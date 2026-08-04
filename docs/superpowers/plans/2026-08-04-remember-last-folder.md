# Remember Last Folder Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.
>
> **Do NOT create a git worktree for this work.** Work directly in the current checkout on `master`, matching how the rest of `internal/library`/`cmd/longbox-reader` has been built so far.

**Goal:** On startup, the Library view opens to the folder the user was last browsing (not always the library root). If that folder no longer exists (deleted, moved, or the whole library was rescanned and the path is gone), fall back to the library root instead of erroring.

**Architecture:** The last-visited folder is persisted as a plain path string (e.g. `/Image/Saga`) in the existing `internal/config` JSON file, alongside `LibraryDir`/`WindowWidth`/`WindowHeight` — no new persistence mechanism. Path, not YACReader's internal folder `ID`, is the identity used: this codebase already treats YACReader's internal row IDs as unstable across rescans (that's exactly why `engine/progress` keys comics by content hash instead of ID), and the same reasoning applies to folders. `internal/library.View` gains a `FindPathChain` tree lookup (resolves a path string to the breadcrumb chain from root down to that folder, or `nil` if not found — `nil` is the "fall back to root" signal, not an error) and an `onFolderChanged` callback fired on every navigation, so `cmd/longbox-reader/main.go` can save the current folder to config after every folder change, not just on clean window close — matching how this app already treats progress/config durability as "save eagerly, don't wait for a graceful exit."

**Tech Stack:** Go, Fyne v2 `widget/test` package for View tests (same as the existing `internal/library` tests) — no new dependencies.

---

## Before You Start

Read `internal/library/view.go` and `internal/library/tree.go` in full before starting Task 3 — this plan modifies both directly rather than adding new files, since the new behavior (resolving/tracking the current folder) is squarely within what those two files already own.

**A note on testing this:** Like the rest of `internal/library`, View-level tests use Fyne's headless `test` package and the existing `dispatch func(func())` seam (`newTestView` in `view_test.go`) to keep all widget work on the test's own goroutine. **Actually launching the app, navigating to a nested folder, restarting, and confirming it reopens there (and that deleting that folder externally and restarting falls back to root) is manual verification you do yourself after Task 4's automated steps pass** — called out explicitly in Task 4, not skipped silently.

Every task ends with the relevant package-scoped `go test` passing before moving on. `gofmt -l .` and `go vet ./...` are safe to run after any task. Tasks 1–3 touch only `internal/config` and `internal/library`, which build and test fine under `CGO_ENABLED=0`. Task 4 touches `cmd/longbox-reader`, which needs the cgo setup CLAUDE.md documents:
```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
```

---

### Task 1: `internal/config` — add `LastFolderPath`

**Files:**
- Modify: `internal/config/config.go`
- Test: `internal/config/config_test.go`

- [ ] **Step 1: Write the failing test**

In `internal/config/config_test.go`, change `TestSave_ThenLoad_RoundTrips` to include the new field:

```go
func TestSave_ThenLoad_RoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	want := Config{LibraryDir: `F:\Comics\Image\.yacreaderlibrary`, WindowWidth: 1280, WindowHeight: 800, LastFolderPath: "/Image/Saga"}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, ok := Load(path)
	if !ok {
		t.Fatal("Load() ok = false after Save(), want true")
	}
	if got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/config/... -run TestSave_ThenLoad_RoundTrips -v`
Expected: FAIL — compile error, `unknown field LastFolderPath in struct literal`.

- [ ] **Step 3: Add the field**

In `internal/config/config.go`, add `LastFolderPath` to `Config`:

```go
type Config struct {
	LibraryDir     string `json:"libraryDir"`
	WindowWidth    int    `json:"windowWidth,omitempty"`
	WindowHeight   int    `json:"windowHeight,omitempty"`
	LastFolderPath string `json:"lastFolderPath,omitempty"`
}
```

- [ ] **Step 4: Run the test to verify it passes**

Run: `go test ./internal/config/... -v`
Expected: PASS (all tests in the package, not just the one changed).

- [ ] **Step 5: Commit**

```bash
git add internal/config/config.go internal/config/config_test.go
git commit -m "Add LastFolderPath to config for remembering the last-browsed folder"
```

---

### Task 2: `internal/library/tree.go` — `FindPathChain`

**Files:**
- Modify: `internal/library/tree.go`
- Test: `internal/library/tree_test.go`

Resolves a folder `Path` string to the chain of ancestor nodes from root down to (and including) the match — the whole chain, not just the leaf, because `View.path` is a breadcrumb trail. Returns `nil` if no folder in the tree has that path, which the caller (Task 3) treats as "fall back to root," not an error.

- [ ] **Step 1: Write the failing tests**

Add to `internal/library/tree_test.go`:

```go
func TestFindPathChain_ResolvesNestedFolder(t *testing.T) {
	folders := []yacreader.Folder{
		{ID: 1, ParentID: 1, Name: "root", Path: "/"},
		{ID: 2, ParentID: 1, Name: "Image", Path: "/Image"},
		{ID: 3, ParentID: 2, Name: "Saga", Path: "/Image/Saga"},
	}
	root, err := BuildTree(folders)
	if err != nil {
		t.Fatalf("BuildTree() error = %v", err)
	}
	chain := FindPathChain(root, "/Image/Saga")
	if len(chain) != 3 {
		t.Fatalf("len(chain) = %d, want 3 (root, Image, Saga)", len(chain))
	}
	if chain[0].ID != 1 || chain[1].ID != 2 || chain[2].ID != 3 {
		t.Errorf("chain IDs = [%d %d %d], want [1 2 3]", chain[0].ID, chain[1].ID, chain[2].ID)
	}
}

func TestFindPathChain_ResolvesRootItself(t *testing.T) {
	folders := []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}
	root, err := BuildTree(folders)
	if err != nil {
		t.Fatalf("BuildTree() error = %v", err)
	}
	chain := FindPathChain(root, "/")
	if len(chain) != 1 || chain[0].ID != 1 {
		t.Fatalf("chain = %+v, want just the root", chain)
	}
}

func TestFindPathChain_UnknownPath_ReturnsNil(t *testing.T) {
	folders := []yacreader.Folder{
		{ID: 1, ParentID: 1, Name: "root", Path: "/"},
		{ID: 2, ParentID: 1, Name: "Image", Path: "/Image"},
	}
	root, err := BuildTree(folders)
	if err != nil {
		t.Fatalf("BuildTree() error = %v", err)
	}
	if chain := FindPathChain(root, "/does-not-exist"); chain != nil {
		t.Errorf("FindPathChain() = %+v, want nil for an unknown path", chain)
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/library/... -run TestFindPathChain -v`
Expected: FAIL — compile error, `undefined: FindPathChain`.

- [ ] **Step 3: Implement `FindPathChain`**

Add to `internal/library/tree.go`:

```go
// FindPathChain returns the chain of nodes from root down to (and
// including) the folder whose Path equals target, or nil if no folder in
// the tree has that path -- the caller's cue to fall back to a default
// (e.g. the root) rather than treat this as an error, since the target
// folder having been deleted, moved, or renamed since it was last
// recorded is an expected, non-exceptional case.
func FindPathChain(root *Node, target string) []*Node {
	if root.Path == target {
		return []*Node{root}
	}
	for _, c := range root.Children {
		if chain := FindPathChain(c, target); chain != nil {
			return append([]*Node{root}, chain...)
		}
	}
	return nil
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/library/... -v`
Expected: PASS (all tests in the package).

- [ ] **Step 5: Commit**

```bash
git add internal/library/tree.go internal/library/tree_test.go
git commit -m "Add FindPathChain to resolve a saved folder path back to a breadcrumb chain"
```

---

### Task 3: `internal/library.View` — resolve and report the current folder

**Files:**
- Modify: `internal/library/view.go`
- Test: `internal/library/view_test.go`

`View` gets two new constructor inputs: `initialFolderPath string` (consumed once, right after the tree loads) and `onFolderChanged func(string)` (called with the new current folder's `Path` after that initial resolution, and again on every subsequent `openFolder`/`openBreadcrumb`). Neither is ever `nil` in practice — same convention as the existing `onSettings func()` parameter, which also has no nil-guard.

- [ ] **Step 1: Update the test helper and existing call sites**

In `internal/library/view_test.go`, change `newTestView` to take and forward the two new parameters:

```go
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), initialFolderPath string, onFolderChanged func(string)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, onSettings, initialFolderPath, onFolderChanged, func(fn func()) { pending <- fn })
	return v, pending
}
```

Update its two existing call sites (`TestView_RendersFoldersThenComics` and `TestView_ContextMenuMarksRead`) — neither cares about the new behavior, so pass a no-op:

```go
v, pending := newTestView(win, worker, engine, func() {}, "", func(string) {})
```

- [ ] **Step 2: Write the new failing tests**

Add to `internal/library/view_test.go`:

```go
func TestView_InitialFolderPath_ResolvesToSavedFolder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga"},
		},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "Root Comic", FileName: "root.cbz"}},
			2: {{ID: 2, FolderID: 2, Hash: "h2", Title: "Saga Comic", FileName: "saga.cbz"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, "/Saga", func(string) {})
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // 1/2: folder tree load, which resolves initialFolderPath and kicks off the comics load
	drainOne(t, pending) // 2/2: comics load, which actually populates cachedItems

	if len(v.path) != 2 || v.path[1].Name != "Saga" {
		t.Fatalf("v.path = %+v, want [root Saga]", v.path)
	}
	if len(v.cachedItems) != 1 || v.cachedItems[0].comic == nil || v.cachedItems[0].comic.Title != "Saga Comic" {
		t.Fatalf("cachedItems = %+v, want the Saga folder's one comic", v.cachedItems)
	}
}

func TestView_InitialFolderPath_UnknownFolder_FallsBackToRoot(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "Root Comic", FileName: "root.cbz"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, "/deleted-folder", func(string) {})
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.path) != 1 || v.path[0].Name != "root" {
		t.Fatalf("v.path = %+v, want just [root] (fallback)", v.path)
	}
}

func TestView_OpenFolder_NotifiesFolderChanged(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga"},
		},
		comics: map[int64][]yacreader.Comic{},
	}
	worker := engineworker.New()
	defer worker.Close()

	var notified []string
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, "", func(p string) { notified = append(notified, p) })
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // folder tree load -- also fires the initial notify (root, since initialFolderPath is "")
	drainOne(t, pending) // comics load

	v.openFolder(v.root.Children[0])
	drainOne(t, pending) // the comics load kicked off by openFolder

	if len(notified) != 2 || notified[0] != "/" || notified[1] != "/Saga" {
		t.Fatalf("notified = %v, want [\"/\" \"/Saga\"] (initial root, then Saga)", notified)
	}
}
```

- [ ] **Step 3: Run the tests to verify they fail**

Run: `go test ./internal/library/... -v`
Expected: FAIL — compile error (`newView` doesn't accept 7 arguments yet).

- [ ] **Step 4: Thread the new parameters through `View`**

In `internal/library/view.go`, add two fields to the `View` struct (near `dispatch`):

```go
	initialFolderPath string
	onFolderChanged   func(string)
```

Change `New` and `newView`:

```go
// New builds a Library view and immediately starts loading the folder
// tree (see refreshTree) -- the grid is empty until that async load
// completes. onSettings is called when the settings gear is tapped (the
// caller wires this to firstrun.PickLibrary). initialFolderPath, if it
// matches a folder in the loaded tree, is opened instead of the root;
// onFolderChanged is called with the current folder's Path after that
// initial resolution and on every subsequent navigation, so the caller
// can persist it.
func New(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), initialFolderPath string, onFolderChanged func(string)) *View {
	return newView(win, worker, state, onSettings, initialFolderPath, onFolderChanged, fyne.Do)
}

// newView is New's real constructor, taking dispatch explicitly so tests
// can install their channel-based dispatch (see view_test.go) *before*
// refreshTree ever runs -- not after New returns. Setting v.dispatch only
// after New(...) kicked off refreshTree's worker.Submit would race: the
// worker goroutine can read v.dispatch to invoke a callback before the
// caller's next line overwrites it (confirmed directly: go test -race
// flagged exactly this when the field was mutated post-construction
// instead).
func newView(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), initialFolderPath string, onFolderChanged func(string), dispatch func(func())) *View {
	v := &View{worker: worker, state: state, win: win, dispatch: dispatch, initialFolderPath: initialFolderPath, onFolderChanged: onFolderChanged}
```

(The rest of `newView`'s body is unchanged.)

- [ ] **Step 5: Resolve `initialFolderPath` and notify on every navigation**

In `refreshTree`, resolve the saved path once the tree loads:

```go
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
			if chain := FindPathChain(root, v.initialFolderPath); chain != nil {
				v.path = chain
			}
			v.notifyFolderChanged()
			v.refreshComicsAndGrid()
		})
	})
}
```

Add `notifyFolderChanged` and call it from `openFolder`/`openBreadcrumb`:

```go
func (v *View) notifyFolderChanged() {
	v.onFolderChanged(v.path[len(v.path)-1].Path)
}

func (v *View) openFolder(n *Node) {
	v.path = append(v.path, n)
	v.notifyFolderChanged()
	v.refreshComicsAndGrid()
}

func (v *View) openBreadcrumb(index int) {
	v.path = v.path[:index+1]
	v.notifyFolderChanged()
	v.refreshComicsAndGrid()
}
```

Note: `FindPathChain(root, "")` correctly returns `nil` (no folder has an empty `Path`), so passing `initialFolderPath == ""` — the first-run case, no saved folder yet — falls straight through to the existing root default with no special-casing needed.

- [ ] **Step 6: Run the tests to verify they pass**

Run: `go test ./internal/library/... -v`
Expected: PASS (all tests in the package).

- [ ] **Step 7: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "Resolve and report the current folder so it can be remembered across restarts"
```

---

### Task 4: `cmd/longbox-reader/main.go` — wire config to the View

**Files:**
- Modify: `cmd/longbox-reader/main.go`

No test file — this package has none today (it's the GUI entry point: a thin wiring layer around a real `fyne.Window`, consistent with how `WindowWidth`/`WindowHeight` are already handled without dedicated tests). Verified by build and manual smoke test instead.

- [ ] **Step 1: Pass the saved folder in, and save it back on every change**

In `cmd/longbox-reader/main.go`, update `openLibrary` and add `onFolderChanged`:

```go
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
	if dir != a.cfg.LibraryDir {
		// Switching to a different library: the saved folder path belongs
		// to the previous one and is meaningless (or, worse, coincidentally
		// valid but wrong) here.
		a.cfg.LastFolderPath = ""
	}
	a.cfg.LibraryDir = dir
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
	view := library.New(a.win, a.worker, a.state, a.pickLibrary, a.cfg.LastFolderPath, a.onFolderChanged)
	a.win.SetContent(view.CanvasObject())
}

func (a *application) onFolderChanged(path string) {
	a.cfg.LastFolderPath = path
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}
```

- [ ] **Step 2: Build to verify it compiles**

```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go build ./...
```
Expected: no errors.

- [ ] **Step 3: Run the full test suite**

```bash
go vet ./...
gofmt -l .
go test ./...
```
Expected: `gofmt -l .` prints nothing; `go vet` and `go test` report no failures.

```bash
unset CGO_ENABLED
```
(remove the MinGW `PATH` entry too, if this is an interactive shell you'll keep using — matches the existing cgo convention in CLAUDE.md)

- [ ] **Step 4: Manual verification**

Launch the built app (`./bin/longbox-reader.exe` or however you normally run it), navigate into a nested folder, close the app, relaunch, and confirm it reopens on that folder. Then rename or delete that folder outside the app (or point `LastFolderPath` in `config.json` at a path that doesn't exist) and relaunch — confirm it falls back to the library root instead of erroring.

- [ ] **Step 5: Commit**

```bash
git add cmd/longbox-reader/main.go
git commit -m "Remember the last-browsed folder across restarts, falling back to root if it's gone"
```
