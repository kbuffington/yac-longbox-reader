# Library Folder Cover Stack Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Render Library grid folder tiles with the folder's first comic's cover (via `library.ydb`'s
`firstChildHash` column) drawn as a two-layer "stack of comics," replacing today's plain folder icon.

**Architecture:** Add `FirstChildHash` to `yacreader.Folder` (NULL-safe scan — confirmed genuinely NULL
for the root folder against real libraries). `tile.go` gains two hidden `canvas.Rectangle` layers plus a
small custom `fyne.Layout` that positions the cover image and both layers within the tile's existing
fixed-size image box — flush at the bottom-right, receding toward the top-left. `view.go`'s `updateItem`
reuses the existing comic-cover-loading path (`setTileCover`) for folders with a resolvable hash, falling
back to today's folder icon otherwise.

**Tech Stack:** Go, Fyne v2.8.0, `modernc.org/sqlite`. Design doc:
`docs/superpowers/specs/2026-08-13-library-folder-cover-stack-design.md`.

---

### Task 1: `FirstChildHash` on `yacreader.Folder`, NULL-safe

**Files:**
- Modify: `engine/yacreader/query.go`
- Modify: `engine/yacreader/schema.go`
- Modify: `engine/yacreader/query_test.go`

- [ ] **Step 1: Write the failing test**

In `engine/yacreader/query_test.go`, change `newTestDB`'s seed to give folder id 2 ("Saga") a
`firstChildHash` value (folders 1 and 3 stay untouched — their `INSERT`s don't mention the new column, so
it's implicitly SQL `NULL` for both, giving `TestFolderTree` real NULL coverage without adding rows):

```go
	seed := `
		INSERT INTO folder (id, parentId, name, path) VALUES (1, 1, 'root', '/');
		INSERT INTO folder (id, parentId, name, path, firstChildHash) VALUES (2, 1, 'Saga', '/Saga', 'hash-saga-1');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read, hasBeenOpened)
			VALUES (1, 'Saga 1', 22, 'hash-saga-1', 5, 0, 1);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path)
			VALUES (1, 2, 1, 'Saga 01.cbz', '/Saga/Saga 01.cbz');
		INSERT INTO folder (id, parentId, name, path) VALUES (3, 1, 'NullFolder', '/NullFolder');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read, hasBeenOpened)
			VALUES (2, NULL, NULL, 'hash-null-1', NULL, NULL, NULL);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path)
			VALUES (2, 3, 2, 'Null 01.cbz', NULL);
	`
```

Replace `TestFolderTree` with:

```go
func TestFolderTree(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	folders, err := db.FolderTree()
	if err != nil {
		t.Fatalf("FolderTree() error = %v", err)
	}
	// 3, not 2: the fixture also seeds folder id 3 (used by
	// TestComicsInFolderWithNulls below).
	if len(folders) != 3 {
		t.Fatalf("got %d folders, want 3", len(folders))
	}

	byID := make(map[int64]Folder, len(folders))
	for _, f := range folders {
		byID[f.ID] = f
	}
	if got := byID[2].FirstChildHash; got != "hash-saga-1" {
		t.Errorf("folder 2 (Saga) FirstChildHash = %q, want %q", got, "hash-saga-1")
	}
	// Folder 1 (root) never gets a firstChildHash written by
	// YACReaderLibrary -- confirmed against three real libraries the
	// column is genuinely SQL NULL there, not an empty string. Scanning
	// must tolerate that without erroring, defaulting to "".
	if got := byID[1].FirstChildHash; got != "" {
		t.Errorf("folder 1 (root) FirstChildHash = %q, want \"\" (column is SQL NULL)", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `.\test-quiet.ps1 ./engine/yacreader/... -run TestFolderTree`
Expected: FAIL — compile error, `Folder` has no field `FirstChildHash` yet.

- [ ] **Step 3: Implement**

In `engine/yacreader/query.go`, add the field to `Folder`:

```go
type Folder struct {
	ID       int64
	ParentID int64
	Name     string
	Path     string
	// FirstChildHash is a descendant comic's hash, already recursively
	// resolved by YACReaderLibrary itself (confirmed against a real
	// library: a pure folder-of-folders with zero comics directly inside
	// still has this populated, pointing at a comic several levels down)
	// -- this Engine doesn't need its own recursive descent. Empty for
	// folders with no comics anywhere in their subtree, which in
	// practice today is just the library root.
	FirstChildHash string
}
```

Replace `FolderTree`:

```go
// FolderTree returns every folder in the library, including the root.
func (db *DB) FolderTree() ([]Folder, error) {
	rows, err := db.sql.Query(`SELECT id, parentId, name, path, firstChildHash FROM folder`)
	if err != nil {
		return nil, wrapQueryErr("query folders", err)
	}
	defer rows.Close()

	var folders []Folder
	for rows.Next() {
		var f Folder
		var firstChildHash sql.NullString
		if err := rows.Scan(&f.ID, &f.ParentID, &f.Name, &f.Path, &firstChildHash); err != nil {
			return nil, wrapQueryErr("scan folder", err)
		}
		if firstChildHash.Valid {
			f.FirstChildHash = firstChildHash.String
		}
		folders = append(folders, f)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("query folders", err)
	}
	return folders, nil
}
```

In `engine/yacreader/schema.go`, add the column (nullable — no `NOT NULL`, no `DEFAULT`, matching the real
schema):

```go
CREATE TABLE folder (
	id INTEGER PRIMARY KEY,
	parentId INTEGER NOT NULL,
	name TEXT NOT NULL,
	path TEXT NOT NULL,
	firstChildHash TEXT,
	FOREIGN KEY(parentId) REFERENCES folder(id)
);
```

- [ ] **Step 4: Run test to verify it passes**

Run: `.\test-quiet.ps1 ./engine/yacreader/...`
Expected: `ok` for the whole package (confirms this change didn't break `TestComicsInFolder`,
`TestFolderPath`, etc.).

- [ ] **Step 5: Commit**

```bash
git add engine/yacreader/query.go engine/yacreader/schema.go engine/yacreader/query_test.go
git commit -m "Add FirstChildHash to yacreader.Folder, NULL-safe"
```

---

### Task 2: Fix `internal/enginestate`'s independently duplicated test fixture

`internal/enginestate/state_test.go`'s `newTestLibrary` helper has its own hand-written
`CREATE TABLE folder` (can't reuse `engine/yacreader`'s `schemaSQL` — it's unexported). Task 1's
`FolderTree()` now selects a `firstChildHash` column this fixture table doesn't have, which breaks
`TestFolderTree_AndComicsInFolder` the moment Task 1 lands.

**Files:**
- Modify: `internal/enginestate/state_test.go`

- [ ] **Step 1: Run the test to confirm it's broken by Task 1**

Run: `.\test-quiet.ps1 ./internal/enginestate/... -run TestFolderTree_AndComicsInFolder`
Expected: FAIL — a SQLite error containing "no such column: firstChildHash".

- [ ] **Step 2: Add the column to the fixture**

In `newTestLibrary`'s `CREATE TABLE folder`:

```go
		CREATE TABLE folder (
			id INTEGER PRIMARY KEY,
			parentId INTEGER NOT NULL,
			name TEXT NOT NULL,
			path TEXT NOT NULL,
			firstChildHash TEXT
		);
```

No `INSERT` changes needed — this test only checks folder count and a comic's hash, not
`FirstChildHash`.

- [ ] **Step 3: Run test to verify it passes**

Run: `.\test-quiet.ps1 ./internal/enginestate/...`
Expected: `ok` for the whole package.

- [ ] **Step 4: Commit**

```bash
git add internal/enginestate/state_test.go
git commit -m "Add firstChildHash to enginestate's duplicated folder fixture"
```

---

### Task 3: `tile.go` — stack layers, custom layout, `setFolderStack`

**Files:**
- Modify: `internal/library/tile.go`
- Modify: `internal/library/tile_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `tile_test.go`:

```go
func TestTile_SetFolderStack_TogglesLayerVisibility(t *testing.T) {
	tl := newTile()
	if !tl.stackLayerBack.Hidden || !tl.stackLayerMid.Hidden {
		t.Fatal("stack layers should start hidden")
	}

	tl.setFolderStack(true)
	if tl.stackLayerBack.Hidden || tl.stackLayerMid.Hidden {
		t.Error("setFolderStack(true) did not show both stack layers")
	}

	tl.setFolderStack(false)
	if !tl.stackLayerBack.Hidden || !tl.stackLayerMid.Hidden {
		t.Error("setFolderStack(false) did not hide both stack layers")
	}
}

// TestTile_SetFolderStack_InsetsCoverImage confirms folderCoverLayout
// actually repositions/resizes the cover image when the stack layers
// toggle, not just the two rectangles: per the design doc, a folder
// tile's cover is inset by folderCoverInset on its top/left edges to
// reveal the stack behind it, while a comic tile's cover fills the
// whole box flush.
func TestTile_SetFolderStack_InsetsCoverImage(t *testing.T) {
	tl := newTile()
	tl.coverArea.Resize(fyne.NewSize(tileImageWidth, tileImageHeight))

	wantFlushSize := fyne.NewSize(tileImageWidth, tileImageHeight)
	if tl.image.Position() != (fyne.Position{}) || tl.image.Size() != wantFlushSize {
		t.Fatalf("cover image should start flush at (0,0) filling the whole box, got pos=%v size=%v", tl.image.Position(), tl.image.Size())
	}

	tl.setFolderStack(true)

	wantPos := fyne.NewPos(folderCoverInset, folderCoverInset)
	wantSize := fyne.NewSize(tileImageWidth-folderCoverInset, tileImageHeight-folderCoverInset)
	if tl.image.Position() != wantPos || tl.image.Size() != wantSize {
		t.Errorf("cover image pos=%v size=%v, want pos=%v size=%v (inset by folderCoverInset)", tl.image.Position(), tl.image.Size(), wantPos, wantSize)
	}

	tl.setFolderStack(false)
	if tl.image.Position() != (fyne.Position{}) || tl.image.Size() != wantFlushSize {
		t.Errorf("cover image pos=%v size=%v after setFolderStack(false), want flush at (0,0) filling the whole box again", tl.image.Position(), tl.image.Size())
	}
}

// TestFolderCoverLayout_BackLayerFillsWholeBox confirms the back stack
// layer always spans the tile's full image box, regardless of size --
// it's the layer furthest back, so it's what makes the top/left "peek"
// visible at all.
func TestFolderCoverLayout_BackLayerFillsWholeBox(t *testing.T) {
	tl := newTile()
	tl.coverArea.Resize(fyne.NewSize(tileImageWidth, tileImageHeight))

	if tl.stackLayerBack.Position() != (fyne.Position{}) {
		t.Errorf("stackLayerBack.Position() = %v, want (0,0)", tl.stackLayerBack.Position())
	}
	want := fyne.NewSize(tileImageWidth, tileImageHeight)
	if tl.stackLayerBack.Size() != want {
		t.Errorf("stackLayerBack.Size() = %v, want %v (fills the whole box)", tl.stackLayerBack.Size(), want)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test-quiet.ps1 ./internal/library/... -run TestTile_SetFolderStack`
Expected: FAIL — compile error, `tile` has no `stackLayerBack`/`stackLayerMid`/`coverArea` fields,
`setFolderStack` and `folderCoverInset` don't exist yet.

- [ ] **Step 3: Implement**

In `tile.go`, add near the other layout-related constants (after `selectionOutlineWidth`):

```go
// folderCoverInset/folderStackMidInset are the top/left insets (in px)
// of a folder tile's cover image and middle stack layer respectively,
// within the tile's fixed tileImageWidth x tileImageHeight image box --
// see folderCoverLayout. Named for which layer each applies to, not a
// relative "outer/inner depth," so the numbers don't read backwards
// from what's intuitive. The back layer has no inset of its own: it
// always fills the whole box (see folderCoverLayout.Layout). All three
// layers are flush (zero inset) on the bottom/right edges, so the
// "peek" this produces only ever appears along the top and left edges.
// Tunable -- expected to get hand-adjusted once visible on screen, same
// as selectionOutlineWidth was.
const (
	folderCoverInset    = 10
	folderStackMidInset = 5
)

// folderStackFillColor/folderStackStrokeColor are a fixed neutral color
// for a folder tile's two stack layers -- deliberately not theme-driven
// and not sampled from the cover itself (design decision: simplicity
// over polish for this pass). Tunable.
var (
	folderStackFillColor   = color.NRGBA{R: 0xcb, G: 0xbf, B: 0xa8, A: 0xff}
	folderStackStrokeColor = color.NRGBA{R: 0x9c, G: 0x8f, B: 0x78, A: 0xff}
)

// folderCoverLayout arranges a folder tile's three stacked layers --
// back stack rectangle, middle stack rectangle, cover image, passed to
// container.New in exactly that order -- within a fixed
// tileImageWidth x tileImageHeight box. All three are flush on the
// bottom/right edges; only the top/left inset varies (back: 0, always
// filling the whole box; middle: folderStackMidInset; cover:
// folderCoverInset when the stack layers are visible, 0 -- flush,
// filling the whole box like a comic tile's cover -- when they're not).
// MinSize is hardcoded rather than computed from children, so toggling
// the stack layers' visibility never changes the composite's own
// reported size -- widget.GridWrap fixes every grid cell's size from
// this tile's measured MinSize() once (see tileImageWidth's doc
// comment), and Fyne's stock padding layouts (used elsewhere in this
// file) grow their container's MinSize by the padding amount instead of
// insetting content within a fixed one, which would be wrong here.
type folderCoverLayout struct{}

func (folderCoverLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(tileImageWidth, tileImageHeight)
}

func (folderCoverLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	back, mid, cover := objects[0], objects[1], objects[2]

	back.Move(fyne.NewPos(0, 0))
	back.Resize(size)

	mid.Move(fyne.NewPos(folderStackMidInset, folderStackMidInset))
	mid.Resize(fyne.NewSize(size.Width-folderStackMidInset, size.Height-folderStackMidInset))

	if back.Visible() {
		cover.Move(fyne.NewPos(folderCoverInset, folderCoverInset))
		cover.Resize(fyne.NewSize(size.Width-folderCoverInset, size.Height-folderCoverInset))
	} else {
		cover.Move(fyne.NewPos(0, 0))
		cover.Resize(size)
	}
}
```

Add fields to the `tile` struct (after `selectionOutline`/`selected`):

```go
	stackLayerBack   *canvas.Rectangle
	stackLayerMid    *canvas.Rectangle
	coverArea        *fyne.Container
```

In `newTile()`, replace:

```go
	border := container.NewBorder(nil, labelBox, nil, nil, img)
```

with:

```go
	stackLayerBack := canvas.NewRectangle(folderStackFillColor)
	stackLayerBack.StrokeColor = folderStackStrokeColor
	stackLayerBack.StrokeWidth = selectionOutlineWidth
	stackLayerBack.Hide()

	stackLayerMid := canvas.NewRectangle(folderStackFillColor)
	stackLayerMid.StrokeColor = folderStackStrokeColor
	stackLayerMid.StrokeWidth = selectionOutlineWidth
	stackLayerMid.Hide()

	coverArea := container.New(folderCoverLayout{}, stackLayerBack, stackLayerMid, img)

	border := container.NewBorder(nil, labelBox, nil, nil, coverArea)
```

And update the final `&tile{...}` construction to include the three new fields:

```go
	t := &tile{
		image: img, label: label, statusLabel: statusLabel,
		content:          container.NewStack(padded, selectionOutline),
		selectionOutline: selectionOutline,
		stackLayerBack:   stackLayerBack,
		stackLayerMid:    stackLayerMid,
		coverArea:        coverArea,
	}
```

Add `setFolderStack` near `setSelected`:

```go
// setFolderStack shows or hides the two "stack of comics" layers behind
// t's cover image, and (via folderCoverLayout, triggered by refreshing
// coverArea) repositions the cover image itself between flush-fills-
// the-box (comic tile, or a folder with no cover) and inset-to-reveal-
// the-stack (folder tile with a cover) -- see the design doc's Visual
// design section. No-op if the tile's current state already matches,
// same guard shape as setSelected.
func (t *tile) setFolderStack(show bool) {
	if !t.stackLayerBack.Hidden == show {
		return
	}
	if show {
		t.stackLayerBack.Show()
		t.stackLayerMid.Show()
	} else {
		t.stackLayerBack.Hide()
		t.stackLayerMid.Hide()
	}
	t.coverArea.Refresh()
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test-quiet.ps1 ./internal/library/...`
Expected: `ok` for the whole package (confirms nothing else in `tile_test.go` broke — in particular
`TestTile_ImageHasExplicitMinSize`, `TestTile_Tapped_InvokesCallback`, and the cover-image tests, since
`img` is now nested one level deeper inside `coverArea`).

- [ ] **Step 5: Commit**

```bash
git add internal/library/tile.go internal/library/tile_test.go
git commit -m "Add folder cover stack layers and setFolderStack to tile"
```

---

### Task 4: `view.go` — wire `FirstChildHash` into `updateItem`

**Files:**
- Modify: `internal/library/view.go`
- Modify: `internal/library/view_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `view_test.go`:

```go
func TestView_UpdateItem_FolderWithFirstChildHash_ShowsCoverAndStack(t *testing.T) {
	_ = test.NewApp()
	coverPath := writeTestCoverFile(t, 4, 5)
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga", FirstChildHash: "saga-cover-hash"},
		},
		coverPaths: map[string]string{"saga-cover-hash": coverPath},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.cachedItems) != 1 || v.cachedItems[0].folder == nil {
		t.Fatalf("cachedItems = %+v, want one folder item", v.cachedItems)
	}

	tl := v.createItem().(*tile)
	v.updateItem(0, tl)

	if tl.image.Image != coverPlaceholder {
		t.Fatalf("updateItem() left image.Image = %v immediately, want the placeholder while the cover decodes", tl.image.Image)
	}
	if tl.stackLayerBack.Hidden || tl.stackLayerMid.Hidden {
		t.Error("folder tile with a FirstChildHash should show both stack layers immediately, not wait for the cover decode")
	}

	drainUntil(t, pending, func() bool { return tl.image.Image != coverPlaceholder })

	if b := tl.image.Image.Bounds(); b.Dx() != 4 || b.Dy() != 5 {
		t.Errorf("decoded cover bounds = %v, want 4x5 (the test fixture's size)", b)
	}
}

func TestView_UpdateItem_FolderWithoutFirstChildHash_ShowsPlainFolderIcon(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Empty", Path: "/Empty"}, // FirstChildHash left zero-value ""
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	tl := v.createItem().(*tile)
	v.updateItem(0, tl)

	if tl.image.Resource != theme.FolderIcon() {
		t.Errorf("image.Resource = %v, want theme.FolderIcon() for a folder with no FirstChildHash", tl.image.Resource)
	}
	if !tl.stackLayerBack.Hidden || !tl.stackLayerMid.Hidden {
		t.Error("folder tile with no FirstChildHash should not show the stack layers")
	}
}

// TestView_UpdateItem_RecycledFromFolderToComic_HidesFolderStack is the
// regression test for widget.GridWrap's tile-reuse behavior (see
// TestView_UpdateItem_StaleCoverResult_DoesNotOverwriteRecycledTile
// above for the equivalent comic-to-comic case): the same *tile
// instance can be reassigned from a folder item to a comic item as the
// grid scrolls, and must stop showing the folder stack layers when that
// happens.
func TestView_UpdateItem_RecycledFromFolderToComic_HidesFolderStack(t *testing.T) {
	_ = test.NewApp()
	coverPath := writeTestCoverFile(t, 4, 5)
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga", FirstChildHash: "saga-cover-hash"},
		},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A Comic", FileName: "a.cbz"}},
		},
		coverPaths: map[string]string{"saga-cover-hash": coverPath},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false)
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.cachedItems) != 2 || v.cachedItems[0].folder == nil || v.cachedItems[1].comic == nil {
		t.Fatalf("cachedItems = %+v, want [folder, comic]", v.cachedItems)
	}

	tl := v.createItem().(*tile)
	v.updateItem(0, tl) // folder with a cover -- shows the stack
	if tl.stackLayerBack.Hidden {
		t.Fatal("stack layers should be visible after rendering the folder item")
	}

	v.updateItem(1, tl) // simulate GridWrap recycling tl onto the comic item
	if !tl.stackLayerBack.Hidden || !tl.stackLayerMid.Hidden {
		t.Error("recycling a tile from a folder to a comic must hide the folder stack layers")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test-quiet.ps1 ./internal/library/... -run TestView_UpdateItem_.*Folder`
Expected: FAIL — folder tiles still always show `theme.FolderIcon()` with no stack, regardless of
`FirstChildHash`.

- [ ] **Step 3: Implement**

In `view.go`'s `updateItem`, replace the folder branch:

```go
	if item.folder != nil {
		folder := item.folder
		if folder.FirstChildHash != "" {
			if t.coverHash != folder.FirstChildHash {
				v.setTileCover(t, folder.FirstChildHash)
			}
			t.setFolderStack(true)
		} else {
			if t.coverHash != "" { // was showing a comic cover -- switch to the folder icon
				t.coverHash = ""
				t.image.Resource = theme.FolderIcon()
				t.image.Image = nil
				t.image.File = ""
				t.image.Refresh()
			}
			t.setFolderStack(false)
		}
		if t.label.Text != folder.Name {
			t.label.SetText(folder.Name)
		}
		if t.statusLabel.Text != "" {
			t.statusLabel.SetText("")
		}
		t.onTapped = func() { v.activateItem(id) }
		t.onTappedSecondary = nil
	} else {
		c := *item.comic
		if t.coverHash != c.Hash {
			v.setTileCover(t, c.Hash)
		}
		t.setFolderStack(false)
		if t.label.Text != item.displayLabel {
			t.label.SetText(item.displayLabel)
		}
		if status := statusText(c); t.statusLabel.Text != status {
			t.statusLabel.SetText(status)
		}
		t.onTapped = func() { v.activateItem(id) }
		t.onTappedSecondary = func(e *fyne.PointEvent) { v.showComicMenu(c, e) }
	}
```

(Only change from today: the folder branch now checks `folder.FirstChildHash` and either calls
`v.setTileCover` + `t.setFolderStack(true)`, or keeps the existing icon-reset path + `t.setFolderStack(false)`;
the comic branch gains one new line, `t.setFolderStack(false)`.)

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test-quiet.ps1 ./internal/library/...`
Expected: `ok` for the whole package.

- [ ] **Step 5: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "Show folder covers with a stack effect in the Library grid"
```

---

### Final check

- [ ] Run `.\verify.ps1` (full build + vet + gofmt + test) and confirm it's clean end to end.
- [ ] Build the GUI (`.\build-gui.ps1`) and manually check a real library: a folder with comics shows its
      first comic's cover with the stack effect (cover flush bottom-right, two layers peeking top-left);
      a folder-of-folders shows a cover too (recursively resolved); the library root (or any folder with
      no comics anywhere inside it) still shows the plain folder icon; a comic tile is unaffected.
