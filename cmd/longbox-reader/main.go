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
