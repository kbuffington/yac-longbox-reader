# Fyne UI — Library Browsing Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.
>
> **Do NOT create a git worktree for this work.** Work directly in the current checkout on `master`.

**Goal:** Build a working desktop app you can launch, point at your `.yacreaderlibrary` folder, and browse — folder tree, cover grid, unread-first sort, mark read/unread — per `docs/superpowers/specs/2026-08-03-fyne-ui-design.md`. This is **plan 2 of 3**; it deliberately does not open or display comic pages (that's plan 3, "Reader").

**Architecture:** `internal/enginestate` opens and holds the three long-lived Engine handles (`yacreader.DB`, `yacreader.Writer`, `progress.Store`) for one library and exposes the calls the UI needs, with no GUI dependency of its own. `internal/library` turns the Engine's flat folder list into a tree (`BuildTree`), and implements the Library view (breadcrumb, virtualized cover grid via `widget.GridWrap`, toolbar, context menu) — every Engine call it makes goes through `internal/engineworker.Worker` (built in plan 1) and results are marshaled back to Fyne's UI thread via `fyne.Do`, per the design spec's threading model. `internal/firstrun` is the folder-picker flow used both on first launch and when switching libraries. `cmd/longbox-reader` is the actual application entry point — the first point this repo produces a runnable GUI binary.

**Tech Stack:** Go, Fyne v2 (`fyne.io/fyne/v2`) — introduced as a new dependency in Task 3, the first task that needs it. **Building `cmd/longbox-reader` requires `CGO_ENABLED=1`** (see "A note on cgo" below) — everything else in this plan (`internal/enginestate`, `internal/library` including its widget code and tests, `internal/firstrun`) stays pure Go and builds/tests fine under `CGO_ENABLED=0`, same as before this plan.

---

## Before You Start

Read `docs/superpowers/specs/2026-08-03-fyne-ui-design.md` in full, especially "Screens" (First-run/Settings, Library view) and the "Startup"/"Read/unread from the grid context menu" bullets under Data flow. This plan builds exactly those pieces, using plan 1's `internal/config` and `internal/engineworker` (already implemented — see `docs/superpowers/plans/2026-08-03-fyne-ui-foundations.md`).

**Scope boundary, deliberately:** clicking a comic tile does **not** open it in this plan — no `comic.Open`, no `comic.Session`, no Reader screen. That entire "open and read a comic" flow, including the path-resolution logic and the App controller's view-switching, belongs to plan 3. Comic tiles in this plan support exactly two interactions: showing a cover + read status, and the right-click "mark read/unread" context menu (which works without opening the archive, via `comic.AdoptIfNotPending`/`comic.Checkpoint` from plan 1).

**A note on testing GUI code:** this plan writes Fyne widget code that cannot be visually verified in this environment (no way to see a rendered window or click through it here). Automated tests use Fyne's `test` package (headless, no real display) wherever meaningful. Fyne's real desktop driver marshals `fyne.Do` calls onto the main thread correctly from any goroutine — that's the whole point of it, and exactly why `View`'s production code calls it from inside the engine worker's background goroutine (see Architecture). **Fyne's `test` driver does not do this** — it documents itself as assuming everything runs on a single thread, and its `fyne.Do` is a bare inline call with no marshaling. Calling it from a background goroutine in a test races against the test's own goroutine touching Fyne's internal caches (confirmed directly: intermittent panics deep in Fyne's font-shaping code, and `go test -race` flags a real data race). Task 5 works around this with a small `dispatch func(func())` seam on `View` — `fyne.Do` in production, swapped for a channel-based hand-off to the test's own goroutine in tests — so tests never trigger Fyne widget work from any goroutine but their own. This is a deliberate design choice forced by a real, verified limitation of Fyne's test driver, not a workaround for a bug in this plan's architecture.

One more thing the `dispatch` seam requires getting right, also `go test -race`-confirmed: it must be set *before* `New` kicks off `refreshTree`'s first `worker.Submit`, not after. `New` returning and then a caller overwriting a field on the result is a real, ordinary-looking Go pattern that's wrong here specifically, because `New` doesn't wait for anything — the worker goroutine can already be running the submitted request, and racing to read `v.dispatch`, before the caller's next line executes. That's why the implementation below splits `New` into a thin public wrapper and an unexported `newView` that takes `dispatch` as a constructor argument — tests call `newView` directly with their channel-based dispatch already in hand, so there's no window where the field is written after it could already have been read.

**Actually launching and clicking through the app is manual verification you do yourself after this plan's automated steps pass** — called out explicitly in Task 7, not skipped silently.

**A note on cgo:** `fyne.io/fyne/v2/app` (used only by `cmd/longbox-reader/main.go`, Task 6) pulls in Fyne's desktop driver (glfw/OpenGL), which needs a C compiler — confirmed directly: `go build ./cmd/longbox-reader` fails under `CGO_ENABLED=0` with `github.com/go-gl/gl/v2.1/gl: build constraints exclude all Go files`, and succeeds under `CGO_ENABLED=1` with the MinGW toolchain `CLAUDE.md`'s race-detector instructions already set up (`C:\ProgramData\mingw64\mingw64\bin`). Tasks 6 and 7, wherever they build or run `cmd/longbox-reader`, need:
```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
```
first (and to unset `CGO_ENABLED`/remove that `PATH` entry afterward, same convention as the race-detector instructions). This is a **new, permanent** requirement for building the GUI binary specifically — not a `-race`-only affair like it was before this plan. Task 7 includes updating `CLAUDE.md` to say so.

Every task ends with the relevant package-scoped `go test` passing before moving on. `gofmt -l .` and `go vet ./...` are safe to run after any task.

---

### Task 1: `internal/enginestate` — open/close the Engine handles

**Files:**
- Create: `internal/enginestate/state.go`
- Test: `internal/enginestate/state_test.go`

Opens `yacreader.DB` + `yacreader.Writer` (both against `<libraryDir>/library.ydb`) and `progress.Store`, and exposes the calls the Library view needs. No GUI dependency.

- [ ] **Step 1: Write the failing tests**

Create `internal/enginestate/state_test.go`:

```go
package enginestate

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"longbox-reader/engine/yacreader"
)

// newTestLibrary creates a temp .yacreaderlibrary-shaped directory with a
// small real dataset: a root folder, a "Saga" subfolder, and one comic in
// it -- seeded via raw SQL against the same trimmed schema
// engine/yacreader's own tests use, since schemaSQL there is unexported.
func newTestLibrary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.ydb")
	setupDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer setupDB.Close()
	if _, err := setupDB.Exec(`
		CREATE TABLE comic_info (
			id INTEGER PRIMARY KEY,
			title TEXT,
			numPages INTEGER,
			hash TEXT UNIQUE NOT NULL,
			currentPage INTEGER DEFAULT 1,
			read BOOLEAN DEFAULT 0,
			hasBeenOpened BOOLEAN DEFAULT 0,
			lastTimeOpened INTEGER DEFAULT 0
		);
		CREATE TABLE folder (
			id INTEGER PRIMARY KEY,
			parentId INTEGER NOT NULL,
			name TEXT NOT NULL,
			path TEXT NOT NULL
		);
		CREATE TABLE comic (
			id INTEGER PRIMARY KEY,
			parentId INTEGER NOT NULL,
			comicInfoId INTEGER NOT NULL,
			fileName TEXT NOT NULL,
			path TEXT
		);
		INSERT INTO folder (id, parentId, name, path) VALUES (1, 1, 'root', '/');
		INSERT INTO folder (id, parentId, name, path) VALUES (2, 1, 'Saga', '/Saga');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (1, 'Saga 01', 44, 'saga-01-hash', 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (1, 2, 1, 'Saga 01.cbz', '/Saga/Saga 01.cbz');
	`); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	return dir
}

func TestOpen_ThenClose(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestFolderTree_AndComicsInFolder(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	folders, err := s.FolderTree()
	if err != nil {
		t.Fatalf("FolderTree() error = %v", err)
	}
	if len(folders) != 2 {
		t.Fatalf("FolderTree() returned %d folders, want 2", len(folders))
	}

	comics, err := s.ComicsInFolder(2)
	if err != nil {
		t.Fatalf("ComicsInFolder() error = %v", err)
	}
	if len(comics) != 1 || comics[0].Hash != "saga-01-hash" {
		t.Fatalf("ComicsInFolder(2) = %+v, want one comic with hash saga-01-hash", comics)
	}
}

func TestCoverPath(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	got := s.CoverPath("saga-01-hash")
	want := filepath.Join(dir, "covers", "saga-01-hash.jpg")
	if got != want {
		t.Errorf("CoverPath() = %q, want %q", got, want)
	}
}

func TestSetRead_MarksReadAndChecksPointsToLibrary(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	comics, err := s.ComicsInFolder(2)
	if err != nil || len(comics) != 1 {
		t.Fatalf("ComicsInFolder() = %+v, %v", comics, err)
	}

	if err := s.SetRead(comics[0], true); err != nil {
		t.Fatalf("SetRead() error = %v", err)
	}

	// Verify it landed in library.ydb, not just the local progress store.
	verifyDB, err := yacreader.Open(filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("yacreader.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	updated, err := verifyDB.ComicsInFolder(2)
	if err != nil || len(updated) != 1 {
		t.Fatalf("verify ComicsInFolder() = %+v, %v", updated, err)
	}
	if !updated[0].Read {
		t.Error("comic not marked read in library.ydb after SetRead()")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/enginestate/... -v`
Expected: compile error (package `internal/enginestate` doesn't exist yet).

- [ ] **Step 3: Implement the package**

Create `internal/enginestate/state.go`:

```go
// Package enginestate holds the Engine handles a running app needs for its
// whole lifetime -- the read-only yacreader.DB, the write-only
// yacreader.Writer, and the app's own progress.Store -- and exposes the
// small set of calls the UI layer needs, with no GUI dependency.
package enginestate

import (
	"fmt"
	"path/filepath"

	"longbox-reader/engine/comic"
	"longbox-reader/engine/progress"
	"longbox-reader/engine/yacreader"
)

// State owns the three long-lived Engine handles for one open library.
type State struct {
	libraryDir string
	db         *yacreader.DB
	writer     *yacreader.Writer
	progress   *progress.Store
}

// Open opens library.ydb (both a read connection and a write connection)
// inside libraryDir (a .yacreaderlibrary directory) and the app's own
// progress store at progressPath.
func Open(libraryDir, progressPath string) (*State, error) {
	dbPath := filepath.Join(libraryDir, "library.ydb")

	db, err := yacreader.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("open library: %w", err)
	}
	writer, err := yacreader.OpenWriter(dbPath)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("open library for writing: %w", err)
	}
	store, err := progress.Open(progressPath)
	if err != nil {
		db.Close()
		writer.Close()
		return nil, fmt.Errorf("open progress store: %w", err)
	}

	return &State{libraryDir: libraryDir, db: db, writer: writer, progress: store}, nil
}

// Close closes all three handles, returning the first error encountered
// (but still attempting to close the rest).
func (s *State) Close() error {
	var firstErr error
	if err := s.db.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := s.writer.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := s.progress.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

// FolderTree returns every folder in the library, as a flat list (see
// yacreader.DB.FolderTree).
func (s *State) FolderTree() ([]yacreader.Folder, error) {
	return s.db.FolderTree()
}

// ComicsInFolder returns every comic directly inside folderID.
func (s *State) ComicsInFolder(folderID int64) ([]yacreader.Comic, error) {
	return s.db.ComicsInFolder(folderID)
}

// CoverPath returns hash's expected cover thumbnail path. Callers must
// still check the file exists (a rescan may not have generated one yet).
func (s *State) CoverPath(hash string) string {
	return yacreader.CoverPath(s.libraryDir, hash)
}

// SetRead marks c read or unread from the grid, without opening a
// Session: adopts library.ydb's fresh current-page value if nothing local
// is pending, applies the toggle, then pushes the result back to
// library.ydb.
func (s *State) SetRead(c yacreader.Comic, read bool) error {
	if err := comic.AdoptIfNotPending(s.progress, c.Hash, c.CurrentPage, c.Read); err != nil {
		return err
	}
	if err := s.progress.SetRead(c.Hash, read); err != nil {
		return err
	}
	return comic.Checkpoint(s.progress, s.writer, c.Hash)
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/enginestate/... -v`
Expected: PASS for all tests.

- [ ] **Step 5: Commit**

```bash
git add internal/enginestate/state.go internal/enginestate/state_test.go
git commit -m "Add internal/enginestate: opens and holds the long-lived Engine handles"
```

---

### Task 2: `internal/library` — folder tree building

**Files:**
- Create: `internal/library/tree.go`
- Test: `internal/library/tree_test.go`

- [ ] **Step 1: Write the failing tests**

Create `internal/library/tree_test.go`:

```go
package library

import (
	"testing"

	"longbox-reader/engine/yacreader"
)

func TestBuildTree_LinksChildrenAndFindsRoot(t *testing.T) {
	folders := []yacreader.Folder{
		{ID: 1, ParentID: 1, Name: "root", Path: "/"},
		{ID: 2, ParentID: 1, Name: "Image", Path: "/Image"},
		{ID: 3, ParentID: 2, Name: "Saga", Path: "/Image/Saga"},
	}
	root, err := BuildTree(folders)
	if err != nil {
		t.Fatalf("BuildTree() error = %v", err)
	}
	if root.ID != 1 {
		t.Fatalf("root.ID = %d, want 1", root.ID)
	}
	if len(root.Children) != 1 || root.Children[0].ID != 2 {
		t.Fatalf("root.Children = %+v, want one child with ID 2", root.Children)
	}
	image := root.Children[0]
	if len(image.Children) != 1 || image.Children[0].ID != 3 {
		t.Fatalf("Image's children = %+v, want one child with ID 3", image.Children)
	}
}

func TestBuildTree_NoRoot_ReturnsError(t *testing.T) {
	folders := []yacreader.Folder{
		{ID: 1, ParentID: 2, Name: "a", Path: "/a"},
		{ID: 2, ParentID: 1, Name: "b", Path: "/b"},
	}
	if _, err := BuildTree(folders); err == nil {
		t.Fatal("BuildTree() error = nil, want non-nil (no self-referential root)")
	}
}

func TestBuildTree_OrphanFolder_ReturnsError(t *testing.T) {
	folders := []yacreader.Folder{
		{ID: 1, ParentID: 1, Name: "root", Path: "/"},
		{ID: 2, ParentID: 99, Name: "orphan", Path: "/orphan"},
	}
	if _, err := BuildTree(folders); err == nil {
		t.Fatal("BuildTree() error = nil, want non-nil (parent 99 doesn't exist)")
	}
}

func TestBuildTree_EmptyInput_ReturnsError(t *testing.T) {
	if _, err := BuildTree(nil); err == nil {
		t.Fatal("BuildTree(nil) error = nil, want non-nil")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/library/... -v`
Expected: compile error (package `internal/library` doesn't exist yet).

- [ ] **Step 3: Implement `BuildTree`**

Create `internal/library/tree.go`:

```go
// Package library implements the Fyne UI's library-browsing screen:
// turning the Engine's flat folder list into a navigable tree, and the
// grid/tile widgets that render it.
package library

import (
	"fmt"

	"longbox-reader/engine/yacreader"
)

// Node is one folder in the library tree, with its children already
// linked -- built once from the flat list yacreader.DB.FolderTree()
// returns, since the Engine doesn't expose a tree structure directly.
type Node struct {
	yacreader.Folder
	Children []*Node
}

// BuildTree links folders (as returned by yacreader.DB.FolderTree()) into
// a tree and returns its root. The root is identified by the
// self-referential parentId == id convention library.ydb uses (there is
// no dedicated "is root" column) -- see
// docs/superpowers/specs/2026-08-03-fyne-ui-design.md's Data flow section.
func BuildTree(folders []yacreader.Folder) (*Node, error) {
	nodes := make(map[int64]*Node, len(folders))
	for _, f := range folders {
		nodes[f.ID] = &Node{Folder: f}
	}

	var root *Node
	for _, f := range folders {
		n := nodes[f.ID]
		if f.ParentID == f.ID {
			root = n
			continue
		}
		parent, ok := nodes[f.ParentID]
		if !ok {
			return nil, fmt.Errorf("folder %d (%q) has parentId %d, which is not in the folder list", f.ID, f.Name, f.ParentID)
		}
		parent.Children = append(parent.Children, n)
	}
	if root == nil {
		return nil, fmt.Errorf("no root folder found (no folder with parentId == id) among %d folders", len(folders))
	}
	return root, nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/library/... -v`
Expected: PASS for all tests.

- [ ] **Step 5: Commit**

```bash
git add internal/library/tree.go internal/library/tree_test.go
git commit -m "Add internal/library: build a folder tree from the Engine's flat list"
```

---

### Task 3: `internal/library` — grid tile widget

**Files:**
- Create: `internal/library/tile.go`
- Test: `internal/library/tile_test.go`

This is the first task that needs Fyne. A tile shows a folder icon or
cover image plus a label, and responds to primary taps (open) and
secondary taps (right-click context menu) — `widget.GridWrap` only reports
selection, not per-item tap callbacks, so grid items that need their own
click behavior implement `fyne.Tappable`/`fyne.SecondaryTappable`
themselves.

- [ ] **Step 1: Add the Fyne dependency**

```bash
go get fyne.io/fyne/v2@latest
```

- [ ] **Step 2: Write the failing tests**

Create `internal/library/tile_test.go`:

```go
package library

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestTile_Tapped_InvokesCallback(t *testing.T) {
	tapped := false
	tl := newTile()
	tl.onTapped = func() { tapped = true }
	w := test.NewTempWindow(t, tl)
	w.Resize(fyne.NewSize(100, 100))

	test.Tap(tl)

	if !tapped {
		t.Error("Tapped callback was not invoked")
	}
}

func TestTile_TappedSecondary_InvokesCallback(t *testing.T) {
	var gotEvent *fyne.PointEvent
	tl := newTile()
	tl.onTappedSecondary = func(e *fyne.PointEvent) { gotEvent = e }
	w := test.NewTempWindow(t, tl)
	w.Resize(fyne.NewSize(100, 100))

	test.TapSecondary(tl)

	if gotEvent == nil {
		t.Error("TappedSecondary callback was not invoked")
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `go test ./internal/library/... -run TestTile -v`
Expected: compile error (`newTile` undefined).

- [ ] **Step 4: Implement the tile widget**

Create `internal/library/tile.go`:

```go
package library

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// tile is one grid cell: an image (folder icon or cover) plus a label
// underneath, responding to primary taps (open) and secondary taps
// (context menu). image/label are named fields set directly rather than
// reached into via a generic content container's Objects slice, since
// container layouts don't guarantee a stable Objects ordering to index
// into blindly.
type tile struct {
	widget.BaseWidget
	image             *canvas.Image
	label             *widget.Label
	onTapped          func()
	onTappedSecondary func(*fyne.PointEvent)
}

func newTile() *tile {
	img := canvas.NewImageFromResource(theme.FolderIcon())
	img.FillMode = canvas.ImageFillContain
	t := &tile{image: img, label: widget.NewLabel("")}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tile) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewBorder(nil, t.label, nil, nil, t.image))
}

func (t *tile) Tapped(*fyne.PointEvent) {
	if t.onTapped != nil {
		t.onTapped()
	}
}

func (t *tile) TappedSecondary(e *fyne.PointEvent) {
	if t.onTappedSecondary != nil {
		t.onTappedSecondary(e)
	}
}
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `go test ./internal/library/... -run TestTile -v`
Expected: PASS for both tests.

- [ ] **Step 6: Commit**

```bash
git add go.mod go.sum internal/library/tile.go internal/library/tile_test.go
git commit -m "Add internal/library tile widget and Fyne dependency"
```

---

### Task 4: `internal/firstrun` — folder picker

**Files:**
- Create: `internal/firstrun/firstrun.go`
- Test: `internal/firstrun/firstrun_test.go`

The folder-picker dialog itself (`dialog.NewFolderOpen`) can't be driven
by an automated test the way plain widgets can — it's manually verified
in Task 7. The validation logic it depends on (does the chosen folder
look like a `.yacreaderlibrary` directory?) is pure and gets a real test.

- [ ] **Step 1: Write the failing test**

Create `internal/firstrun/firstrun_test.go`:

```go
package firstrun

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidate_ValidLibraryDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "library.ydb"), []byte("x"), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
	if err := validate(dir); err != nil {
		t.Errorf("validate() error = %v, want nil", err)
	}
}

func TestValidate_MissingLibraryYdb(t *testing.T) {
	dir := t.TempDir()
	if err := validate(dir); err == nil {
		t.Error("validate() error = nil, want non-nil (no library.ydb in dir)")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./internal/firstrun/... -v`
Expected: compile error (package `internal/firstrun` doesn't exist yet).

- [ ] **Step 3: Implement the package**

Create `internal/firstrun/firstrun.go`:

```go
// Package firstrun implements the folder-picker flow used both on first
// launch (no valid library configured yet) and from the Library view's
// settings gear (switching libraries).
package firstrun

import (
	"fmt"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
)

// PickLibrary opens a folder picker over win, expecting the user to choose
// a .yacreaderlibrary directory (validated by checking library.ydb exists
// inside it). onChosen is called with the chosen directory's OS path if
// valid; onCancelled is called if the user dismisses the dialog without
// choosing, or chooses an invalid folder (after an error dialog explains
// why).
func PickLibrary(win fyne.Window, onChosen func(dir string), onCancelled func()) {
	dialog.NewFolderOpen(func(uri fyne.ListableURI, err error) {
		if err != nil {
			dialog.ShowError(err, win)
			onCancelled()
			return
		}
		if uri == nil {
			onCancelled()
			return
		}
		dir := uri.Path()
		if err := validate(dir); err != nil {
			dialog.ShowError(err, win)
			onCancelled()
			return
		}
		onChosen(dir)
	}, win).Show()
}

// validate reports an error if dir doesn't look like a .yacreaderlibrary
// directory (no library.ydb file inside it).
func validate(dir string) error {
	dbPath := filepath.Join(dir, "library.ydb")
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("%q doesn't look like a .yacreaderlibrary folder (no library.ydb inside it)", dir)
	}
	return nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `go test ./internal/firstrun/... -v`
Expected: PASS for both tests.

- [ ] **Step 5: Commit**

```bash
git add internal/firstrun/firstrun.go internal/firstrun/firstrun_test.go
git commit -m "Add internal/firstrun: library folder picker + validation"
```

---

### Task 5: `internal/library` — the Library view

**Files:**
- Create: `internal/library/view.go`
- Test: `internal/library/view_test.go`

The main piece: breadcrumb, virtualized cover grid, unread-first toggle,
settings gear, and the right-click mark-read/unread context menu. Every
Engine call goes through the `engineworker.Worker` from plan 1 and comes
back via `View.dispatch` (production: `fyne.Do`; see "A note on testing
GUI code" above for why tests override it).

- [ ] **Step 1: Write the failing tests**

Create `internal/library/view_test.go`:

```go
package library

import (
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/engineworker"
)

type fakeEngine struct {
	folders      []yacreader.Folder
	comics       map[int64][]yacreader.Comic
	setReadCalls []setReadCall
}

type setReadCall struct {
	hash string
	read bool
}

func (f *fakeEngine) FolderTree() ([]yacreader.Folder, error)            { return f.folders, nil }
func (f *fakeEngine) ComicsInFolder(id int64) ([]yacreader.Comic, error) { return f.comics[id], nil }
func (f *fakeEngine) CoverPath(hash string) string                       { return "" } // never exists -> broken-image placeholder
func (f *fakeEngine) SetRead(c yacreader.Comic, read bool) error {
	f.setReadCalls = append(f.setReadCalls, setReadCall{hash: c.Hash, read: read})
	return nil
}

// newTestView builds a View wired to a channel-based dispatch instead of
// the real fyne.Do: View's production code calls dispatch from inside
// engineworker.Worker's background goroutine (correct against the real
// Fyne driver, which marshals fyne.Do onto the main thread from any
// goroutine) -- but Fyne's test driver does not do that marshaling, and
// calling it cross-goroutine there races against the test's own goroutine
// touching Fyne's internal caches. Routing dispatch through a channel and
// running the received closure on drainOne's caller (the test's own
// goroutine, every time) keeps all Fyne widget work on a single goroutine
// in tests, sidestepping that limitation entirely.
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	// Uses the unexported newView (not New) to install the test dispatch
	// *before* the constructor kicks off refreshTree's worker.Submit --
	// setting v.dispatch on the *View New returns, one line later, is too
	// late: the worker goroutine can read v.dispatch to invoke its
	// callback before this goroutine's next line overwrites it. This is a
	// real, go-test-race-confirmed race, not a hypothetical one -- see
	// newView's doc comment.
	v := newView(win, worker, state, onSettings, func(fn func()) { pending <- fn })
	return v, pending
}

// drainOne waits for one dispatched closure and runs it on the calling
// (test) goroutine, then returns. Fails the test if none arrives within
// 2 seconds. Note that a fresh View's initial load is two dispatch hops,
// not one -- refreshTree's dispatched closure sets root/path and calls
// refreshComicsAndGrid, which submits a *second* worker request; only
// that second request's dispatched closure actually populates
// cachedItems. Callers waiting on the initial load need two drainOne
// calls, not one (confirmed directly: one call leaves cachedItems empty).
func drainOne(t *testing.T, pending chan func()) {
	t.Helper()
	select {
	case fn := <-pending:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("expected a dispatched UI update, got none within 2s")
	}
}

func TestBuildItems_FoldersFirstThenAlphabeticalComics(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}, Children: []*Node{
		{Folder: yacreader.Folder{ID: 2, Name: "Saga"}},
	}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "B Comic"},
		{Hash: "h2", Title: "A Comic"},
	}
	items := buildItems(path, comics, false)
	if len(items) != 3 {
		t.Fatalf("len(items) = %d, want 3", len(items))
	}
	if items[0].folder == nil || items[0].folder.Name != "Saga" {
		t.Errorf("items[0] = %+v, want the Saga folder first", items[0])
	}
	if items[1].comic == nil || items[1].comic.Title != "A Comic" {
		t.Errorf("items[1] = %+v, want A Comic", items[1])
	}
	if items[2].comic == nil || items[2].comic.Title != "B Comic" {
		t.Errorf("items[2] = %+v, want B Comic", items[2])
	}
}

func TestBuildItems_UnreadFirst(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "A Comic", Read: true},
		{Hash: "h2", Title: "Z Comic", Read: false},
	}
	items := buildItems(path, comics, true)
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if items[0].comic == nil || items[0].comic.Hash != "h2" {
		t.Errorf("items[0] = %+v, want the unread comic (h2) first", items[0])
	}
}

func TestView_RendersFoldersThenComics(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga"},
		},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", Title: "B Comic", FileName: "b.cbz"},
				{ID: 2, FolderID: 1, Hash: "h2", Title: "A Comic", FileName: "a.cbz"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {})
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // 1/2: folder tree load, which kicks off the comics load
	drainOne(t, pending) // 2/2: comics load, which actually populates cachedItems

	if len(v.cachedItems) != 3 { // 1 subfolder + 2 comics
		t.Fatalf("len(cachedItems) = %d, want 3", len(v.cachedItems))
	}
	if v.cachedItems[0].folder == nil || v.cachedItems[0].folder.Name != "Saga" {
		t.Errorf("cachedItems[0] = %+v, want the Saga folder first", v.cachedItems[0])
	}
}

func TestView_ContextMenuMarksRead(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A Comic", FileName: "a.cbz", Read: false}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {})
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // 1/2: folder tree load, which kicks off the comics load
	drainOne(t, pending) // 2/2: comics load, which actually populates cachedItems

	if len(v.cachedItems) != 1 {
		t.Fatalf("len(cachedItems) = %d, want 1", len(v.cachedItems))
	}

	v.setRead(*v.cachedItems[0].comic, true)
	drainOne(t, pending) // setRead's checkpoint result

	if len(engine.setReadCalls) != 1 || engine.setReadCalls[0] != (setReadCall{hash: "h1", read: true}) {
		t.Errorf("setReadCalls = %+v, want one {h1 true}", engine.setReadCalls)
	}
	if !v.comics[0].Read {
		t.Error("comics[0].Read = false, want true after setRead")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/library/... -run 'TestBuildItems|TestView' -v`
Expected: compile error (`buildItems`, `New`, `View` undefined).

- [ ] **Step 3: Implement the view**

Create `internal/library/view.go`:

```go
package library

import (
	"os"
	"sort"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/engineworker"
)

// Engine is the subset of *enginestate.State the Library view needs.
// Declared here rather than importing enginestate directly, so this
// package doesn't need to know how its caller opens/holds Engine handles
// -- only that these four calls exist. Satisfied by *enginestate.State.
type Engine interface {
	FolderTree() ([]yacreader.Folder, error)
	ComicsInFolder(folderID int64) ([]yacreader.Comic, error)
	CoverPath(hash string) string
	SetRead(c yacreader.Comic, read bool) error
}

type gridItem struct {
	folder *Node
	comic  *yacreader.Comic
}

// buildItems returns the current folder's (path's last entry) child
// folders followed by its comics, folders alphabetical by name, comics
// either alphabetical by title (falling back to file name if title is
// empty) or, if unreadFirst is set, unread comics first and alphabetical
// within each group.
func buildItems(path []*Node, comics []yacreader.Comic, unreadFirst bool) []gridItem {
	if len(path) == 0 {
		return nil
	}
	current := path[len(path)-1]

	children := append([]*Node(nil), current.Children...)
	sort.Slice(children, func(i, j int) bool { return children[i].Name < children[j].Name })

	sorted := append([]yacreader.Comic(nil), comics...)
	sort.Slice(sorted, func(i, j int) bool {
		if unreadFirst && sorted[i].Read != sorted[j].Read {
			return !sorted[i].Read
		}
		return comicSortKey(sorted[i]) < comicSortKey(sorted[j])
	})

	items := make([]gridItem, 0, len(children)+len(sorted))
	for _, c := range children {
		items = append(items, gridItem{folder: c})
	}
	for i := range sorted {
		items = append(items, gridItem{comic: &sorted[i]})
	}
	return items
}

func comicSortKey(c yacreader.Comic) string {
	if c.Title != "" {
		return c.Title
	}
	return c.FileName
}

// View is the library-browsing screen.
type View struct {
	worker *engineworker.Worker
	state  Engine
	win    fyne.Window

	// dispatch marshals a closure that touches Fyne widgets onto the
	// correct goroutine. Set to fyne.Do by New -- fyne.Do is documented
	// as safe to call from any goroutine, which is exactly why it's used
	// here rather than requiring every worker callback to hop back
	// through some other channel itself. Tests override this field
	// directly (this file's tests live in package library) to route
	// through a channel instead, since Fyne's headless test driver -
	// unlike the real desktop driver - does not marshal fyne.Do calls
	// made from a background goroutine, and calling it that way in a
	// test races against the test's own goroutine.
	dispatch func(func())

	root        *Node
	path        []*Node
	comics      []yacreader.Comic
	unreadFirst bool
	cachedItems []gridItem

	breadcrumbRow *fyne.Container
	grid          *widget.GridWrap
	container     *fyne.Container
}

// New builds a Library view and immediately starts loading the folder
// tree (see refreshTree) -- the grid is empty until that async load
// completes. onSettings is called when the settings gear is tapped (the
// caller wires this to firstrun.PickLibrary).
func New(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func()) *View {
	return newView(win, worker, state, onSettings, fyne.Do)
}

// newView is New's real constructor, taking dispatch explicitly so tests
// can install their channel-based dispatch (see view_test.go) *before*
// refreshTree ever runs -- not after New returns. Setting v.dispatch only
// after New(...) kicked off refreshTree's worker.Submit would race: the
// worker goroutine can read v.dispatch to invoke a callback before the
// caller's next line overwrites it (confirmed directly: go test -race
// flagged exactly this when the field was mutated post-construction
// instead).
func newView(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), dispatch func(func())) *View {
	v := &View{worker: worker, state: state, win: win, dispatch: dispatch}

	unreadCheck := widget.NewCheck("Unread first", func(checked bool) {
		v.unreadFirst = checked
		v.refreshGrid()
	})
	settingsBtn := widget.NewButtonWithIcon("", theme.SettingsIcon(), onSettings)
	toolbar := container.NewHBox(unreadCheck, layout.NewSpacer(), settingsBtn)

	v.breadcrumbRow = container.NewHBox()
	v.grid = widget.NewGridWrap(v.itemCount, v.createItem, v.updateItem)

	v.container = container.NewBorder(
		container.NewVBox(v.breadcrumbRow, toolbar),
		nil, nil, nil,
		v.grid,
	)

	v.refreshTree()
	return v
}

// CanvasObject returns the view's root canvas object, ready to set as a
// window's content.
func (v *View) CanvasObject() fyne.CanvasObject {
	return v.container
}

func (v *View) itemCount() int { return len(v.cachedItems) }

func (v *View) createItem() fyne.CanvasObject {
	return newTile()
}

func (v *View) updateItem(id widget.GridWrapItemID, obj fyne.CanvasObject) {
	t := obj.(*tile)
	item := v.cachedItems[id]

	if item.folder != nil {
		folder := item.folder
		t.image.Resource = theme.FolderIcon()
		t.image.File = ""
		t.label.SetText(folder.Name)
		t.onTapped = func() { v.openFolder(folder) }
		t.onTappedSecondary = nil
	} else {
		c := *item.comic
		if cover := v.state.CoverPath(c.Hash); fileExists(cover) {
			t.image.File = cover
			t.image.Resource = nil
		} else {
			t.image.Resource = theme.BrokenImageIcon()
			t.image.File = ""
		}
		// The design spec calls for "a small read-status badge in the
		// corner"; a checkmark prefix on the label is a deliberate v1
		// simplification of that (same information, no corner-overlay
		// layout code to get right without being able to see it
		// rendered) -- revisit for visual polish once this can actually
		// be seen running.
		title := comicSortKey(c)
		if c.Read {
			title = "✓ " + title
		}
		t.label.SetText(title)
		t.onTapped = nil // opening a comic is plan 3's scope, not this one
		t.onTappedSecondary = func(e *fyne.PointEvent) { v.showComicMenu(c, e) }
	}
	t.image.Refresh()
	t.Refresh()
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (v *View) refreshTree() {
	v.worker.Submit(func() (any, error) {
		folders, err := v.state.FolderTree()
		if err != nil {
			return nil, err
		}
		return BuildTree(folders)
	}, func(result any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			root := result.(*Node)
			v.root = root
			v.path = []*Node{root}
			v.refreshComicsAndGrid()
		})
	})
}

func (v *View) openFolder(n *Node) {
	v.path = append(v.path, n)
	v.refreshComicsAndGrid()
}

func (v *View) openBreadcrumb(index int) {
	v.path = v.path[:index+1]
	v.refreshComicsAndGrid()
}

func (v *View) refreshComicsAndGrid() {
	current := v.path[len(v.path)-1]
	v.worker.Submit(func() (any, error) {
		return v.state.ComicsInFolder(current.ID)
	}, func(result any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			v.comics = result.([]yacreader.Comic)
			v.refreshGrid()
			v.refreshBreadcrumb()
		})
	})
}

func (v *View) refreshGrid() {
	v.cachedItems = buildItems(v.path, v.comics, v.unreadFirst)
	v.grid.Refresh()
}

func (v *View) refreshBreadcrumb() {
	v.breadcrumbRow.RemoveAll()
	for i, n := range v.path {
		idx := i
		label := n.Name
		if i == 0 {
			label = "Library"
		}
		btn := widget.NewButton(label, func() { v.openBreadcrumb(idx) })
		btn.Importance = widget.LowImportance
		v.breadcrumbRow.Add(btn)
		if i < len(v.path)-1 {
			v.breadcrumbRow.Add(widget.NewLabel(">"))
		}
	}
	v.breadcrumbRow.Refresh()
}

func (v *View) showComicMenu(c yacreader.Comic, e *fyne.PointEvent) {
	label := "Mark read"
	newRead := true
	if c.Read {
		label = "Mark unread"
		newRead = false
	}
	menu := fyne.NewMenu("", fyne.NewMenuItem(label, func() { v.setRead(c, newRead) }))
	widget.NewPopUpMenu(menu, v.win.Canvas()).ShowAtPosition(e.AbsolutePosition)
}

func (v *View) setRead(c yacreader.Comic, read bool) {
	v.worker.Submit(func() (any, error) {
		return nil, v.state.SetRead(c, read)
	}, func(_ any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			for i := range v.comics {
				if v.comics[i].Hash == c.Hash {
					v.comics[i].Read = read
					break
				}
			}
			v.refreshGrid()
		})
	})
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/library/... -v`
Expected: PASS for all tests, including the tile tests from Task 3 and the
tree tests from Task 2.

- [ ] **Step 5: Run with the race detector**

This package is exactly where the two real races described in "A note on
testing GUI code" above were caught — worth confirming directly, not just
trusting the fix:

```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go test ./internal/library/... -race -count=1
unset CGO_ENABLED
export PATH=$(echo "$PATH" | sed 's|/c/ProgramData/mingw64/mingw64/bin:||')
```
Expected: PASS, no data races reported.

- [ ] **Step 6: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "Add the Library view: breadcrumb, grid, toolbar, mark read/unread"
```

---

### Task 6: `cmd/longbox-reader` — application entry point

**Files:**
- Create: `cmd/longbox-reader/main.go`

This is the first runnable GUI binary in this repo. No automated test —
building it is the correctness check; running it is Task 7's manual step.

- [ ] **Step 1: Write the entry point**

Create `cmd/longbox-reader/main.go`:

```go
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/dialog"

	"longbox-reader/internal/config"
	"longbox-reader/internal/enginestate"
	"longbox-reader/internal/engineworker"
	"longbox-reader/internal/firstrun"
	"longbox-reader/internal/library"
)

type application struct {
	win        fyne.Window
	worker     *engineworker.Worker
	configPath string
	cfg        config.Config
	state      *enginestate.State
}

func (a *application) openLibrary(dir string) {
	progressPath := filepath.Join(filepath.Dir(a.configPath), "progress.db")
	state, err := enginestate.Open(dir, progressPath)
	if err != nil {
		dialog.ShowError(err, a.win)
		return
	}
	if a.state != nil {
		a.state.Close()
	}
	a.state = state
	a.cfg.LibraryDir = dir
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
	view := library.New(a.win, a.worker, a.state, a.pickLibrary)
	a.win.SetContent(view.CanvasObject())
}

func (a *application) pickLibrary() {
	firstrun.PickLibrary(a.win, a.openLibrary, func() {})
}

func main() {
	fyneApp := app.New()
	win := fyneApp.NewWindow("Longbox Reader")

	configPath, err := config.Path()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	cfg, _ := config.Load(configPath)

	a := &application{
		win:        win,
		worker:     engineworker.New(),
		configPath: configPath,
		cfg:        cfg,
	}

	if cfg.WindowWidth > 0 && cfg.WindowHeight > 0 {
		win.Resize(fyne.NewSize(float32(cfg.WindowWidth), float32(cfg.WindowHeight)))
	} else {
		win.Resize(fyne.NewSize(1024, 768))
	}

	win.SetOnClosed(func() {
		size := win.Canvas().Size()
		a.cfg.WindowWidth = int(size.Width)
		a.cfg.WindowHeight = int(size.Height)
		config.Save(a.configPath, a.cfg)
		a.worker.Close()
		if a.state != nil {
			a.state.Close()
		}
	})

	if cfg.LibraryDir != "" {
		a.openLibrary(cfg.LibraryDir)
	} else {
		a.pickLibrary()
	}

	win.ShowAndRun()
}
```

- [ ] **Step 2: Build it**

Per "A note on cgo" above, `cmd/longbox-reader` needs `CGO_ENABLED=1` and
the MinGW toolchain on `PATH` — a plain `go build` here fails with
`github.com/go-gl/gl/v2.1/gl: build constraints exclude all Go files`:

```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go build -o bin/longbox-reader.exe ./cmd/longbox-reader
unset CGO_ENABLED
export PATH=$(echo "$PATH" | sed 's|/c/ProgramData/mingw64/mingw64/bin:||')
```
Expected: builds cleanly.

- [ ] **Step 3: Commit**

```bash
git add cmd/longbox-reader/main.go
git commit -m "Add cmd/longbox-reader: the application entry point"
```

---

### Task 7: Final verification

- [ ] **Step 1: Full build and static checks**

`go build ./...` and `go vet ./...` both need `CGO_ENABLED=1` now, since
both have to compile `cmd/longbox-reader` (`go vet` type-checks packages
the same way `go build` does, hitting the identical `github.com/go-gl/gl`
build-constraint failure otherwise — confirmed directly, not assumed).
`gofmt -l .` is unaffected, since it never compiles anything:

```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go build ./...
go vet ./...
unset CGO_ENABLED
export PATH=$(echo "$PATH" | sed 's|/c/ProgramData/mingw64/mingw64/bin:||')

gofmt -l .
```
Expected: all clean, `gofmt -l .` prints nothing.

- [ ] **Step 2: Full test suite**

Also needs `CGO_ENABLED=1`: `go test ./...` still tries to build every
package matched by `./...`, including `cmd/longbox-reader`, even though it
has no test files of its own — a package that fails to build reports as a
test failure (`FAIL ... [setup failed]`), not a silent skip. (An earlier
version of this plan claimed otherwise; that was wrong, caught by actually
running this command without cgo.)

```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go test ./...
unset CGO_ENABLED
export PATH=$(echo "$PATH" | sed 's|/c/ProgramData/mingw64/mingw64/bin:||')
```
Expected: all packages PASS, `cmd/longbox-reader` and `cmd/enginecli` both
reporting `[no test files]` rather than a build failure.

- [ ] **Step 3: Update `CLAUDE.md`**

`CLAUDE.md`'s Commands section currently says building this repo needs
"pure Go, no cgo needed" and that cgo is only for `-race` runs ("unset
`CGO_ENABLED` and remove that `PATH` entry afterward -- the shipping build
is `CGO_ENABLED=0`"). That's no longer true for `cmd/longbox-reader`. Add,
right after the existing race-detector bash block:

```markdown
**Building the GUI** (`cmd/longbox-reader`) also needs the same
`CGO_ENABLED=1` + MinGW setup — Fyne's desktop driver (`fyne.io/fyne/v2/app`)
needs a C compiler, unlike everything else in this repo. `go build ./...`
only needs it because it includes this package; every other package here
still builds and tests fine under `CGO_ENABLED=0`.
```

```bash
git add CLAUDE.md
git commit -m "Note the GUI build's new cgo requirement in CLAUDE.md"
```

- [ ] **Step 4: Manual smoke test (you do this yourself)**

This step needs a real display and human interaction — it can't be
automated in this environment. Run:

```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go build -o bin/longbox-reader.exe ./cmd/longbox-reader
unset CGO_ENABLED
export PATH=$(echo "$PATH" | sed 's|/c/ProgramData/mingw64/mingw64/bin:||')
./bin/longbox-reader.exe
```

On first launch, point it at a real `.yacreaderlibrary` directory (a copy
is safer than the live one, matching the caution used in the
progress-sync plan's own manual verification step). Confirm:
- The folder tree/grid renders subfolders and covers.
- Clicking a subfolder drills in; the breadcrumb updates and lets you
  click back up.
- The "Unread first" checkbox re-sorts the grid.
- Right-clicking a comic shows "Mark read"/"Mark unread" and toggling it
  updates the badge in the grid.
- The settings gear reopens the folder picker.
- Closing and relaunching the app remembers the library and window size.

- [ ] **Step 5: Final commit (if any cleanup was needed)**

If Steps 1–2 required any fixes beyond what Step 3 already committed,
commit them now with a clear message. Otherwise, this task is done once
Steps 1–2 pass and Step 4 has been manually confirmed.
