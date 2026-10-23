package main

import (
	"image"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/openpath"
)

// requestOpenFile opens path (from the command line or a forwarded
// launch) once nothing else is in the way. One pending slot, latest wins
// -- a multi-select "Open" in Explorer sends one path per process.
func (a *application) requestOpenFile(path string) {
	a.pendingFile = path
	a.drainOpenFile()
}

// drainOpenFile starts the pending open unless one is already running, a
// comic is mid-open, Settings is up, or no library is open yet (first
// run). Each of those re-calls this when it clears.
func (a *application) drainOpenFile() {
	if a.pendingFile == "" || a.fileOpenBusy || a.comicOpening || a.settingsOpen || a.state == nil {
		return
	}
	path := a.pendingFile
	a.pendingFile = ""
	a.fileOpenBusy = true
	done := func() {
		a.fileOpenBusy = false
		a.drainOpenFile()
	}
	a.closeReaderThen(func() { a.routeFile(path, done) })
}

// closeReaderThen closes the open comic, if any, through the Reader's
// real back path (checkpoint runs), then runs then with the Library showing.
func (a *application) closeReaderThen(then func()) {
	if a.readerView == nil {
		then()
		return
	}
	a.readerView.CloseThen(func() {
		a.backToLibrary()
		then()
	})
}

// routeFile opens path inside whichever configured library contains it
// (switching to that library first), or standalone if none does. done
// runs once the open has been handed off (or failed).
func (a *application) routeFile(path string, done func()) {
	loc, ok := openpath.Classify(a.cfg.Libraries, path)
	if !ok {
		a.openExternalFile(path)
		done()
		return
	}
	lib := a.cfg.Libraries[loc.Library]
	if lib.Dir != a.activeLibraryDir() {
		a.cfg.LastFolderPath = ""
		if !a.openLibrary(lib.Dir, lib.Name) {
			done()
			return
		}
	}

	type lookup struct {
		c      yacreader.Comic
		folder string
		found  bool
	}
	state := a.state
	a.worker.Submit(func() (any, error) {
		c, folder, found, err := state.FindComicInFolder(loc.FolderPath, loc.FileName)
		return lookup{c, folder, found}, err
	}, func(result any, err error) {
		fyne.Do(func() {
			if err != nil {
				dialog.ShowError(err, a.win)
				done()
				return
			}
			r := result.(lookup)
			folder := loc.FolderPath
			if r.found {
				folder = r.folder
			}
			a.libraryView.NavigateToPathThen(folder, func(navigated bool) {
				switch {
				case !navigated:
					// e.g. a folder YACReaderLibrary hasn't indexed yet
					a.openExternalFile(path)
				case r.found:
					a.openComicInReader(r.c, false)
				default:
					a.openUnindexedFile(folder, loc.FileName, path)
				}
				done()
			})
		})
	})
}

// openUnindexedFile opens a not-yet-indexed comic in the Library's
// current folder, hashing it first (off the UI goroutine).
func (a *application) openUnindexedFile(folderPath, fileName, path string) {
	a.comicOpening = true
	a.worker.Submit(func() (any, error) {
		return yacreader.ComputeHash(path)
	}, func(result any, err error) {
		fyne.Do(func() {
			a.comicOpening = false
			if err != nil {
				dialog.ShowError(err, a.win)
				a.drainOpenFile()
				return
			}
			a.onOpenUnindexedComic(folderPath, fileName, result.(string))
		})
	})
}

// openExternalFile opens a comic by absolute path with local-only
// progress -- outside every library, or a library folder the Library
// view couldn't navigate to. Manga mode is comic-scope only.
func (a *application) openExternalFile(path string) {
	a.openStandalone(stripKnownExtension(filepath.Base(path)), "", nil, true, func() (image.Image, string, error) {
		hash, err := yacreader.ComputeHash(path)
		if err != nil {
			return nil, "", err
		}
		img, err := a.state.OpenExternalComic(path, hash)
		return img, hash, err
	})
}

// openSettled is every open path's completion: lets a queued file go.
func (a *application) openSettled() {
	a.comicOpening = false
	a.drainOpenFile()
}

// focusWindow brings the window forward for a forwarded launch.
func (a *application) focusWindow() {
	a.win.RequestFocus()
	if handle, ok := findOwnWindow(); ok {
		bringToFront(handle)
	}
}
