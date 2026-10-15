//go:build debugserver

// Debug-only HTTP endpoints for measuring and driving the running app
// without keystrokes. Compiled in only with the debugserver build tag
// (build-gui.ps1 -Debug); see debugserver_off.go for the release stub and
// CLAUDE.md's "Debug server" section for the scripts that use it.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	_ "net/http/pprof" // registers /debug/pprof/* on http.DefaultServeMux
	"sort"

	"fyne.io/fyne/v2"

	"longbox-reader/engine/yacreader"
)

const debugServerAddr = "localhost:6061"

func startDebugServer(a *application) {
	http.HandleFunc("/state", a.debugState)
	http.HandleFunc("/folders", a.debugFolders)
	http.HandleFunc("/nav", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Query().Get("path")
		fyne.Do(func() {
			if a.libraryView != nil {
				a.libraryView.NavigateToPath(path)
			}
		})
	})
	http.HandleFunc("/scroll", func(w http.ResponseWriter, r *http.Request) {
		fyne.Do(func() {
			if a.libraryView != nil {
				a.libraryView.DebugScrollToBottom()
			}
		})
	})
	http.HandleFunc("/open", a.debugOpen)
	// /back closes the comic through the Reader's real back path (timers,
	// GIF goroutines, CloseComic) -- skipping it misleads measurements.
	http.HandleFunc("/back", func(w http.ResponseWriter, r *http.Request) {
		fyne.Do(func() {
			if a.readerView != nil {
				a.readerView.DebugBack()
			}
		})
	})
	go func() {
		fmt.Println("debug server on http://" + debugServerAddr)
		if err := http.ListenAndServe(debugServerAddr, nil); err != nil {
			fmt.Println("debug server:", err)
		}
	}()
}

// onWorker runs fn on the engine worker and waits for it -- a.state is
// only ever touched there.
func (a *application) onWorker(fn func() (any, error)) (any, error) {
	type result struct {
		v   any
		err error
	}
	done := make(chan result, 1)
	a.worker.Submit(fn, func(v any, err error) { done <- result{v, err} })
	r := <-done
	return r.v, r.err
}

// debugState reports which view is showing, the window title, the
// Library's current folder and the open comic's hash.
func (a *application) debugState(w http.ResponseWriter, r *http.Request) {
	var st struct {
		View          string `json:"view"`
		Title         string `json:"title"`
		LibraryFolder string `json:"libraryFolder"`
		ComicHash     string `json:"comicHash"`
	}
	fyne.DoAndWait(func() {
		st.View = "library"
		if a.readerView != nil {
			st.View = "reader"
			st.ComicHash = a.currentComic.Hash
		}
		st.Title = a.win.Title()
		if a.libraryView != nil {
			st.LibraryFolder, _ = a.libraryView.CurrentFolderComics()
		}
	})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(st)
}

// debugFolders lists the library-relative paths of every folder that
// directly contains comics, sorted -- the walk script's input.
func (a *application) debugFolders(w http.ResponseWriter, r *http.Request) {
	v, err := a.onWorker(func() (any, error) {
		folders, err := a.state.FolderTree()
		if err != nil {
			return nil, err
		}
		counts, err := a.state.FolderComicCounts()
		if err != nil {
			return nil, err
		}
		var paths []string
		for _, f := range folders {
			if counts[f.ID].Total > 0 {
				paths = append(paths, f.Path)
			}
		}
		sort.Strings(paths)
		return paths, nil
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// debugOpen opens the comic with ?hash= inside ?folder= (a library path)
// the same way tapping its tile does. Opening writes reading progress
// (last-opened time) back to the library -- use an already-read comic.
func (a *application) debugOpen(w http.ResponseWriter, r *http.Request) {
	folderPath, hash := r.URL.Query().Get("folder"), r.URL.Query().Get("hash")
	v, err := a.onWorker(func() (any, error) {
		folders, err := a.state.FolderTree()
		if err != nil {
			return nil, err
		}
		for _, f := range folders {
			if f.Path != folderPath {
				continue
			}
			comics, err := a.state.ComicsInFolder(f.ID)
			if err != nil {
				return nil, err
			}
			for _, c := range comics {
				if c.Hash == hash {
					return c, nil
				}
			}
		}
		return nil, fmt.Errorf("no comic %q in %q", hash, folderPath)
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	fyne.Do(func() { a.onOpenComic(v.(yacreader.Comic)) })
}
