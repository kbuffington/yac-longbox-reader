// Package reader implements the Fyne UI's comic-reading screen: a
// full-window page image with left/right click zones, arrow-key/spacebar
// navigation, a title bar (back arrow, comic title -- always visible
// except in fullscreen), and a page-count label that fades in on mouse
// movement and auto-hides after pageLabelHideDelay, independent of
// fullscreen/windowed mode.
package reader

import (
	"fmt"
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

// pageLabelHideDelay is how long the page-count label ("Page N of M")
// stays visible after the mouse last moved over the page area before it
// auto-hides. A var, not a const, so tests can shrink it instead of
// actually waiting 3 real seconds. Unlike the title bar (back arrow,
// comic title -- visible except in fullscreen, see
// toggleFullScreen/exitFullScreen), this fade/auto-hide behavior applies
// regardless of fullscreen or windowed mode.
var pageLabelHideDelay = 3 * time.Second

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

	titleLabel         *widget.Label
	pageLabel          *widget.Label
	pageLabelHideTimer *time.Timer
	pageImage          *canvas.Image
	titleBar           *fyne.Container
	container          *fyne.Container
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

	v.pageLabel = widget.NewLabel("")
	topRow := container.NewBorder(nil, nil, v.titleBar, v.pageLabel)

	v.pageImage = canvas.NewImageFromResource(nil)
	v.pageImage.FillMode = canvas.ImageFillContain
	area := newPageArea(v.pageImage, v.prevPage, v.nextPage, v.mouseMoved)

	v.container = container.NewBorder(topRow, nil, nil, nil, area)

	win.Canvas().SetOnTypedKey(v.typedKey)

	v.showPage(firstPage)
	v.resetPageLabelHideTimer()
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
// title bar (back arrow, comic title, page count), per the design spec's
// "fullscreen ... hiding the title bar too". Border layout skips hidden
// children entirely, so the page image takes the full window once the
// title bar is hidden.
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
	v.pageLabel.SetText(fmt.Sprintf("Page %d of %d", v.state.CurrentPage()+1, v.state.PageCount()))
}

// mouseMoved re-shows the page-count label and restarts its auto-hide
// countdown. Called directly from pageArea's Hoverable handlers, which
// Fyne already dispatches on the UI goroutine, so no v.dispatch needed
// here -- only resetPageLabelHideTimer's own delayed callback (fired on
// its own goroutine by time.AfterFunc) needs that.
func (v *View) mouseMoved() {
	v.pageLabel.Show()
	v.resetPageLabelHideTimer()
}

func (v *View) resetPageLabelHideTimer() {
	if v.pageLabelHideTimer != nil {
		v.pageLabelHideTimer.Stop()
	}
	v.pageLabelHideTimer = time.AfterFunc(pageLabelHideDelay, func() {
		v.dispatch(func() {
			v.pageLabel.Hide()
		})
	})
}

func (v *View) nextPage() {
	if v.busy {
		return
	}
	v.busy = true
	v.worker.Submit(func() (any, error) {
		return v.state.NextPage()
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

func (v *View) prevPage() {
	if v.busy {
		return
	}
	v.busy = true
	v.worker.Submit(func() (any, error) {
		return v.state.PrevPage()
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

// back closes the current comic and returns to the Library view.
// Clearing the key handler before the async close completes (rather than
// in the dispatched callback) means the Reader stops responding to
// navigation keys the instant Back is pressed, not after a round trip to
// the worker goroutine.
func (v *View) back() {
	v.win.Canvas().SetOnTypedKey(nil)
	if v.pageLabelHideTimer != nil {
		v.pageLabelHideTimer.Stop()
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
