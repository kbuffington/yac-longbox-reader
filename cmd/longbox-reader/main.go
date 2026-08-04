package main

import (
	"fmt"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/dialog"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/config"
	"longbox-reader/internal/enginestate"
	"longbox-reader/internal/engineworker"
	"longbox-reader/internal/firstrun"
	"longbox-reader/internal/library"
	"longbox-reader/internal/reader"
)

type application struct {
	win         fyne.Window
	worker      *engineworker.Worker
	configPath  string
	cfg         config.Config
	state       *enginestate.State
	libraryView *library.View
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
	a.libraryView = library.New(a.win, a.worker, a.state, a.pickLibrary, a.onOpenComic, a.cfg.LastFolderPath, a.onFolderChanged)
	a.win.SetContent(a.libraryView.CanvasObject())
}

func (a *application) onFolderChanged(path string) {
	a.cfg.LastFolderPath = path
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}

func (a *application) pickLibrary() {
	firstrun.PickLibrary(a.win, a.openLibrary, func() {})
}

// onOpenComic opens c on the worker goroutine (archive I/O, potentially
// slow) and only switches to the Reader view once that succeeds -- a
// failure to open shows an error dialog and leaves the Library view
// showing, rather than switching to a Reader with nothing to display.
func (a *application) onOpenComic(c yacreader.Comic) {
	a.worker.Submit(func() (any, error) {
		return a.state.OpenComic(c)
	}, func(result any, err error) {
		fyne.Do(func() {
			if err != nil {
				dialog.ShowError(err, a.win)
				return
			}
			view := reader.New(a.win, a.worker, a.state, c, result.([]byte), a.backToLibrary)
			a.win.SetContent(view.CanvasObject())
		})
	})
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
}

func main() {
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
		// Skip recording the size while fullscreen (the Reader's F
		// toggle) -- otherwise closing fullscreen persists those
		// dimensions as the normal windowed size, so the next launch
		// (now windowed, title bar and all) opens oversized instead of
		// at whatever size the user actually had before going
		// fullscreen. Fyne has no cross-platform way to detect OS-level
		// maximize, so this only guards against our own FullScreen().
		if !win.FullScreen() {
			size := win.Canvas().Size()
			a.cfg.WindowWidth = int(size.Width)
			a.cfg.WindowHeight = int(size.Height)
		}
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
