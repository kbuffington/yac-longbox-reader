package library

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/localscan"
	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/apptheme"
	"longbox-reader/internal/engineworker"
)

type fakeEngine struct {
	folders                []yacreader.Folder
	comics                 map[int64][]yacreader.Comic
	comicCounts            map[int64]yacreader.ComicCounts
	setReadCalls           []setReadCall
	clearProgressCalls     []string // hashes, in call order
	setFolderReadCalls     []setFolderReadCall
	coverPaths             map[string]string           // hash -> cover file path; missing/empty -> broken-image placeholder
	folderResume           map[string]fakeResume       // folder path -> recorded pointer
	scanResults            map[string]localscan.Result // folder path -> ScanFolder result
	comicsInFolderCalls    []int64                     // folder IDs ComicsInFolder was called with
	folderComicCountsCalls int                         // how many times FolderComicCounts was called
	folderResumeChildCalls []string                    // folder paths FolderResumeChild was called with
	openUnindexedCalls     []openUnindexedCall
	unindexedReadCalls     []setReadCall     // SetUnindexedRead (read) / ClearUnindexedProgress (!read)
	archivePaths           map[string]string // hash -> ComicArchivePath result; missing -> not found
	mangaFolders           map[string]bool   // MangaFolders result
	comicArchivePathCalls  []string          // hashes ComicArchivePath was called with
	// blockFolderTree, if non-nil, makes FolderTree block until closed --
	// a convenient way to hold up a whole fetch deliberately, since every
	// refreshComicsAndGrid fetch calls FolderTree first.
	blockFolderTree chan struct{}
}

type openUnindexedCall struct {
	folderPath, fileName, hash string
}

type fakeResume struct {
	isFolder bool
	key      string
}

type setReadCall struct {
	hash string
	read bool
}

type setFolderReadCall struct {
	folderID int64
	read     bool
}

// ComicsInFolder returns a copy, not the stored slice itself: a real
// engine's ComicsInFolder is a fresh SQL query every call, independent
// of whatever a caller's own local patching (e.g. View.setRead's
// v.comics[i] update) did to a previously-returned result.
func (f *fakeEngine) ComicsInFolder(id int64) ([]yacreader.Comic, error) {
	f.comicsInFolderCalls = append(f.comicsInFolderCalls, id)
	return append([]yacreader.Comic(nil), f.comics[id]...), nil
}
func (f *fakeEngine) FolderTree() ([]yacreader.Folder, error) {
	if f.blockFolderTree != nil {
		<-f.blockFolderTree
	}
	return f.folders, nil
}
func (f *fakeEngine) FolderComicCounts() (map[int64]yacreader.ComicCounts, error) {
	f.folderComicCountsCalls++
	return f.comicCounts, nil
}
func (f *fakeEngine) CoverPath(hash string) string           { return f.coverPaths[hash] }
func (f *fakeEngine) MangaFolders() (map[string]bool, error) { return f.mangaFolders, nil }
func (f *fakeEngine) FolderResumeChild(folderPath string) (isFolder bool, key string, ok bool, err error) {
	f.folderResumeChildCalls = append(f.folderResumeChildCalls, folderPath)
	r, ok := f.folderResume[folderPath]
	if !ok {
		return false, "", false, nil
	}
	return r.isFolder, r.key, true, nil
}
func (f *fakeEngine) ScanFolder(folderPath string, knownDirs, knownFiles map[string]bool) (localscan.Result, error) {
	return f.scanResults[folderPath], nil
}
func (f *fakeEngine) OpenUnindexedComic(folderPath, fileName, hash string) (image.Image, error) {
	f.openUnindexedCalls = append(f.openUnindexedCalls, openUnindexedCall{folderPath, fileName, hash})
	return nil, nil
}
func (f *fakeEngine) UnindexedComicPath(folderPath, fileName string) string {
	return folderPath + "/" + fileName
}
func (f *fakeEngine) SetUnindexedRead(hash string, numPages int) error {
	f.unindexedReadCalls = append(f.unindexedReadCalls, setReadCall{hash: hash, read: true})
	return nil
}
func (f *fakeEngine) ClearUnindexedProgress(hash string) error {
	f.unindexedReadCalls = append(f.unindexedReadCalls, setReadCall{hash: hash, read: false})
	return nil
}
func (f *fakeEngine) SetRead(c yacreader.Comic, read bool) error {
	f.setReadCalls = append(f.setReadCalls, setReadCall{hash: c.Hash, read: read})
	f.updateStoredComic(c.Hash, func(stored *yacreader.Comic) {
		stored.Read = read
		stored.HasBeenOpened = true
		if read && stored.NumPages > 0 {
			stored.CurrentPage = stored.NumPages - 1
		}
	})
	return nil
}
func (f *fakeEngine) ClearProgress(c yacreader.Comic) error {
	f.clearProgressCalls = append(f.clearProgressCalls, c.Hash)
	f.updateStoredComic(c.Hash, func(stored *yacreader.Comic) {
		stored.Read = false
		stored.CurrentPage = 0
		stored.HasBeenOpened = false
	})
	return nil
}

// updateStoredComic finds hash across every folder in f.comics and
// applies fn to it in place, so a later independent ComicsInFolder call
// reflects the change -- mirroring a real persistence layer.
func (f *fakeEngine) updateStoredComic(hash string, fn func(*yacreader.Comic)) {
	for _, comics := range f.comics {
		for i := range comics {
			if comics[i].Hash == hash {
				fn(&comics[i])
				return
			}
		}
	}
}

// SetFolderRead records the call and, matching what a real recursive
// mark actually does to that folder's own aggregate counts, updates
// f.comicCounts[folderID] to fully read or fully unread -- not a real
// recursive walk of f.comics (the recursion itself is already covered by
// engine/yacreader and enginestate's own tests), just enough for a View
// test to observe refreshComicsAndGrid's re-fetch reflecting the change.
func (f *fakeEngine) SetFolderRead(folderID int64, read bool) error {
	f.setFolderReadCalls = append(f.setFolderReadCalls, setFolderReadCall{folderID, read})
	c := f.comicCounts[folderID]
	if read {
		c.Read = c.Total
	} else {
		c.Read = 0
	}
	f.comicCounts[folderID] = c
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
// in tests, sidestepping that limitation entirely. Kept positional here
// (rather than also taking an Options struct, the way newView itself
// now does) so the many existing call sites below don't all need
// converting to struct literals for a purely mechanical, no-behavior-
// change refactor -- see the "Options struct" todo item's own reasoning.
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), onOpenComic func(yacreader.Comic), initialFolderPath string, onFolderChanged func(string), hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool, libraryName string) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		OnSettings:               onSettings,
		OnOpenComic:              onOpenComic,
		InitialFolderPath:        initialFolderPath,
		OnFolderChanged:          onFolderChanged,
		HideDuplicateSeriesNames: hideDuplicateSeriesNames,
		HideFileExtensions:       hideFileExtensions,
		BlackBackground:          blackBackground,
		LibraryName:              libraryName,
		OnToggleFullScreen:       func() { win.SetFullScreen(!win.FullScreen()) },
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithLibraries is newTestView plus explicit control over the
// Libraries/ActiveLibraryDir/OnSwitchLibrary constructor params, for
// tests that exercise the breadcrumb row's library-switcher popup.
func newTestViewWithLibraries(win fyne.Window, worker *engineworker.Worker, state Engine, libraries []LibraryEntry, activeLibraryDir string, onSwitchLibrary func(string)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		OnOpenComic:      func(yacreader.Comic) {},
		OnFolderChanged:  func(string) {},
		Libraries:        libraries,
		ActiveLibraryDir: activeLibraryDir,
		OnSwitchLibrary:  onSwitchLibrary,
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithBookmarks is newTestView plus explicit control over the
// ActiveLibraryDir/Bookmarks/OnToggleBookmark/OnOpenBookmark constructor
// params, for tests that exercise bookmarkBtn and the switcher popup's
// bookmarks section.
func newTestViewWithBookmarks(win fyne.Window, worker *engineworker.Worker, state Engine, activeLibraryDir string, bookmarks []BookmarkEntry, onToggleBookmark func(string), onOpenBookmark func(BookmarkEntry)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		OnOpenComic:      func(yacreader.Comic) {},
		OnFolderChanged:  func(string) {},
		ActiveLibraryDir: activeLibraryDir,
		Bookmarks:        bookmarks,
		OnToggleBookmark: onToggleBookmark,
		OnOpenBookmark:   onOpenBookmark,
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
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

// drainUntil repeatedly waits for and runs dispatched closures until
// cond returns true, tolerating any number of unrelated ones along the
// way. This is needed once a test's action can trigger refreshGrid(),
// because that also drives widget.GridWrap's own internally-managed
// tiles (not just whatever *tile a test manually constructs) -- and as
// of coverLoader, populating one of *those* tiles can itself kick off a
// background cover decode whose eventual dispatch lands in the same
// pending channel, interleaved in no particular order with the one a
// test is actually waiting for. Fails the test if cond never becomes
// true within 2 seconds of dispatched updates.
func drainUntil(t *testing.T, pending chan func(), cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatal("condition was not met within 2s of dispatched UI updates")
		}
		select {
		case fn := <-pending:
			fn()
		case <-time.After(remaining):
			t.Fatal("condition was not met within 2s of dispatched UI updates")
		}
	}
}

// TestLibraryDarkTheme_Color_RedirectsBackgroundForegroundDisabled
// confirms libraryDarkTheme -- the Library view's "Background color"
// black-mode override (see View.baseTheme) -- redirects the colors that
// make the black background and its text/buttons readable.
// ColorNameButton/ColorNameHover are the regression-test half of this:
// widget.Button's LowImportance style (used by refreshBreadcrumb's
// buttons) shows no fill at all until hovered, at which point it blends
// ColorNameButton (base) with ColorNameHover (a translucent tint) --
// left un-redirected, that blend used Fyne's plain default theme's
// light-mode-tuned hover color, painting a light-grey box behind the
// near-white breadcrumb text on hover and making it unreadable.
func TestLibraryDarkTheme_Color_RedirectsBackgroundForegroundDisabled(t *testing.T) {
	base := theme.DefaultTheme()
	d := libraryDarkTheme{base}

	if got := d.Color(theme.ColorNameBackground, theme.VariantLight); got != libraryDarkBackgroundColor {
		t.Errorf("Color(ColorNameBackground) = %v, want %v", got, libraryDarkBackgroundColor)
	}
	if got := d.Color(theme.ColorNameForeground, theme.VariantLight); got != libraryDarkForegroundColor {
		t.Errorf("Color(ColorNameForeground) = %v, want %v", got, libraryDarkForegroundColor)
	}
	if got := d.Color(theme.ColorNameDisabled, theme.VariantLight); got != libraryDarkDisabledColor {
		t.Errorf("Color(ColorNameDisabled) = %v, want %v", got, libraryDarkDisabledColor)
	}
	if got := d.Color(theme.ColorNameButton, theme.VariantLight); got != libraryDarkButtonColor {
		t.Errorf("Color(ColorNameButton) = %v, want %v", got, libraryDarkButtonColor)
	}
	if got := d.Color(theme.ColorNameHover, theme.VariantLight); got != libraryDarkHoverColor {
		t.Errorf("Color(ColorNameHover) = %v, want %v", got, libraryDarkHoverColor)
	}
}

// TestLibraryDarkTheme_Color_PassesThroughOtherNames confirms the
// override is scoped to exactly those three names -- every other
// color/size/font/icon lookup must still resolve normally, same as
// gridThemeOverride.
func TestLibraryDarkTheme_Color_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	d := libraryDarkTheme{base}

	got := d.Color(theme.ColorNamePrimary, theme.VariantLight)
	want := base.Color(theme.ColorNamePrimary, theme.VariantLight)
	if got != want {
		t.Errorf("Color(ColorNamePrimary) = %v, want unchanged %v", got, want)
	}
}

func TestNewView_BlackBackgroundTrue_PaintsBlackBgRect(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, true, "")

	if v.bgRect.FillColor != libraryDarkBackgroundColor {
		t.Errorf("bgRect.FillColor = %v, want %v (black mode on)", v.bgRect.FillColor, libraryDarkBackgroundColor)
	}
}

func TestNewView_BlackBackgroundFalse_LeavesBgRectTransparent(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")

	if v.bgRect.FillColor != color.Transparent {
		t.Errorf("bgRect.FillColor = %v, want color.Transparent (black mode off)", v.bgRect.FillColor)
	}
}

func TestView_SetBlackBackground_UpdatesBgRectColorLive(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")

	v.SetBlackBackground(true)
	if v.bgRect.FillColor != libraryDarkBackgroundColor {
		t.Errorf("bgRect.FillColor after SetBlackBackground(true) = %v, want %v", v.bgRect.FillColor, libraryDarkBackgroundColor)
	}

	v.SetBlackBackground(false)
	if v.bgRect.FillColor != color.Transparent {
		t.Errorf("bgRect.FillColor after SetBlackBackground(false) = %v, want color.Transparent", v.bgRect.FillColor)
	}
}

// TestView_SetBlackBackground_UpdatesOuterThemeAndTileTitleColor: black
// mode reaches the breadcrumb/toolbar via outerTheme and the grid's tile
// titles via appTheme (the grid is deliberately outside any override).
func TestView_SetBlackBackground_UpdatesOuterThemeAndTileTitleColor(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")

	v.SetBlackBackground(true)

	if got := v.outerTheme.Theme.Color(theme.ColorNameBackground, theme.VariantLight); got != libraryDarkBackgroundColor {
		t.Errorf("outerTheme.Theme's ColorNameBackground = %v, want %v", got, libraryDarkBackgroundColor)
	}
	if got := v.appTheme.Color(apptheme.ColorNameTileTitle, theme.VariantLight); got != libraryDarkForegroundColor {
		t.Errorf("tile title color = %v, want %v in black mode", got, libraryDarkForegroundColor)
	}

	v.SetBlackBackground(false)
	want := v.appTheme.Theme.Color(theme.ColorNameForeground, theme.VariantLight)
	if got := v.appTheme.Color(apptheme.ColorNameTileTitle, theme.VariantLight); got != want {
		t.Errorf("tile title color = %v, want the normal foreground %v", got, want)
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
	items := buildItems(path, comics, localscan.Result{}, false, false, false)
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

func TestBuildItems_MixesRealAndUnindexedNaturally(t *testing.T) {
	root := &Node{Folder: yacreader.Folder{ID: 1, Path: "/"}}
	path := []*Node{root}
	comics := []yacreader.Comic{
		{Hash: "h2", FileName: "Issue 2.cbz"},
		{Hash: "h10", FileName: "Issue 10.cbz"},
	}
	scan := localscan.Result{
		Dirs:  []string{"NewFolder"},
		Files: []localscan.ScannedFile{{Name: "Issue 5.cbz"}},
	}

	items := buildItems(path, comics, scan, false, false, false)

	var labels []string
	for _, it := range items {
		switch {
		case it.folder != nil:
			labels = append(labels, it.folder.Name)
		case it.unindexedComic != nil:
			labels = append(labels, it.unindexedComic.Name)
		default:
			labels = append(labels, it.comic.FileName)
		}
	}
	want := []string{"NewFolder", "Issue 2.cbz", "Issue 5.cbz", "Issue 10.cbz"}
	if len(labels) != len(want) {
		t.Fatalf("labels = %v, want %v", labels, want)
	}
	for i := range want {
		if labels[i] != want[i] {
			t.Errorf("labels[%d] = %q, want %q (full: %v)", i, labels[i], want[i], labels)
		}
	}

	// The synthetic folder must be marked Unindexed with a Path derived
	// from the current folder's own Path.
	if !items[0].folder.Unindexed || items[0].folder.Path != "/NewFolder" {
		t.Errorf("items[0].folder = %+v, want Unindexed with Path /NewFolder", items[0].folder)
	}
	if items[2].unindexedComic == nil || items[2].unindexedComic.FolderPath != "/" {
		t.Errorf("items[2].unindexedComic = %+v, want FolderPath /", items[2].unindexedComic)
	}
}

func TestBuildItems_EmptyScanResult_MatchesOldBehavior(t *testing.T) {
	root := &Node{Folder: yacreader.Folder{ID: 1, Path: "/"}}
	path := []*Node{root}
	comics := []yacreader.Comic{{Hash: "h1", FileName: "Issue 1.cbz"}}

	items := buildItems(path, comics, localscan.Result{}, false, false, false)
	if len(items) != 1 || items[0].comic == nil || items[0].comic.Hash != "h1" {
		t.Fatalf("items = %+v, want one real comic item", items)
	}
}

// TestBuildItems_ComicsSortedNaturally confirms issue numbers sort
// numerically (1, 2, 3, 10, 11) rather than lexically (1, 10, 11, 2, 3),
// and that a zero-padded number ("Issue 02") sorts the same as its
// unpadded equivalent.
func TestBuildItems_ComicsSortedNaturally(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h10", Title: "Issue 10"},
		{Hash: "h1", Title: "Issue 1"},
		{Hash: "h2", Title: "Issue 02"},
		{Hash: "h11", Title: "Issue 11"},
		{Hash: "h3", Title: "Issue 3"},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	want := []string{"h1", "h2", "h3", "h10", "h11"}
	if len(items) != len(want) {
		t.Fatalf("len(items) = %d, want %d", len(items), len(want))
	}
	for i, h := range want {
		if items[i].comic == nil || items[i].comic.Hash != h {
			t.Errorf("items[%d].comic.Hash = %v, want %s", i, items[i].comic, h)
		}
	}
}

// TestBuildItems_FoldersSortedNaturally is TestBuildItems_ComicsSortedNaturally's
// folder counterpart.
func TestBuildItems_FoldersSortedNaturally(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}, Children: []*Node{
		{Folder: yacreader.Folder{ID: 2, Name: "Volume 10"}},
		{Folder: yacreader.Folder{ID: 3, Name: "Volume 2"}},
		{Folder: yacreader.Folder{ID: 4, Name: "Volume 1"}},
	}}}
	items := buildItems(path, nil, localscan.Result{}, false, false, false)

	want := []string{"Volume 1", "Volume 2", "Volume 10"}
	if len(items) != len(want) {
		t.Fatalf("len(items) = %d, want %d", len(items), len(want))
	}
	for i, name := range want {
		if items[i].folder == nil || items[i].folder.Name != name {
			t.Errorf("items[%d].folder = %+v, want %s", i, items[i].folder, name)
		}
	}
}

func TestBuildItems_UnreadFirst(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "A Comic", Read: true},
		{Hash: "h2", Title: "Z Comic", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, true, false, false)
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if items[0].comic == nil || items[0].comic.Hash != "h2" {
		t.Errorf("items[0] = %+v, want the unread comic (h2) first", items[0])
	}
}

// TestNextUnreadComicIndex_SelectsRightAfterLastRead is the "Select next
// unread in folder" setting's core case: h1/h2 read, h3 not -> h3.
func TestNextUnreadComicIndex_SelectsRightAfterLastRead(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: true},
		{Hash: "h2", Title: "Issue 2", Read: true},
		{Hash: "h3", Title: "Issue 3", Read: false},
		{Hash: "h4", Title: "Issue 4", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := nextUnreadComicIndex(items)
	if got < 0 || items[got].comic.Hash != "h3" {
		t.Errorf("nextUnreadComicIndex() = %d, want the index of h3", got)
	}
}

// TestNextUnreadComicIndex_InProgressComicStillSelected confirms the
// selected comic can itself have partial progress -- only the one
// *before* it needs to be fully Read.
func TestNextUnreadComicIndex_InProgressComicStillSelected(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: true},
		{Hash: "h2", Title: "Issue 2", Read: false, HasBeenOpened: true, CurrentPage: 3},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := nextUnreadComicIndex(items)
	if got < 0 || items[got].comic.Hash != "h2" {
		t.Errorf("nextUnreadComicIndex() = %d, want the index of h2 (in progress but still next)", got)
	}
}

// TestNextUnreadComicIndex_NoneRead_SelectsFirst covers the fallback:
// nothing read yet -> first comic in order.
func TestNextUnreadComicIndex_NoneRead_SelectsFirst(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: false},
		{Hash: "h2", Title: "Issue 2", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := nextUnreadComicIndex(items)
	if got < 0 || items[got].comic.Hash != "h1" {
		t.Errorf("nextUnreadComicIndex() = %d, want the index of h1 (first comic)", got)
	}
}

// TestNextUnreadComicIndex_EverythingRead_SelectsLast covers the other
// edge: every comic read, so there's no "next" -- stay on the last one.
func TestNextUnreadComicIndex_EverythingRead_SelectsLast(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: true},
		{Hash: "h2", Title: "Issue 2", Read: true},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := nextUnreadComicIndex(items)
	if got < 0 || items[got].comic.Hash != "h2" {
		t.Errorf("nextUnreadComicIndex() = %d, want the index of h2 (last comic)", got)
	}
}

// TestNextUnreadComicIndex_UnreadGapBeforeLaterReadComics is the
// regression test for a real report: manually marking one issue in the
// middle unread, while everything after it is still marked read (e.g.
// from an earlier read-through), must select that gap -- not whatever's
// positionally the last Read=true comic, which here is still h5.
func TestNextUnreadComicIndex_UnreadGapBeforeLaterReadComics(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: true},
		{Hash: "h2", Title: "Issue 2", Read: true},
		{Hash: "h3", Title: "Issue 3", Read: false},
		{Hash: "h4", Title: "Issue 4", Read: true},
		{Hash: "h5", Title: "Issue 5", Read: true},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := nextUnreadComicIndex(items)
	if got < 0 || items[got].comic.Hash != "h3" {
		t.Errorf("nextUnreadComicIndex() = %d, want the index of h3 (the gap), not h5", got)
	}
}

// TestNextUnreadComicIndex_FoldersIgnoredForPositionTracking confirms
// only comics count toward "last read" and the fallback "first" --
// folders (always sorted before comics by buildItems) don't interfere.
func TestNextUnreadComicIndex_FoldersIgnoredForPositionTracking(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}, Children: []*Node{
		{Folder: yacreader.Folder{ID: 2, Name: "Subfolder"}},
	}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)
	if items[0].folder == nil {
		t.Fatalf("items[0] = %+v, want the folder first", items[0])
	}

	got := nextUnreadComicIndex(items)
	if got < 0 || items[got].comic == nil || items[got].comic.Hash != "h1" {
		t.Errorf("nextUnreadComicIndex() = %d, want the index of h1, not the folder", got)
	}
}

// TestNextUnreadComicIndex_NoComics_ReturnsNegativeOne confirms a
// folder with only subfolders (no comics at all) has nothing to select.
func TestNextUnreadComicIndex_NoComics_ReturnsNegativeOne(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}, Children: []*Node{
		{Folder: yacreader.Folder{ID: 2, Name: "Subfolder"}},
	}}}
	items := buildItems(path, nil, localscan.Result{}, false, false, false)

	if got := nextUnreadComicIndex(items); got != -1 {
		t.Errorf("nextUnreadComicIndex() = %d, want -1 (no comics)", got)
	}
}

// TestNextUnreadComicIndexAfter_AnchorInMiddle drives the anchor
// explicitly instead of scanning for the last Read comic.
func TestNextUnreadComicIndexAfter_AnchorInMiddle(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: true},
		{Hash: "h2", Title: "Issue 2", Read: true},
		{Hash: "h3", Title: "Issue 3", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := nextUnreadComicIndexAfter(items, 1) // anchor = h2
	if got < 0 || items[got].comic.Hash != "h3" {
		t.Errorf("nextUnreadComicIndexAfter(items, 1) = %d, want the index of h3", got)
	}
}

// TestNextUnreadComicIndexAfter_AnchorIsLastComic_ReturnsAnchor: nothing
// unread left -> returns the anchor itself.
func TestNextUnreadComicIndexAfter_AnchorIsLastComic_ReturnsAnchor(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: true},
		{Hash: "h2", Title: "Issue 2", Read: true},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := nextUnreadComicIndexAfter(items, 1) // anchor = h2, the last comic
	if got != 1 {
		t.Errorf("nextUnreadComicIndexAfter(items, 1) = %d, want 1 (anchor itself, nothing left unread)", got)
	}
}

// TestNextUnreadComicIndexAfter_SkipsPastUnindexedComic is a regression
// test: an unindexed comic sitting right after the anchor used to make
// this fall through to "first unread anywhere" instead of continuing
// forward, which could jump selection backwards to an earlier issue.
func TestNextUnreadComicIndexAfter_SkipsPastUnindexedComic(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root", Path: "/"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: false},
		{Hash: "h2", Title: "Issue 2", Read: true},
		{Hash: "h4", Title: "Issue 4", Read: false},
	}
	scan := localscan.Result{Files: []localscan.ScannedFile{{Name: "Issue 3.cbz"}}} // sorts between Issue 2 and Issue 4
	items := buildItems(path, comics, scan, false, false, false)

	anchor := -1
	for i, it := range items {
		if it.comic != nil && it.comic.Hash == "h2" {
			anchor = i
		}
	}
	if anchor < 0 {
		t.Fatalf("setup: h2 not found in items = %+v", items)
	}

	got := nextUnreadComicIndexAfter(items, anchor)
	if got < 0 || items[got].comic == nil || items[got].comic.Hash != "h4" {
		t.Errorf("nextUnreadComicIndexAfter(items, %d) = %d, want the index of h4 (Issue 4), not an earlier fallback", anchor, got)
	}
}

func TestResumeSelectionIndex_ComicPointer_SelectsNextAfterIt(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}}}
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: true},
		{Hash: "a2", Title: "A 2", Read: false},
		{Hash: "a3", Title: "A 3", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := resumeSelectionIndex(items, nil, true, false, "a1")
	if got < 0 || items[got].comic.Hash != "a2" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a2", got)
	}
}

// TestResumeSelectionIndex_ComicPointer_StillUnread_SelectsItDirectly is
// the regression test for a real report: closing a comic without
// finishing it (e.g. opened, read one page, closed) still bumps the
// folder's resume pointer to that comic's hash. Re-entering the folder
// must land back on that same in-progress comic, not skip past it to
// whatever comes next -- mirroring nextUnreadComicIndex's own
// "in-progress comic still selected" rule (see
// TestNextUnreadComicIndex_InProgressComicStillSelected).
func TestResumeSelectionIndex_ComicPointer_StillUnread_SelectsItDirectly(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}}}
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: true},
		{Hash: "a2", Title: "A 2", Read: false, HasBeenOpened: true, CurrentPage: 0},
		{Hash: "a3", Title: "A 3", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := resumeSelectionIndex(items, nil, true, false, "a2")
	if got < 0 || items[got].comic.Hash != "a2" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a2 (in progress, not yet finished)", got)
	}
}

func TestResumeSelectionIndex_ComicPointer_HashGone_FallsBackToColdStart(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}}}
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: false},
		{Hash: "a2", Title: "A 2", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	// "deleted-hash" no longer appears among A's comics.
	got := resumeSelectionIndex(items, nil, true, false, "deleted-hash")
	if got < 0 || items[got].comic.Hash != "a1" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a1 (cold-start fallback)", got)
	}
}

func TestResumeSelectionIndex_FolderPointer_StillUnread_SelectsFolder(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}, Children: []*Node{
		{Folder: yacreader.Folder{ID: 2, Path: "/A/B", Name: "B"}},
	}}}
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: true},
		{Hash: "a2", Title: "A 2", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)
	fp := map[int64]folderProgress{2: {complete: 2, total: 5}} // B: 3 issues still unread

	got := resumeSelectionIndex(items, fp, true, true, "/A/B")
	if got < 0 || items[got].folder == nil || items[got].folder.ID != 2 {
		t.Errorf("resumeSelectionIndex() = %d, want the index of folder B", got)
	}
}

func TestResumeSelectionIndex_FolderPointer_NowExhausted_FallsBackToOwnComic(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}, Children: []*Node{
		{Folder: yacreader.Folder{ID: 2, Path: "/A/B", Name: "B"}},
	}}}
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: true},
		{Hash: "a2", Title: "A 2", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)
	fp := map[int64]folderProgress{2: {complete: 5, total: 5}} // B: fully read now

	got := resumeSelectionIndex(items, fp, true, true, "/A/B")
	if got < 0 || items[got].comic == nil || items[got].comic.Hash != "a2" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a2 (A's own next unread, B exhausted)", got)
	}
}

func TestResumeSelectionIndex_FolderPointer_PathGone_FallsBackToOwnComic(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}}} // no children at all now
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: true},
		{Hash: "a2", Title: "A 2", Read: false},
	}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := resumeSelectionIndex(items, nil, true, true, "/A/B") // B no longer exists
	if got < 0 || items[got].comic == nil || items[got].comic.Hash != "a2" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a2 (B gone, cold-start fallback)", got)
	}
}

// TestResumeSelectionIndex_NoDirectComics_FallsBackToFirstUnreadSubfolder:
// A has only subfolders -- pick the first still-unread one.
func TestResumeSelectionIndex_NoDirectComics_FallsBackToFirstUnreadSubfolder(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}, Children: []*Node{
		{Folder: yacreader.Folder{ID: 2, Path: "/A/B", Name: "B"}},
		{Folder: yacreader.Folder{ID: 3, Path: "/A/C", Name: "C"}},
	}}}
	items := buildItems(path, nil, localscan.Result{}, false, false, false)
	fp := map[int64]folderProgress{
		2: {complete: 5, total: 5}, // B: fully read
		3: {complete: 1, total: 4}, // C: still has unread issues
	}

	got := resumeSelectionIndex(items, fp, false, false, "")
	if got < 0 || items[got].folder == nil || items[got].folder.ID != 3 {
		t.Errorf("resumeSelectionIndex() = %d, want the index of folder C (first with unread content)", got)
	}
}

func TestResumeSelectionIndex_NothingRecordedAnywhere_MatchesColdStart(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}}}
	comics := []yacreader.Comic{{Hash: "a1", Title: "A 1", Read: false}}
	items := buildItems(path, comics, localscan.Result{}, false, false, false)

	got := resumeSelectionIndex(items, nil, false, false, "")
	if got < 0 || items[got].comic.Hash != "a1" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a1 (cold start, no resume pointer at all)", got)
	}
}

func TestBuildItems_HideDuplicateSeriesNames_StripsPrefixInDisplayLabelOnly(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Spider-Man 001 (digital)"},
		{Hash: "h2", Title: "Spider-Man 002 (digital)"},
	}

	off := buildItems(path, comics, localscan.Result{}, false, false, false)
	if off[0].displayLabel != "Spider-Man 001 (digital)" || off[1].displayLabel != "Spider-Man 002 (digital)" {
		t.Fatalf("displayLabel with the flag off = %+v, want full titles unchanged", off)
	}

	on := buildItems(path, comics, localscan.Result{}, false, true, false)
	if on[0].displayLabel != "001 (digital)" || on[1].displayLabel != "002 (digital)" {
		t.Fatalf("displayLabel with the flag on = %+v, want stripped prefixes", on)
	}
	if on[0].comic.Hash != off[0].comic.Hash || on[1].comic.Hash != off[1].comic.Hash {
		t.Errorf("toggling the flag changed item order: off=%+v on=%+v", off, on)
	}
}

func TestBuildItems_MetadataLabel_KeepsNumberAndTitle(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h2", FileName: "X-Force 002 (1991).cbr", Series: "X-Force", Number: "2", Title: "The Blood Hunters!"},
		{Hash: "h0", FileName: "X-Force 0-1 (1997).cbz", Series: "X-Force", Number: "-1", Title: "Brothers Proudstar"},
		{Hash: "h1", FileName: "X-Force 001 (1991).cbr", Series: "X-Force", Number: "1", Title: "A Force To Be Reckoned With"},
		{Hash: "h3", FileName: "X-Force 003 (1991).cbr"},
	}

	off := buildItems(path, comics, localscan.Result{}, false, false, true)
	want := []string{"X-Force #-1 - Brothers Proudstar", "X-Force #1 - A Force To Be Reckoned With", "X-Force #2 - The Blood Hunters!", "X-Force 003 (1991)"}
	for i, w := range want {
		if off[i].displayLabel != w {
			t.Errorf("off[%d].displayLabel = %q, want %q", i, off[i].displayLabel, w)
		}
	}

	on := buildItems(path, comics, localscan.Result{}, false, true, true)
	want = []string{"#-1 - Brothers Proudstar", "#1 - A Force To Be Reckoned With", "#2 - The Blood Hunters!", "003 (1991)"}
	for i, w := range want {
		if on[i].displayLabel != w {
			t.Errorf("on[%d].displayLabel = %q, want %q", i, on[i].displayLabel, w)
		}
	}
}

func TestView_SetHideDuplicateSeriesNames_UpdatesDisplayedLabels(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", FileName: "Spider-Man 001 (digital)"},
				{ID: 2, FolderID: 1, Hash: "h2", FileName: "Spider-Man 002 (digital)"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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

func TestStripKnownExtension(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "cbz stripped", in: "Saga 01.cbz", want: "Saga 01"},
		{name: "cbr stripped, case-insensitive", in: "Saga 01.CBR", want: "Saga 01"},
		{name: "pdf stripped", in: "Saga 01.pdf", want: "Saga 01"},
		{name: "extension after a release-tag suffix", in: "Saga 01 (digital).cbz", want: "Saga 01 (digital)"},
		{name: "unrecognized extension left unchanged", in: "Saga 01.txt", want: "Saga 01.txt"},
		{name: "no extension left unchanged", in: "Saga 01", want: "Saga 01"},
		{name: "bare extension with no base name left unchanged", in: ".cbz", want: ".cbz"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := stripKnownExtension(tt.in); got != tt.want {
				t.Errorf("stripKnownExtension(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestBuildItems_HideFileExtensions_ComposesAfterHideDuplicateSeriesNames
// confirms the two toggles compose independently, matching the four
// combinations a user can actually select: both off leaves the raw
// filename untouched, either alone removes just its own part, and both
// together remove the series-name prefix and the extension.
func TestBuildItems_HideFileExtensions_ComposesAfterHideDuplicateSeriesNames(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	// no Title -- falls back to FileName; two comics sharing "Saga" so the
	// all-share exception qualifies the prefix for stripping (see
	// seriesname.StripCommonPrefixes).
	comics := []yacreader.Comic{
		{Hash: "h1", FileName: "Saga 01.cbr"},
		{Hash: "h2", FileName: "Saga 02.cbr"},
	}

	neither := buildItems(path, comics, localscan.Result{}, false, false, false)
	if neither[0].displayLabel != "Saga 01.cbr" {
		t.Errorf("neither flag set: displayLabel = %q, want %q", neither[0].displayLabel, "Saga 01.cbr")
	}

	extensionOnly := buildItems(path, comics, localscan.Result{}, false, false, true)
	if extensionOnly[0].displayLabel != "Saga 01" {
		t.Errorf("hideFileExtensions only: displayLabel = %q, want %q", extensionOnly[0].displayLabel, "Saga 01")
	}

	seriesNameOnly := buildItems(path, comics, localscan.Result{}, false, true, false)
	if seriesNameOnly[0].displayLabel != "01.cbr" {
		t.Errorf("hideDuplicateSeriesNames only: displayLabel = %q, want %q", seriesNameOnly[0].displayLabel, "01.cbr")
	}

	both := buildItems(path, comics, localscan.Result{}, false, true, true)
	if both[0].displayLabel != "01" {
		t.Errorf("both flags set: displayLabel = %q, want %q", both[0].displayLabel, "01")
	}
}

func TestView_SetHideFileExtensions_UpdatesDisplayedLabels(t *testing.T) {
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if v.cachedItems[0].displayLabel != "Saga 01.cbz" {
		t.Fatalf("displayLabel before toggling = %q, want the full file name", v.cachedItems[0].displayLabel)
	}

	v.SetHideFileExtensions(true) // synchronous -- v.comics is already loaded, no worker round trip needed

	if v.cachedItems[0].displayLabel != "Saga 01" {
		t.Fatalf("displayLabel after SetHideFileExtensions(true) = %q, want %q", v.cachedItems[0].displayLabel, "Saga 01")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // 1/2: folder tree load, which kicks off the comics load
	drainOne(t, pending) // 2/2: comics load, which actually populates cachedItems

	if len(v.cachedItems) != 1 {
		t.Fatalf("len(cachedItems) = %d, want 1", len(v.cachedItems))
	}

	v.setRead(*v.cachedItems[0].comic, true)
	// drainUntil, not drainOne: setRead's own refreshGrid() also drives
	// GridWrap's internally-managed tile for this comic, which (this
	// engine having no configured cover file) kicks off its own
	// background decode-and-fail dispatch -- drainOne could catch that
	// one instead of setRead's actual checkpoint-result dispatch.
	drainUntil(t, pending, func() bool { return v.comics[0].Read })

	if len(engine.setReadCalls) != 1 || engine.setReadCalls[0] != (setReadCall{hash: "h1", read: true}) {
		t.Errorf("setReadCalls = %+v, want one {h1 true}", engine.setReadCalls)
	}
}

// TestView_SetFolderRead_MarksReadAndRefreshesProgress confirms
// setFolderRead calls through to Engine.SetFolderRead and, unlike
// setRead/clearProgress (which hand-patch a single entry in v.comics),
// re-fetches folder progress afterward rather than trying to locally
// simulate a potentially large recursive change -- fakeEngine.SetFolderRead
// updates its own comicCounts to simulate the folder becoming fully read,
// so this also confirms that refetch actually lands in v.folderProgress.
func TestView_SetFolderRead_MarksReadAndRefreshesProgress(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga"},
		},
		comics:      map[int64][]yacreader.Comic{1: {}},
		comicCounts: map[int64]yacreader.ComicCounts{2: {Total: 10, Read: 3}},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.cachedItems) != 1 || v.cachedItems[0].folder == nil {
		t.Fatalf("cachedItems = %+v, want one folder", v.cachedItems)
	}
	folder := v.cachedItems[0].folder

	v.setFolderRead(folder, true)
	drainUntil(t, pending, func() bool {
		p := v.folderProgress[2]
		return p.total > 0 && p.complete == p.total
	})

	if len(engine.setFolderReadCalls) != 1 || engine.setFolderReadCalls[0] != (setFolderReadCall{folderID: 2, read: true}) {
		t.Errorf("setFolderReadCalls = %+v, want one {2 true}", engine.setFolderReadCalls)
	}
}

// TestView_SetRead_MarkAsRead_UpdatesLocalCurrentPageToLastPage
// reproduces a real reported bug: marking a comic read from the grid,
// then tapping that same tile again without first navigating to another
// folder, opened at wherever the comic was last read rather than its
// true last page.
func TestView_SetRead_MarkAsRead_UpdatesLocalCurrentPageToLastPage(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A Comic", FileName: "a.cbz", Read: false, NumPages: 20, CurrentPage: 3}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.setRead(*v.cachedItems[0].comic, true)
	drainUntil(t, pending, func() bool { return v.comics[0].Read })

	if v.comics[0].CurrentPage != 19 {
		t.Errorf("comics[0].CurrentPage = %d after setRead(true), want 19 (NumPages-1, the last page)", v.comics[0].CurrentPage)
	}
	if !v.comics[0].HasBeenOpened {
		t.Error("comics[0].HasBeenOpened = false after setRead(true), want true (Checkpoint's WriteProgress always sets this)")
	}
}

func TestComicMenuItems_UnreadNeverOpened_OnlyMarkAsRead(t *testing.T) {
	c := yacreader.Comic{Read: false, HasBeenOpened: false}
	items := comicMenuItems(c, func() {}, func() {})

	if len(items) != 1 || items[0].Label != comicMenuLabelMarkRead {
		t.Errorf("items = %+v, want exactly one %q item", items, comicMenuLabelMarkRead)
	}
}

// TestComicMenuItems_UnreadWithProgress_BothItems confirms "Mark as
// unread" becomes visible once a comic has any progress, independent of
// whether it's actually marked read yet -- todo's own "make it visible
// if any progress has been made" requirement, letting a partially-read
// comic offer both "jump to the end" and "clear progress back to the
// start" at once.
func TestComicMenuItems_UnreadWithProgress_BothItems(t *testing.T) {
	c := yacreader.Comic{Read: false, HasBeenOpened: true, CurrentPage: 5}
	items := comicMenuItems(c, func() {}, func() {})

	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if items[0].Label != comicMenuLabelMarkRead {
		t.Errorf("items[0].Label = %q, want %q", items[0].Label, comicMenuLabelMarkRead)
	}
	if items[1].Label != comicMenuLabelMarkUnread {
		t.Errorf("items[1].Label = %q, want %q", items[1].Label, comicMenuLabelMarkUnread)
	}
}

func TestComicMenuItems_Read_OnlyMarkAsUnread(t *testing.T) {
	c := yacreader.Comic{Read: true, HasBeenOpened: true}
	items := comicMenuItems(c, func() {}, func() {})

	if len(items) != 1 || items[0].Label != comicMenuLabelMarkUnread {
		t.Errorf("items = %+v, want exactly one %q item", items, comicMenuLabelMarkUnread)
	}
}

func TestComicMenuItems_MarkReadItem_InvokesOnMarkRead(t *testing.T) {
	var called bool
	c := yacreader.Comic{Read: false}
	items := comicMenuItems(c, func() { called = true }, func() {})

	items[0].Action()

	if !called {
		t.Error("onMarkRead was not invoked")
	}
}

func TestComicMenuItems_MarkUnreadItem_InvokesOnClearProgress(t *testing.T) {
	var called bool
	c := yacreader.Comic{Read: true, HasBeenOpened: true}
	items := comicMenuItems(c, func() {}, func() { called = true })

	items[0].Action()

	if !called {
		t.Error("onClearProgress was not invoked")
	}
}

func TestFolderMenuItems_NoProgress_OnlyMarkAsRead(t *testing.T) {
	p := folderProgress{complete: 0, total: 10}
	items := folderMenuItems(p, func() {}, func() {})

	if len(items) != 1 || items[0].Label != folderMenuLabelMarkRead {
		t.Errorf("items = %+v, want exactly one %q item", items, folderMenuLabelMarkRead)
	}
}

func TestFolderMenuItems_PartialProgress_BothItems(t *testing.T) {
	p := folderProgress{complete: 3, total: 10}
	items := folderMenuItems(p, func() {}, func() {})

	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if items[0].Label != folderMenuLabelMarkRead {
		t.Errorf("items[0].Label = %q, want %q", items[0].Label, folderMenuLabelMarkRead)
	}
	if items[1].Label != folderMenuLabelMarkUnread {
		t.Errorf("items[1].Label = %q, want %q", items[1].Label, folderMenuLabelMarkUnread)
	}
}

func TestFolderMenuItems_FullyRead_OnlyMarkAsUnread(t *testing.T) {
	p := folderProgress{complete: 10, total: 10}
	items := folderMenuItems(p, func() {}, func() {})

	if len(items) != 1 || items[0].Label != folderMenuLabelMarkUnread {
		t.Errorf("items = %+v, want exactly one %q item", items, folderMenuLabelMarkUnread)
	}
}

func TestFolderMenuItems_Empty_OnlyMarkAsRead(t *testing.T) {
	// An empty folder (nothing in its subtree) is treated the same as a
	// never-opened comic: nothing to clear, so only "mark as read" makes
	// sense (a harmless no-op, but matches comicMenuItems' own shape for
	// the equivalent unread/never-opened case).
	p := folderProgress{}
	items := folderMenuItems(p, func() {}, func() {})

	if len(items) != 1 || items[0].Label != folderMenuLabelMarkRead {
		t.Errorf("items = %+v, want exactly one %q item", items, folderMenuLabelMarkRead)
	}
}

func TestFolderMenuItems_MarkReadItem_InvokesOnMarkRead(t *testing.T) {
	var called bool
	items := folderMenuItems(folderProgress{complete: 0, total: 10}, func() { called = true }, func() {})

	items[0].Action()

	if !called {
		t.Error("onMarkRead was not invoked")
	}
}

func TestFolderMenuItems_MarkUnreadItem_InvokesOnMarkUnread(t *testing.T) {
	var called bool
	items := folderMenuItems(folderProgress{complete: 10, total: 10}, func() {}, func() { called = true })

	items[0].Action()

	if !called {
		t.Error("onMarkUnread was not invoked")
	}
}

// TestView_ClearProgress_ResetsReadAndCurrentPage mirrors
// TestView_ContextMenuMarksRead for the "Mark as unread" action: calls
// View.clearProgress directly (bypassing the actual popup menu, same as
// that test does for setRead), and confirms both the Engine call and
// this View's own local comics cache reflect the reset.
func TestView_ClearProgress_ResetsReadAndCurrentPage(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A Comic", FileName: "a.cbz", Read: true, HasBeenOpened: true, CurrentPage: 7}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.cachedItems) != 1 {
		t.Fatalf("len(cachedItems) = %d, want 1", len(v.cachedItems))
	}

	v.clearProgress(*v.cachedItems[0].comic)
	// drainUntil, not drainOne: same GridWrap-tile-cover-decode race
	// TestView_ContextMenuMarksRead's own comment describes.
	drainUntil(t, pending, func() bool { return !v.comics[0].Read })

	if len(engine.clearProgressCalls) != 1 || engine.clearProgressCalls[0] != "h1" {
		t.Errorf("clearProgressCalls = %+v, want one [h1]", engine.clearProgressCalls)
	}
	if v.comics[0].CurrentPage != 0 {
		t.Errorf("comics[0].CurrentPage = %d after clearProgress, want 0", v.comics[0].CurrentPage)
	}
	if v.comics[0].HasBeenOpened {
		t.Error("comics[0].HasBeenOpened = true after clearProgress, want false (else the grid still shows \"Page 1 of N\" instead of \"Not read\")")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "/Saga", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "/deleted-folder", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(p string) { notified = append(notified, p) }, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(c yacreader.Comic) { opened = &c }, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
		if tl.label.Text != item.displayLabel {
			t.Errorf("cachedItems[%d] label.Text = %q, want %q (no checkmark prefix)", i, tl.label.Text, item.displayLabel)
		}
	}
}

// TestProgressFraction covers progressFraction's cases: a fully-read comic
// always reports 1/visible regardless of CurrentPage/NumPages, a
// never-opened comic reports not-visible, an opened comic reports its
// CurrentPage+1-of-NumPages fraction (matching statusText's "Page N of M"
// numbers, including the page-1-of-N sliver case), and a defensive
// NumPages<=0 case (shouldn't happen for a real comic, but must not divide
// by zero) reports visible with a zero fraction.
func TestProgressFraction(t *testing.T) {
	cases := []struct {
		name         string
		comic        yacreader.Comic
		wantFraction float64
		wantVisible  bool
	}{
		{"read comic", yacreader.Comic{Read: true, CurrentPage: 3, NumPages: 10}, 1, true},
		{"never opened", yacreader.Comic{Read: false, HasBeenOpened: false}, 0, false},
		{"opened on page 1 of 20", yacreader.Comic{Read: false, HasBeenOpened: true, CurrentPage: 0, NumPages: 20}, 1.0 / 20, true},
		{"opened on last page, not yet marked read", yacreader.Comic{Read: false, HasBeenOpened: true, CurrentPage: 19, NumPages: 20}, 1, true},
		{"opened, NumPages unknown (defensive)", yacreader.Comic{Read: false, HasBeenOpened: true, CurrentPage: 0, NumPages: 0}, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gotFraction, gotVisible := progressFraction(c.comic)
			if gotVisible != c.wantVisible {
				t.Errorf("visible = %v, want %v", gotVisible, c.wantVisible)
			}
			if gotFraction != c.wantFraction {
				t.Errorf("fraction = %v, want %v", gotFraction, c.wantFraction)
			}
		})
	}
}

func TestFolderCountText(t *testing.T) {
	cases := []struct {
		total, read int
		want        string
	}{
		{0, 0, "0 comics"},
		{1, 0, "1 comic"},
		{2, 0, "2 comics"},
		{387, 0, "387 comics"},
		{387, 142, "387 comics (142 read)"},
		{1, 1, "1 comic (1 read)"},
		{5, 5, "5 comics (5 read)"},
	}
	for _, c := range cases {
		if got := folderCountText(c.total, c.read); got != c.want {
			t.Errorf("folderCountText(%d, %d) = %q, want %q", c.total, c.read, got, c.want)
		}
	}
}

// TestView_UpdateItem_SetsProgressBar confirms updateItem wires a comic
// tile's progress bar visibility to the same Read/HasBeenOpened data
// statusText already reads -- visible for a read or in-progress comic,
// hidden for one that's never been opened.
func TestView_UpdateItem_SetsProgressBar(t *testing.T) {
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	wantVisible := map[string]bool{"h1": true, "h2": false, "h3": true}
	for i, item := range v.cachedItems {
		tl := v.createItem().(*tile)
		v.updateItem(widget.GridWrapItemID(i), tl)
		visible := !tl.progressTrack.Hidden
		if visible != wantVisible[item.comic.Hash] {
			t.Errorf("cachedItems[%d] (hash %s) progress bar visible = %v, want %v", i, item.comic.Hash, visible, wantVisible[item.comic.Hash])
		}
	}
}

// TestView_UpdateItem_SetsFolderProgressBar exercises a folder tree end-
// to-end through updateItem (Engine.FolderComicCounts ->
// View.refreshComicsAndGrid -> computeFolderProgress -> tile.setProgress),
// not just computeFolderProgress in isolation (see folderprogress_test.go).
// B is a leaf; C sums its own issues with its nested child D's, proving
// the recursive sum reaches through the View plumbing too, not just the
// pure function. Zero sits at 0% and so is hidden entirely, same as an
// unopened comic.
// TestView_UpdateItem_SetsFolderProgressBar also covers the folder
// tile's second-line comic count (folderCountText), reusing the same
// B/C/D/Zero fixture: C's count (5) includes its nested child D's
// comics, same as its progress fraction does, and its read count (3)
// sums the same way. Zero has nothing read, so its count omits the
// read parenthetical entirely.
func TestView_UpdateItem_SetsFolderProgressBar(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "B", Path: "/B"},
			{ID: 3, ParentID: 1, Name: "C", Path: "/C"},
			{ID: 4, ParentID: 3, Name: "D", Path: "/C/D"},
			{ID: 5, ParentID: 1, Name: "Zero", Path: "/Zero"},
		},
		comics: map[int64][]yacreader.Comic{
			1: {}, // root's direct children are all folders
		},
		comicCounts: map[int64]yacreader.ComicCounts{
			2: {Total: 10, Read: 5}, // B: leaf, 5/10 -> 50%
			3: {Total: 3, Read: 1},  // C's own 3 issues, 1 read
			4: {Total: 2, Read: 2},  // C's nested child D: 2/2 -> folds into C as 3/5 -> 60%
			5: {Total: 4, Read: 0},  // Zero: nothing read -> hidden
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	wantVisible := map[string]bool{"B": true, "C": true, "Zero": false}
	wantFrac := map[string]float64{"B": 0.5, "C": 0.6}
	wantCount := map[string]string{"B": "10 comics (5 read)", "C": "5 comics (3 read)", "Zero": "4 comics"}
	for i, item := range v.cachedItems {
		if item.folder == nil {
			continue
		}
		tl := v.createItem().(*tile)
		v.updateItem(widget.GridWrapItemID(i), tl)
		name := item.folder.Name
		want, ok := wantVisible[name]
		if !ok {
			continue
		}
		if visible := !tl.progressTrack.Hidden; visible != want {
			t.Errorf("folder %s: progress bar visible = %v, want %v", name, visible, want)
		}
		if want && tl.progressFraction != wantFrac[name] {
			t.Errorf("folder %s: progressFraction = %v, want %v", name, tl.progressFraction, wantFrac[name])
		}
		if tl.statusLabel.Text != wantCount[name] {
			t.Errorf("folder %s: statusLabel.Text = %q, want %q", name, tl.statusLabel.Text, wantCount[name])
		}
	}
}

// TestView_UpdateItem_RecycledFromComicToFolder_HidesProgressBar is the
// progress-bar counterpart to
// TestView_UpdateItem_RecycledFromFolderToComic_HidesFolderStack:
// widget.GridWrap recycles *tile instances across scrolling, so a tile
// that last showed an in-progress comic's bar must have it hidden again
// once recycled onto a folder with nothing inside it to show progress for.
func TestView_UpdateItem_RecycledFromComicToFolder_HidesProgressBar(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga"},
		},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A Comic", FileName: "a.cbz", Read: true}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.cachedItems) != 2 || v.cachedItems[0].folder == nil || v.cachedItems[1].comic == nil {
		t.Fatalf("cachedItems = %+v, want [folder, comic]", v.cachedItems)
	}

	tl := v.createItem().(*tile)
	v.updateItem(1, tl) // read comic -- shows the progress bar
	if tl.progressTrack.Hidden {
		t.Fatal("progress bar should be visible after rendering the read comic item")
	}

	v.updateItem(0, tl) // simulate GridWrap recycling tl onto the folder item
	if !tl.progressTrack.Hidden || !tl.progressFill.Hidden {
		t.Error("recycling a tile from a comic to a folder must hide the progress bar")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	// drainUntil, not drainOne: see TestView_ContextMenuMarksRead's
	// comment -- Refresh()'s own refreshGrid() can likewise interleave
	// an unrelated GridWrap-internal-tile cover dispatch ahead of the
	// one this assertion is actually waiting for.
	drainUntil(t, pending, func() bool { return v.cachedItems[0].comic.CurrentPage == 12 })
}

func TestView_KeyF_TogglesFullScreen(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()
	if handler == nil {
		t.Fatal("OnTypedKey() = nil, want the Library's key handler installed")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyF})
	if !win.FullScreen() {
		t.Fatal("FullScreen() = false after F, want true")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyF})
	if win.FullScreen() {
		t.Fatal("FullScreen() = true after second F, want false")
	}
}

func TestView_KeyBackspace_GoesUpOneFolderLevel(t *testing.T) {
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(p string) { notified = append(notified, p) }, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // folder tree load -- also fires the initial notify (root)
	drainOne(t, pending) // comics load

	v.openFolder(v.root.Children[0])
	drainOne(t, pending) // comics load kicked off by openFolder

	if len(v.path) != 2 {
		t.Fatalf("v.path = %+v, want 2 entries (root, Saga) before Backspace", v.path)
	}

	handler := win.Canvas().OnTypedKey()
	if handler == nil {
		t.Fatal("OnTypedKey() = nil, want the Library's key handler installed")
	}
	handler(&fyne.KeyEvent{Name: fyne.KeyBackspace})
	drainOne(t, pending) // comics load kicked off by Backspace's folder-up navigation

	if len(v.path) != 1 || v.path[0].Name != "root" {
		t.Fatalf("v.path = %+v after Backspace, want just [root]", v.path)
	}
	if len(notified) != 3 || notified[2] != "/" {
		t.Fatalf("notified = %v, want a third notification of \"/\" after Backspace", notified)
	}
}

func TestView_KeyBackspace_AtRoot_DoesNothing(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics:  map[int64][]yacreader.Comic{},
	}
	worker := engineworker.New()
	defer worker.Close()

	var notified []string
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(p string) { notified = append(notified, p) }, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // folder tree load
	drainOne(t, pending) // comics load

	handler := win.Canvas().OnTypedKey()
	handler(&fyne.KeyEvent{Name: fyne.KeyBackspace})

	// No further worker submission happens -- assert synchronously rather
	// than draining, since drainOne would just hang waiting for a
	// dispatch that Backspace must not have triggered at the root.
	if len(v.path) != 1 || v.path[0].Name != "root" {
		t.Fatalf("v.path = %+v after Backspace at root, want unchanged [root]", v.path)
	}
	if len(notified) != 1 {
		t.Fatalf("notified = %v, want just the initial root notification (Backspace at root should be a no-op)", notified)
	}
}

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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) { opened = true }, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(c yacreader.Comic) { opened = &c }, "", func(string) {}, false, false, false, "")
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

func TestNeighboringComic_Forward_ReturnsNextComic(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", Title: "A"},
				{ID: 2, FolderID: 1, Hash: "h2", Title: "B"},
				{ID: 3, FolderID: 1, Hash: "h3", Title: "C"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	next, ok := v.NeighboringComic("h2", true)

	if !ok {
		t.Fatal("NeighboringComic(\"h2\", true) ok = false, want true")
	}
	if next.Hash != "h3" {
		t.Errorf("NeighboringComic(\"h2\", true) = %+v, want C (h3)", next)
	}
}

func TestNeighboringComic_Backward_ReturnsPreviousComic(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", Title: "A"},
				{ID: 2, FolderID: 1, Hash: "h2", Title: "B"},
				{ID: 3, FolderID: 1, Hash: "h3", Title: "C"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	prev, ok := v.NeighboringComic("h2", false)

	if !ok {
		t.Fatal("NeighboringComic(\"h2\", false) ok = false, want true")
	}
	if prev.Hash != "h1" {
		t.Errorf("NeighboringComic(\"h2\", false) = %+v, want A (h1)", prev)
	}
}

func TestNeighboringComic_Forward_AtLastComic_ReturnsNotOK(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", Title: "A"},
				{ID: 2, FolderID: 1, Hash: "h2", Title: "B"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	_, ok := v.NeighboringComic("h2", true)

	if ok {
		t.Error("NeighboringComic(\"h2\", true) ok = true, want false (h2 is last)")
	}
}

func TestNeighboringComic_Backward_AtFirstComic_ReturnsNotOK(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", Title: "A"},
				{ID: 2, FolderID: 1, Hash: "h2", Title: "B"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	_, ok := v.NeighboringComic("h1", false)

	if ok {
		t.Error("NeighboringComic(\"h1\", false) ok = true, want false (h1 is first)")
	}
}

func TestNeighboringComic_UnknownHash_ReturnsNotOK(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", Title: "A"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	_, ok := v.NeighboringComic("does-not-exist", true)

	if ok {
		t.Error("NeighboringComic(\"does-not-exist\", true) ok = true, want false")
	}
}

// TestNeighboringComic_SkipsPastUnindexedComic is a regression test: an
// unindexed comic between two real ones used to be treated as a hard
// stop (buildItems now interleaves it into the same run buildItems
// always used to reserve for real comics only), silently disabling
// skip-to-next/previous for the real comics on either side of it.
func TestNeighboringComic_SkipsPastUnindexedComic(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", Title: "A"},
				{ID: 2, FolderID: 1, Hash: "h2", Title: "C"},
			},
		},
		scanResults: map[string]localscan.Result{
			"/": {Files: []localscan.ScannedFile{{Name: "B.cbz"}}}, // sorts between "A" and "C"
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.cachedItems) != 3 || v.cachedItems[1].unindexedComic == nil {
		t.Fatalf("cachedItems = %+v, want [A, B.cbz (unindexed), C]", v.cachedItems)
	}

	next, ok := v.NeighboringComic("h1", true)
	if !ok || next.Hash != "h2" {
		t.Errorf("NeighboringComic(\"h1\", true) = %+v, %v, want C (h2), true", next, ok)
	}

	prev, ok := v.NeighboringComic("h2", false)
	if !ok || prev.Hash != "h1" {
		t.Errorf("NeighboringComic(\"h2\", false) = %+v, %v, want A (h1), true", prev, ok)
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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

// TestActivateItem_NoOpOnFirstVisitBeforeFetchLands is a regression test:
// entering a folder mutates v.path (and the breadcrumb) immediately, but
// a stray tap during the still-in-flight fetch used to land on the
// previous folder's tiles and push another path segment onto v.path
// (e.g. "root/A/B" -> "root/A/B/B"). On a first visit (no folderCache
// entry) enterFolder blanks the grid instead, so there's nothing to
// stray-tap.
func TestActivateItem_NoOpOnFirstVisitBeforeFetchLands(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
			{ID: 3, ParentID: 1, Name: "B", Path: "/B"},
		},
		comics: map[int64][]yacreader.Comic{},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // folder tree load
	drainOne(t, pending) // root's comics load

	if len(v.cachedItems) != 2 {
		t.Fatalf("cachedItems = %+v, want 2 folders (A, B)", v.cachedItems)
	}

	v.activateItem(0) // enter "A" for the first time -- its fetch is queued but not yet drained
	if v.cachedItems != nil {
		t.Errorf("cachedItems = %+v, want nil immediately after entering an uncached folder", v.cachedItems)
	}
	if len(v.path) != 2 || v.path[1].Name != "A" {
		t.Fatalf("v.path = %+v, want [root A]", v.path)
	}
	if last := v.breadcrumbRow.Objects[len(v.breadcrumbRow.Objects)-1].(*crumbButton); last.Text != "A" {
		t.Errorf("breadcrumb's last button = %q, want \"A\" immediately, before the fetch lands", last.Text)
	}

	// A stray tap (or rapid double-tap) while "A"'s fetch is still
	// pending must be a complete no-op -- there's nothing in the blanked
	// grid to land on.
	v.activateItem(1)
	if len(v.path) != 2 || v.path[1].Name != "A" {
		t.Errorf("v.path = %+v after a tap while loading, want unchanged [root A]", v.path)
	}

	drainOne(t, pending) // "A"'s fetch lands
}

// withShortLoadingIndicatorDelay shrinks loadingIndicatorDelay for the
// duration of a test (see internal/reader's resizeDebounceDelay for the
// same pattern), restoring it on cleanup.
func withShortLoadingIndicatorDelay(t *testing.T) {
	t.Helper()
	original := loadingIndicatorDelay
	loadingIndicatorDelay = 20 * time.Millisecond
	t.Cleanup(func() { loadingIndicatorDelay = original })
}

// TestEnterFolder_ShowsLoadingIndicatorOnlyAfterDelay confirms the
// indicator is debounced: not shown immediately, but appears once
// loadingIndicatorDelay elapses without the fetch landing, and hides
// again once it does.
func TestEnterFolder_ShowsLoadingIndicatorOnlyAfterDelay(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
		},
		comics: map[int64][]yacreader.Comic{},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // folder tree load
	drainOne(t, pending) // root's comics load

	// Shrink the delay only now, after startup's own (real-delay) call --
	// otherwise it fires mid-test and leaves an extra dispatch in pending
	// that a later drainOne could grab instead of the one it's waiting for.
	withShortLoadingIndicatorDelay(t)

	// Hold up "A"'s fetch so it can't win the race against the (shrunk)
	// debounce timer the way a near-instant fake-engine call always would.
	engine.blockFolderTree = make(chan struct{})

	v.activateItem(0) // enter "A" -- its fetch is blocked before it can even reach FolderTree's return
	if v.loadingIndicator.Visible() {
		t.Error("loadingIndicator should not be visible immediately -- it's debounced")
	}

	time.Sleep(loadingIndicatorDelay + 20*time.Millisecond)
	drainOne(t, pending) // the debounce timer's own dispatched Show() call
	if !v.loadingIndicator.Visible() {
		t.Error("loadingIndicator should be visible once the delay elapses without the fetch landing")
	}

	close(engine.blockFolderTree)
	drainOne(t, pending) // "A"'s fetch lands
	if v.loadingIndicator.Visible() {
		t.Error("loadingIndicator should be hidden once the fetch lands")
	}
}

// TestEnterFolder_FastFetch_NeverShowsLoadingIndicator confirms a fetch
// that lands before loadingIndicatorDelay elapses never shows the
// indicator at all, even briefly.
func TestEnterFolder_FastFetch_NeverShowsLoadingIndicator(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
		},
		comics: map[int64][]yacreader.Comic{},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // folder tree load
	drainOne(t, pending) // root's comics load

	// Shrink the delay only now -- see the identical comment in
	// TestEnterFolder_ShowsLoadingIndicatorOnlyAfterDelay for why.
	withShortLoadingIndicatorDelay(t)

	v.activateItem(0)    // enter "A"
	drainOne(t, pending) // "A"'s fetch lands well before loadingIndicatorDelay elapses

	time.Sleep(loadingIndicatorDelay + 20*time.Millisecond)
	drainOne(t, pending) // "A"'s own debounce timer, now firing too late to matter -- it must find cachedItems already populated and decline to show
	if v.loadingIndicator.Visible() {
		t.Error("loadingIndicator should never appear for a fetch that already landed before the delay elapsed")
	}
}

// TestEnterFolder_CachedVisit_ShowsInstantlyBeforeFetchLands confirms
// re-entering a folder already visited this session renders its
// last-known contents immediately, before the fresh fetch is drained.
func TestEnterFolder_CachedVisit_ShowsInstantlyBeforeFetchLands(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
		},
		comics: map[int64][]yacreader.Comic{
			2: {{ID: 1, FolderID: 2, Hash: "a1", Title: "A 1"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // folder tree load
	drainOne(t, pending) // root's comics load

	v.activateItem(0) // enter "A" for the first time
	drainOne(t, pending)
	if len(v.cachedItems) != 1 || v.cachedItems[0].comic == nil {
		t.Fatalf("cachedItems after first visit = %+v, want one comic (A 1)", v.cachedItems)
	}

	v.openBreadcrumb(0) // back to root
	drainOne(t, pending)

	v.activateItem(0) // re-enter "A" -- cached from the first visit
	if len(v.cachedItems) != 1 || v.cachedItems[0].comic == nil || v.cachedItems[0].comic.Hash != "a1" {
		t.Fatalf("cachedItems immediately after re-entering \"A\" = %+v, want the cached comic (A 1), not blank", v.cachedItems)
	}
	if v.loadingIndicator.Visible() {
		t.Error("loadingIndicator should stay hidden on a cache hit -- content is already showing")
	}

	drainOne(t, pending) // the fresh re-fetch for "A" still lands
}

// TestRefreshComicsAndGrid_StaleFetchDoesNotClobberNewerFolder confirms a
// fetch landing for a folder navigated away from is discarded, not
// applied over whatever's actually on screen.
func TestRefreshComicsAndGrid_StaleFetchDoesNotClobberNewerFolder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
			{ID: 3, ParentID: 1, Name: "B", Path: "/B"},
		},
		comics: map[int64][]yacreader.Comic{
			2: {{ID: 1, FolderID: 2, Hash: "a1", Title: "A 1"}},
			3: {{ID: 2, FolderID: 3, Hash: "b1", Title: "B 1"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // folder tree load
	drainOne(t, pending) // root's comics load

	v.activateItem(0) // enter "A" -- its fetch (fetchA) is queued but not yet drained
	if len(v.path) != 2 || v.path[1].Name != "A" {
		t.Fatalf("v.path = %+v, want [root A]", v.path)
	}

	v.openBreadcrumb(0)  // back to root before fetchA lands
	drainOne(t, pending) // root's own re-fetch

	v.activateItem(1) // enter "B" -- its fetch (fetchB) is queued but not yet drained
	if len(v.path) != 2 || v.path[1].Name != "B" {
		t.Fatalf("v.path = %+v, want [root B]", v.path)
	}

	// fetchA lands now, out of order relative to the user's navigation --
	// it must not overwrite what's displayed for "B".
	drainOne(t, pending)
	if len(v.path) != 2 || v.path[1].Name != "B" {
		t.Errorf("v.path = %+v after fetchA landed, want unchanged [root B]", v.path)
	}
	if len(v.cachedItems) == 1 && v.cachedItems[0].comic != nil && v.cachedItems[0].comic.Hash == "a1" {
		t.Errorf("cachedItems = %+v, want B's data (or still blank), not A's stale fetch", v.cachedItems)
	}

	drainOne(t, pending) // fetchB lands
	if len(v.cachedItems) != 1 || v.cachedItems[0].comic == nil || v.cachedItems[0].comic.Hash != "b1" {
		t.Fatalf("cachedItems after fetchB landed = %+v, want B's comic (B 1)", v.cachedItems)
	}
}

func TestActivateItem_UnindexedComic_CallsOnOpenUnindexedComic(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // 1/2: folder tree load, which kicks off the root folder's comics load
	drainOne(t, pending) // 2/2: root folder's comics load

	var got openUnindexedCall
	v.onOpenUnindexedComic = func(folderPath, fileName, hash string) { got = openUnindexedCall{folderPath, fileName, hash} }
	v.cachedItems = []gridItem{{unindexedComic: &UnindexedComic{Name: "New 01.cbz", FolderPath: "/", Hash: "new-01-hash"}}}

	v.activateItem(0)

	if got != (openUnindexedCall{"/", "New 01.cbz", "new-01-hash"}) {
		t.Errorf("onOpenUnindexedComic called with %+v, want {/ New 01.cbz new-01-hash}", got)
	}
}

// TestUpdateItem_UnindexedComic_ShowsCoverStatusAndMenu is a direct
// regression test for updateItem's unindexedComic branch. A never-opened
// unindexed comic (HasProgress=false) shows the placeholder cover (the
// real decode is async, unreachable here) and the fixed "Not indexed"
// status with no progress bar, and still gets a context menu (Open
// containing folder only).
func TestUpdateItem_UnindexedComic_ShowsCoverStatusAndMenu(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // 1/2
	drainOne(t, pending) // 2/2

	v.cachedItems = []gridItem{{unindexedComic: &UnindexedComic{Name: "New 01.cbz", FolderPath: "/", Hash: "new-01-hash"}, displayLabel: "New 01.cbz"}}

	tl := v.createItem().(*tile)
	v.updateItem(0, tl)

	if tl.label.Text != "New 01.cbz" {
		t.Errorf("label.Text = %q, want %q", tl.label.Text, "New 01.cbz")
	}
	if tl.statusLabel.Text != unindexedStatusText {
		t.Errorf("statusLabel.Text = %q, want %q", tl.statusLabel.Text, unindexedStatusText)
	}
	if tl.image.Image != coverPlaceholder {
		t.Error("image.Image should be the grey placeholder while the real cover decodes")
	}
	if !tl.progressTrack.Hidden || !tl.progressFill.Hidden {
		t.Error("progress bar should stay hidden for a never-opened unindexed comic")
	}
	if !tl.unindexed {
		t.Error("tile.unindexed should be true after rendering an unindexed comic")
	}
	if tl.onTappedSecondary == nil {
		t.Error("onTappedSecondary should be set for an unindexed comic (Open containing folder)")
	}
}

// TestUpdateItem_UnindexedComic_WithProgress_ShowsRealStatusAndBar confirms
// a tile renders real status/progress once its hash has a local progress
// row, instead of the fixed placeholder.
func TestUpdateItem_UnindexedComic_WithProgress_ShowsRealStatusAndBar(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	cases := []struct {
		name       string
		uc         *UnindexedComic
		wantStatus string
		wantVis    bool
	}{
		{
			name:       "in progress",
			uc:         &UnindexedComic{Name: "New 01.cbz", FolderPath: "/", Hash: "h1", NumPages: 10, HasProgress: true, CurrentPage: 3},
			wantStatus: "Page 4 of 10",
			wantVis:    true,
		},
		{
			name:       "read",
			uc:         &UnindexedComic{Name: "New 02.cbz", FolderPath: "/", Hash: "h2", NumPages: 10, HasProgress: true, CurrentPage: 9, Read: true},
			wantStatus: "Read",
			wantVis:    true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v.cachedItems = []gridItem{{unindexedComic: c.uc, displayLabel: c.uc.Name}}
			tl := v.createItem().(*tile)
			v.updateItem(0, tl)
			if tl.statusLabel.Text != c.wantStatus {
				t.Errorf("statusLabel.Text = %q, want %q", tl.statusLabel.Text, c.wantStatus)
			}
			if tl.progressTrack.Hidden == c.wantVis {
				t.Errorf("progress bar hidden = %v, want visible=%v", tl.progressTrack.Hidden, c.wantVis)
			}
		})
	}
}

// TestActivateItem_UnindexedFolder_StillCallsOpenFolder confirms tapping a
// synthetic folder tile goes through the same openFolder path as a real
// one -- the design's Testing section calls this out explicitly, since
// it's the one activateItem branch that must NOT change for an Unindexed
// folder.
func TestActivateItem_UnindexedFolder_StillCallsOpenFolder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // 1/2
	drainOne(t, pending) // 2/2

	unindexed := &Node{Unindexed: true, Folder: yacreader.Folder{Name: "NewSeries", Path: "/NewSeries"}}
	v.cachedItems = []gridItem{{folder: unindexed}}

	v.activateItem(0)
	drainOne(t, pending) // refreshComicsAndGrid's own dispatch, triggered by openFolder

	if len(v.path) != 2 || v.path[1] != unindexed {
		t.Errorf("v.path = %+v, want root followed by the tapped Unindexed node", v.path)
	}
}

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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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

// TestView_TappedSecondary_Comic_MovesSelectionCursor confirms right-
// clicking a comic tile moves the selection cursor there, same as
// left-click via activateItem -- previously right-click only opened the
// context menu without touching v.selected, leaving the highlight on
// whatever tile (if any) was selected before.
func TestView_TappedSecondary_Comic_MovesSelectionCursor(t *testing.T) {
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if v.selected != -1 {
		t.Fatalf("v.selected = %d before any right-click, want -1", v.selected)
	}

	tl := v.createItem().(*tile)
	v.updateItem(1, tl)
	tl.onTappedSecondary(&fyne.PointEvent{})

	if v.selected != 1 {
		t.Errorf("v.selected = %d after right-clicking the second comic tile, want 1", v.selected)
	}
}

// TestView_TappedSecondary_Folder_MovesSelectionCursor mirrors the comic
// case above for a folder tile.
func TestView_TappedSecondary_Folder_MovesSelectionCursor(t *testing.T) {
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if v.selected != -1 {
		t.Fatalf("v.selected = %d before any right-click, want -1", v.selected)
	}

	tl := v.createItem().(*tile)
	v.updateItem(0, tl)
	tl.onTappedSecondary(&fyne.PointEvent{})

	if v.selected != 0 {
		t.Errorf("v.selected = %d after right-clicking the folder tile, want 0", v.selected)
	}
}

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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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

// TestView_KeyPageUpDown_MovesSelectionByVisibleRowCount mirrors
// TestView_KeyUpDown_MovesSelectionByColumnCount's approach: assert
// against values read live from the test itself (v.grid.ColumnCount()
// and the same row-height math pageRowDelta uses) rather than hardcoded
// numbers, so the test isn't coupled to a specific window/tile size --
// but still forces a large enough window that PageDown's delta is
// meaningfully more than a single Down press would move.
func TestView_KeyPageUpDown_MovesSelectionByVisibleRowCount(t *testing.T) {
	_ = test.NewApp()
	comics := make([]yacreader.Comic, 200)
	for i := range comics {
		comics[i] = yacreader.Comic{ID: int64(i + 1), FolderID: 1, Hash: fmt.Sprintf("h%d", i), FileName: fmt.Sprintf("%03d.cbz", i)}
	}
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics:  map[int64][]yacreader.Comic{1: comics},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(1200, 800))

	drainOne(t, pending)
	drainOne(t, pending)

	cols := v.grid.ColumnCount()
	if cols <= 1 {
		t.Fatalf("ColumnCount() = %d in this test environment, want > 1 -- widen the window resize above", cols)
	}
	wantDelta := v.pageRowDelta()
	if wantDelta <= cols {
		t.Fatalf("pageRowDelta() = %d, want more than one row's worth (%d) -- heighten the window resize above", wantDelta, cols)
	}

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyPageDown}) // nothing selected yet -> 0, same rule as every other movement key
	if v.selected != 0 {
		t.Fatalf("v.selected = %d after first PageDown (nothing selected), want 0", v.selected)
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyPageDown})
	if v.selected != wantDelta {
		t.Fatalf("v.selected = %d after second PageDown, want %d (pageRowDelta())", v.selected, wantDelta)
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyPageUp})
	if v.selected != 0 {
		t.Fatalf("v.selected = %d after PageUp, want 0", v.selected)
	}
}

func TestView_KeyPageDown_ClampsAtLastIndex(t *testing.T) {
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	handler := win.Canvas().OnTypedKey()
	handler(&fyne.KeyEvent{Name: fyne.KeyPageDown}) // nothing selected -> 0
	handler(&fyne.KeyEvent{Name: fyne.KeyPageDown}) // would overshoot -> clamps to the last index

	if v.selected != 1 {
		t.Fatalf("v.selected = %d after PageDown past the end, want 1 (clamped to last index)", v.selected)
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
	v, pending := newTestView(win, worker, engine, func() {}, func(c yacreader.Comic) { opened = &c }, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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

// TestRestoreRememberedChild_DistinguishesSiblingsWithSameFolderID would
// have collided under the old ID-based selectedItemKey/folderChildMemory
// (both unindexed folders below share Folder.ID == 0) -- Path-based
// identity must tell them apart.
func TestRestoreRememberedChild_DistinguishesSiblingsWithSameFolderID(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
	}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // 1/2: folder tree load, which kicks off the root folder's comics load
	drainOne(t, pending) // 2/2: root folder's comics load

	// Two synthetic folders, same zero ID, distinct paths.
	a := &Node{Unindexed: true, Folder: yacreader.Folder{Name: "A", Path: "/A"}}
	b := &Node{Unindexed: true, Folder: yacreader.Folder{Name: "B", Path: "/B"}}
	v.cachedItems = []gridItem{{folder: a}, {folder: b}}

	v.folderChildMemory["/"] = "/B"
	v.selected = -1
	v.restoreRememberedChild("/")

	if v.selected != 1 {
		t.Fatalf("selected = %d, want 1 (folder B, not A -- both have ID 0)", v.selected)
	}
}

// TestView_BlackBackgroundAtStartup_BreadcrumbButtonPicksUpDarkTheme: a
// startup with blackBackground already true must draw crumbs in
// libraryDarkForegroundColor, not Fyne's default foreground.
func TestView_BlackBackgroundAtStartup_BreadcrumbButtonPicksUpDarkTheme(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, true, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	btn := v.breadcrumbRow.Objects[1].(*crumbButton)
	if got := btn.text.Color; got != libraryDarkForegroundColor {
		t.Errorf("breadcrumb text color = %v, want %v (libraryDarkForegroundColor)", got, libraryDarkForegroundColor)
	}
}

// TestCrumbs_DarkColorsWithoutThemeOverride is the regression test for
// pooled crumbs re-shown after Fyne's renderer expiry (which drops their
// override scope) drawing dim: their colors must not depend on any
// override, so render them bare.
func TestCrumbs_DarkColorsWithoutThemeOverride(t *testing.T) {
	_ = test.NewApp()
	btn := newCrumbButton(true, nil)
	btn.SetText("Annuals")
	sep := newCrumbSeparator(true)
	_ = test.NewTempWindow(t, container.NewHBox(btn, sep))

	if got := btn.text.Color; got != libraryDarkForegroundColor {
		t.Errorf("crumbButton text color = %v, want %v", got, libraryDarkForegroundColor)
	}
	if got := sep.text.Color; got != libraryDarkForegroundColor {
		t.Errorf("crumbSeparator text color = %v, want %v", got, libraryDarkForegroundColor)
	}
}

// TestView_SetBlackBackground_RecolorsPooledCrumbs: crumbs no longer
// follow outerTheme, so SetBlackBackground must reach them directly,
// including pooled ones not currently shown.
func TestView_SetBlackBackground_RecolorsPooledCrumbs(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	v.SetBlackBackground(true)
	if got := v.crumbBtns[0].text.Color; got != libraryDarkForegroundColor {
		t.Errorf("crumb text color after SetBlackBackground(true) = %v, want %v", got, libraryDarkForegroundColor)
	}
	if got := v.crumbSeps[0].text.Color; got != libraryDarkForegroundColor {
		t.Errorf("separator color after SetBlackBackground(true) = %v, want %v", got, libraryDarkForegroundColor)
	}
}

// TestView_RefreshBreadcrumb_UsesLibraryNameForRootLabel confirms the
// root breadcrumb shows the configured library's friendly name (set via
// the Settings dialog) instead of the literal word "Library".
// TestView_RefreshBreadcrumb_StorageButtonLeadsTheRow confirms the
// library-switcher storage icon is always the breadcrumb row's first
// element, ahead of the library-name/folder-path breadcrumb buttons.
func TestView_RefreshBreadcrumb_StorageButtonLeadsTheRow(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "My Comics")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	if _, ok := v.breadcrumbRow.Objects[0].(*libraryStorageButton); !ok {
		t.Fatalf("breadcrumbRow.Objects[0] = %T, want *libraryStorageButton", v.breadcrumbRow.Objects[0])
	}
	btn := v.breadcrumbRow.Objects[1].(*crumbButton)
	if btn.Text != "My Comics" {
		t.Errorf("root breadcrumb label (Objects[1]) = %q, want %q", btn.Text, "My Comics")
	}
}

func TestNewView_SeedsLibrariesAndActiveDirFromOptions(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	libraries := []LibraryEntry{
		{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`},
		{Name: "Image", Dir: `E:\Comics\Image\.yacreaderlibrary`},
	}
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithLibraries(win, worker, engine, libraries, libraries[1].Dir, func(string) {})
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	if len(v.libraries) != 2 || v.libraries[0].Name != "Marvel" || v.libraries[1].Name != "Image" {
		t.Errorf("v.libraries = %+v, want the two configured entries in order", v.libraries)
	}
	if v.activeLibraryDir != libraries[1].Dir {
		t.Errorf("v.activeLibraryDir = %q, want %q", v.activeLibraryDir, libraries[1].Dir)
	}
}

// TestView_SetLibraries_UpdatesLiveForNextSwitcherOpen confirms a
// Settings save that adds/renames/deletes libraries without changing
// which one is active (cmd/longbox-reader's openSettings "else" branch)
// still reaches the already-open View's switcher list -- the dropdown is
// built fresh from v.libraries each time it's opened, so updating the
// field is all SetLibraries needs to do.
func TestView_SetLibraries_UpdatesLiveForNextSwitcherOpen(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	original := []LibraryEntry{{Name: "Marvel", Dir: `F:\Comics\Marvel\.yacreaderlibrary`}}
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithLibraries(win, worker, engine, original, original[0].Dir, func(string) {})
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	updated := []LibraryEntry{
		original[0],
		{Name: "Image", Dir: `E:\Comics\Image\.yacreaderlibrary`},
	}
	v.SetLibraries(updated)

	if len(v.libraries) != 2 || v.libraries[1].Name != "Image" {
		t.Errorf("v.libraries = %+v, want the updated two-entry list", v.libraries)
	}
}

// TestView_BookmarkButton_HiddenAtRoot_VisibleInFolder confirms the
// toolbar bookmark icon only shows once inside a folder, per the todo's
// own wording ("not the root of a Library").
func TestView_BookmarkButton_HiddenAtRoot_VisibleInFolder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
		},
		comics: map[int64][]yacreader.Comic{},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	if v.bookmarkBtn.Visible() {
		t.Error("bookmarkBtn.Visible() = true at library root, want false")
	}

	v.activateItem(0) // descend into A
	drainOne(t, pending)

	if !v.bookmarkBtn.Visible() {
		t.Error("bookmarkBtn.Visible() = false inside folder A, want true")
	}
}

// TestView_ToggleBookmark_ReportsCurrentFolderPath confirms tapping the
// toolbar icon reports the current folder's Path -- not, say, its Node
// ID or display name -- matching Bookmark.Path's own convention.
func TestView_ToggleBookmark_ReportsCurrentFolderPath(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
		},
		comics: map[int64][]yacreader.Comic{},
	}
	worker := engineworker.New()
	defer worker.Close()

	var gotPath string
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithBookmarks(win, worker, engine, "", nil, func(path string) { gotPath = path }, nil)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	v.activateItem(0) // descend into A
	drainOne(t, pending)

	v.toggleBookmark()

	if gotPath != "/A" {
		t.Errorf("onToggleBookmark called with %q, want %q", gotPath, "/A")
	}
}

// TestView_SetBookmarks_MarksCurrentFolderBookmarked confirms
// refreshBookmarkButton matches on both LibraryDir and Path -- a
// same-Path bookmark in a *different* library must not show as
// bookmarked here.
func TestView_SetBookmarks_MarksCurrentFolderBookmarked(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
		},
		comics: map[int64][]yacreader.Comic{},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithBookmarks(win, worker, engine, `F:\Comics\Marvel\.yacreaderlibrary`, nil, nil, nil)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)
	v.activateItem(0) // descend into A
	drainOne(t, pending)

	v.SetBookmarks([]BookmarkEntry{
		{LibraryDir: `E:\Comics\Image\.yacreaderlibrary`, Path: "/A"}, // same Path, different library
	})
	if v.bookmarkBtn.bookmarked {
		t.Error("bookmarkBtn.bookmarked = true for a bookmark in a different library, want false")
	}

	v.SetBookmarks([]BookmarkEntry{
		{LibraryDir: `F:\Comics\Marvel\.yacreaderlibrary`, Path: "/A"},
	})
	if !v.bookmarkBtn.bookmarked {
		t.Error("bookmarkBtn.bookmarked = false for a matching (LibraryDir, Path) bookmark, want true")
	}
}

// TestView_NavigateToPath_DescendsToMatchingFolder confirms the switcher
// popup's bookmark-click path (same library, no engine reopen needed)
// lands on the right folder.
func TestView_NavigateToPath_DescendsToMatchingFolder(t *testing.T) {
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	v.NavigateToPath("/A/B")
	drainOne(t, pending)

	if got := v.path[len(v.path)-1].Path; got != "/A/B" {
		t.Errorf("current folder Path = %q, want %q", got, "/A/B")
	}
	if len(v.path) != 3 {
		t.Errorf("len(v.path) = %d, want 3 (root, A, B)", len(v.path))
	}
}

// TestView_SelectNextUnreadInFolder_SelectsRightAfterLastRead confirms
// the setting applies end-to-end when entering a folder (here via
// NavigateToPath, same code path openFolder/openBreadcrumb share).
func TestView_SelectNextUnreadInFolder_SelectsRightAfterLastRead(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga"},
		},
		comics: map[int64][]yacreader.Comic{
			2: {
				{Hash: "h1", Title: "Issue 1", Read: true},
				{Hash: "h2", Title: "Issue 2", Read: true},
				{Hash: "h3", Title: "Issue 3", Read: false},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	v.SetSelectNextUnreadInFolder(true)
	v.NavigateToPath("/Saga")
	drainOne(t, pending)

	if v.selected < 0 {
		t.Fatal("selected = -1, want the index of h3")
	}
	if got := v.cachedItems[v.selected].comic; got == nil || got.Hash != "h3" {
		t.Errorf("selected item = %+v, want h3", got)
	}
}

// TestView_SelectNextUnreadInFolder_Disabled_LeavesNothingSelected
// confirms the default (off) behavior is unchanged.
func TestView_SelectNextUnreadInFolder_Disabled_LeavesNothingSelected(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga"},
		},
		comics: map[int64][]yacreader.Comic{
			2: {
				{Hash: "h1", Title: "Issue 1", Read: true},
				{Hash: "h2", Title: "Issue 2", Read: false},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	v.NavigateToPath("/Saga")
	drainOne(t, pending)

	if v.selected >= 0 {
		t.Errorf("selected = %d, want -1 (setting is off)", v.selected)
	}
}

// TestView_SelectNextUnreadInFolder_ReflectsMarkUnreadAfterLeavingAndReturning
// reproduces a reported bug: mark an issue unread from within a folder,
// leave (ascend), then re-enter -- the newly-unread issue should become
// the target, not whatever was picked before the mark-unread.
func TestView_SelectNextUnreadInFolder_ReflectsMarkUnreadAfterLeavingAndReturning(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga"},
		},
		comics: map[int64][]yacreader.Comic{
			2: {
				{Hash: "h1", Title: "Issue 1", Read: true},
				{Hash: "h2", Title: "Issue 2", Read: true},
				{Hash: "h3", Title: "Issue 3", Read: false},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)
	v.SetSelectNextUnreadInFolder(true)

	// drainUntil throughout, not drainOne: refreshGrid also drives
	// GridWrap's own cover-decode dispatches on the same channel, which
	// drainOne could consume instead of the navigation dispatch actually
	// being waited for. v.path/v.selected can already reflect a pending
	// change synchronously (openFolder/openBreadcrumb update v.path
	// immediately; v.selected may already be set from an earlier
	// dispatch), so conditions here key off v.comics, only ever mutated
	// inside the async dispatch callback.
	// hasSelectedComic waits for the selection to land on hash, not just
	// for v.comics to be populated -- a cache hit can populate v.comics
	// from a stale snapshot before the fresh fetch recomputes selection
	// (see applyFolderResult's doc comment).
	hasSelectedComic := func(hash string) func() bool {
		return func() bool {
			return v.selected >= 0 && v.cachedItems[v.selected].comic != nil && v.cachedItems[v.selected].comic.Hash == hash
		}
	}

	saga := v.root.Children[0]
	v.openFolder(saga)
	drainUntil(t, pending, hasSelectedComic("h3"))

	// Mark h2 (currently read) unread from within the folder -- h2
	// becomes the new "right after the last read one" target.
	var h2 yacreader.Comic
	for _, c := range v.comics {
		if c.Hash == "h2" {
			h2 = c
		}
	}
	v.clearProgress(h2)
	drainUntil(t, pending, func() bool {
		for _, c := range v.comics {
			if c.Hash == "h2" {
				return !c.Read
			}
		}
		return false
	})

	v.openBreadcrumb(0) // leave: ascend to root
	drainUntil(t, pending, func() bool { return len(v.comics) == 0 })
	v.openFolder(saga) // come back
	drainUntil(t, pending, hasSelectedComic("h2"))

	if got := v.cachedItems[v.selected].comic; got == nil || got.Hash != "h2" {
		t.Errorf("selection after leaving and returning = %+v, want h2 (the newly-unread issue)", got)
	}
}

// TestView_SelectNextUnreadInFolder_SubfolderMemoryDoesNotStealSelection
// reproduces the same bug via a more realistic setup: Saga has both a
// subfolder (Annuals) and direct issues, and the user previously
// descended into Annuals (setting v.folderChildMemory[Saga.ID]).
// restoreRememberedChild, which runs before selectNextUnreadComic, must
// not let that stale child-folder memory steal the selection away from
// the freshly-unread comic on a later re-entry.
func TestView_SelectNextUnreadInFolder_SubfolderMemoryDoesNotStealSelection(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Saga", Path: "/Saga"},
			{ID: 3, ParentID: 2, Name: "Annuals", Path: "/Saga/Annuals"},
		},
		comics: map[int64][]yacreader.Comic{
			2: {
				{Hash: "h1", Title: "Issue 1", Read: true},
				{Hash: "h2", Title: "Issue 2", Read: true},
				{Hash: "h3", Title: "Issue 3", Read: false},
			},
			3: {{Hash: "a1", Title: "Annual 1", Read: false}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)
	v.SetSelectNextUnreadInFolder(true)

	// drainUntil throughout, not drainOne (cover-decode dispatches share
	// the channel), and keyed off v.comics specifically -- v.path
	// updates synchronously inside openFolder/openBreadcrumb, before the
	// dispatch even runs, so waiting on it (or on v.selected, which an
	// earlier dispatch may have already set) can be satisfied before the
	// real navigation dispatch is drained at all.
	hasComic := func(hash string) func() bool {
		return func() bool {
			for _, c := range v.comics {
				if c.Hash == hash {
					return true
				}
			}
			return false
		}
	}
	// hasSelectedComic waits for the selection to land on hash, not just
	// for v.comics to be populated -- a cache hit can populate v.comics
	// from a stale snapshot before the fresh fetch recomputes selection
	// (see applyFolderResult's doc comment).
	hasSelectedComic := func(hash string) func() bool {
		return func() bool {
			return v.selected >= 0 && v.cachedItems[v.selected].comic != nil && v.cachedItems[v.selected].comic.Hash == hash
		}
	}

	saga := v.root.Children[0]
	annuals := saga.Children[0]

	// Enter Saga, then descend into Annuals -- this records
	// v.folderChildMemory[saga.ID] = annuals.ID, same as a real earlier
	// browsing session would.
	v.openFolder(saga)
	drainUntil(t, pending, hasComic("h1"))
	v.openFolder(annuals)
	drainUntil(t, pending, hasComic("a1"))
	v.openBreadcrumb(0) // back to root
	drainUntil(t, pending, func() bool { return len(v.comics) == 0 })

	// Mark h2 unread as if done from within Saga in an earlier visit,
	// then return to Saga fresh.
	var h2 yacreader.Comic
	for _, c := range engine.comics[2] {
		if c.Hash == "h2" {
			h2 = c
		}
	}
	// drainOne, not drainUntil keyed on engine.comics: v.comics is empty
	// here (we're at root, so clearProgress's own patch of v.comics
	// finds nothing to touch), and polling engine.comics directly from
	// this goroutine would race the worker goroutine's in-flight write
	// to it. Nothing else is pending at root (no comic tiles, so no
	// cover-decode dispatches to compete with), so draining exactly one
	// dispatch is both sufficient and safe.
	v.clearProgress(h2)
	drainOne(t, pending)

	v.openFolder(saga)
	drainUntil(t, pending, hasSelectedComic("h2"))

	if v.cachedItems[v.selected].folder != nil {
		t.Fatalf("selected = folder %+v, want the comic h2 (Annuals memory should not steal selection)", v.cachedItems[v.selected].folder)
	}
	if got := v.cachedItems[v.selected].comic; got == nil || got.Hash != "h2" {
		t.Errorf("selected comic = %+v, want h2", got)
	}
}

// TestSelectNextUnread_ResumesIntoSubfolder_ThenBackToOwnComic: A (3
// issues, A-1 read) has subfolder B (5 issues); resume pointer says B ->
// entering A selects B. Pointer then says A-2 (still unread) -> entering
// A resumes on A-2 itself, not whatever comes after it.
func TestSelectNextUnread_ResumesIntoSubfolder_ThenBackToOwnComic(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
			{ID: 3, ParentID: 2, Name: "B", Path: "/A/B"},
		},
		comics: map[int64][]yacreader.Comic{
			2: {
				{Hash: "a1", Title: "A 1", Read: true},
				{Hash: "a2", Title: "A 2", Read: false},
				{Hash: "a3", Title: "A 3", Read: false},
			},
			3: {
				{Hash: "b1", Title: "B 1", Read: true},
				{Hash: "b2", Title: "B 2", Read: true},
				{Hash: "b3", Title: "B 3", Read: false},
				{Hash: "b4", Title: "B 4", Read: false},
				{Hash: "b5", Title: "B 5", Read: false},
			},
		},
		comicCounts: map[int64]yacreader.ComicCounts{
			2: {Total: 3, Read: 1},
			3: {Total: 5, Read: 2},
		},
		folderResume: map[string]fakeResume{
			"/A": {isFolder: true, key: "/A/B"},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // 1/2: folder tree load (root has no comics of its own)
	drainOne(t, pending) // 2/2: comics load for root, populates cachedItems
	v.SetSelectNextUnreadInFolder(true)

	v.NavigateToPath("/A")
	drainUntil(t, pending, func() bool { return len(v.comics) == 3 })

	if v.selected < 0 || v.cachedItems[v.selected].folder == nil || v.cachedItems[v.selected].folder.ID != 3 {
		t.Fatalf("selected = %+v, want folder B selected (resume pointer says B, B still has unread issues)", v.cachedItems[v.selected])
	}

	// Simulate CloseComic(A 2): A's pointer now says "a2". Force
	// v.selected back to -1 to re-exercise entering-folder directly.
	engine.folderResume["/A"] = fakeResume{isFolder: false, key: "a2"}
	v.selected = -1
	v.refreshComicsAndGrid(true, noDone)
	drainUntil(t, pending, func() bool { return v.selected >= 0 })

	if v.cachedItems[v.selected].comic == nil || v.cachedItems[v.selected].comic.Hash != "a2" {
		t.Fatalf("selected = %+v, want a2 (A itself was more recently touched than B, and a2 is still unread so it's the target itself)", v.cachedItems[v.selected])
	}
}

// TestView_NavigateToPath_UnknownPath_IsNoOp confirms a bookmark whose
// folder no longer exists (deleted/moved/renamed since it was saved)
// leaves the current folder untouched rather than erroring.
func TestView_NavigateToPath_UnknownPath_IsNoOp(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
		},
		comics: map[int64][]yacreader.Comic{},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	v.NavigateToPath("/does-not-exist")

	if got := v.path[len(v.path)-1].Path; got != "/" {
		t.Errorf("current folder Path = %q, want %q (unchanged)", got, "/")
	}
}

// TestView_OpenLibrarySwitcher_NilOnSwitchLibrary_DoesNotPanic guards
// against a nil OnSwitchLibrary.
func TestView_OpenLibrarySwitcher_NilOnSwitchLibrary_DoesNotPanic(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	v.openLibrarySwitcher()
}

func TestView_RefreshBreadcrumb_UsesLibraryNameForRootLabel(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "My Comics")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	btn := v.breadcrumbRow.Objects[1].(*crumbButton)
	if btn.Text != "My Comics" {
		t.Errorf("root breadcrumb label = %q, want %q", btn.Text, "My Comics")
	}
}

// TestView_RefreshBreadcrumb_EmptyLibraryName_FallsBackToLibrary confirms
// an unnamed library (LibraryConfig.Name may be empty -- callers
// displaying it fall back to the path) still shows a sensible root
// breadcrumb label rather than an empty button.
func TestView_RefreshBreadcrumb_EmptyLibraryName_FallsBackToLibrary(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	btn := v.breadcrumbRow.Objects[1].(*crumbButton)
	if btn.Text != "Library" {
		t.Errorf("root breadcrumb label = %q, want %q (fallback for an empty libraryName)", btn.Text, "Library")
	}
}

// TestView_SetLibraryName_UpdatesRootBreadcrumbLive confirms a rename via
// the Settings dialog (SetLibraryName) updates the already-visible root
// breadcrumb, without needing a full folder navigation.
func TestView_SetLibraryName_UpdatesRootBreadcrumbLive(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "Old Name")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.SetLibraryName("New Name")

	btn := v.breadcrumbRow.Objects[1].(*crumbButton)
	if btn.Text != "New Name" {
		t.Errorf("root breadcrumb label after SetLibraryName = %q, want %q", btn.Text, "New Name")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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

// Returning from the Reader with "select next unread" on should advance
// past a comic that was just finished, not leave it selected.
func TestView_Refresh_SelectNextUnreadEnabled_AdvancesPastFinishedComic(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", FileName: "a.cbz", Read: false},
				{ID: 2, FolderID: 1, Hash: "h2", FileName: "b.cbz", Read: false},
			},
		},
		folderResume: map[string]fakeResume{"/": {isFolder: false, key: "h1"}},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	v.SetSelectNextUnreadInFolder(true)

	drainOne(t, pending)
	drainOne(t, pending)

	v.activateItem(0) // "opens" h1 (onOpenComic is a no-op stub here)

	// Simulate finishing it while the Reader was showing.
	engine.comics[1][0].Read = true

	v.Refresh() // what main.go calls when swapping content back from the Reader
	drainUntil(t, pending, func() bool {
		return v.selected >= 0 && v.cachedItems[v.selected].comic.Hash == "h2"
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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

func TestView_UpdateItem_SetsSelectionOutlineForSelectedTile(t *testing.T) {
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	v.selectIndex(0)

	tl0 := v.createItem().(*tile)
	v.updateItem(0, tl0)
	tl1 := v.createItem().(*tile)
	v.updateItem(1, tl1)

	if tl0.selectionOutline.Hidden {
		t.Error("tile 0 (the selected item) should show its selection outline")
	}
	if !tl1.selectionOutline.Hidden {
		t.Error("tile 1 (not selected) should not show its selection outline")
	}
}

// TestView_UpdateItem_ReflectsChangedDataOnRepeatedCallsAtSameIndex
// guards updateItem's skip-unchanged-work optimization (added to keep
// keyboard navigation responsive on a large grid -- see the comment on
// updateItem): a naive version that skips re-rendering based on the
// comic's hash alone, without recomputing status/label text fresh every
// call, would leave stale text in place when the comic's own data
// changes (e.g. marked read) without its hash or grid position changing.
func TestView_UpdateItem_ReflectsChangedDataOnRepeatedCallsAtSameIndex(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {{ID: 1, FolderID: 1, Hash: "h1", FileName: "a.cbz", Read: false, HasBeenOpened: false}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	tl := v.createItem().(*tile)
	v.updateItem(0, tl)
	if tl.statusLabel.Text != "Not read" {
		t.Fatalf("statusLabel.Text = %q, want \"Not read\"", tl.statusLabel.Text)
	}

	// Same hash, same index -- but the underlying data changed (marked
	// read). updateItem must still reflect the current data on every
	// call, not just the first.
	v.comics[0].Read = true
	v.refreshGrid()
	v.updateItem(0, tl)

	if tl.statusLabel.Text != "Read" {
		t.Errorf("statusLabel.Text = %q after the comic was marked read, want \"Read\"", tl.statusLabel.Text)
	}
}

// TestView_Refresh_ReinstallsKeyHandler is the regression test for F not
// working after returning from the Reader: reader.View.back() explicitly
// clears the window's key handler (SetOnTypedKey(nil)) so the Reader
// stops responding to keys the instant Back is pressed, but nothing
// then re-installed the Library's own handler when main.go swapped
// content back -- leaving F (and everything else) dead until the next
// full app restart. Refresh() is main.go's established "the Library is
// visible again" hook (see its doc comment), so it needs to redo this
// too.
func TestView_Refresh_ReinstallsKeyHandler(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // 1/2: folder tree load, which kicks off the comics load
	drainOne(t, pending) // 2/2: comics load, which actually populates cachedItems

	win.Canvas().SetOnTypedKey(nil) // simulate reader.View.back() having cleared it

	v.Refresh()
	drainOne(t, pending)

	if win.Canvas().OnTypedKey() == nil {
		t.Error("OnTypedKey() = nil after Refresh(), want the Library's key handler reinstalled")
	}
}

// TestView_RefreshThen_RefetchesComicsInCurrentFolder is
// TestView_Refresh_RefetchesComicsInCurrentFolder's counterpart for
// RefreshThen -- same re-fetch behavior, plus a then callback.
func TestView_RefreshThen_RefetchesComicsInCurrentFolder(t *testing.T) {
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	// Simulate having read the comic and returned: library.ydb (behind
	// the Engine) now has a newer CurrentPage, but this View's cached
	// data doesn't know that yet.
	engine.comics[1][0].CurrentPage = 12

	v.RefreshThen(func() {})
	drainUntil(t, pending, func() bool { return v.cachedItems[0].comic.CurrentPage == 12 })
}

// TestView_RefreshThen_InvokesThenOnlyAfterCachedItemsAreFresh confirms
// then fires after v.cachedItems has actually been rebuilt from the
// re-fetched comics, not before -- cmd/longbox-reader's onSkipComic
// depends on this ordering: it looks up the neighboring comic to open
// (NeighboringComic) from inside then, and needs that lookup to see the
// just-closed comic's fresh CurrentPage/Read.
func TestView_RefreshThen_InvokesThenOnlyAfterCachedItemsAreFresh(t *testing.T) {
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	engine.comics[1][0].CurrentPage = 12

	var currentPageWhenThenFired int
	var thenCalled bool
	v.RefreshThen(func() {
		thenCalled = true
		currentPageWhenThenFired = v.cachedItems[0].comic.CurrentPage
	})
	drainUntil(t, pending, func() bool { return thenCalled })

	if currentPageWhenThenFired != 12 {
		t.Errorf("cachedItems[0].comic.CurrentPage = %d when then fired, want 12 (the re-fetched value)", currentPageWhenThenFired)
	}
}

// paddingComics returns n throwaway comics, titled to sort before any
// "Target ..." comic a test appends after them. widget.GridWrap creates
// and populates a couple of its own internally-managed tiles as a side
// effect of any refreshGrid() call -- even before the grid is ever
// actually shown at a real size -- so a test that manually constructs
// its own separate *tile and drives it through updateItem needs its
// target comic placed at an index beyond that range, or it ends up
// racing GridWrap's own tile for control of the same cache entry.
// Empirically, indices 0-2 got touched, more once the toolbar widened
// the test window; n=20 leaves a comfortable
// margin.
func paddingComics(n int) []yacreader.Comic {
	comics := make([]yacreader.Comic, n)
	for i := 0; i < n; i++ {
		comics[i] = yacreader.Comic{ID: int64(100 + i), FolderID: 1, Hash: fmt.Sprintf("pad%d", i), Title: fmt.Sprintf("%d Pad", i), FileName: fmt.Sprintf("%d pad.cbz", i)}
	}
	return comics
}

// TestView_UpdateItem_ComicCover_ShowsPlaceholderThenLoadsAsync is the
// regression test for the original performance bug this whole
// coverLoader/coverCache pair exists to fix: populating a folder's grid
// used to synchronously decode every visible tile's cover JPEG on the
// UI goroutine, inside a single dispatched closure -- freezing the
// whole window for as long as all of them combined took. updateItem
// must now show the grey placeholder immediately (synchronously, no
// blocking file I/O) and only receive the real decoded cover later, via
// a background coverLoader dispatch.
func TestView_UpdateItem_ComicCover_ShowsPlaceholderThenLoadsAsync(t *testing.T) {
	_ = test.NewApp()
	coverPath := writeTestCoverFile(t, 4, 6) // h/w = 1.5, above minCoverHeightToWidthRatio so decodeCover doesn't crop it
	targetIdx := len(paddingComics(20))
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: append(paddingComics(20), yacreader.Comic{ID: 1, FolderID: 1, Hash: "target", Title: "Target Comic", FileName: "target.cbz"}),
		},
		coverPaths: map[string]string{"target": coverPath},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	tl := v.createItem().(*tile)
	v.updateItem(widget.GridWrapItemID(targetIdx), tl)

	if tl.image.Image != coverPlaceholder {
		t.Fatalf("updateItem() left image.Image = %v immediately, want the placeholder (the real cover decodes in the background)", tl.image.Image)
	}

	drainUntil(t, pending, func() bool { return tl.image.Image != coverPlaceholder })

	if tl.image.Image == nil {
		t.Fatal("image.Image is nil after the async decode dispatch")
	}
	if b := tl.image.Image.Bounds(); b.Dx() != 4 || b.Dy() != 6 {
		t.Errorf("decoded cover bounds = %v, want 4x6 (the test fixture's size)", b)
	}
}

// TestView_UpdateItem_ComicCover_CacheHitSkipsPlaceholder confirms a
// second tile asking for an already-decoded hash gets the real cover
// immediately, with no placeholder flash -- e.g. toggling "Unread
// first" re-renders visible tiles, and covers already decoded
// shouldn't redecode or flicker back to grey.
func TestView_UpdateItem_ComicCover_CacheHitSkipsPlaceholder(t *testing.T) {
	_ = test.NewApp()
	coverPath := writeTestCoverFile(t, 4, 6) // h/w = 1.5, above minCoverHeightToWidthRatio so decodeCover doesn't crop it
	targetIdx := len(paddingComics(20))
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: append(paddingComics(20), yacreader.Comic{ID: 1, FolderID: 1, Hash: "target", Title: "Target Comic", FileName: "target.cbz"}),
		},
		coverPaths: map[string]string{"target": coverPath},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	first := v.createItem().(*tile)
	v.updateItem(widget.GridWrapItemID(targetIdx), first)
	drainUntil(t, pending, func() bool { return first.image.Image != coverPlaceholder }) // warms the cache

	second := v.createItem().(*tile)
	v.updateItem(widget.GridWrapItemID(targetIdx), second)

	if second.image.Image != first.image.Image {
		t.Errorf("second tile's image.Image = %v, want the same already-decoded cover as the first tile", second.image.Image)
	}
}

// TestView_UpdateItem_ComicCover_MissingFileShowsBrokenImageAsync
// confirms a cover file that doesn't exist still resolves to the
// broken-image icon -- just asynchronously, after the background decode
// attempt fails, instead of synchronously as before.
func TestView_UpdateItem_ComicCover_MissingFileShowsBrokenImageAsync(t *testing.T) {
	_ = test.NewApp()
	targetIdx := len(paddingComics(20))
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: append(paddingComics(20), yacreader.Comic{ID: 1, FolderID: 1, Hash: "target", Title: "Target Comic", FileName: "target.cbz"}),
		},
		coverPaths: map[string]string{"target": `Z:\does\not\exist.jpg`},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	tl := v.createItem().(*tile)
	v.updateItem(widget.GridWrapItemID(targetIdx), tl)
	drainUntil(t, pending, func() bool { return tl.image.Resource == theme.BrokenImageIcon() })
}

func TestView_UpdateItem_FolderWithFirstChildHash_ShowsCoverAndStack(t *testing.T) {
	_ = test.NewApp()
	coverPath := writeTestCoverFile(t, 4, 6) // h/w = 1.5, above minCoverHeightToWidthRatio so decodeCover doesn't crop it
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")

	// Blocks the real decode until release closes, so the "still the
	// placeholder immediately after updateItem" assertion below is
	// deterministic rather than racing a real background goroutine
	// (which, for a tiny 4x6 fixture, can finish fast enough to flake) --
	// same pattern (and the same reason for swapping in a whole new
	// coverLoader rather than mutating the existing one's decode field)
	// as TestView_UpdateItem_StaleCoverResult_DoesNotOverwriteRecycledTile.
	// Installed before win.SetContent/the first drain, since GridWrap's
	// own internal Refresh -- not just this test's later explicit
	// updateItem call -- can itself kick off the same hash's decode.
	release := make(chan struct{})
	v.covers = newCoverLoader(coverCacheCapacity, coverWorkers)
	v.covers.decode = func(path string) (image.Image, error) {
		<-release
		return decodeCover(path)
	}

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

	close(release)
	drainUntil(t, pending, func() bool { return tl.image.Image != coverPlaceholder })

	if b := tl.image.Image.Bounds(); b.Dx() != 4 || b.Dy() != 6 {
		t.Errorf("decoded cover bounds = %v, want 4x6 (the test fixture's size)", b)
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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
	coverPath := writeTestCoverFile(t, 4, 6) // h/w = 1.5, above minCoverHeightToWidthRatio so decodeCover doesn't crop it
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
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

// TestView_UpdateItem_RecycledFromUnindexedComicToFolder_ShowsFolderIcon
// confirms an unindexed comic's real (non-empty) coverHash correctly
// fires the folder branch's "was this showing something else?" guard on
// a transition back to a plain, cover-less folder.
func TestView_UpdateItem_RecycledFromUnindexedComicToFolder_ShowsFolderIcon(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	emptyFolder := &Node{Folder: yacreader.Folder{ID: 2, Name: "Empty", Path: "/Empty"}} // FirstChildHash left zero-value ""
	v.cachedItems = []gridItem{
		{unindexedComic: &UnindexedComic{Name: "New 01.cbz", FolderPath: "/", Hash: "new-01-hash"}, displayLabel: "New 01.cbz"},
		{folder: emptyFolder},
	}

	tl := v.createItem().(*tile)
	v.updateItem(0, tl) // unindexed comic -- shows the placeholder cover
	if tl.coverHash != "new-01-hash" {
		t.Fatalf("coverHash = %q, want new-01-hash after rendering the unindexed comic item", tl.coverHash)
	}

	v.updateItem(1, tl) // simulate GridWrap recycling tl onto a cover-less folder
	if tl.image.Resource != theme.FolderIcon() {
		t.Error("recycling a tile from an unindexed comic to a cover-less folder must reset the icon to theme.FolderIcon()")
	}
}

// TestView_UpdateItem_StaleCoverResult_DoesNotOverwriteRecycledTile is
// the regression test for widget.GridWrap's tile-reuse behavior: it
// reuses the same *tile instance for different items as the grid
// scrolls (see gridwrap.go's item pool), so a cover decode requested
// for one comic can still be in flight after that same tile object gets
// reassigned to a different comic. That stale result must not land on
// the tile's now-unrelated content.
func TestView_UpdateItem_StaleCoverResult_DoesNotOverwriteRecycledTile(t *testing.T) {
	_ = test.NewApp()
	pad := len(paddingComics(20))
	idxA, idxB := pad, pad+1
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: append(paddingComics(20),
				yacreader.Comic{ID: 1, FolderID: 1, Hash: "targetA", Title: "Target A Comic", FileName: "a.cbz"},
				yacreader.Comic{ID: 2, FolderID: 1, Hash: "targetB", Title: "Target B Comic", FileName: "b.cbz"},
			),
		},
		coverPaths: map[string]string{"targetA": "path-a", "targetB": "path-b"},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending)
	drainOne(t, pending)

	// A's decode blocks until release closes; B's resolves right away --
	// lets the test deterministically observe B's real result land
	// before A's now-stale one arrives, instead of racing two
	// concurrently-dispatched closures against each other. This
	// replaces v.covers outright (rather than mutating the existing
	// loader's decode field) because the initial drains above, besides
	// touching only the padding comics (see paddingComics' doc
	// comment), can still leave one or two of *those* comics' own
	// background decode goroutines in flight -- go test -race caught
	// exactly this: writing v.covers.decode raced against such a
	// goroutine's read of that same field on the shared loader.
	// Swapping in a brand new coverLoader with decode set at
	// construction, before any goroutine has a reference to it, has no
	// such race.
	release := make(chan struct{})
	v.covers = newCoverLoader(coverCacheCapacity, coverWorkers)
	v.covers.decode = func(path string) (image.Image, error) {
		if path == "path-a" {
			<-release
		}
		return fakeCoverImage(1), nil
	}

	tl := v.createItem().(*tile)
	v.updateItem(widget.GridWrapItemID(idxA), tl) // kicks off A's decode on tl, blocked on release

	v.updateItem(widget.GridWrapItemID(idxB), tl) // simulate GridWrap recycling tl onto B
	if tl.coverHash != "targetB" {
		t.Fatalf("tl.coverHash = %q after recycling onto B, want targetB", tl.coverHash)
	}

	drainUntil(t, pending, func() bool { return tl.image.Image != coverPlaceholder })
	bImg := tl.image.Image

	close(release)
	// Nothing else can still be in flight at this point (the padding
	// comics' own decodes were already flushed by the initial drains,
	// and no other comic here was ever touched), so A's now-unblocked
	// decode is the only dispatch left to arrive.
	drainOne(t, pending) // A's now-stale dispatch; must be a no-op

	if tl.image.Image != bImg {
		t.Errorf("tl.image.Image changed after A's stale decode result arrived (was B's %v, now %v) -- coverHash guard should have dropped it", bImg, tl.image.Image)
	}
}

func TestShouldRescrollSelection(t *testing.T) {
	cases := []struct {
		name             string
		oldCols, newCols int
		selected         int
		want             bool
	}{
		{"first layout (oldCols unset)", 0, 4, 2, false},
		{"unchanged column count", 4, 4, 2, false},
		{"changed column count, nothing selected", 4, 6, -1, false},
		{"changed column count, item selected", 4, 6, 2, true},
		{"changed column count, first item selected", 6, 4, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := shouldRescrollSelection(c.oldCols, c.newCols, c.selected); got != c.want {
				t.Errorf("shouldRescrollSelection(%d, %d, %d) = %v, want %v", c.oldCols, c.newCols, c.selected, got, c.want)
			}
		})
	}
}

// TestWindowResizeObserverLayout_FillsChildAndFiresCallback confirms the
// layout replicates a plain Stack (child moved to origin, resized to
// fill) and reports each Layout call via onResize.
func TestWindowResizeObserverLayout_FillsChildAndFiresCallback(t *testing.T) {
	var calls int
	l := windowResizeObserverLayout{onResize: func() { calls++ }}
	child := canvas.NewRectangle(color.Black)

	l.Layout([]fyne.CanvasObject{child}, fyne.NewSize(300, 200))

	if child.Position() != (fyne.Position{}) {
		t.Errorf("child.Position() = %v, want (0,0)", child.Position())
	}
	if child.Size() != (fyne.NewSize(300, 200)) {
		t.Errorf("child.Size() = %v, want 300x200", child.Size())
	}
	if calls != 1 {
		t.Errorf("onResize called %d times, want 1", calls)
	}
}

// TestView_ResizeChangingColumnCount_RescrollsSelectedItemIntoView is the
// regression test for the reported bug: scrolled near the bottom of a
// narrow grid, then maximizing/fullscreening (which widens the window and
// reflows the grid to fewer rows) left the selected item off-screen
// because the scroll position never followed it.
func TestView_ResizeChangingColumnCount_RescrollsSelectedItemIntoView(t *testing.T) {
	_ = test.NewApp()
	comics := make([]yacreader.Comic, 60)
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
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(300, 400))
	drainOne(t, pending)
	drainOne(t, pending)

	narrowCols := v.grid.ColumnCount()
	v.selectIndex(len(comics) - 1)
	narrowOffset := v.grid.GetScrollOffset()
	if narrowOffset <= 0 {
		t.Fatalf("GetScrollOffset() = %v after selecting the last item at narrow width, want > 0", narrowOffset)
	}

	win.Resize(fyne.NewSize(1600, 400))

	wideCols := v.grid.ColumnCount()
	if wideCols == narrowCols {
		t.Fatalf("ColumnCount() = %d unchanged after widening from %d, want different -- adjust the test sizes above", wideCols, narrowCols)
	}
	gotOffset := v.grid.GetScrollOffset()
	if gotOffset == narrowOffset {
		t.Errorf("GetScrollOffset() = %v unchanged after the resize reflowed the grid, want it re-scrolled toward the selected item's new (earlier) row", gotOffset)
	}
}

// TestRefreshComicsAndGrid_UnindexedFolder_SkipsDBCallsAndUsesScan confirms
// a synthetic (Unindexed) current folder skips ComicsInFolder/
// FolderComicCounts/FolderResumeChild entirely -- folder ID 0 is
// meaningless to library.ydb -- and relies purely on ScanFolder.
func TestRefreshComicsAndGrid_UnindexedFolder_SkipsDBCallsAndUsesScan(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders:     []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comicCounts: map[int64]yacreader.ComicCounts{},
		scanResults: map[string]localscan.Result{
			"/NewSeries": {Files: []localscan.ScannedFile{{Name: "New 01.cbz"}}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // 1/2: folder tree load, which kicks off the root folder's comics load
	drainOne(t, pending) // 2/2: root folder's comics load -- ComicsInFolder(1)/FolderComicCounts()/FolderResumeChild("/") all happen here, not because of anything this test is checking

	comicsCallsBefore := len(engine.comicsInFolderCalls)
	countsCallsBefore := engine.folderComicCountsCalls
	resumeCallsBefore := len(engine.folderResumeChildCalls)

	unindexed := &Node{Unindexed: true, Folder: yacreader.Folder{Name: "NewSeries", Path: "/NewSeries"}}
	v.path = append(v.path, unindexed)
	v.refreshComicsAndGrid(true, noDone)
	drainUntil(t, pending, func() bool { return len(v.cachedItems) == 1 })

	if len(engine.comicsInFolderCalls) != comicsCallsBefore {
		t.Errorf("ComicsInFolder called again (calls = %v) while browsing an Unindexed folder, want no new calls", engine.comicsInFolderCalls)
	}
	if engine.folderComicCountsCalls != countsCallsBefore {
		t.Errorf("FolderComicCounts called again (%d calls) while browsing an Unindexed folder, want no new calls", engine.folderComicCountsCalls)
	}
	if len(engine.folderResumeChildCalls) != resumeCallsBefore {
		t.Errorf("FolderResumeChild called again (calls = %v) while browsing an Unindexed folder, want no new calls", engine.folderResumeChildCalls)
	}
	if v.cachedItems[0].unindexedComic == nil || v.cachedItems[0].unindexedComic.Name != "New 01.cbz" {
		t.Errorf("cachedItems = %+v, want one unindexedComic New 01.cbz", v.cachedItems)
	}
}

func TestCurrentFolderComics_ReturnsFolderPathAndComicHashes(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "h1", Title: "A"},
				{ID: 2, FolderID: 1, Hash: "h2", Title: "B"},
			},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	// Folder entries are skipped; unindexed comics count.
	v.allItems = append(v.allItems,
		gridItem{folder: &Node{Folder: yacreader.Folder{Path: "/Sub"}}},
		gridItem{unindexedComic: &UnindexedComic{Hash: "u1", FolderPath: "/"}},
	)

	path, hashes := v.CurrentFolderComics()
	if path != "/" {
		t.Errorf("path = %q, want /", path)
	}
	want := []string{"h1", "h2", "u1"}
	if len(hashes) != len(want) {
		t.Fatalf("hashes = %v, want %v", hashes, want)
	}
	for i := range want {
		if hashes[i] != want[i] {
			t.Errorf("hashes = %v, want %v", hashes, want)
			break
		}
	}
}

// newFilterTestView opens a root folder holding comics A (read), B
// (unread), C (read), D (unread).
func newFilterTestView(t *testing.T) *View {
	t.Helper()
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comics: map[int64][]yacreader.Comic{
			1: {
				{ID: 1, FolderID: 1, Hash: "a", Title: "A", Read: true},
				{ID: 2, FolderID: 1, Hash: "b", Title: "B"},
				{ID: 3, FolderID: 1, Hash: "c", Title: "C", Read: true},
				{ID: 4, FolderID: 1, Hash: "d", Title: "D"},
			},
		},
	}
	worker := engineworker.New()
	t.Cleanup(worker.Close)
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)
	return v
}

func hashesOf(items []gridItem) string {
	var hs []string
	for _, it := range items {
		if it.comic != nil {
			hs = append(hs, it.comic.Hash)
		}
	}
	return strings.Join(hs, ",")
}

func TestView_FilterDropdown_HidesNonMatchingComics(t *testing.T) {
	v := newFilterTestView(t)

	v.filterDropdown.Choose(int(filterUnread))
	if got := hashesOf(v.cachedItems); got != "b,d" {
		t.Errorf("Unread shows %q, want b,d", got)
	}
	v.filterDropdown.Choose(int(filterRead))
	if got := hashesOf(v.cachedItems); got != "a,c" {
		t.Errorf("Read shows %q, want a,c", got)
	}
	v.filterDropdown.Choose(int(filterEverything))
	if got := hashesOf(v.cachedItems); got != "a,b,c,d" {
		t.Errorf("Everything shows %q, want a,b,c,d", got)
	}
}

func TestView_NeighboringComic_SkipsFilteredOut(t *testing.T) {
	v := newFilterTestView(t)
	v.filterDropdown.Choose(int(filterUnread))

	if c, ok := v.NeighboringComic("b", true); !ok || c.Hash != "d" {
		t.Errorf("next after b = %q,%v, want d (c is read, hidden)", c.Hash, ok)
	}
	// a is itself filtered out (read), but still has visible neighbors.
	if c, ok := v.NeighboringComic("a", true); !ok || c.Hash != "b" {
		t.Errorf("next after hidden a = %q,%v, want b", c.Hash, ok)
	}
}

// The open list must contrast with its text in black mode.
func TestView_FilterPalette_DarkPopupIsDark(t *testing.T) {
	v := newFilterTestView(t)
	v.SetBlackBackground(true)
	p := v.filterPalette()
	if p.PopupBG != libraryDarkBackgroundColor || p.FG != libraryDarkForegroundColor {
		t.Errorf("dark palette = %+v, want dark popup with light text", p)
	}
}

func TestView_FilterIcon_OutlineOnlyForEverything(t *testing.T) {
	v := newFilterTestView(t)
	if v.filterDropdown.LeadingIcon() != filterIconOutline {
		t.Error("initial icon is not the outline")
	}
	v.filterDropdown.Choose(int(filterUnread))
	if v.filterDropdown.LeadingIcon() != filterIconFilled {
		t.Error("Unread icon is not the filled funnel")
	}
	v.filterDropdown.Choose(int(filterEverything))
	if v.filterDropdown.LeadingIcon() != filterIconOutline {
		t.Error("back to Everything, icon is not the outline")
	}
}

func TestCacheFolderResult_DropsLibraryWideDataAndEvictsOldest(t *testing.T) {
	v := &View{folderCache: map[string]comicsAndCounts{}}
	r := comicsAndCounts{
		comics:  []yacreader.Comic{{Hash: "h"}},
		counts:  map[int64]yacreader.ComicCounts{1: {}},
		folders: []yacreader.Folder{{ID: 1}},
	}
	for i := 0; i < folderCacheCapacity+1; i++ {
		v.cacheFolderResult(fmt.Sprintf("/f%d", i), r)
	}
	if len(v.folderCache) != folderCacheCapacity {
		t.Fatalf("len(folderCache) = %d, want %d", len(v.folderCache), folderCacheCapacity)
	}
	if _, ok := v.folderCache["/f0"]; ok {
		t.Error("oldest entry /f0 not evicted")
	}
	got := v.folderCache["/f1"]
	if got.folders != nil || got.counts != nil || len(got.comics) != 1 {
		t.Errorf("entry = %+v, want comics kept, folders/counts dropped", got)
	}

	v.cacheFolderResult("/f1", r) // re-store moves /f1 to most recent
	v.cacheFolderResult("/new", r)
	if _, ok := v.folderCache["/f1"]; !ok {
		t.Error("/f1 evicted despite being re-stored most recently")
	}
	if _, ok := v.folderCache["/f2"]; ok {
		t.Error("/f2 should be the next evicted")
	}
}

func TestView_BreadcrumbStrip_FollowsBlackBackground(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")

	if got := v.breadcrumbStrip.FillColor; got != breadcrumbStripColor(false) {
		t.Errorf("white mode strip = %v, want translucent white", got)
	}
	v.SetBlackBackground(true)
	if got := v.breadcrumbStrip.FillColor; got != breadcrumbStripColor(true) {
		t.Errorf("black mode strip = %v, want translucent black", got)
	}
}

func TestLibraryLightTheme_DarkerInputBorderOnly(t *testing.T) {
	l := libraryLightTheme{theme.DefaultTheme()}
	if got := l.Color(theme.ColorNameInputBorder, theme.VariantLight); got != libraryLightInputBorderColor {
		t.Errorf("input border = %v, want %v", got, libraryLightInputBorderColor)
	}
	want := theme.DefaultTheme().Color(theme.ColorNameForeground, theme.VariantLight)
	if got := l.Color(theme.ColorNameForeground, theme.VariantLight); got != want {
		t.Errorf("foreground = %v, want unchanged %v", got, want)
	}
}

func TestUpdateItem_UnindexedFolder_NoStatusLine(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	v.cachedItems = []gridItem{{folder: &Node{Unindexed: true, Folder: yacreader.Folder{Name: "New Series", Path: "/New Series"}}}}
	tl := v.createItem().(*tile)
	tl.statusLabel.SetText("stale") // recycled from an indexed tile
	v.updateItem(0, tl)

	if tl.statusLabel.Text != "" {
		t.Errorf("status = %q for an unindexed folder, want empty (not \"0 comics\")", tl.statusLabel.Text)
	}
}

func navTestEngine() *fakeEngine {
	return &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
		},
		comics: map[int64][]yacreader.Comic{
			2: {{ID: 1, FolderID: 2, FileName: "a1.cbz", Hash: "a1"}},
		},
	}
}

// TestView_NavigateToPathThen_CallsBackOnceItemsLoad: the callback fires
// only after the target folder's items are in cachedItems.
func TestView_NavigateToPathThen_CallsBackOnceItemsLoad(t *testing.T) {
	_ = test.NewApp()
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, navTestEngine(), func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	var result *bool
	v.NavigateToPathThen("/A", func(ok bool) { result = &ok })
	drainUntil(t, pending, func() bool { return result != nil })

	if !*result {
		t.Fatal("NavigateToPathThen ok = false, want true")
	}
	if len(v.cachedItems) != 1 || v.cachedItems[0].comic == nil || v.cachedItems[0].comic.Hash != "a1" {
		t.Errorf("cachedItems = %+v, want a1", v.cachedItems)
	}
}

func TestView_NavigateToPathThen_UnknownPath_ReportsFalse(t *testing.T) {
	_ = test.NewApp()
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, navTestEngine(), func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)
	drainOne(t, pending)

	var result *bool
	v.NavigateToPathThen("/nope", func(ok bool) { result = &ok })
	if result == nil || *result {
		t.Fatalf("result = %v, want immediate false", result)
	}
}

// TestView_NavigateToPathThen_BeforeTreeLoads waits for the tree, then
// lands on the requested folder instead of the initial one.
func TestView_NavigateToPathThen_BeforeTreeLoads(t *testing.T) {
	_ = test.NewApp()
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, navTestEngine(), func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	var result *bool
	v.NavigateToPathThen("/A", func(ok bool) { result = &ok })
	drainUntil(t, pending, func() bool { return result != nil })

	if !*result {
		t.Fatal("ok = false, want true")
	}
	if got := v.path[len(v.path)-1].Path; got != "/A" {
		t.Errorf("current folder = %q, want /A", got)
	}
}

// TestMangaIndicator_ShownOnlyInMangaFolder: the toolbar indicator
// follows the current folder's manga default.
func TestMangaIndicator_ShownOnlyInMangaFolder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "Manga", Path: "/Manga"},
			{ID: 3, ParentID: 1, Name: "Other", Path: "/Other"},
		},
		mangaFolders: map[string]bool{"/Manga": true},
	}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "/Manga", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // 1/2
	drainOne(t, pending) // 2/2

	if !v.mangaIndicator.Visible() {
		t.Error("indicator hidden in manga folder")
	}

	engine.mangaFolders = map[string]bool{}
	v.Refresh()
	drainOne(t, pending)
	if v.mangaIndicator.Visible() {
		t.Error("indicator still shown after folder's manga default cleared")
	}
}
