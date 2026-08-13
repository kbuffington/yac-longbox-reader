# Library Keyboard Navigation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add Left/Right/Up/Down/Home/End/Enter keyboard navigation to the Library grid, with mouse-click/keyboard-cursor sync and identity-based selection restore (same-folder relabel/reorder, Backspace/breadcrumb ascent, and Reader-return all reselect the right item).

**Architecture:** All new logic lives in `internal/library/view.go` (and its test file), driven entirely through the existing canvas-level `View.typedKey` handler — never real Fyne widget focus, which would silently break the app's existing F/Backspace key routing (see the spec's "no fallthrough" explanation). `widget.GridWrap.Select`/`UnselectAll`/`ColumnCount` are reused for the visual highlight and column math; everything else (cursor state, restore-by-identity) is new `View` state and helpers.

**Tech Stack:** Go, Fyne v2.8.0 (`widget.GridWrap`), existing `internal/library` package and its `fakeEngine`-based test harness.

**Spec:** `docs/superpowers/specs/2026-08-12-library-keyboard-navigation-design.md` — read this first; it has the full rationale. This plan implements it task by task.

---

## Before you start

Read `docs/superpowers/specs/2026-08-12-library-keyboard-navigation-design.md` in full. Every task below implements one piece of that spec; the "why" for each design choice lives there, not repeated here.

All test commands use the repo's `test.ps1` wrapper (handles the `CGO_ENABLED=1` + MinGW `PATH` setup `internal/library` doesn't strictly need, but it's the established convention — see `CLAUDE.md`):

```powershell
.\test.ps1 ./internal/library/... -run <TestName> -v
```

---

### Task 1: Selection state and core helpers (`selectIndex`, `clearSelection`, `activateItem`)

**Files:**
- Modify: `internal/library/view.go`
- Test: `internal/library/view_test.go`

- [ ] **Step 1: Write the failing tests**

Append to `internal/library/view_test.go` (after `TestView_KeyBackspace_AtRoot_DoesNothing`, i.e. right before the `// TestView_Refresh_ReinstallsKeyHandler` comment block):

```go
func TestSelectIndex_ClampsIntoRange(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", FileName: "a.cbz"},
				{ID: 2, FolderID: 1, Hash: "h2", FileName: "b.cbz"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.selectIndex(-5)
	if v.selected != 0 {
		t.Errorf("selectIndex(-5) -> v.selected = %d, want 0 (clamped)", v.selected)
	}
	v.selectIndex(99)
	if v.selected != 1 {
		t.Errorf("selectIndex(99) -> v.selected = %d, want 1 (clamped to last index)", v.selected)
	}
}

func TestSelectIndex_NoOpOnEmptyFolder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.selectIndex(0)
	if v.selected != -1 {
		t.Errorf("v.selected = %d after selectIndex on empty folder, want -1 (unchanged)", v.selected)
	}
}

func TestClearSelection_ResetsToMinusOne(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", FileName: "a.cbz"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.selectIndex(0)
	v.clearSelection()
	if v.selected != -1 {
		t.Errorf("v.selected = %d after clearSelection(), want -1", v.selected)
	}
}

func TestActivateItem_OutOfRange_NoOp(t *testing.T) {
	_ = test.NewApp()
	opened := false
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) { opened = true }, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.activateItem(-1)
	v.activateItem(0) // empty folder -- index 0 is out of range too

	if opened {
		t.Error("onOpenComic was called, want no-op for out-of-range activateItem")
	}
	if v.selected != -1 {
		t.Errorf("v.selected = %d, want -1 (unchanged by an out-of-range activateItem)", v.selected)
	}
}

func TestActivateItem_Comic_SelectsAndInvokesOnOpenComic(t *testing.T) {
	_ = test.NewApp()
	var opened *yacreader.Comic
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A Comic", FileName: "a.cbz"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(c yacreader.Comic) { opened = &c }, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.activateItem(0)

	if opened == nil || opened.Hash != "h1" {
		t.Fatalf("opened = %+v, want the activated comic (hash h1)", opened)
	}
	if v.selected != 0 {
		t.Errorf("v.selected = %d after activateItem, want 0", v.selected)
	}
}

func TestActivateItem_Folder_SelectsAndDescends(t *testing.T) {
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

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.cachedItems) != 1 || v.cachedItems[0].folder == nil {
		t.Fatalf("cachedItems = %+v, want one folder item (Saga)", v.cachedItems)
	}

	v.activateItem(0)
	drainOne(t, pending) // comics load kicked off by the descend

	if len(v.path) != 2 || v.path[1].Name != "Saga" {
		t.Fatalf("v.path = %+v, want [root Saga] after activateItem on the Saga folder", v.path)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/library/... -run "TestSelectIndex|TestClearSelection|TestActivateItem" -v`
Expected: FAIL — compile error (`v.selectIndex`, `v.clearSelection`, `v.activateItem` undefined) or, once those exist as stubs, assertion failures. The point is these symbols don't exist yet.

- [ ] **Step 3: Add the state fields and helpers**

In `internal/library/view.go`, add `selected` and `folderChildMemory` to the `View` struct (around line 186, right after `cachedItems []gridItem`):

```go
	cachedItems              []gridItem

	// selected is the keyboard/mouse selection cursor: an index into
	// cachedItems, or -1 if nothing is selected. folderChildMemory maps a
	// parent folder's ID to the ID of the child folder last descended
	// into from it, so ascending (Backspace or a breadcrumb click) can
	// restore that folder's highlight -- see selectIndex/clearSelection/
	// activateItem below and refreshGrid/refreshComicsAndGrid further
	// down. Both are session-only state, never persisted.
	selected          int
	folderChildMemory map[int64]int64
```

Initialize both in `newView`'s `v := &View{...}` literal (around line 219) — add `selected: -1, folderChildMemory: make(map[int64]int64),` to the existing field list.

Add the three helpers right after `updateItem` (after line 336, before `setTileCover`):

```go
// selectIndex sets the selection cursor to idx, clamped into
// [0, len(cachedItems)-1] (a no-op if cachedItems is empty), and paints
// GridWrap's own persistent highlight to match -- Select also scrolls
// the item into view, so no separate scroll call is needed.
func (v *View) selectIndex(idx int) {
	count := len(v.cachedItems)
	if count == 0 {
		return
	}
	if idx < 0 {
		idx = 0
	}
	if idx >= count {
		idx = count - 1
	}
	v.selected = idx
	v.grid.Select(idx)
}

// clearSelection marks nothing as selected. Must be called explicitly
// whenever selection should be empty: widget.GridWrap tracks its own
// selected index internally (independent of v.selected), and rebuilding
// cachedItems doesn't touch it on its own -- skipping this call would
// leave GridWrap painting whatever tile now happens to occupy its
// previous numeric index.
func (v *View) clearSelection() {
	v.selected = -1
	v.grid.UnselectAll()
}

// activateItem opens the item at idx -- a folder descends into it, a
// comic opens it in the Reader -- after first moving the selection
// cursor there, so mouse taps and Enter share one cursor. A no-op if idx
// is out of range: deliberately its own bounds check, not delegated to
// selectIndex's clamping, since Enter with nothing selected (idx == -1)
// must do nothing, not clamp up to 0 and open whatever sits there.
func (v *View) activateItem(idx int) {
	if idx < 0 || idx >= len(v.cachedItems) {
		return
	}
	v.selectIndex(idx)
	item := v.cachedItems[idx]
	if item.folder != nil {
		v.openFolder(item.folder)
	} else {
		v.onOpenComic(*item.comic)
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/library/... -run "TestSelectIndex|TestClearSelection|TestActivateItem" -v`
Expected: PASS (5 tests)

- [ ] **Step 5: Run the full package test suite to confirm nothing else broke**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS, all tests

- [ ] **Step 6: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "Add Library grid selection cursor (selectIndex/clearSelection/activateItem)"
```

---

### Task 2: Wire tile taps through `activateItem`

**Files:**
- Modify: `internal/library/view.go`
- Test: `internal/library/view_test.go`

- [ ] **Step 1: Write the failing test**

Append to `internal/library/view_test.go`:

```go
func TestView_TappingTile_MovesSelectionCursor(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A Comic", FileName: "a.cbz"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if v.selected != -1 {
		t.Fatalf("v.selected = %d before any tap, want -1", v.selected)
	}

	tl := v.createItem().(*tile)
	v.updateItem(0, tl)
	tl.onTapped()

	if v.selected != 0 {
		t.Errorf("v.selected = %d after tapping the only tile, want 0", v.selected)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `.\test.ps1 ./internal/library/... -run TestView_TappingTile_MovesSelectionCursor -v`
Expected: FAIL — `v.selected` stays `-1` after the tap, since `updateItem`'s tap closures currently call `v.onOpenComic(c)`/`v.openFolder(folder)` directly and never touch selection.

- [ ] **Step 3: Wire the tap closures through `activateItem`**

In `internal/library/view.go`'s `updateItem` (around lines 312-336), change both `t.onTapped` assignments:

```go
	if item.folder != nil {
		folder := item.folder
		t.coverHash = ""
		t.image.Resource = theme.FolderIcon()
		t.image.Image = nil
		t.image.File = ""
		t.image.Refresh()
		t.label.SetText(folder.Name)
		t.statusLabel.SetText("")
		t.onTapped = func() { v.activateItem(id) }
		t.onTappedSecondary = nil
	} else {
		c := *item.comic
		v.setTileCover(t, c.Hash)
		t.label.SetText(item.displayLabel)
		t.statusLabel.SetText(statusText(c))
		t.onTapped = func() { v.activateItem(id) }
		t.onTappedSecondary = func(e *fyne.PointEvent) { v.showComicMenu(c, e) }
	}
```

(Only the two `t.onTapped = ...` lines change, from `func() { v.openFolder(folder) }` / `func() { v.onOpenComic(c) }` to `func() { v.activateItem(id) }`. `onTappedSecondary` is unchanged — right-click doesn't move selection.)

- [ ] **Step 4: Run test to verify it passes**

Run: `.\test.ps1 ./internal/library/... -run TestView_TappingTile_MovesSelectionCursor -v`
Expected: PASS

- [ ] **Step 5: Run the full package test suite**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS, all tests — in particular confirm `TestView_TappingComicTile_InvokesOnOpenComic` and `TestView_OpenFolder_NotifiesFolderChanged` still pass unchanged (they don't assert on `v.selected`, so this refactor shouldn't touch their outcomes).

- [ ] **Step 6: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "Sync tile taps to the Library selection cursor"
```

---

### Task 3: Keyboard navigation (Left/Right/Up/Down/Home/End/Enter)

**Files:**
- Modify: `internal/library/view.go`
- Test: `internal/library/view_test.go`

- [ ] **Step 1: Write the failing tests**

Append to `internal/library/view_test.go`:

```go
func TestView_KeyLeftRight_MovesSelectionByOne(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", FileName: "a.cbz"},
				{ID: 2, FolderID: 1, Hash: "h2", FileName: "b.cbz"},
				{ID: 3, FolderID: 1, Hash: "h3", FileName: "c.cbz"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyRight}) // nothing selected -> 0
	if v.selected != 0 {
		t.Fatalf("v.selected = %d after first Right, want 0", v.selected)
	}
	handler(&fyne.KeyEvent{Name: fyne.KeyRight})
	if v.selected != 1 {
		t.Fatalf("v.selected = %d after second Right, want 1", v.selected)
	}
	handler(&fyne.KeyEvent{Name: fyne.KeyLeft})
	if v.selected != 0 {
		t.Fatalf("v.selected = %d after Left, want 0", v.selected)
	}
	handler(&fyne.KeyEvent{Name: fyne.KeyLeft}) // clamps at 0
	if v.selected != 0 {
		t.Fatalf("v.selected = %d after Left at index 0, want 0 (clamped)", v.selected)
	}
}

func TestView_KeyHomeEnd_JumpsToFirstAndLast(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", FileName: "a.cbz"},
				{ID: 2, FolderID: 1, Hash: "h2", FileName: "b.cbz"},
				{ID: 3, FolderID: 1, Hash: "h3", FileName: "c.cbz"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyEnd})
	if v.selected != 2 {
		t.Fatalf("v.selected = %d after End, want 2 (last index)", v.selected)
	}
	handler(&fyne.KeyEvent{Name: fyne.KeyHome})
	if v.selected != 0 {
		t.Fatalf("v.selected = %d after Home, want 0", v.selected)
	}
}

// TestView_KeyUpDown_MovesSelectionByColumnCount asserts against
// v.grid.ColumnCount() read live from the test itself, per the design
// spec, rather than a hardcoded column count -- but forces the window
// wide enough that ColumnCount() > 1 in practice, since a too-narrow
// test window would make Down behave identically to Right (a naive
// implementation missing the ColumnCount() step would still pass a test
// that only ever saw a 1-column layout).
func TestView_KeyUpDown_MovesSelectionByColumnCount(t *testing.T) {
	_ = test.NewApp()
	comics := make([]yacreader.Comic, 20)
	for i := range comics {
		comics[i] = yacreader.Comic{ID: int64(i + 1), FolderID: 1, Hash: fmt.Sprintf("h%d", i), FileName: fmt.Sprintf("%02d.cbz", i)}
	}
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics:  map[int64][]yacreader.Comic{1: comics},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(1200, 800))

	drainOne(t, pending)
	drainOne(t, pending)

	cols := v.grid.ColumnCount()
	if cols <= 1 {
		t.Fatalf("ColumnCount() = %d in this test environment, want > 1 -- widen the window resize above", cols)
	}

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyDown}) // nothing selected yet -> 0, per spec, regardless of cols
	if v.selected != 0 {
		t.Fatalf("v.selected = %d after first Down (nothing selected), want 0", v.selected)
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyDown})
	if v.selected != cols {
		t.Fatalf("v.selected = %d after second Down, want %d (ColumnCount())", v.selected, cols)
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyUp})
	if v.selected != 0 {
		t.Fatalf("v.selected = %d after Up, want 0", v.selected)
	}
}

func TestView_KeyEnter_ActivatesSelectedItem(t *testing.T) {
	_ = test.NewApp()
	var opened *yacreader.Comic
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A Comic", FileName: "a.cbz"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(c yacreader.Comic) { opened = &c }, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyReturn}) // nothing selected -> no-op
	if opened != nil {
		t.Fatal("Enter with nothing selected opened a comic, want no-op")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyRight}) // selects index 0
	handler(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if opened == nil || opened.Hash != "h1" {
		t.Fatalf("opened = %+v after Enter, want the selected comic (hash h1)", opened)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/library/... -run "TestView_KeyLeftRight|TestView_KeyHomeEnd|TestView_KeyUpDown|TestView_KeyEnter_ActivatesSelectedItem" -v`
Expected: FAIL — `typedKey` doesn't handle any of these keys yet, so `v.selected` never leaves `-1` and `opened` never gets set.

- [ ] **Step 3: Implement `moveSelection` and extend `typedKey`**

In `internal/library/view.go`, replace the current `typedKey` (lines 246-261):

```go
// typedKey handles F (toggle fullscreen), Backspace (go up one folder
// level, a no-op at the library root), Left/Right/Up/Down/Home/End
// (move the selection cursor), and Enter/Return (activate the selected
// item) -- the Library view's key bindings. Reinstalled by Refresh (see
// its doc comment) since reader.View.back() explicitly clears the
// window's key handler when leaving the Reader, and nothing else would
// restore it once the window content is swapped back to this view.
func (v *View) typedKey(e *fyne.KeyEvent) {
	switch e.Name {
	case fyne.KeyF:
		v.onToggleFullScreen()
	case fyne.KeyBackspace:
		if len(v.path) > 1 {
			v.openBreadcrumb(len(v.path) - 2)
		}
	case fyne.KeyLeft:
		v.moveSelection(-1)
	case fyne.KeyRight:
		v.moveSelection(1)
	case fyne.KeyUp:
		v.moveSelection(-v.grid.ColumnCount())
	case fyne.KeyDown:
		v.moveSelection(v.grid.ColumnCount())
	case fyne.KeyHome:
		v.selectIndex(0)
	case fyne.KeyEnd:
		v.selectIndex(len(v.cachedItems) - 1)
	case fyne.KeyReturn, fyne.KeyEnter:
		v.activateItem(v.selected)
	}
}

// moveSelection shifts the selection cursor by delta -- a flat index
// step, so it naturally continues into the next/previous row at a row
// boundary, matching widget.GridWrap's own reference Left/Right/Up/Down
// behavior. If nothing is selected yet (v.selected == -1), the first
// press selects index 0 regardless of delta's sign, establishing a
// starting point rather than moving relative to nothing.
func (v *View) moveSelection(delta int) {
	if v.selected < 0 {
		v.selectIndex(0)
		return
	}
	v.selectIndex(v.selected + delta)
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/library/... -run "TestView_KeyLeftRight|TestView_KeyHomeEnd|TestView_KeyUpDown|TestView_KeyEnter_ActivatesSelectedItem" -v`
Expected: PASS

- [ ] **Step 5: Run the full package test suite**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS, all tests — in particular confirm `TestView_KeyF_TogglesFullScreen` and both `TestView_KeyBackspace_*` tests still pass (the `switch` gained cases, but F/Backspace behavior is untouched).

- [ ] **Step 6: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "Add Left/Right/Up/Down/Home/End/Enter keyboard navigation to the Library grid"
```

---

### Task 4: Same-folder identity preserve (`refreshGrid`)

**Files:**
- Modify: `internal/library/view.go`
- Test: `internal/library/view_test.go`

- [ ] **Step 1: Write the failing tests**

Append to `internal/library/view_test.go`:

```go
func TestRefreshGrid_PreservesSelectionAcrossUnreadFirstReorder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", FileName: "a.cbz", Read: true},
				{ID: 2, FolderID: 1, Hash: "h2", FileName: "b.cbz", Read: false},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	// Alphabetical, unreadFirst off: a.cbz (h1) at 0, b.cbz (h2) at 1.
	v.selectIndex(0)
	if v.cachedItems[v.selected].comic.Hash != "h1" {
		t.Fatalf("selected comic hash = %q, want h1", v.cachedItems[v.selected].comic.Hash)
	}

	v.unreadFirst = true
	v.refreshGrid() // h2 (unread) now sorts before h1 (read)

	if v.selected != 1 || v.cachedItems[v.selected].comic.Hash != "h1" {
		t.Fatalf("after unreadFirst reorder: v.selected = %d, cachedItems[selected].Hash = %q, want index 1 still holding h1",
			v.selected, v.cachedItems[v.selected].comic.Hash)
	}
}

func TestRefreshGrid_PreservesSelectionAcrossRelabel(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", FileName: "Saga 01.cbz"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.selectIndex(0)
	v.SetHideFileExtensions(true) // relabels "Saga 01.cbz" -> "Saga 01", same underlying comic

	if v.selected != 0 || v.cachedItems[0].comic.Hash != "h1" {
		t.Fatalf("v.selected = %d after relabel, want 0 (still the same comic h1)", v.selected)
	}
}

func TestRefreshGrid_NothingSelected_StaysUnselected(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", FileName: "a.cbz"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if v.selected != -1 {
		t.Fatalf("v.selected = %d before any interaction, want -1", v.selected)
	}
	v.refreshGrid()
	if v.selected != -1 {
		t.Errorf("v.selected = %d after refreshGrid with no prior selection, want -1", v.selected)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/library/... -run TestRefreshGrid -v`
Expected: FAIL — `refreshGrid` currently just rebuilds `cachedItems` and calls `v.grid.Refresh()`; it never looks at `v.selected` at all, so the reorder/relabel tests see the selection land on the wrong comic (or `v.selected` simply staying at its old, now-meaningless index).

- [ ] **Step 3: Add the identity-key helpers and update `refreshGrid`**

Add near the `gridItem` struct definition in `internal/library/view.go` (right after it, before `const gridPadding = 15`):

```go
// selectedItemKey identifies a gridItem across a rebuild of cachedItems
// -- a folder's ID, or a comic's Hash -- so selection can be restored by
// identity rather than raw index (which unreadFirst can invalidate: see
// refreshGrid and refreshComicsAndGrid below). Comparable via ==, since
// every field is a plain scalar.
type selectedItemKey struct {
	isFolder bool
	folderID int64
	hash     string
}

func keyOf(item gridItem) selectedItemKey {
	if item.folder != nil {
		return selectedItemKey{isFolder: true, folderID: item.folder.ID}
	}
	return selectedItemKey{hash: item.comic.Hash}
}
```

Replace `refreshGrid` (currently lines 429-432):

```go
func (v *View) refreshGrid() {
	priorKey, hadSelection := v.selectedKey()
	v.cachedItems = buildItems(v.path, v.comics, v.unreadFirst, v.hideDuplicateSeriesNames, v.hideFileExtensions)
	v.clearSelection()
	if hadSelection {
		if idx, ok := v.findItemIndex(priorKey); ok {
			v.selectIndex(idx)
		}
	}
	v.grid.Refresh()
}

// selectedKey returns the currently selected item's identity key, if
// v.selected points at a real item.
func (v *View) selectedKey() (selectedItemKey, bool) {
	if v.selected < 0 || v.selected >= len(v.cachedItems) {
		return selectedItemKey{}, false
	}
	return keyOf(v.cachedItems[v.selected]), true
}

// findItemIndex returns the index of the first item in cachedItems whose
// identity matches key.
func (v *View) findItemIndex(key selectedItemKey) (int, bool) {
	for i, item := range v.cachedItems {
		if keyOf(item) == key {
			return i, true
		}
	}
	return 0, false
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/library/... -run TestRefreshGrid -v`
Expected: PASS

- [ ] **Step 5: Run the full package test suite**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS, all tests

- [ ] **Step 6: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "Preserve Library grid selection by identity across refreshGrid"
```

---

### Task 5: Cross-folder restore (`folderChildMemory`)

**Files:**
- Modify: `internal/library/view.go`
- Test: `internal/library/view_test.go`

- [ ] **Step 1: Write the failing tests**

Append to `internal/library/view_test.go`:

```go
func TestView_Backspace_RestoresLastDescendedFolder(t *testing.T) {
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

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.activateItem(0) // descend into Saga (root's only child)
	drainOne(t, pending)

	handler := win.Canvas().OnTypedKey()
	handler(&fyne.KeyEvent{Name: fyne.KeyBackspace})
	drainOne(t, pending)

	if v.selected != 0 || v.cachedItems[0].folder == nil || v.cachedItems[0].folder.Name != "Saga" {
		t.Fatalf("after Backspace, selected item = %+v, want folder Saga restored-selected", v.cachedItems)
	}
}

func TestView_BreadcrumbClick_RestoresFolder_AcrossMultipleLevels(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
			{ID: 3, ParentID: 2, Name: "B", Path: "/A/B"},
		},
		comics: map[int64][]yacreader.Comic{},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.activateItem(0) // descend into A
	drainOne(t, pending)
	v.activateItem(0) // descend into B
	drainOne(t, pending)

	// Jump straight back to root via the breadcrumb (index 0), skipping A.
	v.openBreadcrumb(0)
	drainOne(t, pending)

	if v.selected != 0 || v.cachedItems[0].folder == nil || v.cachedItems[0].folder.Name != "A" {
		t.Fatalf("after jumping to root via breadcrumb, selected item = %+v, want folder A restored-selected", v.cachedItems)
	}
}

// TestView_DescendIntoNeverVisitedFolder_ClearsSelection is the
// regression test for the bug the spec review caught: without an
// explicit clearSelection() call, widget.GridWrap keeps painting
// whatever tile now occupies its previously-selected numeric index,
// even after cachedItems has been rebuilt for an entirely different
// folder. v.selected == -1 alone doesn't fully prove GridWrap's own
// internal state was cleared (that field is unexported), so this also
// checks that the next arrow key establishes a fresh cursor at index 0
// rather than moving relative to a stale leftover index.
func TestView_DescendIntoNeverVisitedFolder_ClearsSelection(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
		},
		comics: map[int64][]yacreader.Comic{
			2: {
				{ID: 1, FolderID: 2, Hash: "a1", FileName: "a1.cbz"},
				{ID: 2, FolderID: 2, Hash: "a2", FileName: "a2.cbz"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.activateItem(0) // descend into A, a folder never visited before
	drainOne(t, pending)

	if v.selected != -1 {
		t.Fatalf("v.selected = %d after descending into a never-visited folder, want -1", v.selected)
	}

	handler := win.Canvas().OnTypedKey()
	handler(&fyne.KeyEvent{Name: fyne.KeyRight})
	if v.selected != 0 {
		t.Errorf("v.selected = %d after Right with nothing selected, want 0", v.selected)
	}
}

func TestView_Refresh_RestoresOpenedComicSelectionAfterReorder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", FileName: "a.cbz", Read: false},
				{ID: 2, FolderID: 1, Hash: "h2", FileName: "b.cbz", Read: false},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())
	v.unreadFirst = true

	drainOne(t, pending)
	drainOne(t, pending)

	// Both unread -> alphabetical order: a.cbz (h1) at 0, b.cbz (h2) at 1.
	v.activateItem(0) // "opens" h1 (onOpenComic is a no-op stub here)

	// Simulate having read it while the Reader was showing: now Read, so
	// unreadFirst sorts it after the still-unread h2.
	engine.comics[1][0].Read = true

	v.Refresh() // what main.go calls when swapping content back from the Reader
	drainUntil(t, pending, func() bool {
		return v.selected >= 0 && v.cachedItems[v.selected].comic.Hash == "h1"
	})
}

func TestView_MarkReadViaContextMenu_PreservesSelectionAfterReorder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", FileName: "a.cbz", Read: false},
				{ID: 2, FolderID: 1, Hash: "h2", FileName: "b.cbz", Read: false},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())
	v.unreadFirst = true

	drainOne(t, pending)
	drainOne(t, pending)

	v.selectIndex(0) // a.cbz (h1)
	v.setRead(*v.cachedItems[0].comic, true)
	drainUntil(t, pending, func() bool {
		return v.selected >= 0 && v.cachedItems[v.selected].comic.Hash == "h1"
	})
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/library/... -run "TestView_Backspace_RestoresLastDescendedFolder|TestView_BreadcrumbClick_RestoresFolder|TestView_DescendIntoNeverVisitedFolder|TestView_Refresh_RestoresOpenedComicSelection|TestView_MarkReadViaContextMenu" -v`
Expected:
- `TestView_Backspace_RestoresLastDescendedFolder` and `TestView_BreadcrumbClick_RestoresFolder_AcrossMultipleLevels` FAIL: `folderChildMemory` is never written, so nothing is selected on return.
- `TestView_DescendIntoNeverVisitedFolder_ClearsSelection` should already PASS after Task 4 (Task 4's `clearSelection()` in `refreshGrid` already covers this) — run it anyway to confirm.
- `TestView_Refresh_RestoresOpenedComicSelectionAfterReorder` and `TestView_MarkReadViaContextMenu_PreservesSelectionAfterReorder` should already PASS after Task 4 (both are same-folder cases, mechanism 1's job) — run them to confirm Task 4 already covers them; if either fails, stop and re-check Task 4 before proceeding.

- [ ] **Step 3: Record descent memory in `openFolder`, consult it in `refreshComicsAndGrid`**

Replace `openFolder` (currently lines 400-404):

```go
func (v *View) openFolder(n *Node) {
	current := v.path[len(v.path)-1]
	v.folderChildMemory[current.ID] = n.ID
	v.path = append(v.path, n)
	v.notifyFolderChanged()
	v.refreshComicsAndGrid()
}
```

Replace `refreshComicsAndGrid` (currently lines 412-427):

```go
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
			if v.selected < 0 {
				v.restoreRememberedChild(current.ID)
			}
			v.refreshBreadcrumb()
		})
	})
}

// restoreRememberedChild selects the child folder last descended into
// from parentID, if any -- consulted only when refreshGrid's own
// same-folder identity preserve found nothing (v.selected < 0), which in
// practice means the current folder just changed. A no-op if nothing was
// ever remembered for parentID, or if the remembered child no longer
// appears in the newly built cachedItems.
func (v *View) restoreRememberedChild(parentID int64) {
	childID, ok := v.folderChildMemory[parentID]
	if !ok {
		return
	}
	if idx, ok := v.findItemIndex(selectedItemKey{isFolder: true, folderID: childID}); ok {
		v.selectIndex(idx)
	}
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/library/... -run "TestView_Backspace_RestoresLastDescendedFolder|TestView_BreadcrumbClick_RestoresFolder|TestView_DescendIntoNeverVisitedFolder|TestView_Refresh_RestoresOpenedComicSelection|TestView_MarkReadViaContextMenu" -v`
Expected: PASS, all five

- [ ] **Step 5: Run the full package test suite**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS, all tests

- [ ] **Step 6: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "Restore last-descended folder selection on Library ascent (Backspace/breadcrumb)"
```

---

### Task 6: Full verification and manual GUI smoke test

**Files:** none (verification only)

- [ ] **Step 1: Run the full CI-equivalent check**

Run: `.\verify.ps1`
Expected: `go build ./...`, `go vet ./...`, `gofmt -l .` (no output), and `go test ./...` all pass — `All checks passed`.

- [ ] **Step 2: Build the GUI**

Run: `.\build-gui.ps1`
Expected: `Built bin\longbox-reader.exe (debug, console attached)`

- [ ] **Step 3: Manual smoke test**

Launch `bin\longbox-reader.exe` against a real configured library (see `CLAUDE.md`'s enginecli section, or just run the app if a library is already configured in `config.json`) and confirm, in the Library view:

- Right/Down from a fresh folder selects the first item; Left/Up clamp at the first item.
- Home/End jump to the first/last item in the current folder.
- Enter on a selected folder descends into it; Enter on a selected comic opens the Reader.
- Backspace from inside a folder goes back up, with that folder highlighted in the parent grid.
- Click an ancestor breadcrumb from two or more levels deep — the folder you last descended through at the landing level is highlighted.
- Open a comic (Enter or click), read a page or two so it auto-marks-read or manually mark it read, close the Reader (Backspace) — the same comic is highlighted back in the Library grid, even if "Unread first" is on and it moved position.
- Toggling "Unread first" while a comic is selected keeps that same comic highlighted after the reorder.

If any of these don't hold, stop and compare against the spec (`docs/superpowers/specs/2026-08-12-library-keyboard-navigation-design.md`) before making ad-hoc fixes.

- [ ] **Step 4: Close the test app**

No commit for this task — it's verification only.
