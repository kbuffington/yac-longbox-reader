// Package reader implements the Fyne UI's comic-reading screen: a
// full-window page image with left/right click zones, arrow-key/spacebar
// navigation (plus Home/End to jump straight to the first/last page), a
// top overlay bar (comic title, settings cog) and a bottom overlay
// progress bar (current page, a draggable slider, total pages) that both
// fade in together when Up is pressed and auto-hide together after
// progressBarHideDelay, independent of fullscreen/windowed mode. An
// always-visible back button floats above both, in its own layer outside
// that fade cycle, so there's always a way back to the Library view (see
// backbutton.go). The settings cog opens the Reading Settings dialog
// (readingsettings.go) for the "Background color" (white/black)
// preference applied to the page area's letterbox background.
package reader

import (
	"image"
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/engineworker"
)

// progressBarHideDelay is how long the top bar and progress bar stay
// visible after Up was last pressed before they auto-hide together. A
// var, not a const, so tests can shrink it instead of actually waiting 3
// real seconds. Applies regardless of fullscreen or windowed mode.
var progressBarHideDelay = 3 * time.Second

// Engine is the subset of *enginestate.State the Reader view needs.
// Opening the comic (enginestate.State.OpenComic) happens before a View
// is constructed -- see New's firstPage parameter -- so that a failure to
// open never causes a Reader screen to be shown at all; the caller just
// stays on the Library view and reports the error there. Declared here
// rather than importing enginestate directly, matching internal/library's
// Engine interface for the same reason.
type Engine interface {
	NextPage() (image.Image, error)
	PrevPage() (image.Image, error)
	SetCurrentPage(i int) (image.Image, error)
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

	// onBackgroundColorChanged reports a Reading Settings background-color
	// change to the caller (cmd/longbox-reader persists it to config.json)
	// -- see setBackgroundWhite.
	onBackgroundColorChanged func(white bool)

	// onPagesPerScreenChanged reports a pages-per-screen dropdown
	// selection to the caller (cmd/longbox-reader persists it to
	// config.json) -- see setTwoPageMode. Doesn't affect rendering yet;
	// see setTwoPageMode's own doc comment.
	onPagesPerScreenChanged func(twoPage bool)

	busy bool // true while a page-turn/close request is in flight

	topBar        *topBar
	progressBar   *progressBar
	backButton    *backButton
	barsLayer     *fyne.Container
	barsHideTimer *time.Timer
	pageImage     *canvas.Image
	pageArea      *pageArea
	container     *fyne.Container

	backgroundWhite bool
	twoPageMode     bool
}

// New builds a Reader view already showing firstPage (the comic's
// current page, already fetched by the caller via
// enginestate.State.OpenComic) for comic c. onBack is called once the
// comic has been closed (see back), so the caller can swap window
// content back to the Library view. backgroundWhite seeds the page
// area's letterbox background (see internal/config.Config's
// ReaderBackgroundWhite, whose zero value is false/black);
// onBackgroundColorChanged is called with the new value whenever the
// Reading Settings dialog's toggle changes it, so the caller can persist
// it.
func New(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), twoPageMode bool, onPagesPerScreenChanged func(twoPage bool)) *View {
	return newView(win, worker, state, c, firstPage, onBack, backgroundWhite, onBackgroundColorChanged, twoPageMode, onPagesPerScreenChanged, fyne.Do)
}

// newView is New's real constructor, taking dispatch explicitly so tests
// can install their channel-based dispatch -- same reasoning as
// internal/library's newView.
func newView(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), twoPageMode bool, onPagesPerScreenChanged func(twoPage bool), dispatch func(func())) *View {
	v := &View{
		worker:                   worker,
		state:                    state,
		win:                      win,
		dispatch:                 dispatch,
		onBack:                   onBack,
		onBackgroundColorChanged: onBackgroundColorChanged,
		backgroundWhite:          backgroundWhite,
		onPagesPerScreenChanged:  onPagesPerScreenChanged,
		twoPageMode:              twoPageMode,
	}

	v.topBar = newTopBar(comicTitle(c), v.twoPageMode, v.openReadingSettings, v.setTwoPageMode)
	v.progressBar = newProgressBar(state.PageCount(), v.seekPage)
	v.backButton = newBackButton(backgroundWhite, v.back)

	v.pageImage = canvas.NewImageFromResource(nil)
	v.pageImage.FillMode = canvas.ImageFillContain
	// canvas.Image defaults to ImageScaleSmooth, which CPU-rescales the
	// full decoded page (via golang.org/x/image/draw's CatmullRom filter)
	// down to display size on every page turn -- measured at ~150-215ms
	// for a representative ~6-megapixel digital scan, on top of the
	// ~200ms image.Decode already paid to load it, regardless of whether
	// engine/cache had the encoded bytes ready. ImageScaleFastest skips
	// that CPU pass entirely and uploads the full-resolution image as a
	// GPU texture, letting hardware scaling handle the downsize instead.
	v.pageImage.ScaleMode = canvas.ImageScaleFastest
	v.pageArea = newPageArea(v.pageImage, backgroundColor(backgroundWhite), v.prevPage, v.nextPage)

	// pageArea is the sole layer that determines the window's content
	// size: both fading bars float over it as a single Border with no
	// center object (top=topBar, bottom=progressBar) stacked on top, so
	// showing/hiding either bar -- via Up-press/auto-hide or fullscreen --
	// never resizes the image (last in a Stack renders/hit-tests on top --
	// see layout.NewStackLayout's doc comment and
	// internal/driver/util.go's FindObjectAtPositionMatching, both
	// confirmed directly). backLayer positions backButton in that same
	// top-left corner but as a further, separate overlay on top of
	// everything else -- it's not part of overlayBars, and so isn't
	// touched by topBar/progressBar's Show()/Hide() at all, keeping it
	// visible regardless of the other bars' fade state. Padded to match
	// topBar's own inner padding so the button lines up with where it
	// used to sit when it was still part of topBar.
	v.barsLayer = container.NewBorder(v.topBar, v.progressBar, nil, nil)
	backLayer := container.NewBorder(
		container.New(layout.NewCustomPaddedLayout(progressBarPadding, progressBarPadding, progressBarPadding, progressBarPadding), container.NewHBox(v.backButton)),
		nil, nil, nil,
	)
	v.container = container.NewStack(v.pageArea, v.barsLayer, backLayer)

	win.Canvas().SetOnTypedKey(v.typedKey)

	v.showPage(firstPage)
	v.resetBarsHideTimer()
	return v
}

func comicTitle(c yacreader.Comic) string {
	if c.Title != "" {
		return c.Title
	}
	return c.FileName
}

// backgroundColor maps the Reading Settings "Background color" toggle's
// boolean state to the actual fixed color pageArea should paint --
// white/black are the only two choices, per the design.
func backgroundColor(white bool) color.Color {
	if white {
		return color.White
	}
	return color.Black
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
		v.showBars()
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

// toggleFullScreen/exitFullScreen are local window state only (no Engine
// call, no worker round trip needed). Neither touches topBar/progressBar
// visibility -- both bars are governed solely by the shared Up-press/
// auto-hide timer (see showBars/resetBarsHideTimer), the same in
// fullscreen or windowed mode.
func (v *View) toggleFullScreen() {
	if v.win.FullScreen() {
		v.exitFullScreen()
		return
	}
	v.win.SetFullScreen(true)
}

func (v *View) exitFullScreen() {
	v.win.SetFullScreen(false)
}

// showPage displays img, already decoded by the Engine (a cache hit is
// already-decoded pixels from the prefetcher; a miss decodes
// synchronously on the worker goroutine -- see engine/comic.Session).
// Setting .Image directly rather than .Resource is what actually skips
// canvas.Image.Refresh()'s own image.Decode call -- the whole point of
// prefetching decoded pixels instead of raw bytes is wasted if Fyne just
// re-decodes them here anyway.
func (v *View) showPage(img image.Image) {
	v.pageImage.Image = img
	v.pageImage.Refresh()
	v.progressBar.SetCurrentPage(v.state.CurrentPage())
}

// showBars shows both the top bar and the progress bar and restarts
// their shared auto-hide countdown. Called directly from typedKey
// (KeyUp), which Fyne already dispatches on the UI goroutine, so no
// v.dispatch needed here -- only resetBarsHideTimer's own delayed
// callback (fired on its own goroutine by time.AfterFunc) needs that.
func (v *View) showBars() {
	v.topBar.Show()
	v.progressBar.Show()
	// container.NewBorder's layout skips resizing top/bottom children
	// while they're Hidden, so if the window was resized (e.g. an F
	// fullscreen toggle) while topBar/progressBar were auto-hidden,
	// they're still carrying whatever width they had before that resize.
	// Refresh forces barsLayer to recompute their size for the window's
	// current dimensions -- Resize() alone would no-op here since
	// barsLayer's own size didn't just change, only its children's
	// Hidden state did.
	v.barsLayer.Refresh()
	v.backButton.SetBarVisible(true)
	v.resetBarsHideTimer()
}

func (v *View) resetBarsHideTimer() {
	if v.barsHideTimer != nil {
		v.barsHideTimer.Stop()
	}
	v.barsHideTimer = time.AfterFunc(progressBarHideDelay, func() {
		v.dispatch(func() {
			v.topBar.Hide()
			v.progressBar.Hide()
			v.backButton.SetBarVisible(false)
		})
	})
}

// openReadingSettings shows the Reading Settings dialog (the settings
// cog's only action -- see topbar.go), seeded with the current
// background-color state and wired to apply changes immediately via
// setBackgroundWhite.
func (v *View) openReadingSettings() {
	showReadingSettings(v.win, v.backgroundWhite, v.setBackgroundWhite)
}

// setBackgroundWhite applies a Reading Settings background-color change
// immediately (no Save/Cancel staging) to the live page area, then
// reports it to the caller via onBackgroundColorChanged so it can be
// persisted.
func (v *View) setBackgroundWhite(white bool) {
	v.backgroundWhite = white
	v.pageArea.SetBackgroundColor(backgroundColor(white))
	v.backButton.SetPageBackgroundWhite(white)
	if v.onBackgroundColorChanged != nil {
		v.onBackgroundColorChanged(white)
	}
}

// setTwoPageMode records the pages-per-screen dropdown's selection and
// reports it to the caller (cmd/longbox-reader persists it to
// config.json) via onPagesPerScreenChanged -- unlike setBackgroundWhite,
// it doesn't touch pageArea or any rendering path: two-page layout isn't
// implemented yet (see the design doc's Non-goals), so this only
// persists the preference for a future reader that does honor it. The
// dropdown already updates its own button label internally when tapped,
// so there's nothing to push back to topBar here.
func (v *View) setTwoPageMode(twoPage bool) {
	v.twoPageMode = twoPage
	if v.onPagesPerScreenChanged != nil {
		v.onPagesPerScreenChanged(twoPage)
	}
}

// turnPage runs fetch (a call that returns a new current page's decoded
// pixels -- NextPage, PrevPage, or a specific SetCurrentPage target) on
// the worker goroutine and shows its result, guarded by busy so a second
// call before the first lands (e.g. a fast double-click, or a page turn
// racing a slider seek) is ignored rather than queued on top of it.
func (v *View) turnPage(fetch func() (image.Image, error)) {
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
			v.showPage(result.(image.Image))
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
	v.turnPage(func() (image.Image, error) { return v.state.SetCurrentPage(page) })
}

// back closes the current comic and returns to the Library view.
// Clearing the key handler before the async close completes (rather than
// in the dispatched callback) means the Reader stops responding to
// navigation keys the instant Back is pressed, not after a round trip to
// the worker goroutine.
func (v *View) back() {
	v.win.Canvas().SetOnTypedKey(nil)
	if v.barsHideTimer != nil {
		v.barsHideTimer.Stop()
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
