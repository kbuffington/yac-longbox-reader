# Hide Duplicate Series Names on Issues Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.
>
> **Do NOT create a git worktree for this work.** Work directly in the current checkout on `master`, matching how the rest of `internal/library`/`internal/settings`/`cmd/longbox-reader` has been built so far.

**Goal:** Add a Settings toggle, "Hide duplicate series names on issues," that strips a folder's common series-name prefix from the Library view's comic tile labels (e.g. `Spider-Man 001 (digital)` → `001 (digital)`), leaving issues that don't share that prefix unchanged. Display-only; sort order and underlying data are untouched.

**Architecture:** A new standalone `internal/seriesname` package implements the pure prefix-stripping algorithm (no Fyne/engine dependency, independently unit-testable). `internal/library`'s `buildItems` computes a per-item `displayLabel` using that package whenever the flag is on, leaving sort order (still driven by the full `comicSortKey`) untouched; `View` gets a `SetHideDuplicateSeriesNames` method for live updates without a full reload. The setting itself is a new global `bool` field on `internal/config.Config`, surfaced as a checkbox in the `internal/settings` dialog, and threaded through `cmd/longbox-reader/main.go`'s existing config-save/library-open/rename wiring.

**Tech Stack:** Go, standard `regexp`, Fyne v2 `widget/test` package for View/Dialog tests (same as existing `internal/library`/`internal/settings` tests) — no new dependencies.

---

## Before You Start

Read the full design spec at `docs/superpowers/specs/2026-08-04-hide-duplicate-series-names-design.md` — it documents the algorithm's 7 steps, three worked-example groups (A/B/C), and the exact reasoning behind every integration point below; this plan implements it directly, task by task.

Also read `internal/library/view.go`, `internal/settings/settings.go`, `internal/config/config.go`, and `cmd/longbox-reader/main.go` in full before starting — this plan modifies all four directly.

Every task ends with the relevant package-scoped `go test` passing before moving on. `gofmt -l .` and `go vet ./internal/...` are safe to run after any task without the cgo setup below. Tasks 1–4 touch only `internal/seriesname`, `internal/config`, `internal/library`, and `internal/settings`, which all build and test fine under `CGO_ENABLED=0`. Task 5 touches `cmd/longbox-reader` and also runs the full `./...` suite, which needs the cgo setup CLAUDE.md documents:
```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
```

---

### Task 1: `internal/seriesname` — the stripping algorithm

**Files:**
- Create: `internal/seriesname/seriesname.go`
- Test: `internal/seriesname/seriesname_test.go`

- [ ] **Step 1: Write the failing tests**

Create `internal/seriesname/seriesname_test.go`:

```go
package seriesname

import (
	"reflect"
	"testing"
)

func TestStripCommonPrefixes(t *testing.T) {
	tests := []struct {
		name  string
		input []string
		want  []string
	}{
		{
			name: "shared prefix wins plurality, non-matching and no-token names untouched",
			input: []string{
				"Spider-Man 001 (digital)",
				"Spider-Man 002 (digital)",
				"Spiderman One More Day 001",
				"Batman (1942) 001",
				"Free Comic Book Day Special",
			},
			want: []string{
				"001 (digital)",
				"002 (digital)",
				"Spiderman One More Day 001",
				"Batman (1942) 001",
				"Free Comic Book Day Special",
			},
		},
		{
			name:  "parenthetical year stays part of the stripped prefix",
			input: []string{"Batman (1942) 001"},
			want:  []string{"001"},
		},
		{
			name:  "last numeric token wins over an earlier year-like token",
			input: []string{"X-Men 2019 001"},
			want:  []string{"001"},
		},
		{
			name:  "extension-suffixed issue number, no other tag",
			input: []string{"Saga 01.cbz"},
			want:  []string{"01.cbz"},
		},
		{
			name:  "extension-suffixed issue number with a release-tag suffix",
			input: []string{"Saga 01 (digital).cbz"},
			want:  []string{"01 (digital).cbz"},
		},
		{
			name:  "extension case-insensitivity",
			input: []string{"Saga 01.CBZ"},
			want:  []string{"01.CBZ"},
		},
		{
			name:  "case-insensitive prefix grouping",
			input: []string{"Spider-Man 001", "spider-man 002"},
			want:  []string{"001", "002"},
		},
		{
			name:  "tie between two equally-common prefixes strips nothing",
			input: []string{"X 001", "X 002", "Y 001", "Y 002"},
			want:  []string{"X 001", "X 002", "Y 001", "Y 002"},
		},
		{
			name:  "winning prefix occurring only once still strips",
			input: []string{"Spider-Man 001"},
			want:  []string{"001"},
		},
		{
			name:  "hash-prefixed and decimal issue numbers",
			input: []string{"Saga #001", "Saga 001.5"},
			want:  []string{"#001", "001.5"},
		},
		{
			name:  "bare numeric-only names never blank out a name with no numeric token",
			input: []string{"001", "002", "Free Comic Book Day Special"},
			want:  []string{"001", "002", "Free Comic Book Day Special"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := StripCommonPrefixes(tt.input)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("StripCommonPrefixes(%v) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}
```

The last case is a deliberate regression guard: a naive implementation that uses an empty string as both "prefix not found" and "found an empty prefix" collapses these two different situations together, and a bare-numeric winning group (`"001"`, `"002"` — prefix `""`, count 2) can end up overwriting `"Free Comic Book Day Special"` (no numeric token at all) with an empty string. The implementation below keeps them distinct with a separate `hasPrefix` slice.

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/seriesname/... -v`
Expected: FAIL — compile error, `no Go files in internal/seriesname` (package doesn't exist yet).

- [ ] **Step 3: Implement `StripCommonPrefixes`**

Create `internal/seriesname/seriesname.go`:

```go
// Package seriesname implements a display-only heuristic for trimming a
// folder's repeated series-name prefix from comic issue titles -- see
// docs/superpowers/specs/2026-08-04-hide-duplicate-series-names-design.md
// for the full algorithm writeup and worked examples.
package seriesname

import (
	"regexp"
	"strings"
)

var (
	tokenRe = regexp.MustCompile(`\S+`)
	// numericRe matches a whitespace-delimited token that looks like an
	// issue number: digits, optionally prefixed with '#', optionally with
	// a decimal component (half/annual issues like "001.5"), optionally
	// followed by a recognized comic-archive extension. The extension
	// case matters because the Library view falls back to a comic's raw
	// FileName (extension included) whenever it has no scraped Title --
	// without it, "01.cbz" (no other release-tag suffix) would never be
	// recognized as containing an issue number at all.
	numericRe = regexp.MustCompile(`(?i)^#?\d+(\.\d+)?(\.(cbz|cbr))?$`)
)

// StripCommonPrefixes returns, for each name in names, the name with its
// folder's most common series-name prefix removed -- or the name
// unchanged if it doesn't share that prefix, has no identifiable issue
// number at all, or if no prefix in the set is strictly more common than
// every other. names is expected to be one folder's worth of comic
// display names (title, or file name when title is empty); order is
// irrelevant to the result, and the returned slice is the same length and
// order as names.
func StripCommonPrefixes(names []string) []string {
	prefixes := make([]string, len(names))
	suffixes := make([]string, len(names))
	hasPrefix := make([]bool, len(names)) // false: no numeric token found; result[i] must stay untouched
	counts := make(map[string]int)

	for i, name := range names {
		splitAt := -1
		for _, tok := range tokenRe.FindAllStringIndex(name, -1) {
			if numericRe.MatchString(name[tok[0]:tok[1]]) {
				splitAt = tok[0] // keep overwriting -- ends up as the LAST matching token
			}
		}
		if splitAt < 0 {
			continue
		}
		prefixes[i] = strings.TrimSpace(name[:splitAt])
		suffixes[i] = name[splitAt:]
		hasPrefix[i] = true
		counts[strings.ToLower(prefixes[i])]++
	}

	winner, winnerCount, tie := "", 0, false
	for key, count := range counts {
		switch {
		case count > winnerCount:
			winner, winnerCount, tie = key, count, false
		case count == winnerCount:
			tie = true
		}
	}

	result := make([]string, len(names))
	copy(result, names)
	if winnerCount == 0 || tie {
		return result
	}
	for i := range names {
		if hasPrefix[i] && strings.ToLower(prefixes[i]) == winner {
			result[i] = suffixes[i]
		}
	}
	return result
}
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/seriesname/... -v`
Expected: PASS (all subtests).

- [ ] **Step 5: Commit**

```bash
git add internal/seriesname/seriesname.go internal/seriesname/seriesname_test.go
git commit -m "Add internal/seriesname with the duplicate-prefix-stripping algorithm"
```

---

### Task 2: `internal/config` — add `HideDuplicateSeriesNames`

**Files:**
- Modify: `internal/config/config.go`
- Test: `internal/config/config_test.go`

- [ ] **Step 1: Write the failing test**

In `internal/config/config_test.go`, change `TestSave_ThenLoad_RoundTrips` to include the new field:

```go
func TestSave_ThenLoad_RoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	want := Config{
		Libraries:                []LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}},
		WindowWidth:               1280,
		WindowHeight:              800,
		WindowMaximized:           true,
		LastFolderPath:            "/Image/Saga",
		HideDuplicateSeriesNames:  true,
	}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, ok := Load(path)
	if !ok {
		t.Fatal("Load() ok = false after Save(), want true")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}
```

(Run `gofmt -w internal/config/config_test.go` after this edit, or just line up the struct literal fields yourself — the alignment above is illustrative, not gofmt-exact.)

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/config/... -run TestSave_ThenLoad_RoundTrips -v`
Expected: FAIL — compile error, `unknown field HideDuplicateSeriesNames in struct literal`.

- [ ] **Step 3: Add the field**

In `internal/config/config.go`, add `HideDuplicateSeriesNames` to `Config`, and a clause to its doc comment (the comment block currently ends with "...so the OS's own 'Restore' title bar button has a real, correct size to return to."):

```go
type Config struct {
	Libraries                []LibraryConfig `json:"libraries"`
	WindowWidth              int             `json:"windowWidth,omitempty"`
	WindowHeight             int             `json:"windowHeight,omitempty"`
	WindowMaximized          bool            `json:"windowMaximized,omitempty"`
	LastFolderPath           string          `json:"lastFolderPath,omitempty"`
	HideDuplicateSeriesNames bool            `json:"hideDuplicateSeriesNames,omitempty"`
}
```

Append one sentence to the doc comment above `Config`: `HideDuplicateSeriesNames is the Library view's "Hide duplicate series names on issues" setting -- see internal/seriesname for the stripping algorithm it controls.`

- [ ] **Step 4: Run the test to verify it passes**

Run: `go test ./internal/config/... -v`
Expected: PASS (all tests in the package).

- [ ] **Step 5: Commit**

```bash
git add internal/config/config.go internal/config/config_test.go
git commit -m "Add HideDuplicateSeriesNames to config"
```

---

### Task 3: `internal/library` — compute and display stripped labels

**Files:**
- Modify: `internal/library/view.go`
- Test: `internal/library/view_test.go`

`buildItems` gains a `hideDuplicateSeriesNames bool` parameter and computes each comic item's `displayLabel` (via `seriesname.StripCommonPrefixes` when the flag is on, or the unchanged `comicSortKey` otherwise) — sorting itself is untouched, so toggling the flag never reorders tiles. `View` gains a `hideDuplicateSeriesNames` field (set at construction) and a `SetHideDuplicateSeriesNames` method for live updates.

- [ ] **Step 1: Update the test helper and existing call sites**

In `internal/library/view_test.go`, change `newTestView` to take and forward the new parameter:

```go
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), onOpenComic func(yacreader.Comic), initialFolderPath string, onFolderChanged func(string), hideDuplicateSeriesNames bool) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, onSettings, onOpenComic, initialFolderPath, onFolderChanged, func(fn func()) { pending <- fn }, hideDuplicateSeriesNames)
	return v, pending
}
```

Update the two `buildItems` calls in `TestBuildItems_FoldersFirstThenAlphabeticalComics` and `TestBuildItems_UnreadFirst` to pass the new trailing `false`:

```go
items := buildItems(path, comics, false, false)
```
```go
items := buildItems(path, comics, true, false)
```

Update the 8 identical `newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {})` call sites (in `TestView_RendersFoldersThenComics`, `TestView_ContextMenuMarksRead`, `TestView_UpdateItem_SetsStatusLabelText`, `TestView_Refresh_RefetchesComicsInCurrentFolder`, `TestView_UpdateItem_ComicCover_ShowsPlaceholderThenLoadsAsync`, `TestView_UpdateItem_ComicCover_CacheHitSkipsPlaceholder`, `TestView_UpdateItem_ComicCover_MissingFileShowsBrokenImageAsync`, `TestView_UpdateItem_StaleCoverResult_DoesNotOverwriteRecycledTile`) to append `, false` — use a single `replace_all` edit, since all 8 are byte-identical:

```go
v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false)
```

Update the remaining 4 call sites individually, each appending `, false`:
- `TestView_InitialFolderPath_ResolvesToSavedFolder`: `newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "/Saga", func(string) {}, false)`
- `TestView_InitialFolderPath_UnknownFolder_FallsBackToRoot`: `newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "/deleted-folder", func(string) {}, false)`
- `TestView_OpenFolder_NotifiesFolderChanged`: `newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(p string) { notified = append(notified, p) }, false)`
- `TestView_TappingComicTile_InvokesOnOpenComic`: `newTestView(win, worker, engine, func() {}, func(c yacreader.Comic) { opened = &c }, "", func(string) {}, false)`

- [ ] **Step 2: Write the new failing tests**

Add to `internal/library/view_test.go`:

```go
func TestBuildItems_HideDuplicateSeriesNames_StripsPrefixInDisplayLabelOnly(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Spider-Man 001 (digital)"},
		{Hash: "h2", Title: "Spider-Man 002 (digital)"},
	}

	off := buildItems(path, comics, false, false)
	if off[0].displayLabel != "Spider-Man 001 (digital)" || off[1].displayLabel != "Spider-Man 002 (digital)" {
		t.Fatalf("displayLabel with the flag off = %+v, want full titles unchanged", off)
	}

	on := buildItems(path, comics, false, true)
	if on[0].displayLabel != "001 (digital)" || on[1].displayLabel != "002 (digital)" {
		t.Fatalf("displayLabel with the flag on = %+v, want stripped prefixes", on)
	}
	if on[0].comic.Hash != off[0].comic.Hash || on[1].comic.Hash != off[1].comic.Hash {
		t.Errorf("toggling the flag changed item order: off=%+v on=%+v", off, on)
	}
}

func TestView_SetHideDuplicateSeriesNames_UpdatesDisplayedLabels(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", Title: "Spider-Man 001 (digital)", FileName: "a.cbz"},
				{ID: 2, FolderID: 1, Hash: "h2", Title: "Spider-Man 002 (digital)", FileName: "b.cbz"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if v.cachedItems[0].displayLabel != "Spider-Man 001 (digital)" {
		t.Fatalf("displayLabel before toggling = %q, want the full title", v.cachedItems[0].displayLabel)
	}

	v.SetHideDuplicateSeriesNames(true) // synchronous -- v.comics is already loaded, no worker round trip needed

	if v.cachedItems[0].displayLabel != "001 (digital)" || v.cachedItems[1].displayLabel != "002 (digital)" {
		t.Fatalf("cachedItems after SetHideDuplicateSeriesNames(true) = %+v, want stripped labels", v.cachedItems)
	}
}
```

- [ ] **Step 3: Run the tests to verify they fail**

Run: `go test ./internal/library/... -v`
Expected: FAIL — compile errors (`buildItems`/`newView` don't accept the new arguments yet, `gridItem` has no `displayLabel` field, `View` has no `SetHideDuplicateSeriesNames` method).

- [ ] **Step 4: Implement the changes in `view.go`**

Add `displayLabel` to `gridItem`:

```go
type gridItem struct {
	folder       *Node
	comic        *yacreader.Comic
	displayLabel string // comics only; folders use folder.Name directly
}
```

Add the import and change `buildItems`:

```go
import (
	"fmt"
	"image"
	"image/color"
	"sort"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/engineworker"
	"longbox-reader/internal/seriesname"
)
```

```go
// buildItems returns the current folder's (path's last entry) child
// folders followed by its comics, folders alphabetical by name, comics
// either alphabetical by title (falling back to file name if title is
// empty) or, if unreadFirst is set, unread comics first and alphabetical
// within each group. hideDuplicateSeriesNames only affects each comic
// item's displayLabel (via seriesname.StripCommonPrefixes) -- it never
// changes sort order.
func buildItems(path []*Node, comics []yacreader.Comic, unreadFirst bool, hideDuplicateSeriesNames bool) []gridItem {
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

	names := make([]string, len(sorted))
	for i, c := range sorted {
		names[i] = comicSortKey(c)
	}
	labels := names
	if hideDuplicateSeriesNames {
		labels = seriesname.StripCommonPrefixes(names)
	}

	items := make([]gridItem, 0, len(children)+len(sorted))
	for _, c := range children {
		items = append(items, gridItem{folder: c})
	}
	for i := range sorted {
		items = append(items, gridItem{comic: &sorted[i], displayLabel: labels[i]})
	}
	return items
}
```

Change `updateItem`'s comic branch to use `item.displayLabel` instead of `comicSortKey(c)`:

```go
	} else {
		c := *item.comic
		v.setTileCover(t, c.Hash)
		t.label.SetText(item.displayLabel)
		t.statusLabel.SetText(statusText(c))
		t.onTapped = func() { v.onOpenComic(c) }
		t.onTappedSecondary = func(e *fyne.PointEvent) { v.showComicMenu(c, e) }
	}
```

Add the `hideDuplicateSeriesNames` field to `View` (near `unreadFirst`):

```go
	root        *Node
	path        []*Node
	comics      []yacreader.Comic
	unreadFirst bool
	hideDuplicateSeriesNames bool
	cachedItems []gridItem
```

Change `New` and `newView` to accept and thread the new trailing parameter:

```go
// New builds a Library view and immediately starts loading the folder
// tree (see refreshTree) -- the grid is empty until that async load
// completes. onSettings is called when the settings gear is tapped (the
// caller wires this to the Settings dialog, internal/settings.Show).
// onOpenComic is called when
// a comic tile is tapped. initialFolderPath, if it matches a folder in
// the loaded tree, is opened instead of the root; onFolderChanged is
// called with the current folder's Path after that initial resolution
// and on every subsequent navigation, so the caller can persist it.
// hideDuplicateSeriesNames is this setting's initial value (from config);
// see SetHideDuplicateSeriesNames to change it after construction.
func New(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), onOpenComic func(yacreader.Comic), initialFolderPath string, onFolderChanged func(string), hideDuplicateSeriesNames bool) *View {
	return newView(win, worker, state, onSettings, onOpenComic, initialFolderPath, onFolderChanged, fyne.Do, hideDuplicateSeriesNames)
}
```

```go
func newView(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), onOpenComic func(yacreader.Comic), initialFolderPath string, onFolderChanged func(string), dispatch func(func()), hideDuplicateSeriesNames bool) *View {
	v := &View{worker: worker, state: state, win: win, dispatch: dispatch, covers: newCoverLoader(coverCacheCapacity, coverWorkers), onOpenComic: onOpenComic, initialFolderPath: initialFolderPath, onFolderChanged: onFolderChanged, hideDuplicateSeriesNames: hideDuplicateSeriesNames}
```

(The rest of `newView`'s body is unchanged.)

Add `SetHideDuplicateSeriesNames` near `Refresh`, and pass the field into `buildItems` from `refreshGrid`:

```go
// SetHideDuplicateSeriesNames updates the flag and redraws the currently
// loaded folder's labels. Cheap: v.comics is already loaded, so this only
// recomputes buildItems and refreshes the grid -- no re-fetch from the
// Engine, unlike refreshComicsAndGrid.
func (v *View) SetHideDuplicateSeriesNames(hide bool) {
	v.hideDuplicateSeriesNames = hide
	v.refreshGrid()
}
```

```go
func (v *View) refreshGrid() {
	v.cachedItems = buildItems(v.path, v.comics, v.unreadFirst, v.hideDuplicateSeriesNames)
	v.grid.Refresh()
}
```

- [ ] **Step 5: Run the tests to verify they pass**

Run: `go test ./internal/library/... -v`
Expected: PASS (all tests in the package).

- [ ] **Step 6: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "Add hide-duplicate-series-names display stripping to the Library view"
```

---

### Task 4: `internal/settings` — add the checkbox

**Files:**
- Modify: `internal/settings/settings.go`
- Test: `internal/settings/settings_test.go`

`Show` gains a `currentHideDuplicateSeriesNames bool` parameter (seeds a new checkbox) and `onSave` gains a third `hideDuplicateSeriesNames bool` argument.

- [ ] **Step 1: Update existing test call sites**

In `internal/settings/settings_test.go`, two exact `Show(...)` call-site patterns are each repeated twice — update both occurrences of each with one `replace_all` edit:

Pattern 1 (in `TestOpenLibrary_ValidPick_UpdatesStagedStateAndEnablesSave` and `TestOpenLibrary_NoExisting_StartDirIsEmpty`), use `replace_all`:
old: `d := Show(win, config.LibraryConfig{}, false, fakePick, func(name, dir string) {}, func() {})`
new: `d := Show(win, config.LibraryConfig{}, false, false, fakePick, func(name, dir string, hideDuplicateSeriesNames bool) {}, func() {})`

Pattern 2 (in `TestOpenLibrary_ValidPick_AlwaysResetsCustomName` and `TestOpenLibrary_PassesCurrentDirAsStartDir`), use `replace_all`:
old: `d := Show(win, current, true, fakePick, func(name, dir string) {}, func() {})`
new: `d := Show(win, current, true, false, fakePick, func(name, dir string, hideDuplicateSeriesNames bool) {}, func() {})`

Then update the four remaining, distinct call sites individually — note `TestShow_NoExisting_ShowsPlaceholderAndDisabledSave` and `TestCancel_InvokesOnCancel` look similar but are NOT identical (their `onCancel` closures differ), so each needs its own edit, not a shared `replace_all`:

`TestShow_NoExisting_ShowsPlaceholderAndDisabledSave`:
old: `d := Show(win, config.LibraryConfig{}, false, noopPick, func(name, dir string) {}, func() {})`
new: `d := Show(win, config.LibraryConfig{}, false, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool) {}, func() {})`

`TestCancel_InvokesOnCancel`:
old: `d := Show(win, config.LibraryConfig{}, false, noopPick, func(name, dir string) {}, func() { called = true })`
new: `d := Show(win, config.LibraryConfig{}, false, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool) {}, func() { called = true })`

`TestShow_HasExisting_PrepopulatesFromCurrent`:
old: `d := Show(win, current, true, noopPick, func(name, dir string) {}, func() {})`
new: `d := Show(win, current, true, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool) {}, func() {})`

`TestSave_InvokesOnSaveWithStagedValues`:
old:
```go
	onSave := func(name, dir string) {
		called = true
		gotName, gotDir = name, dir
	}

	d := Show(win, current, true, noopPick, onSave, func() {})
```
new:
```go
	onSave := func(name, dir string, hideDuplicateSeriesNames bool) {
		called = true
		gotName, gotDir = name, dir
	}

	d := Show(win, current, true, false, noopPick, onSave, func() {})
```

`TestSave_RenameOnly_InvokesOnSaveWithUnchangedDir`:
old: `d := Show(win, current, true, noopPick, func(name, dir string) { gotName, gotDir = name, dir }, func() {})`
new: `d := Show(win, current, true, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool) { gotName, gotDir = name, dir }, func() {})`

- [ ] **Step 2: Write the new failing tests**

Add to `internal/settings/settings_test.go`:

```go
func TestShow_SeedsHideDuplicateCheckFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	d := Show(win, current, true, true, noopPick, func(name, dir string, hideDuplicateSeriesNames bool) {}, func() {})

	if !d.hideDuplicateCheck.Checked {
		t.Error("hideDuplicateCheck.Checked = false, want true (seeded from currentHideDuplicateSeriesNames)")
	}
}

func TestSave_InvokesOnSaveWithHideDuplicateCheckedValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	var gotHide bool
	d := Show(win, current, true, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool) { gotHide = hideDuplicateSeriesNames }, func() {})
	d.hideDuplicateCheck.SetChecked(true)
	test.Tap(d.saveBtn)

	if !gotHide {
		t.Error("onSave's hideDuplicateSeriesNames = false, want true after checking the box before Save")
	}
}
```

- [ ] **Step 3: Run the tests to verify they fail**

Run: `go test ./internal/settings/... -v`
Expected: FAIL — compile errors (`Show` doesn't accept the new arguments yet, `Dialog` has no `hideDuplicateCheck` field).

- [ ] **Step 4: Implement the changes in `settings.go`**

Add the field to `Dialog`:

```go
type Dialog struct {
	win         fyne.Window
	pickLibrary func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func())
	onSave      func(name, dir string, hideDuplicateSeriesNames bool)
	onCancel    func()

	dialog             *dialog.CustomDialog
	pathLabel          *widget.Label
	nameEntry          *widget.Entry
	openLibBtn         *widget.Button
	hideDuplicateCheck *widget.Check
	saveBtn            *widget.Button
	cancelBtn          *widget.Button

	dir string // staged; "" until current.Dir or a fresh pick populates it
}
```

Change `Show`'s signature and body:

```go
// Show builds and displays a modal Settings dialog over win.
//
// current/hasExisting describe the presently-active library, if any (zero
// value/false on first run): the dialog prepopulates its path display and
// name field from current when hasExisting is true, or shows a placeholder
// otherwise. currentHideDuplicateSeriesNames seeds the "Hide duplicate
// series names on issues" checkbox's initial state.
//
// pickLibrary is firstrun.PickLibrary in production, injected so tests can
// fake the folder-picker without touching the real OS dialog. It's called
// with the currently staged dir as startDir, so the picker opens already
// browsing near the active library instead of wherever it last happened
// to be -- empty on first run, before anything is staged.
//
// onSave is called with the staged (name, dir, hideDuplicateSeriesNames)
// when Save is pressed; the dialog does not persist or apply anything
// itself. onCancel is called when Cancel is pressed, unconditionally --
// the caller decides what that means.
func Show(
	win fyne.Window,
	current config.LibraryConfig,
	hasExisting bool,
	currentHideDuplicateSeriesNames bool,
	pickLibrary func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()),
	onSave func(name, dir string, hideDuplicateSeriesNames bool),
	onCancel func(),
) *Dialog {
	d := &Dialog{win: win, pickLibrary: pickLibrary, onSave: onSave, onCancel: onCancel}

	pathText := noLibrarySelected
	nameText := ""
	if hasExisting {
		pathText = firstrun.DisplayPath(current.Dir)
		nameText = current.Name
		d.dir = current.Dir
	}
	d.pathLabel = widget.NewLabel(pathText)
	d.nameEntry = widget.NewEntry()
	d.nameEntry.SetText(nameText)

	d.hideDuplicateCheck = widget.NewCheck("Hide duplicate series names on issues", nil)
	d.hideDuplicateCheck.SetChecked(currentHideDuplicateSeriesNames)

	d.saveBtn = widget.NewButton("Save", func() {
		d.dialog.Hide()
		d.onSave(d.nameEntry.Text, d.dir, d.hideDuplicateCheck.Checked)
	})
	if !hasExisting {
		d.saveBtn.Disable()
	}

	d.cancelBtn = widget.NewButton("Cancel", func() {
		d.dialog.Hide()
		d.onCancel()
	})

	d.openLibBtn = widget.NewButton("Open Library", func() {
		d.pickLibrary(d.win, d.dir, d.onLibraryPicked, func() {})
	})

	content := widget.NewForm(
		widget.NewFormItem("Path", d.pathLabel),
		widget.NewFormItem("Name", d.nameEntry),
		widget.NewFormItem("", d.openLibBtn),
		widget.NewFormItem("", d.hideDuplicateCheck),
	)

	d.dialog = dialog.NewCustomWithoutButtons("Settings", content, win)
	d.dialog.SetButtons([]fyne.CanvasObject{d.cancelBtn, d.saveBtn})
	d.dialog.Show()

	return d
}
```

(`onLibraryPicked` is unchanged.)

- [ ] **Step 5: Run the tests to verify they pass**

Run: `go test ./internal/settings/... -v`
Expected: PASS (all tests in the package).

- [ ] **Step 6: Commit**

```bash
git add internal/settings/settings.go internal/settings/settings_test.go
git commit -m "Add hide-duplicate-series-names checkbox to the Settings dialog"
```

---

### Task 5: `cmd/longbox-reader/main.go` — wire config, settings, and the Library view

**Files:**
- Modify: `cmd/longbox-reader/main.go`

No test file — this package has none today (it's the GUI entry point: a thin wiring layer around a real `fyne.Window`, consistent with how `WindowWidth`/`WindowHeight`/`LastFolderPath` are already handled without dedicated tests). Verified by build, the full test suite, and a manual smoke test.

- [ ] **Step 1: Pass the flag into `library.New`**

In `cmd/longbox-reader/main.go`'s `openLibrary`, add the new trailing argument:

```go
	a.libraryView = library.New(a.win, a.worker, a.state, a.openSettings, a.onOpenComic, a.cfg.LastFolderPath, a.onFolderChanged, a.cfg.HideDuplicateSeriesNames)
```

- [ ] **Step 2: Update `openSettings`**

Replace the whole function body:

```go
func (a *application) openSettings() {
	current := config.LibraryConfig{}
	hasExisting := len(a.cfg.Libraries) > 0
	if hasExisting {
		current = a.cfg.Libraries[0]
	}
	settings.Show(a.win, current, hasExisting, a.cfg.HideDuplicateSeriesNames, firstrun.PickLibrary,
		func(name, dir string, hideDuplicateSeriesNames bool) {
			a.cfg.HideDuplicateSeriesNames = hideDuplicateSeriesNames
			if hasExisting && dir == current.Dir {
				a.renameLibrary(name)
			} else {
				a.openLibrary(dir, name)
			}
			if a.libraryView != nil {
				a.libraryView.SetHideDuplicateSeriesNames(hideDuplicateSeriesNames)
			}
		},
		func() {
			if !hasExisting {
				a.quit()
			}
		},
	)
}
```

`a.cfg.HideDuplicateSeriesNames` is set *before* the `renameLibrary`/`openLibrary` branch, so it's persisted as part of whichever `config.Save` call those already make -- no extra save needed. The `a.libraryView != nil` guard matters specifically on first run: if the very first "Open Library" pick fails inside `openLibrary` (e.g. `enginestate.Open` errors on an invalid directory), `openLibrary` shows an error dialog and returns *before* ever assigning `a.libraryView`, which would still be `nil` at this point -- calling `SetHideDuplicateSeriesNames` on a nil `*library.View` panics. On every other path the guard is simply true: on a successful `openLibrary`, the freshly-built `a.libraryView` already received the same flag value via `library.New`'s trailing argument (Step 1), so this call is a harmless, redundant extra `refreshGrid()` there -- do not remove it as an "optimization," since the rename-only path has no other way to apply the flag to the existing, un-rebuilt `a.libraryView`.

- [ ] **Step 3: Build to verify it compiles**

```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go build ./...
```
Expected: no errors.

- [ ] **Step 4: Run the full test suite**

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

- [ ] **Step 5: Manual verification**

Launch the built app (`./bin/longbox-reader.exe` or however you normally run it) against a real library:
1. Navigate to a folder with several issues sharing a common series-name prefix (e.g. `Spider-Man 001`, `Spider-Man 002`, ...). Confirm tiles show full names by default.
2. Open Settings, check "Hide duplicate series names on issues," click Save. Confirm the folder's tiles immediately update to show just the issue number (and any suffix) — no reopen/restart needed.
3. Navigate to a different folder with a mixed set (some issues sharing a prefix, at least one that doesn't, e.g. a crossover one-shot). Confirm only the matching issues are shortened.
4. If the library has any comics with no scraped title (raw filename shown, extension included, e.g. `Saga 01.cbz`), confirm those also shorten correctly (e.g. to `01.cbz`).
5. Restart the app. Confirm the setting is still checked and folders still show shortened labels (persistence).
6. Uncheck the setting and Save. Confirm labels revert to full names immediately.

- [ ] **Step 6: Commit**

```bash
git add cmd/longbox-reader/main.go
git commit -m "Wire hide-duplicate-series-names setting through Settings and the Library view"
```
