//go:build debugserver

// Debug-only HTTP endpoints for measuring and driving the running app
// without keystrokes. Compiled in only with the debugserver build tag
// (scripts\build-gui.ps1 -Debug); see debugserver_off.go for the release stub and
// CLAUDE.md's "Debug server" section for the scripts that use it.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	_ "net/http/pprof" // registers /debug/pprof/* on http.DefaultServeMux
	"sort"
	"strconv"

	"fyne.io/fyne/v2"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/reader"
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
	// /next, /prev, /page?n= (0-based) turn pages through the Reader's real
	// navigation. Fire-and-forget: poll /state's page for the turn to land
	// (debug-page.ps1 does). /next past the last page continues to the
	// next issue when that setting is on, like a key press would.
	http.HandleFunc("/next", a.debugReader(func(v *reader.View) { v.DebugNext() }))
	http.HandleFunc("/prev", a.debugReader(func(v *reader.View) { v.DebugPrev() }))
	http.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.URL.Query().Get("n"))
		if err != nil || n < 0 {
			http.Error(w, "need ?n=<0-based page>", http.StatusBadRequest)
			return
		}
		a.debugReader(func(v *reader.View) { v.DebugSeek(n) })(w, r)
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

// debugReader wraps fn as a handler running on the UI goroutine against
// the open Reader; 409 if no comic is open.
func (a *application) debugReader(fn func(*reader.View)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var open bool
		fyne.DoAndWait(func() {
			if a.readerView != nil {
				open = true
				fn(a.readerView)
			}
		})
		if !open {
			http.Error(w, "no comic open", http.StatusConflict)
		}
	}
}

// debugState reports which view is showing, the window title, the
// Library's current folder, and the open comic's hash and page (0-based).
func (a *application) debugState(w http.ResponseWriter, r *http.Request) {
	var st struct {
		View          string `json:"view"`
		Title         string `json:"title"`
		LibraryFolder string `json:"libraryFolder"`
		ComicHash     string `json:"comicHash"`
		Page          int    `json:"page"`
		PageCount     int    `json:"pageCount"`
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
	if st.View == "reader" {
		// Session is worker-owned; a close racing this read is tolerated.
		_, _ = a.onWorker(func() (any, error) {
			if a.state.HasOpenComic() {
				st.Page, st.PageCount = a.state.CurrentPage(), a.state.PageCount()
			}
			return nil, nil
		})
	}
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
