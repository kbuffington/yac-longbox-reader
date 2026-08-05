// Package reader implements the Fyne UI's comic-reading screen: a
// full-window page image with left/right click zones, arrow-key/spacebar
// navigation (plus Home/End to jump straight to the first/last page), a
// title bar (back arrow, comic title -- always visible except in
// fullscreen), and a bottom progress bar (current page, a draggable
// slider, total pages) that fades in when Up is pressed and auto-hides
// after progressBarHideDelay, independent of fullscreen/windowed mode.
package reader

import (
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/engineworker"
)

// progressBarHideDelay is how long the progress bar stays visible after
// the mouse last moved over the page area before it auto-hides. A var,
// not a const, so tests can shrink it instead of actually waiting 3 real
// seconds. Unlike the title bar (back arrow, comic title -- visible
// except in fullscreen, see toggleFullScreen/exitFullScreen), this
// fade/auto-hide behavior applies regardless of fullscreen or windowed
// mode.
var progressBarHideDelay = 3 * time.Second

// Engine is the subset of *enginestate.State the Reader view needs.
// Opening the comic (enginestate.State.OpenComic) happens before a View
// is constructed -- see New's firstPage parameter -- so that a failure to
// open never causes a Reader screen to be shown at all; the caller just
// stays on the Library view and reports the error there. Declared here
// rather than importing enginestate directly, matching internal/library's
// Engine interface for the same reason.
type Engine interface {
	NextPage() ([]byte, error)
	PrevPage() ([]byte, error)
	SetCurrentPage(i int) ([]byte, error)
	PageCount() int
	CurrentPage() int
	CloseComic() error
}

// View is the comic-reading screen.
type View struct {
	worker *engineworker.Worker
	state  Engine
	win    fyne.Window

	// dispatch marshals a closure that touches Fyne widgets onto the
	// correct goroutine -- same reasoning as internal/library.View's
	// identically-named field: fyne.Do in production, a channel-based
	// hand-off in tests (see view_test.go).
	dispatch func(func())
	onBack   func()

	busy bool // true while a page-turn/close request is in flight

	titleLabel           *widget.Label
	progressBar          *progressBar
	progressBarHideTimer *time.Timer
	pageImage            *canvas.Image
	titleBar             *fyne.Container
	container            *fyne.Container
}

// New builds a Reader view already showing firstPage (the comic's
// current page, already fetched by the caller via
// enginestate.State.OpenComic) for comic c. onBack is called once the
// comic has been closed (see back), so the caller can swap window
// content back to the Library view.
func New(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage []byte, onBack func()) *View {
	return newView(win, worker, state, c, firstPage, onBack, fyne.Do)
}

// newView is New's real constructor, taking dispatch explicitly so tests
// can install their channel-based dispatch -- same reasoning as
// internal/library's newView.
func newView(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage []byte, onBack func(), dispatch func(func())) *View {
	v := &View{worker: worker, state: state, win: win, dispatch: dispatch, onBack: onBack}

	backBtn := widget.NewButtonWithIcon("", theme.NavigateBackIcon(), v.back)
	v.titleLabel = widget.NewLabel(comicTitle(c))
	v.titleBar = container.NewBorder(nil, nil, backBtn, nil, v.titleLabel)

	v.progressBar = newProgressBar(state.PageCount(), v.seekPage)

	v.pageImage = canvas.NewImageFromResource(nil)
	v.pageImage.FillMode = canvas.ImageFillContain
	area := newPageArea(v.pageImage, v.prevPage, v.nextPage)

	// The progress bar floats over the page image instead of sharing its
	// Border with it: two full-size Stack layers, image below and a
	// bar-only overlay on top (last in a Stack renders/hit-tests on top --
	// see layout.NewStackLayout's doc comment and
	// internal/driver/util.go's FindObjectAtPositionMatching, both
	// confirmed directly). imageLayer alone controls the image's size
	// (only the title bar, via fullscreen, ever changes it); the overlay's
	// inner Border has only a bottom child, so it draws just the bar
	// pinned to the true bottom edge and leaves the rest transparent,
	// letting the image show through unaffected by the bar's visibility.
	imageLayer := container.NewBorder(v.titleBar, nil, nil, nil, area)
	progressOverlay := container.NewBorder(nil, v.progressBar, nil, nil)
	v.container = container.NewStack(imageLayer, progressOverlay)

	win.Canvas().SetOnTypedKey(v.typedKey)

	v.showPage(firstPage)
	v.resetProgressBarHideTimer()
	return v
}

func comicTitle(c yacreader.Comic) string {
	if c.Title != "" {
		return c.Title
	}
	return c.FileName
}

// CanvasObject returns the view's root canvas object, ready to set as a
// window's content.
func (v *View) CanvasObject() fyne.CanvasObject {
	return v.container
}

func (v *View) typedKey(e *fyne.KeyEvent) {
	switch e.Name {
	case fyne.KeyRight, fyne.KeySpace:
		v.nextPage()
	case fyne.KeyLeft:
		v.prevPage()
	case fyne.KeyHome:
		v.seekPage(0)
	case fyne.KeyEnd:
		v.seekPage(v.state.PageCount() - 1)
	case fyne.KeyUp:
		v.showProgressBar()
	case fyne.KeyF:
		v.toggleFullScreen()
	case fyne.KeyEscape:
		if v.win.FullScreen() {
			v.exitFullScreen()
		} else {
			v.back()
		}
	}
}

// toggleFullScreen/exitFullScreen are local window/UI state only (no
// Engine call, no worker round trip needed) -- fullscreen also hides the
// title bar (back arrow, comic title), per the design spec's "fullscreen
// ... hiding the title bar too". The progress bar is unaffected -- it
// has its own, separate fade/auto-hide behavior (see
// resetProgressBarHideTimer) that applies regardless of fullscreen.
// Border layout skips hidden children entirely, so the page image takes
// the full window once the title bar is hidden.
func (v *View) toggleFullScreen() {
	if v.win.FullScreen() {
		v.exitFullScreen()
		return
	}
	v.win.SetFullScreen(true)
	v.titleBar.Hide()
}

func (v *View) exitFullScreen() {
	v.win.SetFullScreen(false)
	v.titleBar.Show()
}

func (v *View) showPage(data []byte) {
	v.pageImage.Resource = fyne.NewStaticResource("page", data)
	v.pageImage.Refresh()
	v.progressBar.SetCurrentPage(v.state.CurrentPage())
}

// showProgressBar shows the progress bar and restarts its auto-hide
// countdown. Called directly from typedKey (KeyUp), which Fyne already
// dispatches on the UI goroutine, so no v.dispatch needed here -- only
// resetProgressBarHideTimer's own delayed callback (fired on its own
// goroutine by time.AfterFunc) needs that.
func (v *View) showProgressBar() {
	v.progressBar.Show()
	v.resetProgressBarHideTimer()
}

func (v *View) resetProgressBarHideTimer() {
	if v.progressBarHideTimer != nil {
		v.progressBarHideTimer.Stop()
	}
	v.progressBarHideTimer = time.AfterFunc(progressBarHideDelay, func() {
		v.dispatch(func() {
			v.progressBar.Hide()
		})
	})
}

// turnPage runs fetch (a call that returns a new current page's bytes --
// NextPage, PrevPage, or a specific SetCurrentPage target) on the worker
// goroutine and shows its result, guarded by busy so a second call before
// the first lands (e.g. a fast double-click, or a page turn racing a
// slider seek) is ignored rather than queued on top of it.
func (v *View) turnPage(fetch func() ([]byte, error)) {
	if v.busy {
		return
	}
	v.busy = true
	v.worker.Submit(func() (any, error) {
		return fetch()
	}, func(result any, err error) {
		v.dispatch(func() {
			v.busy = false
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			v.showPage(result.([]byte))
		})
	})
}

func (v *View) nextPage() { v.turnPage(v.state.NextPage) }
func (v *View) prevPage() { v.turnPage(v.state.PrevPage) }

// seekPage jumps straight to page (0-based): progressBar's onSeek
// callback, fired once a slider drag or tap completes (see
// progressbar.go), not on every intermediate position during a drag; also
// typedKey's Home/End handler (page 0 / v.state.PageCount()-1).
func (v *View) seekPage(page int) {
	v.turnPage(func() ([]byte, error) { return v.state.SetCurrentPage(page) })
}

// back closes the current comic and returns to the Library view.
// Clearing the key handler before the async close completes (rather than
// in the dispatched callback) means the Reader stops responding to
// navigation keys the instant Back is pressed, not after a round trip to
// the worker goroutine.
func (v *View) back() {
	v.win.Canvas().SetOnTypedKey(nil)
	if v.progressBarHideTimer != nil {
		v.progressBarHideTimer.Stop()
	}
	v.worker.Submit(func() (any, error) {
		return nil, v.state.CloseComic()
	}, func(_ any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
			}
			v.onBack()
		})
	})
}
