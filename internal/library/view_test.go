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
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), onOpenComic func(yacreader.Comic), initialFolderPath string, onFolderChanged func(string)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, onSettings, onOpenComic, initialFolderPath, onFolderChanged, func(fn func()) { pending <- fn })
	return v, pending
}

// drainOne waits for one dispatched closure and runs it on the calling
// (test) goroutine, then returns. Fails the test if none arrives within
// 2 seconds.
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {})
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {})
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "/Saga", func(string) {})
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "/deleted-folder", func(string) {})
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(p string) { notified = append(notified, p) })
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // folder tree load -- also fires the initial notify (root, since initialFolderPath is "")
	drainOne(t, pending) // comics load

	v.openFolder(v.root.Children[0])
	drainOne(t, pending) // the comics load kicked off by openFolder

	if len(notified) != 2 || notified[0] != "/" || notified[1] != "/Saga" {
		t.Fatalf("notified = %v, want [\"/\" \"/Saga\"] (initial root, then Saga)", notified)
	}
}

func TestView_TappingComicTile_InvokesOnOpenComic(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A Comic", FileName: "a.cbz"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	var opened *yacreader.Comic
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(c yacreader.Comic) { opened = &c }, "", func(string) {})
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.cachedItems) != 1 {
		t.Fatalf("len(cachedItems) = %d, want 1", len(v.cachedItems))
	}

	tl := v.createItem().(*tile)
	v.updateItem(0, tl)
	tl.onTapped()

	if opened == nil || opened.Hash != "h1" {
		t.Fatalf("opened = %+v, want the tapped comic (hash h1)", opened)
	}
}

func TestView_UpdateItem_SetsStatusLabelText(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", Title: "Read Comic", FileName: "a.cbz", Read: true},
				{ID: 2, FolderID: 1, Hash: "h2", Title: "Unopened Comic", FileName: "b.cbz", Read: false, HasBeenOpened: false},
				{ID: 3, FolderID: 1, Hash: "h3", Title: "In Progress Comic", FileName: "c.cbz", Read: false, HasBeenOpened: true, CurrentPage: 11, NumPages: 23},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {})
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.cachedItems) != 3 {
		t.Fatalf("len(cachedItems) = %d, want 3", len(v.cachedItems))
	}

	wantStatus := map[string]string{
		"h1": "Read",
		"h2": "Not read",
		"h3": "Page 12 of 23",
	}
	for i, item := range v.cachedItems {
		tl := v.createItem().(*tile)
		v.updateItem(widget.GridWrapItemID(i), tl)
		want := wantStatus[item.comic.Hash]
		if tl.statusLabel.Text != want {
			t.Errorf("cachedItems[%d] (hash %s) statusLabel.Text = %q, want %q", i, item.comic.Hash, tl.statusLabel.Text, want)
		}
		if tl.label.Text != item.comic.Title {
			t.Errorf("cachedItems[%d] label.Text = %q, want %q (no checkmark prefix)", i, tl.label.Text, item.comic.Title)
		}
	}
}

// TestView_Refresh_RefetchesComicsInCurrentFolder is the regression test
// for a real bug: after returning from the Reader (main.go's
// backToLibrary swaps window content back to the same, never-refreshed
// *View), a tile's tap handler still closed over the CurrentPage this
// View fetched *before* the comic was ever read -- so reopening it
// passed that stale value into comic.Open, which adopted it as if it
// were library.ydb's fresh value (since the just-completed checkpoint
// had already cleared the local progress store's pending flag),
// overwriting the correct just-persisted resume position with the old
// one. Refresh() is the fix: re-fetch so both cachedItems and any
// freshly-built tile's closure see the real current state.
func TestView_Refresh_RefetchesComicsInCurrentFolder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A Comic", FileName: "a.cbz", CurrentPage: 0}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {})
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if v.cachedItems[0].comic.CurrentPage != 0 {
		t.Fatalf("cachedItems[0].comic.CurrentPage = %d, want 0 before the simulated read session", v.cachedItems[0].comic.CurrentPage)
	}

	// Simulate having read the comic and returned: library.ydb (behind
	// the Engine) now has a newer CurrentPage, but this View's cached
	// data doesn't know that yet.
	engine.comics[1][0].CurrentPage = 12

	v.Refresh()
	drainOne(t, pending)

	if v.cachedItems[0].comic.CurrentPage != 12 {
		t.Fatalf("cachedItems[0].comic.CurrentPage = %d after Refresh(), want 12 (freshly reloaded)", v.cachedItems[0].comic.CurrentPage)
	}
}
