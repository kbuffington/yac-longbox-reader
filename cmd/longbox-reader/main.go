package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/dialog"

	"longbox-reader/engine/comic"
	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/config"
	"longbox-reader/internal/enginestate"
	"longbox-reader/internal/engineworker"
	"longbox-reader/internal/firstrun"
	"longbox-reader/internal/library"
	"longbox-reader/internal/reader"
	"longbox-reader/internal/settings"
	"longbox-reader/internal/singleinstance"
)

// appTitle is this app's own name, as shown in the OS window's title bar
// (both on its own, in the Library, and as the suffix while a comic is
// open -- see windowTitleForComic) and passed to app.NewWindow at
// startup.
const appTitle = "Longbox Reader"

type application struct {
	win         fyne.Window
	worker      *engineworker.Worker
	configPath  string
	cfg         config.Config
	state       *enginestate.State
	libraryView *library.View
	quit        func()

	// readerView is the Reader view while it's the window's content, nil
	// otherwise -- window focus changes are forwarded to it (click shield).
	readerView *reader.View

	// currentComic is whichever comic is currently open in the Reader
	// view (the zero value while none is), set by openComicInReader --
	// onSkipComic reads its Hash to find the neighboring comic to open
	// next via a.libraryView.
	currentComic yacreader.Comic

	// fsWidth/fsHeight/fsMaximized are the window's normal size (and
	// whether it was OS-maximized) as of the last toggleFullScreen(true) call
	fsWidth, fsHeight int
	fsMaximized       bool

	// pendingFile is the latest file to open from the command line or a
	// forwarded launch (see requestOpenFile). fileOpenBusy: one is being
	// routed; comicOpening: a comic open is in flight (LoadingView up);
	// settingsOpen: the Settings dialog is up. Each holds pendingFile back.
	pendingFile  string
	fileOpenBusy bool
	comicOpening bool
	settingsOpen bool
}

// openLibrary opens dir as the active library: a new enginestate.State (a
// new set of SQLite connections against dir's library.ydb/progress.db),
// closing the old one only once the new one has succeeded, then rebuilds
// libraryView. Callers are responsible for staging a.cfg.Libraries (and
// resetting a.cfg.LastFolderPath, if switching to a genuinely different
// library) before calling this -- openLibrary itself only sets
// a.cfg.ActiveLibraryIndex to dir's position via setActiveLibrary and
// does not verify the library changed. Returns false if it didn't open
// (missing library prompt or an error dialog instead).
func (a *application) openLibrary(dir, name string) bool {
	if !libraryFileExists(dir) {
		a.promptMissingLibrary(dir, name)
		return false
	}
	progressPath := filepath.Join(filepath.Dir(a.configPath), "progress.db")
	state, err := enginestate.Open(dir, progressPath)
	if err != nil {
		dialog.ShowError(err, a.win)
		return false
	}
	if old := a.state; old != nil {
		// On the worker (FIFO), so jobs the old view already queued against
		// it -- e.g. backToLibrary's refresh -- run before it closes.
		a.worker.Submit(func() (any, error) { return nil, old.Close() }, nil)
	}
	a.state = state
	a.setActiveLibrary(dir)
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
	a.libraryView = library.New(a.win, a.worker, a.state, library.Options{
		OnSettings:               a.openSettings,
		OnOpenComic:              a.onOpenComic,
		OnOpenUnindexedComic:     a.onOpenUnindexedComic,
		InitialFolderPath:        a.cfg.LastFolderPath,
		OnFolderChanged:          a.onFolderChanged,
		HideDuplicateSeriesNames: a.cfg.HideDuplicateSeriesNames,
		HideFileExtensions:       a.cfg.HideFileExtensions,
		BlackBackground:          a.cfg.LibraryBlackBackground,
		SelectNextUnreadInFolder: a.cfg.SelectNextUnreadInFolder,
		LibraryName:              name,
		Libraries:                toLibraryEntries(a.cfg.Libraries),
		ActiveLibraryDir:         dir,
		OnSwitchLibrary:          a.switchActiveLibrary,
		Bookmarks:                toBookmarkEntries(a.cfg.Bookmarks),
		OnToggleBookmark:         a.onToggleBookmark,
		OnOpenBookmark:           a.onOpenBookmark,
		OnToggleFullScreen:       a.toggleFullScreen,
		BackdropCacheDir:         config.BackdropCacheDir(),
	})
	a.win.SetContent(a.libraryView.CanvasObject())
	a.readerView = nil
	applyTitleBarDarkMode(a.cfg.LibraryBlackBackground)
	a.drainOpenFile() // a file queued before any library was open (first run)
	return true
}

// activeLibraryDir returns a.cfg's currently active library's Dir, or ""
// if none is configured.
func (a *application) activeLibraryDir() string {
	lib, ok := a.cfg.ActiveLibrary()
	if !ok {
		return ""
	}
	return lib.Dir
}

// setActiveLibrary sets a.cfg.ActiveLibraryIndex to dir's position in
// a.cfg.Libraries -- a no-op if dir isn't found there (shouldn't happen;
// every caller passes a dir that's already in a.cfg.Libraries).
func (a *application) setActiveLibrary(dir string) {
	for i, lib := range a.cfg.Libraries {
		if lib.Dir == dir {
			a.cfg.ActiveLibraryIndex = i
			return
		}
	}
}

// libraryFileExists reports whether dir (a .yacreaderlibrary directory)
// still has its library.ydb file on disk, so a moved/renamed/unplugged
// library (e.g. an external drive that isn't currently connected) gets
// this app's own friendly "Library not found" dialog (see
// promptMissingLibrary) instead of a raw SQLite error.
func libraryFileExists(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, "library.ydb"))
	return err == nil
}

// promptMissingLibrary shows "Library no longer found at <path>" with
// Cancel/Remove options.
//
// Neither choice should ever strand the user on a blank, non-interactive
// window: if a.libraryView is already showing a valid library (this was
// an attempted switch away from it), both options just close the dialog
// and leave that view exactly as it was. If not (this happened at app
// open, before any view has ever been shown), both fall back to
// openNextLibrary -- differing only in whether dir's stale entry is still
// in a.cfg.Libraries for it to (correctly) skip past.
func (a *application) promptMissingLibrary(dir, name string) {
	message := fmt.Sprintf("Library no longer found at %s", firstrun.DisplayPath(dir))
	confirm := dialog.NewConfirm("Library Not Found", message, func(remove bool) {
		if remove {
			a.removeLibrary(dir)
		}
		if a.libraryView == nil {
			a.openNextLibrary(dir)
		}
	}, a.win)
	confirm.SetDismissText("Cancel")
	confirm.SetConfirmText("Remove")
	confirm.Show()
}

// removeLibrary drops dir's entry from a.cfg.Libraries and persists --
// promptMissingLibrary's Remove option. Refreshes the already-showing
// library view's switcher data too, if there is one, so a removed entry
// stops appearing there immediately rather than only after the next
// reopen. Removing an entry shifts every later entry's index down by one,
// so the active library's index has to be re-derived by Dir afterward
// (via setActiveLibrary) rather than left as-is -- otherwise it would
// silently end up pointing at whichever library now happens to occupy
// its old numeric slot. If dir itself was the active entry, it no longer
// resolves to anything, so setActiveLibrary is a no-op and the index is
// reset to 0 -- ActiveLibrary()'s own Libraries[0] fallback then takes
// over, same as the old Dir-based behavior.
func (a *application) removeLibrary(dir string) {
	activeDir := a.activeLibraryDir()
	for i, lib := range a.cfg.Libraries {
		if lib.Dir == dir {
			a.cfg.Libraries = append(a.cfg.Libraries[:i], a.cfg.Libraries[i+1:]...)
			break
		}
	}
	if activeDir == dir {
		a.cfg.ActiveLibraryIndex = 0
	} else {
		a.setActiveLibrary(activeDir)
	}
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
	if a.libraryView != nil {
		a.libraryView.SetLibraries(toLibraryEntries(a.cfg.Libraries))
	}
}

// openNextLibrary is promptMissingLibrary's fallback for when there is no
// already-showing library view to leave in place (only possible at app
// open, before any library has ever successfully opened): opens the
// first configured library other than excludeDir (the one that was just
// found missing -- skipped so choosing Cancel there, which leaves it in
// a.cfg.Libraries, can't loop straight back into re-prompting about the
// same entry), if any remain. openLibrary re-checks existence itself, so
// a second/third missing library in a row just chains into another
// prompt rather than failing silently. Opens Settings if none remain --
// the same "nothing configured yet" flow main() uses for a first run.
func (a *application) openNextLibrary(excludeDir string) {
	for _, lib := range a.cfg.Libraries {
		if lib.Dir == excludeDir {
			continue
		}
		a.openLibrary(lib.Dir, lib.Name)
		return
	}
	a.openSettings()
}

// toLibraryEntries converts config.Config's own library shape into
// library.LibraryEntry, the plain local type internal/library uses
// instead -- that package stays decoupled from internal/config.
func toLibraryEntries(libs []config.LibraryConfig) []library.LibraryEntry {
	entries := make([]library.LibraryEntry, len(libs))
	for i, lib := range libs {
		entries[i] = library.LibraryEntry{Name: lib.Name, Dir: lib.Dir}
	}
	return entries
}

// toBookmarkEntries converts config.Config's own bookmark shape into
// library.BookmarkEntry, the plain local type internal/library uses
// instead -- same decoupling reasoning as toLibraryEntries.
func toBookmarkEntries(bookmarks []config.Bookmark) []library.BookmarkEntry {
	entries := make([]library.BookmarkEntry, len(bookmarks))
	for i, b := range bookmarks {
		entries[i] = library.BookmarkEntry{LibraryDir: b.LibraryDir, Path: b.Path}
	}
	return entries
}

// onToggleBookmark is library.View's OnToggleBookmark callback (the
// toolbar bookmark icon): removes a bookmark for path in the active
// library if one already exists there, otherwise adds one at the front
// of a.cfg.Bookmarks (todo's own "adding a new bookmark inserts it at
// the first entry" requirement). Persists, then pushes the updated list
// back so the toolbar icon and switcher popup both reflect it.
func (a *application) onToggleBookmark(path string) {
	activeDir := a.activeLibraryDir()
	for i, b := range a.cfg.Bookmarks {
		if b.LibraryDir == activeDir && b.Path == path {
			a.cfg.Bookmarks = append(a.cfg.Bookmarks[:i], a.cfg.Bookmarks[i+1:]...)
			a.saveBookmarks()
			return
		}
	}
	a.cfg.Bookmarks = append([]config.Bookmark{{LibraryDir: activeDir, Path: path}}, a.cfg.Bookmarks...)
	a.saveBookmarks()
}

// saveBookmarks persists a.cfg (bookmarks changed) and pushes the
// current list back into libraryView -- shared by onToggleBookmark and,
// eventually, the item-17 edit-bookmarks dialog.
func (a *application) saveBookmarks() {
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
	if a.libraryView != nil {
		a.libraryView.SetBookmarks(toBookmarkEntries(a.cfg.Bookmarks))
	}
}

// onRemoveBookmark is internal/settings' Edit Bookmarks dialog's
// OnRemoveBookmark callback: removes b from a.cfg.Bookmarks (matched by
// full equality -- Bookmark is a plain two-string struct, so == is exact
// and cheap) and persists via the same saveBookmarks helper
// onToggleBookmark uses. A no-op if b isn't found (shouldn't happen --
// the dialog is built from a.cfg.Bookmarks itself).
func (a *application) onRemoveBookmark(b config.Bookmark) {
	for i, existing := range a.cfg.Bookmarks {
		if existing == b {
			a.cfg.Bookmarks = append(a.cfg.Bookmarks[:i], a.cfg.Bookmarks[i+1:]...)
			a.saveBookmarks()
			return
		}
	}
}

// onOpenBookmark is library.View's OnOpenBookmark callback (a bookmark
// selected from the switcher popup): navigates directly if b's library
// is already active (no engine reopen), otherwise stages b.Path as
// LastFolderPath and opens that library -- openLibrary's own
// InitialFolderPath resolution (same mechanism this app's startup uses)
// lands on the bookmarked folder once its tree loads. A no-op if b's
// LibraryDir doesn't match any configured library (shouldn't happen --
// the popup is built from a.cfg.Bookmarks itself).
func (a *application) onOpenBookmark(b library.BookmarkEntry) {
	if b.LibraryDir == a.activeLibraryDir() {
		if a.libraryView != nil {
			a.libraryView.NavigateToPath(b.Path)
		}
		return
	}
	for _, lib := range a.cfg.Libraries {
		if lib.Dir == b.LibraryDir {
			a.cfg.LastFolderPath = b.Path
			a.openLibrary(lib.Dir, lib.Name)
			return
		}
	}
}

// switchActiveLibrary is library.View's OnSwitchLibrary callback, wired
// as the breadcrumb row's storage-icon popup's selection handler. A
// no-op for the already-active library (selecting it from the popup just
// closes the menu, not an error) or a dir that doesn't match any
// configured library (shouldn't happen -- the popup is built from
// a.cfg.Libraries itself). openLibrary sets a.cfg.ActiveLibraryIndex via
// setActiveLibrary itself, matching every other openLibrary caller.
func (a *application) switchActiveLibrary(dir string) {
	if dir == a.activeLibraryDir() {
		return
	}
	for _, lib := range a.cfg.Libraries {
		if lib.Dir == dir {
			a.cfg.LastFolderPath = ""
			a.openLibrary(lib.Dir, lib.Name)
			return
		}
	}
}

func (a *application) onFolderChanged(path string) {
	a.cfg.LastFolderPath = path
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

// openSettings shows the Settings dialog (see internal/settings), wired
// as library.View's onSettings callback -- the gear icon's only action --
// and also called directly from main() in place of a direct picker call
// when no library is configured yet, so first run and later changes go
// through the same dialog.
func (a *application) openSettings() {
	previousActiveDir := a.activeLibraryDir()
	a.settingsOpen = true
	settings.Show(a.win, settings.Options{
		Libraries:                a.cfg.Libraries,
		ActiveDir:                previousActiveDir,
		HideDuplicateSeriesNames: a.cfg.HideDuplicateSeriesNames,
		HideFileExtensions:       a.cfg.HideFileExtensions,
		BlackBackground:          a.cfg.LibraryBlackBackground,
		SelectNextUnreadInFolder: a.cfg.SelectNextUnreadInFolder,
		Bookmarks:                a.cfg.Bookmarks,
		PickLibrary:              firstrun.PickLibrary,
		OnSave: func(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool, selectNextUnreadInFolder bool) {
			a.settingsOpen = false
			defer a.drainOpenFile()
			a.cfg.HideDuplicateSeriesNames = hideDuplicateSeriesNames
			a.cfg.HideFileExtensions = hideFileExtensions
			a.cfg.LibraryBlackBackground = blackBackground
			a.cfg.SelectNextUnreadInFolder = selectNextUnreadInFolder
			a.cfg.Libraries = libraries

			if activeDir != previousActiveDir {
				// setActiveLibrary must run before ActiveLibrary()
				// resolves below -- that helper reads
				// a.cfg.ActiveLibraryIndex, so resolving it first would
				// still return the outgoing library, not the
				// newly-selected one.
				a.setActiveLibrary(activeDir)
				a.cfg.LastFolderPath = ""
				lib, _ := a.cfg.ActiveLibrary()
				a.openLibrary(lib.Dir, lib.Name)
			} else {
				// libraries may have been added/renamed/deleted even
				// though the active one didn't change, so its index
				// still needs re-deriving here (a deletion earlier in
				// the list shifts every later index down by one).
				a.setActiveLibrary(activeDir)
				if err := config.Save(a.configPath, a.cfg); err != nil {
					dialog.ShowError(err, a.win)
				}
				if a.libraryView != nil {
					lib, _ := a.cfg.ActiveLibrary()
					a.libraryView.SetHideDuplicateSeriesNames(hideDuplicateSeriesNames)
					a.libraryView.SetHideFileExtensions(hideFileExtensions)
					a.libraryView.SetBlackBackground(blackBackground)
					a.libraryView.SetSelectNextUnreadInFolder(selectNextUnreadInFolder)
					a.libraryView.SetLibraryName(lib.Name)
					a.libraryView.SetLibraries(toLibraryEntries(libraries))
				}
			}
			applyTitleBarDarkMode(a.cfg.LibraryBlackBackground)
		},
		OnCancel: func() {
			a.settingsOpen = false
			if len(a.cfg.Libraries) == 0 {
				a.quit()
				return
			}
			a.drainOpenFile()
		},
		OnRemoveBookmark: a.onRemoveBookmark,
	})
}

// onOpenComic is library.View's OnOpenComic callback (a grid tile
// tapped): opens c normally, resuming wherever its progress was last
// left -- see openComicInReader's landOnLastPageIfRead param.
func (a *application) onOpenComic(c yacreader.Comic) {
	a.openComicInReader(c, false)
}

// onSkipComic is progressBar's skip-to-previous/skip-to-next-comic
// button handler (reader.Options.OnSkipPrevious/OnSkipNext, via
// reader.View.skipComic): finds a.currentComic's neighbor in the folder
// it was opened from and opens it -- a no-op if there isn't one
// (shouldn't happen; skipButton's own Disabled() guard already keeps a
// tap from reaching here in that case). Called only after reader.View
// has already closed the outgoing comic (see View.skipComic/
// closeComicThen), so a.state has no open session by the time this
// runs. Unlike onOpenComic, an already-read neighbor opens straight to
// its last page rather than resuming wherever its progress happened to
// be last left -- "read" here implies there's nothing left to pick up
// from (e.g. a comic marked read from the grid without ever having
// advanced its page).
//
// RefreshThen, not a.libraryView.NeighboringComic directly: closing the
// outgoing comic just checkpointed its real position to library.ydb,
// but a.libraryView's cachedItems is a stale snapshot from whenever this
// folder was last loaded and doesn't know that yet -- looking up the
// neighbor from it directly risks the exact stale-CurrentPage-overwrite
// Refresh's own doc comment describes (comic.Open's AdoptIfNotPending
// adopts a stale value once the checkpoint clears the local progress
// store's pending flag), and here that neighbor could just as easily be
// the very comic being navigated back to a few taps later.
func (a *application) onSkipComic(forward bool) {
	a.comicOpening = true // hold queued files until the neighbor's open lands
	a.libraryView.RefreshThen(func() {
		next, ok := a.libraryView.NeighboringComic(a.currentComic.Hash, forward)
		if !ok {
			a.openSettled()
			return
		}
		a.openComicInReader(next, true)
	})
}

// openComicInReader shows a LoadingView immediately (a grid tap should
// register right away, not leave the Library looking frozen during the
// archive open -- can take a few seconds for a large issue), then opens
// c on the worker goroutine and swaps to the real Reader view on
// success, or back to the Library with an error dialog on failure.
// landOnLastPageIfRead, if true and c is already marked read, jumps to
// c's true last page instead of resuming its last position (see
// onOpenComic/onSkipComic, its two callers). Sets the OS window's title
// bar to the issue being read (windowTitleForComic) -- backToLibrary
// resets it back to appTitle.
func (a *application) openComicInReader(c yacreader.Comic, landOnLastPageIfRead bool) {
	// a.libraryView still shows c's folder (not swapped out until the
	// loading screen below), so cachedItems is current -- computed up
	// front since it doesn't depend on the async open below. Also doubles
	// as the skip buttons' enabled-state signal (hasPrevious/hasNext).
	prev, hasPrevious := a.libraryView.NeighboringComic(c.Hash, false)
	next, hasNext := a.libraryView.NeighboringComic(c.Hash, true)
	var prevCoverPath, nextCoverPath string
	if hasPrevious {
		prevCoverPath = a.state.CoverPath(prev.Hash)
	}
	if hasNext {
		nextCoverPath = a.state.CoverPath(next.Hash)
	}
	title := issueDisplayName(c)
	coverPath := a.state.CoverPath(c.Hash)
	mangaFolder, mangaHashes := a.libraryView.CurrentFolderComics()
	var mangaMode bool
	var mangaErr error

	capW, capH := a.readerDisplayCap(title, c.FileName)

	a.comicOpening = true
	loading := reader.NewLoading(title, coverPath, a.win, a.cfg.ReaderBackgroundBlack, fyne.Do)
	a.win.SetContent(loading.CanvasObject())
	a.readerView = nil
	applyTitleBarDarkMode(a.cfg.ReaderBackgroundBlack)

	a.worker.Submit(func() (any, error) {
		a.state.SetDisplayCap(capW, capH)
		img, err := a.state.OpenComic(c)
		if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
			return nil, err
		}
		mangaMode, mangaErr = a.state.MangaMode(c.Hash, mangaFolder)
		if landOnLastPageIfRead && c.Read && a.state.CurrentPage() != a.state.PageCount()-1 {
			img, err = a.state.SetCurrentPage(a.state.PageCount() - 1)
			if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
				return nil, err
			}
		}
		return img, err
	}, func(result any, err error) {
		fyne.Do(func() {
			defer a.openSettled()
			loading.Stop()
			if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
				a.backToLibrary()
				dialog.ShowError(err, a.win)
				return
			}
			firstPage, _ := result.(image.Image)
			a.currentComic = c
			view := reader.New(a.win, a.worker, a.state, reader.Options{
				Title:                        title,
				CoverPath:                    coverPath,
				FirstPage:                    firstPage,
				FirstPageFailed:              errors.Is(err, comic.ErrPageLoadFailed),
				Read:                         c.Read,
				OnBack:                       a.backToLibrary,
				BackgroundBlack:              a.cfg.ReaderBackgroundBlack,
				OnBackgroundColorChanged:     a.onReaderBackgroundColorChanged,
				PageMode:                     reader.PageModeFor(reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode), title, c.FileName),
				OnPageDisplayModeChanged:     a.onReaderPageDisplayModeChanged,
				FitMode:                      reader.FitMode(a.cfg.ReaderFitMode),
				OnFitModeChanged:             a.onReaderFitModeChanged,
				ContinuousWidth:              reader.ContinuousWidth(a.cfg.ReaderContinuousWidth),
				OnContinuousWidthChanged:     a.onReaderContinuousWidthChanged,
				AutoDetectSpreads:            a.cfg.ReaderSpreadAutoDetect,
				OnSpreadAutoDetectChanged:    a.onReaderSpreadAutoDetectChanged,
				DetectBorders:                a.cfg.ReaderDetectBorders,
				OnDetectBordersChanged:       a.onReaderDetectBordersChanged,
				BorderSensitive:              a.cfg.ReaderBorderDetectionSensitive,
				OnBorderSensitivityChanged:   a.onReaderBorderSensitivityChanged,
				ShowProgressRing:             a.cfg.ReaderShowProgressRing,
				OnShowProgressRingChanged:    a.onReaderShowProgressRingChanged,
				ShowPageNumber:               a.cfg.ReaderShowPageNumber,
				OnShowPageNumberChanged:      a.onReaderShowPageNumberChanged,
				ContinueToNextIssue:          a.cfg.ReaderContinueToNextIssue,
				OnContinueToNextIssueChanged: a.onReaderContinueToNextIssueChanged,
				MangaMode:                    mangaMode,
				OnMangaModeChanged:           a.mangaModeSaver(c.Hash, mangaFolder, mangaHashes),
				HasPreviousComic:             hasPrevious,
				HasNextComic:                 hasNext,
				PreviousCoverPath:            prevCoverPath,
				NextCoverPath:                nextCoverPath,
				OnSkipPrevious:               func() { a.onSkipComic(false) },
				OnSkipNext:                   func() { a.onSkipComic(true) },
				OnToggleFullScreen:           a.toggleFullScreen,
				OnSetCursorVisible:           setSystemCursorVisible,
			})
			a.win.SetContent(view.CanvasObject())
			a.readerView = view
			a.win.SetTitle(windowTitleForComic(c))
			applyTitleBarDarkMode(a.cfg.ReaderBackgroundBlack)
			if mangaErr != nil {
				dialog.ShowError(mangaErr, a.win)
			}
		})
	})
}

// readerDisplayCap is the decode cap the Reader will push once laid out,
// computed from the window size up front so a comic's first pages decode
// at it rather than uncapped (PDF pages would otherwise render twice).
// names are passed to reader.PageModeFor, as for the Reader's PageMode.
func (a *application) readerDisplayCap(names ...string) (w, h int) {
	mode := reader.PageModeFor(reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode), names...)
	return reader.DisplayCapFor(a.win.Canvas().Size(), mode, reader.FitMode(a.cfg.ReaderFitMode), reader.ContinuousWidth(a.cfg.ReaderContinuousWidth))
}

// onOpenUnindexedComic is library.Options.OnOpenUnindexedComic's handler --
// tapping a tile for a comic engine/localscan found that library.ydb
// hasn't indexed yet. Deliberately simpler than openComicInReader (and
// not split into two functions the way onOpenComic/openComicInReader
// are): no c.Read/landOnLastPageIfRead handling (nothing to read from),
// no NeighboringComic-based skip-to-next/previous-comic wiring (there's
// no yacreader.Comic list an unindexed file belongs to) -- so there's no
// second caller needing a shared helper with varying behavior. Reading
// preferences (background color, page mode, spread/border detection,
// etc.) still come from a.cfg like any other comic.
func (a *application) onOpenUnindexedComic(folderPath, fileName, hash string) {
	_, mangaHashes := a.libraryView.CurrentFolderComics()
	a.openStandalone(stripKnownExtension(fileName), folderPath, mangaHashes, false, func() (image.Image, string, error) {
		img, err := a.state.OpenUnindexedComic(folderPath, fileName, hash)
		return img, hash, err
	})
}

// openStandalone opens a comic with no yacreader.Comic behind it
// (unindexed or external): open runs on the worker and returns the first
// page and the comic's hash. mangaFolder/mangaHashes feed the manga
// setting; comicOnly limits it to comic scope (no folder to apply to).
func (a *application) openStandalone(title, mangaFolder string, mangaHashes []string, comicOnly bool, open func() (image.Image, string, error)) {
	var hash string
	var mangaMode bool
	var mangaErr error

	capW, capH := a.readerDisplayCap(title)

	a.comicOpening = true
	loading := reader.NewLoading(title, "", a.win, a.cfg.ReaderBackgroundBlack, fyne.Do)
	a.win.SetContent(loading.CanvasObject())
	a.readerView = nil
	applyTitleBarDarkMode(a.cfg.ReaderBackgroundBlack)

	a.worker.Submit(func() (any, error) {
		a.state.SetDisplayCap(capW, capH)
		img, h, err := open()
		if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
			return nil, err
		}
		hash = h
		mangaMode, mangaErr = a.state.MangaMode(hash, mangaFolder)
		return img, err
	}, func(result any, err error) {
		fyne.Do(func() {
			defer a.openSettled()
			loading.Stop()
			if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
				a.backToLibrary()
				dialog.ShowError(err, a.win)
				return
			}
			firstPage, _ := result.(image.Image)
			// Clears whatever real comic was previously open -- there's no
			// yacreader.Comic for an unindexed file to hold here, and a
			// stale value would otherwise sit unnoticed until something
			// reads a.currentComic.Hash (currently nothing does while this
			// comic is open: OnSkipPrevious/OnSkipNext are left unset below
			// since Has{Previous,Next}Comic are both false).
			a.currentComic = yacreader.Comic{}
			view := reader.New(a.win, a.worker, a.state, reader.Options{
				Title:                        title,
				CoverPath:                    "",
				FirstPage:                    firstPage,
				FirstPageFailed:              errors.Is(err, comic.ErrPageLoadFailed),
				Read:                         false,
				OnBack:                       a.backToLibrary,
				BackgroundBlack:              a.cfg.ReaderBackgroundBlack,
				OnBackgroundColorChanged:     a.onReaderBackgroundColorChanged,
				PageMode:                     reader.PageModeFor(reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode), title),
				OnPageDisplayModeChanged:     a.onReaderPageDisplayModeChanged,
				FitMode:                      reader.FitMode(a.cfg.ReaderFitMode),
				OnFitModeChanged:             a.onReaderFitModeChanged,
				ContinuousWidth:              reader.ContinuousWidth(a.cfg.ReaderContinuousWidth),
				OnContinuousWidthChanged:     a.onReaderContinuousWidthChanged,
				AutoDetectSpreads:            a.cfg.ReaderSpreadAutoDetect,
				OnSpreadAutoDetectChanged:    a.onReaderSpreadAutoDetectChanged,
				DetectBorders:                a.cfg.ReaderDetectBorders,
				OnDetectBordersChanged:       a.onReaderDetectBordersChanged,
				BorderSensitive:              a.cfg.ReaderBorderDetectionSensitive,
				OnBorderSensitivityChanged:   a.onReaderBorderSensitivityChanged,
				ShowProgressRing:             a.cfg.ReaderShowProgressRing,
				OnShowProgressRingChanged:    a.onReaderShowProgressRingChanged,
				ShowPageNumber:               a.cfg.ReaderShowPageNumber,
				OnShowPageNumberChanged:      a.onReaderShowPageNumberChanged,
				ContinueToNextIssue:          a.cfg.ReaderContinueToNextIssue,
				OnContinueToNextIssueChanged: a.onReaderContinueToNextIssueChanged,
				MangaMode:                    mangaMode,
				OnMangaModeChanged:           a.mangaModeSaver(hash, mangaFolder, mangaHashes),
				MangaComicOnly:               comicOnly,
				HasPreviousComic:             false,
				HasNextComic:                 false,
				OnToggleFullScreen:           a.toggleFullScreen,
				OnSetCursorVisible:           setSystemCursorVisible,
			})
			a.win.SetContent(view.CanvasObject())
			a.readerView = view
			a.win.SetTitle(title + " - " + appTitle)
			applyTitleBarDarkMode(a.cfg.ReaderBackgroundBlack)
			if mangaErr != nil {
				dialog.ShowError(mangaErr, a.win)
			}
		})
	})
}

// issueDisplayName returns c's display name: IssueName (extension
// stripped) plus " - Title" when metadata has one. Shared by
// windowTitleForComic (OS title bar) and onOpenComic (the Reader's
// cover/title panel), so both always agree on the same issue name.
func issueDisplayName(c yacreader.Comic) string {
	name := stripKnownExtension(c.IssueName())
	switch {
	case name == "":
		return c.Title
	case c.Title != "":
		return name + " - " + c.Title
	}
	return name
}

// windowTitleForComic returns the OS title bar text to show while c is
// open in the Reader: issueDisplayName(c), always suffixed with
// " - "+appTitle so the taskbar/alt-tab entry still reads as this app,
// not just the issue name.
func windowTitleForComic(c yacreader.Comic) string {
	return issueDisplayName(c) + " - " + appTitle
}

// stripKnownExtension removes a trailing ".cbz"/".cbr"/".cb7"/".cbt"/".pdf" (case-insensitive)
// from name, if present -- the archive extensions this app's Engine
// recognizes (see engine/archive). A no-op for names with any other or
// no extension. Deliberately duplicated from internal/library's
// identically-named, unexported helper rather than shared across the
// package boundary.
func stripKnownExtension(name string) string {
	for _, ext := range []string{".cbz", ".cbr", ".cb7", ".cbt", ".pdf"} {
		if len(name) > len(ext) && strings.EqualFold(name[len(name)-len(ext):], ext) {
			return name[:len(name)-len(ext)]
		}
	}
	return name
}

// onReaderBackgroundColorChanged persists a Reading Settings background-
// color change (see internal/reader.View's onBackgroundColorChanged
// param). Updates background and titlebar color immediately.
func (a *application) onReaderBackgroundColorChanged(black bool) {
	a.cfg.ReaderBackgroundBlack = black
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
	applyTitleBarDarkMode(black)
}

// onReaderPageDisplayModeChanged persists the pages-per-screen dropdown's
// selection (see internal/reader.View's onPageDisplayModeChanged param)
// -- called immediately as the dropdown selection changes, matching
// onReaderBackgroundColorChanged's apply-immediately behavior.
func (a *application) onReaderPageDisplayModeChanged(mode reader.PageDisplayMode) {
	a.cfg.ReaderPageDisplayMode = int(mode)
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

// onReaderFitModeChanged persists the fit dropdown's selection.
func (a *application) onReaderFitModeChanged(fit reader.FitMode) {
	a.cfg.ReaderFitMode = int(fit)
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

// onReaderContinuousWidthChanged persists the continuous width dropdown.
func (a *application) onReaderContinuousWidthChanged(width reader.ContinuousWidth) {
	a.cfg.ReaderContinuousWidth = int(width)
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

// onReaderSpreadAutoDetectChanged persists the Reading Settings
// "Auto-detect double-page spreads" checkbox (see internal/reader.View's
// onSpreadAutoDetectChanged param) -- called immediately as it's
// flipped, matching onReaderBackgroundColorChanged/
// onReaderPageDisplayModeChanged's apply-immediately behavior.
func (a *application) onReaderSpreadAutoDetectChanged(auto bool) {
	a.cfg.ReaderSpreadAutoDetect = auto
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

// onReaderDetectBordersChanged persists the Reading Settings "Detect
// page borders" checkbox (see internal/reader.View's
// onDetectBordersChanged param) -- called immediately as it's flipped,
// matching onReaderSpreadAutoDetectChanged's apply-immediately pattern.
func (a *application) onReaderDetectBordersChanged(detect bool) {
	a.cfg.ReaderDetectBorders = detect
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

// onReaderBorderSensitivityChanged persists the Reading Settings
// "Border sensitivity" Standard/Sensitive toggle (see
// internal/reader.View's onBorderSensitivityChanged param) -- called
// immediately as it's flipped, matching
// onReaderDetectBordersChanged's apply-immediately pattern.
func (a *application) onReaderBorderSensitivityChanged(sensitive bool) {
	a.cfg.ReaderBorderDetectionSensitive = sensitive
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

func (a *application) onReaderShowProgressRingChanged(show bool) {
	a.cfg.ReaderShowProgressRing = show
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

func (a *application) onReaderShowPageNumberChanged(show bool) {
	a.cfg.ReaderShowPageNumber = show
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

func (a *application) onReaderContinueToNextIssueChanged(continueToNext bool) {
	a.cfg.ReaderContinueToNextIssue = continueToNext
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

// mangaModeSaver persists a Reader manga-mode choice on the worker.
// folderHashes are the folder's comics, whose per-comic overrides a
// folder-scope choice clears.
func (a *application) mangaModeSaver(hash, folderPath string, folderHashes []string) func(bool, reader.MangaScope) {
	return func(on bool, scope reader.MangaScope) {
		a.worker.Submit(func() (any, error) {
			if scope == reader.MangaScopeFolder {
				return nil, a.state.SetFolderMangaMode(folderPath, on, folderHashes)
			}
			return nil, a.state.SetComicMangaMode(hash, on)
		}, func(_ any, err error) {
			if err != nil {
				fyne.Do(func() { dialog.ShowError(err, a.win) })
			}
		})
	}
}

// backToLibrary swaps window content back to the retained *library.View
// -- reused rather than rebuilt, so it's still showing the same folder at
// the same breadcrumb depth the user left it at. Always called from
// inside a fyne.Do (see reader.View.back), so no marshaling needed here.
// Refresh() re-fetches that folder's comics before showing it again --
// without this, the comic just read would still show its pre-read
// CurrentPage/Read, and reopening it would feed that stale value back
// into comic.Open, overwriting the resume position the checkpoint on
// close just correctly persisted (see library.View.Refresh's doc
// comment for the full mechanism).
func (a *application) backToLibrary() {
	a.libraryView.Refresh()
	a.win.SetContent(a.libraryView.CanvasObject())
	a.readerView = nil
	a.win.SetTitle(appTitle)
	applyTitleBarDarkMode(a.cfg.LibraryBlackBackground)
}

// toggleFullScreen is the Reader and Library views' shared F-key handler
// (passed into reader.New/library.New as onToggleFullScreen), wrapping
// win.SetFullScreen instead of either view calling it directly. Confirmed
// via diagnostic logging (entering the Reader's fullscreen, going back to
// the Library while still fullscreen, then exiting fullscreen from
// there): Fyne's own glfw driver restores an exited fullscreen window to
// the fullscreen monitor's own dimensions, not the size the window had
// before entering fullscreen -- it tracks that "size to restore to" in an
// internal field this app has no access to, and that field doesn't
// survive intact across the trip. windowSizeAndMaximized already exists
// for exactly this "get the window's true normal size, independent of
// Fyne's own internal tracking" need (used at close time to persist the
// right size regardless of current maximize state); capturing it here
// before going fullscreen and reapplying it via setNormalPlacement after
// Fyne turns fullscreen back off sidesteps Fyne's unreliable internal
// state entirely rather than depending on it.
func (a *application) toggleFullScreen() {
	if a.win.FullScreen() {
		a.win.SetFullScreen(false)
		if handle, ok := findOwnWindow(); ok {
			setNormalPlacement(handle, a.fsWidth, a.fsHeight, a.fsMaximized)
		} else {
			a.win.Resize(fyne.NewSize(float32(a.fsWidth), float32(a.fsHeight)))
		}
		return
	}
	a.fsWidth, a.fsHeight, a.fsMaximized = windowSizeAndMaximized(a.win)
	a.win.SetFullScreen(true)
	// SetFullScreen leaves the window WS_EX_TOPMOST with no way back off
	// it via Alt+Tab -- see clearAlwaysOnTop's doc comment
	// (windowplacement_windows.go) for the full mechanism. Safe to call
	// synchronously right here: SetFullScreen above already ran on this
	// same goroutine (async.EnsureMain runs inline when already on the
	// main goroutine, which key handlers like this one are), so the
	// native fullscreen transition -- and the topmost flag it sets --
	// has already happened by the time this line runs.
	if handle, ok := findOwnWindow(); ok {
		clearAlwaysOnTop(handle)
	}
}

// version is set by scripts\build-gui.ps1 -Version (release builds).
var version = "dev"

func main() {
	// The Reader's decode-ahead page cache (engine/comic.Session) does
	// bursty, large (tens of MB each) transient allocations -- one per
	// prefetched page, mostly progressive-JPEG decode scratch space that's
	// garbage again almost immediately after decodeArchivePage returns.
	// Go's default GC pacing (GOGC=100, collect once the live heap
	// roughly doubles) doesn't suit that pattern: confirmed via pprof that
	// a heap snapshot showing 300M+MB in use dropped to ~150MB after a
	// forced GC, meaning most of it was uncollected garbage, not actually
	// live cache. SetMemoryLimit makes the GC work proactively as
	// resident memory approaches the cap instead of waiting for the
	// GOGC=100 threshold, without changing the cache's own size/behavior.
	debug.SetMemoryLimit(400 << 20) // 400MB

	// A file to open (Explorer double-click passes it as the only arg).
	// If another instance is running, hand it over and exit.
	var openArg string
	if len(os.Args) > 1 {
		openArg, _ = filepath.Abs(os.Args[1])
	}
	instance, forwarded := acquireInstance(openArg)
	if forwarded {
		return
	}
	go registerFileTypes()

	// A unique ID is required for Fyne's own Preferences API, which the
	// folder-picker dialog (firstrun.PickLibrary) uses internally to
	// remember its last-visited folder and view layout -- without one,
	// Fyne logs "Preferences API requires a unique ID" the first time
	// that dialog is shown and falls back to a fresh, non-persistent ID
	// every run. "longbox-reader" matches the app-identity string
	// internal/config already uses as this app's own config folder name;
	// Fyne stores its preferences under a separate %AppData%/fyne/<ID>
	// subtree, so there's no overlap with internal/config's own file.
	fyneApp := app.NewWithID("longbox-reader")
	fyneApp.SetIcon(appIcon)
	win := fyneApp.NewWindow(appTitle)
	win.SetIcon(appIcon)

	// Fyne windows reserve theme.Padding() around their content by
	// default, showing the canvas's own background color (light grey/
	// white in the default theme). Disabling it here (rather
	// than toggling per view) applies to both the Library and Reader
	// views, since they share this one window across SetContent calls.
	win.SetPadded(false)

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
		quit:       fyneApp.Quit,
	}

	if cfg.WindowWidth > 0 && cfg.WindowHeight > 0 {
		win.Resize(fyne.NewSize(float32(cfg.WindowWidth), float32(cfg.WindowHeight)))
	} else {
		win.Resize(fyne.NewSize(1024, 768))
	}

	// Fyne's desktop driver reports window focus changes as
	// foreground/background lifecycle events.
	fyneApp.Lifecycle().SetOnExitedForeground(func() {
		if a.readerView != nil {
			a.readerView.WindowFocusLost()
		}
	})
	fyneApp.Lifecycle().SetOnEnteredForeground(func() {
		if a.readerView != nil {
			a.readerView.WindowFocusGained()
		}
	})

	win.SetOnClosed(func() {
		// Skip recording anything while fullscreen (the Reader's F
		// toggle) -- there's no visible close button in that state, but
		// Alt+F4 (or similar) can still trigger this, and closing while
		// genuinely fullscreen would otherwise persist full-monitor
		// dimensions as the normal windowed size. This is a separate,
		// unrelated window state from OS-level maximize, handled below.
		if !win.FullScreen() {
			w, h, maximized := windowSizeAndMaximized(win)
			a.cfg.WindowWidth = w
			a.cfg.WindowHeight = h
			a.cfg.WindowMaximized = maximized
		}
		config.Save(a.configPath, a.cfg)
		a.worker.Close()
		if a.state != nil {
			a.state.Close()
		}
	})

	// Show (and, if remembered, maximize) the window before loading any
	// library content -- opening a folder with a lot of comics can keep
	// the main thread busy for a second or more dispatching cover-image
	// UI updates (fyne.Do calls from the worker's async grid load), and
	// if the maximize hasn't been fully applied before that starts, its
	// visual effect visibly lags behind: the window opens at its normal
	// size, sits there while the grid populates, then jumps to maximized
	// only once that backlog clears. Doing the maximize first, and
	// synchronously on this goroutine rather than a spawned one, avoids
	// both problems: restoreMaximized calls the native ShowWindow API
	// against a window GLFW owns on this same OS thread (calling it
	// cross-thread risks the OS deferring its effect regardless of
	// timing), and finishes before openLibrary/openSettings ever submits
	// the first bit of async content-loading work.
	win.Show()
	if cfg.WindowMaximized {
		// win.Resize above already set the window to its remembered
		// normal (non-maximized) size; maximizing it now, on top of
		// that, is what makes the OS record that size as what the title
		// bar's Restore button should return to.
		restoreMaximized()
	}

	if lib, ok := cfg.ActiveLibrary(); ok {
		a.openLibrary(lib.Dir, lib.Name)
	} else {
		// New install, never configured before: default "Hide file
		// extensions" to on, unlike every other setting here (which
		// defaults to Go's bool zero value, false). An existing user
		// upgrading from a version without this field keeps whatever
		// their config.json already has (its absence there also reads as
		// false) -- len(cfg.Libraries) > 0 for them skips this branch
		// entirely, going straight to openLibrary above instead.
		a.cfg.HideFileExtensions = true
		a.cfg.ReaderSpreadAutoDetect = true
		a.cfg.ReaderShowProgressRing = true
		a.cfg.ReaderShowPageNumber = true
		a.cfg.ReaderContinueToNextIssue = true
		a.cfg.LibraryBlackBackground = true
		a.cfg.ReaderBackgroundBlack = true
		a.openSettings()
	}

	// Redundant with openLibrary's own call for the already-configured
	// branch above (harmless -- same value, applied twice); it's the
	// only titlebar call at all for the brand new install branch, which
	// never reaches openLibrary.
	applyTitleBarDarkMode(a.cfg.LibraryBlackBackground)

	if openArg != "" {
		a.requestOpenFile(openArg)
	}
	if instance != nil {
		instance.Serve(func(path string) {
			fyne.Do(func() {
				a.focusWindow()
				if path != "" {
					a.requestOpenFile(path)
				}
			})
		})
	}

	startDebugServer(a) // no-op unless built with -tags debugserver
	fyneApp.Run()
	if instance != nil {
		instance.Close() // not in SetOnClosed: a.quit (fyneApp.Quit) may skip it
	}
}

// acquireInstance claims single-instance ownership, or forwards arg to the
// running owner (forwarded true -- the caller exits). Any failure just
// runs this process normally, without a server.
func acquireInstance(arg string) (srv *singleinstance.Server, forwarded bool) {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return nil, false
	}
	sock := filepath.Join(cacheDir, "longbox-reader", "instance.sock")
	srv, forwarded, err = singleinstance.Acquire(`Local\LongboxReader`, sock, arg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "single instance:", err)
		return nil, false
	}
	return srv, forwarded
}

// windowSizeAndMaximized returns the size to persist -- preferring the
// OS's own remembered normal/restored size (via a native lookup, see
// nativeWindowHandle in windowplacement.go) over win.Canvas().Size(),
// since only the native lookup can tell the two apart from a window
// that's currently OS-maximized -- and whether it's currently maximized.
// Falls back to win.Canvas().Size() and maximized=false wherever no
// native implementation exists (e.g. non-Windows).
func windowSizeAndMaximized(win fyne.Window) (width, height int, maximized bool) {
	if handle, ok := findOwnWindow(); ok {
		if w, h, ok := normalSize(handle); ok {
			return w, h, windowIsMaximized(handle)
		}
	}
	size := win.Canvas().Size()
	return int(size.Width), int(size.Height), false
}

// restoreMaximized waits for this process's native window handle (see
// waitForOwnWindow) then maximizes it. Deliberately not spawned as its
// own goroutine: ShowWindow is a native call against a window owned by
// this thread, and calling it cross-thread risks the OS deferring its
// effect (see main's call site for the fuller reasoning). Best-effort:
// if the handle never turns up, the window just stays at whatever size
// win.Resize already set it to.
func restoreMaximized() {
	if handle, ok := waitForOwnWindow(); ok {
		maximizeWindow(handle)
	}
}

// applyTitleBarDarkMode sets the OS window's title bar to dark or light
// chrome -- black background means dark title bar, white means light.
// Tied to whichever view is currently showing's own background-color
// preference (LibraryBlackBackground or ReaderBackgroundBlack), not a
// single global setting -- every call site that switches which view is
// showing, or changes that view's own background color live, is
// responsible for calling this with the right one.
func applyTitleBarDarkMode(dark bool) {
	if handle, ok := waitForOwnWindow(); ok {
		setTitleBarDarkMode(handle, dark)
	}
}
