// Package reader implements the Fyne UI's comic-reading screen: a
// full-window page image with three tap zones (left/center/right --
// previous page, show the menus, next page -- while the menus are
// hidden; any zone just dismisses them while shown), arrow-key/spacebar
// navigation (plus Home/End to jump straight to the first/last page,
// unaffected by menu visibility), a top overlay bar (pages-per-screen
// dropdown, settings cog), a centered "now reading" card (cover
// thumbnail + title -- see coverpanel.go) and a bottom overlay progress
// bar (current page, a draggable slider, total pages) that all show
// together on Enter/Return or a center-zone tap and hide together on Escape or
// any tap while shown, with a semi-transparent overlay over the page art
// while shown to make that clear. Auto-hide-after-a-delay exists but is
// currently paused (see autoHideBarsEnabled), independent of
// fullscreen/windowed mode either way. An always-visible back button
// floats above both, in its own layer outside that show/hide cycle, so
// there's always a way back to the Library view (see backbutton.go).
// The settings cog opens the Reading Settings dialog (readingsettings.go)
// for the "Background color" (white/black) preference applied to the
// page area's letterbox background.
package reader

import (
	"errors"
	"image"
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	xwidget "fyne.io/x/fyne/widget"

	"longbox-reader/engine/comic"
	"longbox-reader/internal/engineworker"
)

// progressBarHideDelay is how long the top bar and progress bar stay
// visible before they'd auto-hide together, when autoHideBarsEnabled is
// true (currently paused by default -- see autoHideBarsEnabled below). A
// var, not a const, so tests can shrink it instead of actually waiting 3
// real seconds. Applies regardless of fullscreen or windowed mode.
var progressBarHideDelay = 3 * time.Second

// autoHideBarsEnabled gates whether resetBarsHideTimer actually
// schedules the auto-hide countdown -- paused (not deleted) per explicit
// request, in favor of the show/hide-on-Enter/Escape/tap model. Flip
// back to true (a likely future Reading Settings toggle) to re-enable
// the old auto-hide-after-progressBarHideDelay behavior; no other code
// needs to change to do that.
var autoHideBarsEnabled = false

// cursorHideDelay is how long the mouse cursor stays visible in
// fullscreen, with the menus hidden, before it auto-hides. A var, not a
// const, so tests can shrink it.
var cursorHideDelay = 5 * time.Second

// barsSlideInDuration/barsSlideOutDuration are how long topBar/
// progressBar take to slide fully in or out of view.
const (
	barsSlideInDuration  = 350 * time.Millisecond
	barsSlideOutDuration = 250 * time.Millisecond
)

// scrollPageTurnCooldown is the minimum time between two scroll-wheel-
// triggered page turns (see View.pageAreaScrolled) -- continuous wheel
// spin generates many Scrolled events in quick succession, and turning a
// page on every single one would flip through the comic far faster than
// intended. A var, not a const, so tests can shrink it instead of
// actually waiting. Layered on top of, not a replacement for,
// nextPage/prevPage's own v.busy guard: that alone only prevents
// overlapping in-flight requests, and wouldn't by itself stop a fast
// page turn (e.g. a cache hit) from being immediately followed by
// another.
var scrollPageTurnCooldown = 333 * time.Millisecond

// continuousEdgeGap is how long continuous-mode navigation input must
// pause before input at an edge counts as a fresh gesture (see
// View.continuousInput). A var so tests can shrink it.
var continuousEdgeGap = 400 * time.Millisecond

// resizeDebounceDelay is how long a window resize must settle before
// onPageAreaResized actually pushes the new size down to the Engine --
// a drag-resize fires many Resize calls in quick succession, and
// clearing+re-prefetching the whole page cache on every single one
// would be wasteful and could visibly stall the UI. A var, not a
// const, so tests can shrink it instead of actually waiting.
var resizeDebounceDelay = 300 * time.Millisecond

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
	PeekPage(i int) (image.Image, error)
	PageCount() int
	CurrentPage() int
	MarkRead() error
	CloseComic() error
	IsAnimatedPage(i int) bool
	AnimatedPageBytes(i int) ([]byte, error)
	SetDisplayCap(w, h int)
}

// View is the comic-reading screen.
type View struct {
	worker *engineworker.Worker
	state  Engine
	win    fyne.Window

	// dispatch marshals a closure that touches Fyne widgets onto the
	// correct goroutine -- same reasoning as internal/library.View's
	// identically-named field: fyne.Do in production, a channel-based
	// hand-off in tests (see view_test.go). Once closing, it drops
	// callbacks: work queued after CloseComic (e.g. a first layout's spread
	// turn when the comic is closed right after opening) would otherwise
	// touch a nil session. rawDispatch is the unguarded original.
	dispatch    func(func())
	rawDispatch func(func())
	closing     bool
	onBack      func()

	// onBackgroundColorChanged reports a Reading Settings background-color
	// change to the caller (cmd/longbox-reader persists it to config.json)
	// -- see setBackgroundBlack.
	onBackgroundColorChanged func(black bool)

	// onPageDisplayModeChanged reports a pages-per-screen dropdown
	// selection to the caller (cmd/longbox-reader persists it to
	// config.json) -- see setPageDisplayMode.
	onPageDisplayModeChanged func(mode PageDisplayMode)

	// fitMode is the fit dropdown's selection (paged display only);
	// onFitModeChanged reports it for persisting. landAtEnd makes the
	// next turn land on the spread's end edge (a backward turn);
	// lastFitInput gates pan-edge page turns like lastContinuousInput.
	fitMode          FitMode
	onFitModeChanged func(fit FitMode)
	// scrollbarHideTimer fades the fit-width scroll thumb (see
	// flashScrollbar).
	scrollbarHideTimer *time.Timer
	// continuousWidth is continuous mode's width dropdown selection;
	// onContinuousWidthChanged reports it for persisting.
	continuousWidth          ContinuousWidth
	onContinuousWidthChanged func(width ContinuousWidth)
	landAtEnd                bool
	lastFitInput             time.Time

	// autoDetectSpreads mirrors internal/config.Config.ReaderSpreadAutoDetect
	// -- gates nextPage/prevPage/turnToSpread between today's unchanged
	// plain path and the auto-detect path (view_autodetect.go). onSpreadAutoDetectChanged
	// reports a Reading Settings checkbox change to the caller, same
	// apply-immediately pattern as onBackgroundColorChanged.
	autoDetectSpreads         bool
	onSpreadAutoDetectChanged func(auto bool)

	// curSpread and spreadAnchors are populated only while running the
	// auto-detect path (pageMode is two-page AND autoDetectSpreads is
	// on) -- see view_autodetect.go. Untouched, and never read, while
	// running the plain path.
	curSpread     spreadResolution
	spreadAnchors []int

	// detectBorders mirrors internal/config.Config.ReaderDetectBorders --
	// gates whether showSpread crops each displayed page to its detected
	// content box (see borders.go's cropToContent). onDetectBordersChanged
	// reports a Reading Settings checkbox change to the caller, same
	// apply-immediately pattern as onSpreadAutoDetectChanged.
	detectBorders          bool
	onDetectBordersChanged func(detect bool)

	// borderSensitive mirrors internal/config.Config.ReaderBorderDetectionSensitive
	// -- selects cropToContent's stricter Sensitive preset over Standard
	// (see borders.go's borderDetectionParams) whenever detectBorders is
	// also on. Meaningless on its own when detectBorders is off (the crop
	// step in showSpread is skipped entirely in that case), but still
	// persisted/reported independently, same shape as every other Reading
	// Settings field. onBorderSensitivityChanged reports a change to the
	// caller, same apply-immediately pattern as onDetectBordersChanged.
	borderSensitive            bool
	onBorderSensitivityChanged func(sensitive bool)

	showProgressRing          bool
	onShowProgressRingChanged func(show bool)

	showPageNumber          bool
	onShowPageNumberChanged func(show bool)

	// mangaMode flips reading direction (keys, taps, spread order, bars).
	// mangaDialog is non-nil while the manga prompt is open.
	mangaMode          bool
	onMangaModeChanged func(enabled bool, scope MangaScope)
	mangaDialog        *mangaModeDialog
	mangaComicOnly     bool

	// continueToNextIssue mirrors ReaderContinueToNextIssue -- governs
	// auto-continue in both directions (see showBarsOrContinueToNextIssue/
	// showBarsOrContinueToPreviousIssue).
	continueToNextIssue          bool
	onContinueToNextIssueChanged func(continueToNext bool)
	hasNextComic                 bool
	onSkipNext                   func()
	hasPreviousComic             bool
	onSkipPrevious               func()

	// onToggleFullScreen is typedKey's F/Escape fullscreen handler -- see
	// main.go's application.toggleFullScreen doc comment for why this
	// routes through the caller rather than calling win.SetFullScreen
	// directly.
	onToggleFullScreen func()

	// onSetCursorVisible shows/hides the OS mouse cursor -- see
	// resetCursorHideTimer/hideCursor/showCursor.
	onSetCursorVisible func(visible bool)
	cursorHideTimer    *time.Timer
	cursorHidden       bool

	busy bool // true while a page-turn/close request is in flight

	// barsShown is set synchronously by showBars/hideBars -- unlike
	// topBar.Visible(), which animateBars only flips once its slide-out
	// animation visually completes (~250ms on the real driver), so
	// canContinueToNextIssue/canContinueToPreviousIssue don't read a stale
	// "still visible" mid-animation. See those two functions' own comments.
	barsShown bool

	topBar                *topBar
	progressBar           *progressBar
	progressRing          *progressRing
	ringLayer             *fyne.Container
	coverPanel            *coverPanel
	backButton            *backButton
	continueIndicator     *continueIndicator
	continuePrevIndicator *continueIndicator
	barsLayer             *fyne.Container
	barsHideTimer         *time.Timer
	resizeDebounceTimer   *time.Timer
	barsAnimation         *fyne.Animation
	// barsSlideProgress is topBar/progressBar's current slide position,
	// 0 (fully hidden) to 1 (fully shown).
	barsSlideProgress float32
	pageImageLeft     *canvas.Image
	pageImageRight    *canvas.Image
	pageGIFLeft       *xwidget.AnimatedGif
	pageGIFRight      *xwidget.AnimatedGif
	pageArea          *pageArea
	container         *fyne.Container

	// continuous replaces pageArea in PageDisplayContinuous (see
	// view_continuous.go). contPendingPage/contSyncInFlight coalesce its
	// current-page syncs (see syncContinuousCurrentPage).
	continuous       *continuousArea
	contPendingPage  int
	contSyncInFlight bool
	// lastContinuousInput gates edge actions -- see continuousInput.
	lastContinuousInput time.Time

	backgroundBlack bool
	pageMode        PageDisplayMode

	// lastScrollPageTurn is when pageAreaScrolled last turned a page
	lastScrollPageTurn time.Time

	// clickShield eats the click that refocuses the window; shieldTimer
	// is its post-focus grace period (see WindowFocusGained).
	clickShield *clickShield
	shieldTimer *time.Timer
}

// Options groups New's construction-time configuration: the comic being
// opened, the initial value of every Reading Settings toggle, and the
// callbacks the caller is wired up to receive changes through. Kept as
// one struct, rather than New growing another positional parameter every
// time a new setting is added -- win/worker/state stay their own
// positional parameters since they're required collaborators, not
// configuration.
type Options struct {
	// Title and CoverPath feed the centered "now reading" card (see
	// coverpanel.go) -- Title is the issue's display name (no file
	// extension, no app-name suffix), CoverPath its cover thumbnail's
	// file path (a decode failure or empty path shows a broken-cover
	// placeholder instead).
	Title     string
	CoverPath string
	// FirstPage is the comic's current page, already fetched by the caller
	// via enginestate.State.OpenComic -- nil when FirstPageFailed is true.
	FirstPage image.Image
	// FirstPageFailed is true when the opening/resumed page failed to
	// decode -- OpenComic still succeeds in that case. Only consulted by
	// New's initial single-page-mode render; two-page modes get their own
	// flags via turnToSpread.
	FirstPageFailed bool
	// Read is whether this comic was already marked read at the moment
	// it was opened. Reader starts with its bars shown instead of hidden
	// in that case, so that it's obvious an issue has already been finished.
	Read bool
	// OnBack is called once the comic has been closed (see back), so the
	// caller can swap window content back to the Library view.
	OnBack func()

	// BackgroundBlack seeds the page area's letterbox background (see
	// internal/config.Config's ReaderBackgroundBlack); OnBackgroundColorChanged
	// is called with the new value whenever the Reading Settings
	// dialog's toggle changes it, so the caller can persist it.
	BackgroundBlack          bool
	OnBackgroundColorChanged func(black bool)

	PageMode                 PageDisplayMode
	OnPageDisplayModeChanged func(mode PageDisplayMode)

	FitMode          FitMode
	OnFitModeChanged func(fit FitMode)

	ContinuousWidth          ContinuousWidth
	OnContinuousWidthChanged func(width ContinuousWidth)

	AutoDetectSpreads         bool
	OnSpreadAutoDetectChanged func(auto bool)

	DetectBorders          bool
	OnDetectBordersChanged func(detect bool)

	BorderSensitive            bool
	OnBorderSensitivityChanged func(sensitive bool)

	ShowProgressRing          bool
	OnShowProgressRingChanged func(show bool)

	ShowPageNumber          bool
	OnShowPageNumberChanged func(show bool)

	// ContinueToNextIssue seeds the "Auto-continue to next issue" checkbox.
	ContinueToNextIssue          bool
	OnContinueToNextIssueChanged func(continueToNext bool)

	// MangaMode seeds right-to-left reading; OnMangaModeChanged reports a
	// manga dialog choice so the caller can persist it at that scope.
	MangaMode          bool
	OnMangaModeChanged func(enabled bool, scope MangaScope)
	// MangaComicOnly skips the scope prompt (always MangaScopeComic) --
	// for a comic with no library folder to apply a folder default to.
	MangaComicOnly bool

	// HasPreviousComic/HasNextComic seed progressBar's skip-to-previous/
	// skip-to-next-comic buttons' initial enabled state: whether another
	// comic exists before/after this one in the folder it was opened
	// from, per the Library view's current sort order (see
	// library.View.NeighboringComic, cmd/longbox-reader's
	// openComicInReader). OnSkipPrevious/OnSkipNext are those buttons'
	// tap handlers -- called only when the corresponding button is
	// enabled (skipButton ignores taps while Disabled()); the caller
	// owns closing this comic and opening its neighbor
	// (cmd/longbox-reader's onSkipComic). PreviousCoverPath/
	// NextCoverPath are those neighboring comics' cover image paths.
	HasPreviousComic  bool
	HasNextComic      bool
	OnSkipPrevious    func()
	OnSkipNext        func()
	PreviousCoverPath string
	NextCoverPath     string

	// OnToggleFullScreen is typedKey's F/Escape fullscreen handler -- see
	// main.go's application.toggleFullScreen doc comment for why this
	// routes through the caller rather than calling win.SetFullScreen
	// directly.
	OnToggleFullScreen func()

	// OnSetCursorVisible shows/hides the OS mouse cursor -- called while
	// fullscreen, with the menus hidden, after cursorHideDelay of no
	// mouse movement (hide) or on the next mouse movement (show).
	OnSetCursorVisible func(visible bool)
}

// New builds a Reader view already showing opts.FirstPage. See Options'
// own field comments for what each configures.
func New(win fyne.Window, worker *engineworker.Worker, state Engine, opts Options) *View {
	return newView(win, worker, state, opts, fyne.Do)
}

// newView is New's real constructor, taking dispatch explicitly so tests
// can install their channel-based dispatch -- same reasoning as
// internal/library's newView. dispatch stays its own parameter rather
// than an Options field -- it's a test seam, not user-facing
// configuration.
func newView(win fyne.Window, worker *engineworker.Worker, state Engine, opts Options, dispatch func(func())) *View {
	v := &View{
		worker:                       worker,
		state:                        state,
		win:                          win,
		rawDispatch:                  dispatch,
		onBack:                       opts.OnBack,
		onBackgroundColorChanged:     opts.OnBackgroundColorChanged,
		backgroundBlack:              opts.BackgroundBlack,
		onPageDisplayModeChanged:     opts.OnPageDisplayModeChanged,
		pageMode:                     opts.PageMode,
		fitMode:                      opts.FitMode,
		onFitModeChanged:             opts.OnFitModeChanged,
		continuousWidth:              opts.ContinuousWidth,
		onContinuousWidthChanged:     opts.OnContinuousWidthChanged,
		autoDetectSpreads:            opts.AutoDetectSpreads,
		onSpreadAutoDetectChanged:    opts.OnSpreadAutoDetectChanged,
		detectBorders:                opts.DetectBorders,
		onDetectBordersChanged:       opts.OnDetectBordersChanged,
		borderSensitive:              opts.BorderSensitive,
		onBorderSensitivityChanged:   opts.OnBorderSensitivityChanged,
		showProgressRing:             opts.ShowProgressRing,
		onShowProgressRingChanged:    opts.OnShowProgressRingChanged,
		showPageNumber:               opts.ShowPageNumber,
		onShowPageNumberChanged:      opts.OnShowPageNumberChanged,
		continueToNextIssue:          opts.ContinueToNextIssue,
		onContinueToNextIssueChanged: opts.OnContinueToNextIssueChanged,
		mangaMode:                    opts.MangaMode,
		onMangaModeChanged:           opts.OnMangaModeChanged,
		mangaComicOnly:               opts.MangaComicOnly,
		hasNextComic:                 opts.HasNextComic,
		onSkipNext:                   opts.OnSkipNext,
		hasPreviousComic:             opts.HasPreviousComic,
		onSkipPrevious:               opts.OnSkipPrevious,
		onToggleFullScreen:           opts.OnToggleFullScreen,
		onSetCursorVisible:           opts.OnSetCursorVisible,
	}
	v.dispatch = func(fn func()) {
		v.rawDispatch(func() {
			if !v.closing {
				fn()
			}
		})
	}

	v.topBar = newTopBar(topBarOptions{
		Mode:           v.pageMode,
		Fit:            v.fitMode,
		Width:          v.continuousWidth,
		OnSettings:     v.openReadingSettings,
		OnPagesChanged: v.setPageDisplayMode,
		OnFitChanged:   v.setFitMode,
		OnWidthChanged: v.setContinuousWidth,
	})
	v.progressBar = newProgressBar(progressBarOptions{
		Total:          state.PageCount(),
		HasPrevious:    opts.HasPreviousComic,
		HasNext:        opts.HasNextComic,
		OnSkipPrevious: func() { v.skipComic(opts.OnSkipPrevious) },
		OnSkipNext:     func() { v.skipComic(opts.OnSkipNext) },
		PrevCoverPath:  opts.PreviousCoverPath,
		NextCoverPath:  opts.NextCoverPath,
		OnSeek:         v.seekPage,
		Dispatch:       v.dispatch,
	})
	v.progressRing = newProgressRing(!opts.BackgroundBlack)
	v.progressRing.SetShowRing(opts.ShowProgressRing)
	v.progressRing.SetShowPageNumber(opts.ShowPageNumber)
	if v.showProgressRingWanted() {
		v.progressRing.Show()
	} else {
		v.progressRing.Hide()
	}
	v.coverPanel = newCoverPanel(opts.Title, opts.CoverPath, win, v.dispatch)
	v.backButton = newBackButton(!opts.BackgroundBlack, v.back)
	v.continueIndicator = newContinueIndicator(continueIndicatorRight)
	v.continuePrevIndicator = newContinueIndicator(continueIndicatorLeft)
	v.pageImageLeft = newReaderPageImage()
	v.pageImageRight = newReaderPageImage()
	v.pageImageRight.Hide()
	v.pageGIFLeft = newReaderPageGIF()
	v.pageGIFRight = newReaderPageGIF()
	v.pageArea = newPageArea(v.pageImageLeft, v.pageImageRight, v.pageGIFLeft, v.pageGIFRight, backgroundColor(!opts.BackgroundBlack), v.pageAreaTapped)
	v.pageArea.SetFitMode(v.fitMode)
	v.pageArea.SetOnScrolled(v.pageAreaScrolled)
	v.pageArea.SetOnMouseActivity(v.showCursor)
	v.pageArea.SetOnSizeChanged(v.onPageAreaResized)
	v.continuous = newContinuousArea(backgroundColor(!opts.BackgroundBlack), v.pageAreaTapped)
	v.continuous.SetWidth(v.continuousWidth)
	v.continuous.onScrolled = v.continuousScrolled
	v.continuous.onMouseActivity = v.showCursor
	v.continuous.onFetch = v.fetchContinuousPage
	v.continuous.onCurrentPage = v.syncContinuousCurrentPage
	v.continuous.Hide()
	v.contPendingPage = -1
	v.onPageAreaResized(win.Canvas().Size())

	// pageArea is the sole layer that determines the window's content
	// size: both fading bars float over it as a single barsSlideLayout
	// (top=topBar, bottom=progressBar, center=coverPanel) stacked on top,
	// so showing/hiding any of them -- via the show/hide interaction or
	// fullscreen -- never resizes the image (last in a Stack renders/hit-tests on top --
	// see layout.NewStackLayout's doc comment and
	// internal/driver/util.go's FindObjectAtPositionMatching, both
	// confirmed directly). backLayer positions backButton in that same
	// top-left corner but as a further, separate overlay on top of
	// everything else -- it's not part of overlayBars, and so isn't
	// touched by topBar/progressBar's Show()/Hide() at all, keeping it
	// visible regardless of the other bars' fade state. Padded to match
	// topBar's own inner padding so the button lines up with where it
	// used to sit when it was still part of topBar.
	v.barsLayer = container.New(barsSlideLayout{progress: func() float32 { return v.barsSlideProgress }}, v.topBar, v.progressBar, v.coverPanel)
	backLayer := container.NewBorder(
		container.New(layout.NewCustomPaddedLayout(progressBarPadding, progressBarPadding, progressBarPadding, progressBarPadding), container.NewHBox(v.backButton)),
		nil, nil, nil,
	)
	// ringLayer positions progressRing in its own overlay, on top of
	// barsLayer (so it stays crisp above the semi-transparent dismiss
	// overlay when the menus are shown -- see pageArea's
	// dismissOverlay/SetOverlayVisible) but not part of barsLayer itself,
	// so it's unaffected by showBars/hideBars -- see this func's own
	// setShowProgressRing method and design's "always visible" decision.
	v.ringLayer = container.New(bottomCornerLayout{bottom: progressRingBottomInset, side: progressRingSideInset}, v.progressRing)
	// continueIndicatorLayer: independent of barsLayer, like ringLayer --
	// its visibility (syncContinueIndicator) isn't just show/hide-driven.
	continueIndicatorLayer := container.New(edgeCenterLayout{side: continueIndicatorRight, margin: continueIndicatorEdgeMargin}, v.continueIndicator)
	continuePrevIndicatorLayer := container.New(edgeCenterLayout{side: continueIndicatorLeft, margin: continueIndicatorEdgeMargin}, v.continuePrevIndicator)
	v.clickShield = newClickShield()
	v.container = container.NewStack(v.pageArea, v.continuous, v.barsLayer, v.ringLayer, continueIndicatorLayer, continuePrevIndicatorLayer, backLayer, v.clickShield)

	v.topBar.mangaBtn.onTapped = v.openMangaDialog
	v.applyMangaChrome()

	win.Canvas().SetOnTypedKey(v.typedKey)

	if v.pageMode == PageDisplayContinuous {
		v.enterContinuous(state.CurrentPage())
	} else if v.pageMode == PageDisplaySingle {
		// Single-page mode keeps this instant, zero-round-trip path:
		// firstPage was already fetched by enginestate.State.OpenComic
		// before this View was constructed (see this func's own doc
		// comment), so there's nothing left to fetch for the static case.
		// The animated-bytes fetch below is a small synchronous exception
		// (same accepted one-time-UI-thread-cost precedent as border
		// detection's crop in this same call) -- a failure here folds into
		// firstFailed, routing to the same inline error card.
		firstFailed := opts.FirstPageFailed
		var firstAnimBytes []byte
		if !firstFailed && v.state.IsAnimatedPage(v.state.CurrentPage()) {
			b, err := v.state.AnimatedPageBytes(v.state.CurrentPage())
			if err != nil {
				firstFailed = true
			} else {
				firstAnimBytes = b
			}
		}
		v.showSpread(opts.FirstPage, nil, false, false, firstFailed, false, firstAnimBytes, nil)
	} else {
		// Two-page modes route the initial render through the same
		// worker round trip every other navigation uses, so a resumed
		// page that isn't spread-aligned for the selected mode snaps to
		// its correct spread immediately -- left is cache-warm from
		// OpenComic's own fetch, so this round trip is cheap.
		v.turnToSpread(state.CurrentPage())
	}
	if opts.Read {
		v.showBars()
	} else {
		v.hideBars()
	}
	return v
}

// newReaderPageImage builds one of pageArea's two page-image slots (left,
// and -- in two-page modes -- right) with the settings shared by both:
// contain-fit, and ImageScaleFastest instead of the default
// ImageScaleSmooth, which CPU-rescales the full decoded page (via
// golang.org/x/image/draw's CatmullRom filter) down to display size on
// every page turn -- measured at ~150-215ms for a representative
// ~6-megapixel digital scan, on top of the ~200ms image.Decode already
// paid to load it, regardless of whether engine/cache had the encoded
// bytes ready. ImageScaleFastest skips that CPU pass entirely and
// uploads the full-resolution image as a GPU texture, letting hardware
// scaling handle the downsize instead.
func newReaderPageImage() *canvas.Image {
	img := canvas.NewImageFromResource(nil)
	img.FillMode = canvas.ImageFillContain
	img.ScaleMode = canvas.ImageScaleFastest
	return img
}

// newReaderPageGIF constructs an initially-empty AnimatedGif widget --
// mirrors newReaderPageImage's role for the static path. The
// nil-resource error case can't occur (fyne.io/x/fyne's LoadResource
// always returns a nil error for a nil resource), so it's deliberately
// discarded here rather than threaded through every call site.
func newReaderPageGIF() *xwidget.AnimatedGif {
	g, _ := xwidget.NewAnimatedGifFromResource(nil)
	return g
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

// typedKey handles the Reader's keyboard shortcuts. Left/Right follow
// reading direction (flipped in manga mode); Space is always forward.
// While the manga prompt is open, only Escape (closing it) is handled.
func (v *View) typedKey(e *fyne.KeyEvent) {
	if v.mangaDialog != nil {
		if e.Name == fyne.KeyEscape {
			v.mangaDialog.hide()
		}
		return
	}
	if v.pageMode == PageDisplayContinuous && v.continuousKey(e.Name) {
		return
	}
	if v.pageMode != PageDisplayContinuous && v.fitKey(e.Name) {
		return
	}
	switch e.Name {
	case fyne.KeySpace:
		v.nextPage()
	case fyne.KeyRight:
		v.turnRight()
	case fyne.KeyLeft:
		v.turnLeft()
	case fyne.KeyHome:
		v.seekPage(0)
	case fyne.KeyEnd:
		v.seekPage(v.state.PageCount() - 1)
	case fyne.KeyReturn, fyne.KeyEnter:
		v.toggleBars()
	case fyne.KeyBackspace:
		v.back()
	case fyne.KeyF:
		v.onToggleFullScreen()
		v.syncCursorForFullScreen()
	case fyne.KeyEscape:
		switch {
		case v.topBar.Visible():
			v.hideBars()
		case v.win.FullScreen():
			v.onToggleFullScreen()
			v.syncCursorForFullScreen()
		default:
			v.back()
		}
	}
}

// showSpread displays left (and right, if hasRight -- or the "more"
// indicator instead of right, if showMore). leftAnimBytes/rightAnimBytes
// are non-nil exactly when that slot is an animated GIF page (see
// View.fetchAnimBytes) -- showPageSlot routes each slot to either the
// static canvas.Image (setting .Image directly, which skips
// canvas.Image.Refresh()'s own image.Decode call -- the whole point of
// prefetching decoded pixels instead of raw bytes is wasted if Fyne just
// re-decodes them here anyway) or the AnimatedGif widget. pageArea.Refresh()
// (not just the child widgets' own Refresh) is what makes pageSpreadLayout
// recompute for right's new Visible() state -- same reasoning as showBars'
// v.barsLayer.Refresh() call: a child's own Show()/Hide() doesn't itself
// trigger its parent container's Layout.
//
// Manga mode swaps a two-page spread's slots so the earlier page is on
// the right -- display only; page indices are untouched.
func (v *View) showSpread(left, right image.Image, hasRight, showMore, leftFailed, rightFailed bool, leftAnimBytes, rightAnimBytes []byte) {
	if v.mangaMode && hasRight {
		left, right = right, left
		leftFailed, rightFailed = rightFailed, leftFailed
		leftAnimBytes, rightAnimBytes = rightAnimBytes, leftAnimBytes
	}
	v.pageGIFLeft, leftFailed = v.showPageSlot(v.pageImageLeft, v.pageGIFLeft, v.pageArea.SetLeftGIF, left, leftFailed, leftAnimBytes)
	if hasRight {
		v.pageGIFRight, rightFailed = v.showPageSlot(v.pageImageRight, v.pageGIFRight, v.pageArea.SetRightGIF, right, rightFailed, rightAnimBytes)
	} else {
		v.pageImageRight.Image = nil
		v.pageImageRight.Hide()
		v.pageGIFRight.Stop()
		v.pageGIFRight.Hide()
	}
	v.pageArea.ShowMoreIndicator(showMore)
	v.pageArea.SetLoadErrors(leftFailed, rightFailed)
	v.pageArea.Refresh()
	v.syncPageIndicators(v.state.CurrentPage())
}

// syncPageIndicators points the progress bar, ring, and continue
// indicators at page.
func (v *View) syncPageIndicators(page int) {
	v.progressBar.SetCurrentPage(page)
	v.progressRing.SetProgress(float64(page+1) / float64(v.state.PageCount()))
	v.progressRing.SetPage(page)
	v.syncContinueIndicator()
}

// showPageSlot displays one spread slot: a static image (img, optionally
// border-cropped) when animBytes is nil, or an animated GIF (raw bytes,
// no border-crop -- see the design's border-detection decision) when
// animBytes is non-nil. Returns the slot's actual failed state, which can
// differ from the failed argument: a GIF page whose bytes fetched fine
// but whose frame data doesn't actually decode (a LoadResource error, or
// an empty byte slice -- see below) is also a failure, even though every
// earlier SetCurrentPage/PeekPage/AnimatedPageBytes call already
// succeeded -- gif.DecodeConfig's header-only read (see engine/comic's
// animatedPagePlaceholder) can succeed on data whose frame blocks are
// later found corrupt.
//
// pageImg.Image is always set to img, even on the animated path, since
// pageArea's spread-layout math reads bounds off pageImg regardless of
// which widget ends up visible (see pagearea.go's activeSlot). img is
// only ever the bounds-only GIF placeholder (whose At() panics if
// Fyne's render pass actually samples it) when the slot is animated --
// but animBytes and failed are set independently (AnimatedPageBytes is a
// second, separate arc.PageBytes read from the one behind the
// placeholder, and can fail on its own -- see View.fetchAnimBytes), so a
// failed slot must never call pageImg.Show() even when animBytes is nil:
// img could still be that placeholder from an animated page whose
// second read failed.
//
// oldGIF is the slot's previously-displayed AnimatedGif widget; setGIF is
// pageArea.SetLeftGIF/SetRightGIF. On the animated path, a *fresh*
// AnimatedGif is constructed for every display rather than reusing
// oldGIF via LoadResource -- fyne.io/x/fyne's AnimatedGif provides no
// synchronization between Stop() (fire-and-forget) and a subsequent
// LoadResource() on the same instance, so a still-running previous
// animation's background goroutine can read g.src fields that
// LoadResource has already swapped to a different (possibly differently-
// sized) GIF, panicking with an index-out-of-range that kills the whole
// process -- observed in practice after paging through several animated
// GIFs. oldGIF.Stop() is still called (best-effort, so its goroutine
// winds down promptly instead of running forever for a looping GIF), but
// oldGIF itself is discarded: its own goroutine only ever touches its own
// private state from here on, so it can't race with anything even if it
// briefly outlives being swapped out. The returned widget becomes the
// caller's new v.pageGIFLeft/v.pageGIFRight.
func (v *View) showPageSlot(pageImg *canvas.Image, oldGIF *xwidget.AnimatedGif, setGIF func(*xwidget.AnimatedGif), img image.Image, failed bool, animBytes []byte) (*xwidget.AnimatedGif, bool) {
	pageImg.Image = img
	if failed {
		oldGIF.Stop()
		oldGIF.Hide()
		pageImg.Hide()
		return oldGIF, true
	}
	if animBytes == nil {
		if v.detectBorders {
			pageImg.Image = cropToContent(img, v.borderSensitive)
		}
		oldGIF.Stop()
		oldGIF.Hide()
		pageImg.Show()
		return oldGIF, false
	}

	// LoadResource silently no-ops (nil error, the widget's internal
	// image stays nil) for a zero-length resource -- fyne.io/x/fyne's own
	// LoadResource treats "no content" as "nothing to show," not an
	// error. Treat it as a failure here too: Start() would otherwise
	// nil-pointer-panic reading that internal image's bounds.
	if len(animBytes) == 0 {
		oldGIF.Stop()
		oldGIF.Hide()
		pageImg.Hide()
		return oldGIF, true
	}
	newGIF := newReaderPageGIF()
	if err := newGIF.LoadResource(fyne.NewStaticResource("page.gif", animBytes)); err != nil {
		oldGIF.Stop()
		oldGIF.Hide()
		pageImg.Hide()
		return oldGIF, true
	}
	oldGIF.Stop()
	pageImg.Hide()
	setGIF(newGIF)
	newGIF.Show()
	newGIF.Start()
	return newGIF, false
}

// fetchAnimBytes returns page i's raw GIF bytes if it's an animated
// page, or (nil, nil) for a static one. Called from every worker-
// goroutine closure that resolves a spread (turnToSpreadPlain,
// turnToSpreadAuto, resolveFromAndShow), alongside the existing
// SetCurrentPage/PeekPage calls, so the archive fetch (including a .cbr
// page's full non-solid-archive rescan, see engine/archive/rar.go) stays
// off the UI goroutine like every other Engine round trip in this file --
// AnimatedGif.LoadResource's own decode, called later from showPageSlot
// on the UI goroutine, can't be avoided the same way (see the design
// doc's Error handling/Threading section).
func (v *View) fetchAnimBytes(i int) ([]byte, error) {
	if !v.state.IsAnimatedPage(i) {
		return nil, nil
	}
	return v.state.AnimatedPageBytes(i)
}

// showBars shows both the top bar and the progress bar (plus the page
// area's semi-transparent dismiss overlay), sliding them in over
// barsSlideInDuration (see animateBars). Called from typedKey's KeyReturn/KeyEnter
// case (via toggleBars) and pageAreaTapped's center-zone tap, both of
// which Fyne already dispatches on the UI goroutine, so no v.dispatch
// needed here.
func (v *View) showBars() {
	v.barsShown = true
	v.topBar.Show()
	v.progressBar.Show()
	v.progressBar.SetCoversVisible(true)
	v.coverPanel.Show()
	// progressRing would otherwise show page position redundantly
	// alongside progressBar's own scrubber.
	v.progressRing.Hide()
	v.pageArea.SetOverlayVisible(true)
	v.continuous.SetOverlayVisible(true)
	// barsSlideLayout resizes/repositions topBar/progressBar
	// unconditionally on every Layout() call regardless of their Hidden
	// state so this Refresh() only needs to force a
	// layout pass, not work around a resize-while-hidden gap. Still
	// needed: barsLayer's own size didn't just change on a plain
	// Show()/animateBars() call, only its children's state did, so
	// nothing would otherwise trigger a Layout() this frame.
	v.barsLayer.Refresh()
	v.backButton.SetBarVisible(true)
	v.resetBarsHideTimer()
	v.forceShowCursor()
	v.resetCursorHideTimer()
	v.animateBars(1)
	v.syncContinueIndicator()
}

// hideBars hides the cover panel and the dismiss overlay immediately then starts
// sliding the bars themselves out (see animateBars), actually Hide()ing
// them only once that slide visually completes so they don't vanish
// mid-animation. Stops any
// pending auto-hide timer immediately. Called by toggleBars,
// pageAreaTapped (any zone, while shown), typedKey's KeyEscape case
// (menus-shown branch), resetBarsHideTimer's own delayed callback (only
// reachable while autoHideBarsEnabled), and once from newView to
// establish the reader's initial hidden-menus state.
func (v *View) hideBars() {
	v.barsShown = false
	v.coverPanel.Hide()
	// Hidden directly, not via syncContinueIndicator: topBar's own
	// Hide() is deferred until the slide-out animation completes, so
	// checking Visible() here would still read stale true.
	v.continueIndicator.Hide()
	v.continuePrevIndicator.Hide()
	v.progressBar.SetCoversVisible(false)
	v.pageArea.SetOverlayVisible(false)
	v.continuous.SetOverlayVisible(false)
	v.backButton.SetBarVisible(false)
	if v.showProgressRingWanted() {
		v.progressRing.Show()
	}
	if v.barsHideTimer != nil {
		v.barsHideTimer.Stop()
	}
	v.animateBars(0)
}

// animateBars starts (or redirects, if one is already in flight) a slide
// of topBar/progressBar toward target (1 = fully shown, using
// barsSlideInDuration; 0 = fully hidden, using barsSlideOutDuration),
// updating barsSlideProgress every tick and refreshing barsLayer to
// match. Reaching target 0 additionally Hides topBar/progressBar once the
// slide is visually complete.
//
// Fyne's glfw driver ticks animations from its own main event/render
// loop (internal/driver/glfw/loop.go), the same goroutine that dispatches
// every other UI event this View handles -- so, unlike
// resetBarsHideTimer's time.AfterFunc callback, Tick here needs no
// v.dispatch wrapping. Fyne's test driver instead ticks synchronously to
// completion inside Start() (fyne.io/fyne/v2/test/driver.go), which is
// what makes showBars/hideBars's effects deterministic in tests despite
// this being "an animation."
func (v *View) animateBars(target float32) {
	if v.barsAnimation != nil {
		v.barsAnimation.Stop()
	}
	from := v.barsSlideProgress
	duration := barsSlideOutDuration
	if target == 1 {
		duration = barsSlideInDuration
	}
	anim := fyne.NewAnimation(duration, func(t float32) {
		v.barsSlideProgress = from + (target-from)*t
		v.barsLayer.Refresh()
		if t >= 1 {
			v.barsAnimation = nil
			if target == 0 {
				v.topBar.Hide()
				v.progressBar.Hide()
				v.resetCursorHideTimer()
			}
		}
	})
	v.barsAnimation = anim
	anim.Start()
}

// toggleBars shows the menus if hidden, hides them if shown --
// typedKey's KeyReturn/KeyEnter binding.
func (v *View) toggleBars() {
	if v.topBar.Visible() {
		v.hideBars()
	} else {
		v.showBars()
	}
}

// resetBarsHideTimer is a no-op while autoHideBarsEnabled is false --
// auto-hide is paused (per explicit request) rather than deleted, so
// flipping that one flag back to true is all a future "auto-hide"
// Reading Settings option would need to re-enable the countdown below.
func (v *View) resetBarsHideTimer() {
	if v.barsHideTimer != nil {
		v.barsHideTimer.Stop()
	}
	if !autoHideBarsEnabled {
		return
	}
	v.barsHideTimer = time.AfterFunc(progressBarHideDelay, func() {
		v.dispatch(func() {
			v.hideBars()
		})
	})
}

// resetCursorHideTimer restarts the cursor auto-hide countdown. A no-op
// while not fullscreen or while the menus are visible.
func (v *View) resetCursorHideTimer() {
	if v.cursorHideTimer != nil {
		v.cursorHideTimer.Stop()
	}
	if !v.win.FullScreen() || v.topBar.Visible() {
		return
	}
	v.cursorHideTimer = time.AfterFunc(cursorHideDelay, func() {
		v.dispatch(func() {
			v.hideCursor()
		})
	})
}

// hideCursor hides the OS mouse cursor. A no-op if already hidden, or if
// no longer fullscreen/menus have been shown since the timer was
// scheduled.
func (v *View) hideCursor() {
	if v.cursorHidden || !v.win.FullScreen() || v.topBar.Visible() {
		return
	}
	v.cursorHidden = true
	if v.onSetCursorVisible != nil {
		v.onSetCursorVisible(false)
	}
}

// forceShowCursor shows the OS mouse cursor. A no-op if already visible.
func (v *View) forceShowCursor() {
	if !v.cursorHidden {
		return
	}
	v.cursorHidden = false
	if v.onSetCursorVisible != nil {
		v.onSetCursorVisible(true)
	}
}

// showCursor shows the OS mouse cursor and restarts the auto-hide
// countdown -- pageArea's mouse-activity callback.
func (v *View) showCursor() {
	v.forceShowCursor()
	v.resetCursorHideTimer()
}

// syncCursorForFullScreen starts the cursor auto-hide countdown on
// entering fullscreen, or force-shows the cursor and stops the countdown
// on exiting it.
func (v *View) syncCursorForFullScreen() {
	if v.win.FullScreen() {
		v.resetCursorHideTimer()
		return
	}
	if v.cursorHideTimer != nil {
		v.cursorHideTimer.Stop()
	}
	v.forceShowCursor()
}

// pageAreaTapped interprets a pageArea tap according to whether the
// menus are currently shown: any zone dismisses them if shown (no page
// turn on that click) -- except a right-zone tap when
// canContinueToNextIssue (or a left-zone tap when
// canContinueToPreviousIssue), which continues to the next/previous
// comic like that arrow key's second press would. Otherwise left/right
// zones turn pages and the center zone shows them, mirroring typedKey's
// KeyReturn/KeyEnter binding. pageArea itself has no notion of menu
// visibility -- this is the one place that state-dependent decision is
// made (see pagearea.go). Manga mode swaps the left/right zones' meaning.
func (v *View) pageAreaTapped(zone tapZone) {
	forwardZone, backZone := tapZoneRight, tapZoneLeft
	if v.mangaMode {
		forwardZone, backZone = tapZoneLeft, tapZoneRight
	}
	if v.topBar.Visible() {
		if zone == forwardZone && v.canContinueToNextIssue() {
			v.nextPage()
			return
		}
		if zone == backZone && v.canContinueToPreviousIssue() {
			v.prevPage()
			return
		}
		v.hideBars()
		return
	}
	if horiz, vert := fitAxis(v.fitMode); (horiz || vert) && zone != tapZoneCenter {
		// Taps pan like the matching arrow key.
		if zone == tapZoneLeft {
			v.fitKey(fyne.KeyLeft)
		} else {
			v.fitKey(fyne.KeyRight)
		}
		return
	}
	switch zone {
	case backZone:
		v.prevPage()
	case tapZoneCenter:
		v.showBars()
	case forwardZone:
		v.nextPage()
	}
}

// pageAreaScrolled is pageArea's onScrolled callback (see newView):
// negative deltaY scrolls down, positive scrolls up.
// scrollPageTurnCooldown throttles how often a continuous scroll
// gesture actually turns a page; nextPage/prevPage's own v.busy guard
// (unconditionally checked inside them) independently prevents a scroll
// from landing while a turn is already in flight.
func (v *View) pageAreaScrolled(deltaY float32) {
	if deltaY == 0 || v.fitScrolled(deltaY) {
		return
	}
	if time.Since(v.lastScrollPageTurn) < scrollPageTurnCooldown {
		return
	}
	v.lastScrollPageTurn = time.Now()
	if deltaY > 0 {
		v.prevPage()
	} else {
		v.nextPage()
	}
}

// onPageAreaResized is pageArea's onSizeChanged callback -- called
// whenever the reader window's content size actually changes (see
// pageArea.Resize). Debounced: only the last size within
// resizeDebounceDelay of quiet actually reaches the Engine via
// Engine.SetDisplayCap, so a drag-resize doesn't clear+re-prefetch the
// whole page cache on every intermediate frame. time.AfterFunc's own
// callback runs on its own goroutine, not the UI goroutine, so it's
// wrapped in v.dispatch before touching v.state.
func (v *View) onPageAreaResized(size fyne.Size) {
	if v.resizeDebounceTimer != nil {
		v.resizeDebounceTimer.Stop()
	}
	v.resizeDebounceTimer = time.AfterFunc(resizeDebounceDelay, func() {
		v.dispatch(func() {
			v.state.SetDisplayCap(v.displayCapFor(size))
		})
	})
}

// openReadingSettings shows the Reading Settings dialog (the settings
// cog's only action -- see topbar.go), seeded with the current settings
// state and wired to apply changes immediately via
// setBackgroundBlack/setSpreadAutoDetect/setDetectBorders/setBorderSensitivity.
func (v *View) openReadingSettings() {
	showReadingSettings(v.win, v.backgroundBlack, v.setBackgroundBlack, v.autoDetectSpreads, v.setSpreadAutoDetect, v.detectBorders, v.setDetectBorders, v.borderSensitive, v.setBorderSensitivity, v.showProgressRing, v.setShowProgressRing, v.showPageNumber, v.setShowPageNumber, v.continueToNextIssue, v.setContinueToNextIssue)
}

// setBackgroundBlack applies a Reading Settings background-color change
// immediately (no Save/Cancel staging) to the live page area, then
// reports it to the caller via onBackgroundColorChanged so it can be
// persisted. backButton/progressRing's own SetPageBackgroundWhite still
// wants the literal white/black pixel value, not the black-polarity
// setting, so it's negated here once, at this single boundary between
// the two -- not threaded as a negation through any further call site.
func (v *View) setBackgroundBlack(black bool) {
	v.backgroundBlack = black
	white := !black
	v.pageArea.SetBackgroundColor(backgroundColor(white))
	v.continuous.SetBackgroundColor(backgroundColor(white))
	v.backButton.SetPageBackgroundWhite(white)
	v.progressRing.SetPageBackgroundWhite(white)
	if v.onBackgroundColorChanged != nil {
		v.onBackgroundColorChanged(black)
	}
}

// setPageDisplayMode records the pages-per-screen dropdown's selection,
// reports it to the caller (cmd/longbox-reader persists it to
// config.json) via onPageDisplayModeChanged, and immediately reflows the
// display to the new mode's spread containing the current page -- no
// need to turn a page first. The dropdown already updates its own button
// label internally when tapped, so there's nothing to push back to
// topBar here.
func (v *View) setPageDisplayMode(mode PageDisplayMode) {
	prev := v.pageMode
	page := v.state.CurrentPage()
	if prev == PageDisplayContinuous {
		page = v.continuous.CurrentPage()
	}
	v.pageMode = mode
	if v.onPageDisplayModeChanged != nil {
		v.onPageDisplayModeChanged(mode)
	}
	v.topBar.SetContinuous(mode == PageDisplayContinuous)
	if (prev == PageDisplayContinuous) != (mode == PageDisplayContinuous) {
		v.onPageAreaResized(v.pageArea.Size()) // display cap differs
	}
	switch {
	case mode == PageDisplayContinuous && prev != mode:
		v.enterContinuous(page)
	case mode == PageDisplayContinuous:
	case prev == PageDisplayContinuous:
		v.exitContinuous()
		v.turnToSpread(page)
	default:
		v.turnToSpread(page)
	}
}

// setFitMode applies a fit dropdown selection: reports it, updates the
// display cap right away (it's fit-dependent), and redisplays the
// current spread at its start edge.
func (v *View) setFitMode(fit FitMode) {
	v.fitMode = fit
	if v.onFitModeChanged != nil {
		v.onFitModeChanged(fit)
	}
	v.pageArea.SetFitMode(fit)
	if v.pageMode == PageDisplayContinuous {
		return
	}
	v.state.SetDisplayCap(v.displayCapFor(v.pageArea.Size()))
	v.turnToSpread(v.state.CurrentPage())
}

// setContinuousWidth applies a continuous width dropdown selection:
// reports it, reflows, pushes the new display cap, and refetches pages at
// that cap.
func (v *View) setContinuousWidth(width ContinuousWidth) {
	v.continuousWidth = width
	if v.onContinuousWidthChanged != nil {
		v.onContinuousWidthChanged(width)
	}
	v.continuous.SetWidth(width)
	if v.pageMode != PageDisplayContinuous {
		return
	}
	v.state.SetDisplayCap(v.displayCapFor(v.continuous.Size()))
	v.continuous.Reload()
}

// setSpreadAutoDetect applies a Reading Settings "Auto-detect double-page
// spreads" change immediately, reports it to the caller (persisted to
// config.json) via onSpreadAutoDetectChanged, and reflows the display to
// the current page under the new setting -- matching
// setPageDisplayMode's "no need to turn a page first" behavior. Routes
// through turnToSpread (the gated dispatcher), so the new setting takes
// effect immediately: turning it on establishes curSpread/spreadAnchors
// fresh; turning it off just leaves the plain path in charge, since it
// never reads them.
func (v *View) setSpreadAutoDetect(auto bool) {
	v.autoDetectSpreads = auto
	if v.onSpreadAutoDetectChanged != nil {
		v.onSpreadAutoDetectChanged(auto)
	}
	if v.pageMode == PageDisplayContinuous {
		return
	}
	v.turnToSpread(v.state.CurrentPage())
}

// setDetectBorders applies a Reading Settings "Detect page borders"
// change immediately, reports it to the caller (persisted to
// config.json) via onDetectBordersChanged, and reflows the display to
// the current page under the new setting -- matching
// setSpreadAutoDetect's "no need to turn a page first" behavior.
func (v *View) setDetectBorders(detect bool) {
	v.detectBorders = detect
	if v.onDetectBordersChanged != nil {
		v.onDetectBordersChanged(detect)
	}
	v.reflowForBorders()
}

// setBorderSensitivity applies a Reading Settings "Border sensitivity"
// change immediately, reports it to the caller via onBorderSensitivityChanged,
// and reflows the display to the current page under the new setting.
func (v *View) setBorderSensitivity(sensitive bool) {
	v.borderSensitive = sensitive
	if v.onBorderSensitivityChanged != nil {
		v.onBorderSensitivityChanged(sensitive)
	}
	v.reflowForBorders()
}

// reflowForBorders redisplays the current page(s) after a border
// setting change.
func (v *View) reflowForBorders() {
	if v.pageMode == PageDisplayContinuous {
		v.continuous.Reload()
		return
	}
	v.turnToSpread(v.state.CurrentPage())
}

// setShowProgressRing applies a Reading Settings "Show circular progress
// bar" change immediately (shows/hides progressRing), then reports it to
// the caller (persisted to config.json) via onShowProgressRingChanged --
// no reflow needed, unlike setDetectBorders/setBorderSensitivity/
// setSpreadAutoDetect: showing/hiding the ring doesn't change how any
// page is rendered.
//
// Reading Settings (where this toggle lives) is only reachable while
// topBar is already shown, so turning the ring on here must not
// immediately show it behind the still-open bars -- showBars/hideBars'
// own "hidden while the full progress bar is shown" rule takes priority;
// this only shows the ring right away if the bars happen to already be
// hidden, and otherwise leaves it for hideBars to pick up once they are.
// This toggle no longer solely decides the ring widget's own visibility
// -- see showProgressRingWanted -- so a "Show circular progress bar" off
// doesn't hide the page number if "Always show page number" is still on.
func (v *View) setShowProgressRing(show bool) {
	v.showProgressRing = show
	v.progressRing.SetShowRing(show)
	if v.showProgressRingWanted() && !v.topBar.Visible() {
		v.progressRing.Show()
	} else {
		v.progressRing.Hide()
	}
	if v.onShowProgressRingChanged != nil {
		v.onShowProgressRingChanged(show)
	}
}

// setShowPageNumber applies a Reading Settings "Always show page number"
// change immediately (shows/hides the ring's centered page-number text),
// then reports it to the caller (persisted to config.json) via
// onShowPageNumberChanged. Same bars-interaction rule as
// setShowProgressRing, and for the same reason: this setting can now
// keep the ring widget itself visible (just its text, with the circle
// off) so it needs the identical "don't show behind still-open bars"
// guard setShowProgressRing already has.
func (v *View) setShowPageNumber(show bool) {
	v.showPageNumber = show
	v.progressRing.SetShowPageNumber(show)
	if v.showProgressRingWanted() && !v.topBar.Visible() {
		v.progressRing.Show()
	} else {
		v.progressRing.Hide()
	}
	if v.onShowPageNumberChanged != nil {
		v.onShowPageNumberChanged(show)
	}
}

func (v *View) setContinueToNextIssue(continueToNext bool) {
	v.continueToNextIssue = continueToNext
	if v.onContinueToNextIssueChanged != nil {
		v.onContinueToNextIssueChanged(continueToNext)
	}
}

// applyMangaChrome syncs direction-dependent widgets to v.mangaMode.
func (v *View) applyMangaChrome() {
	v.topBar.mangaBtn.SetActive(v.mangaMode)
	v.progressBar.SetRightToLeft(v.mangaMode)
	v.pageArea.SetRightToLeft(v.mangaMode)
	v.progressRing.SetCounterClockwise(v.mangaMode)
	v.ringLayer.Layout = bottomCornerLayout{bottom: progressRingBottomInset, side: progressRingSideInset, left: v.mangaMode}
	v.ringLayer.Refresh()
	v.continueIndicator.SetNext(!v.mangaMode)
	v.continuePrevIndicator.SetNext(v.mangaMode)
}

func (v *View) openMangaDialog() {
	if v.mangaDialog != nil {
		return
	}
	if v.mangaComicOnly {
		v.setMangaMode(!v.mangaMode, MangaScopeComic)
		return
	}
	v.mangaDialog = showMangaModeDialog(v.win, v.mangaMode,
		func(scope MangaScope) { v.setMangaMode(!v.mangaMode, scope) },
		func() { v.mangaDialog = nil })
}

// setMangaMode applies a manga dialog choice immediately, reflows the
// current spread (slot order depends on it), and reports it.
func (v *View) setMangaMode(on bool, scope MangaScope) {
	v.mangaMode = on
	v.applyMangaChrome()
	v.syncContinueIndicator()
	if v.pageMode != PageDisplaySingle && v.pageMode != PageDisplayContinuous {
		v.turnToSpread(v.state.CurrentPage())
	}
	if v.onMangaModeChanged != nil {
		v.onMangaModeChanged(on, scope)
	}
}

// turnLeft/turnRight map physical direction to reading direction.
func (v *View) turnLeft() {
	if v.mangaMode {
		v.nextPage()
	} else {
		v.prevPage()
	}
}

func (v *View) turnRight() {
	if v.mangaMode {
		v.prevPage()
	} else {
		v.nextPage()
	}
}

// canContinueToNextIssue reports whether a forward action should skip
// straight to the next comic right now: Auto-continue is on, there's a
// next comic (or skipComic would close this, the folder's last comic,
// with nowhere to open next), the bars are up, and the book's true last
// page is what's showing. Shared by showBarsOrContinueToNextIssue,
// syncContinueIndicator, and pageAreaTapped. Checks barsShown, not
// topBar.Visible() -- animateBars only flips the latter once its
// slide-out animation visually completes, so it can read stale-true for
// up to barsSlideOutDuration after hideBars() runs.
func (v *View) canContinueToNextIssue() bool {
	return v.continueToNextIssue && v.hasNextComic && v.barsShown &&
		v.state.CurrentPage() == v.state.PageCount()-1
}

// canContinueToPreviousIssue mirrors canContinueToNextIssue for the
// backward direction: page 0 instead of the true last page.
func (v *View) canContinueToPreviousIssue() bool {
	return v.continueToNextIssue && v.hasPreviousComic && v.barsShown &&
		v.state.CurrentPage() == 0
}

// showBarsOrContinueToNextIssue is nextPage/nextPageAuto's shared
// already-at-the-end handler: skip to the next comic if eligible (see
// canContinueToNextIssue), otherwise just show the bars.
func (v *View) showBarsOrContinueToNextIssue() {
	if v.canContinueToNextIssue() {
		v.skipComic(v.onSkipNext)
		return
	}
	v.showBars()
}

// showBarsOrContinueToPreviousIssue mirrors showBarsOrContinueToNextIssue
// for prevPage/prevPageAuto's already-at-page-0 case.
func (v *View) showBarsOrContinueToPreviousIssue() {
	if v.canContinueToPreviousIssue() {
		v.skipComic(v.onSkipPrevious)
		return
	}
	v.showBars()
}

// syncContinueIndicator shows continueIndicator/continuePrevIndicator
// exactly when canContinueToNextIssue/canContinueToPreviousIssue does.
// Called from showSpread and showBars, not hideBars -- see its comment.
// Manga mode swaps which edge's widget means next vs previous.
func (v *View) syncContinueIndicator() {
	nextInd, prevInd := v.continueIndicator, v.continuePrevIndicator
	if v.mangaMode {
		nextInd, prevInd = prevInd, nextInd
	}
	if v.canContinueToNextIssue() {
		nextInd.Show()
	} else {
		nextInd.Hide()
	}
	if v.canContinueToPreviousIssue() {
		prevInd.Show()
	} else {
		prevInd.Hide()
	}
}

// showProgressRingWanted reports whether the progressRing widget should
// be visible at all: true if either "Show circular
// progress bar" or "Always show page number" is on. The ring circle and
// page-number text each then independently show/hide within that via
// progressRing.SetShowRing/SetShowPageNumber.
func (v *View) showProgressRingWanted() bool {
	return v.showProgressRing || v.showPageNumber
}

// turnToSpread fetches and displays the spread containing target (any
// raw page index -- Home/End/slider-seek/mode-switch/Reading-Settings-
// auto-detect-toggle/open all funnel through this one path).
//
// Single-page mode, and two-page mode with auto-detect off, run
// turnToSpreadPlain: today's unmodified spreadFor-driven resolution,
// completely untouched by this function. Two-page mode with auto-detect
// on runs turnToSpreadAuto instead (view_autodetect.go), which
// additionally checks each candidate page's aspect ratio and may show
// fewer pages than spreadFor's naive pairing would.
func (v *View) turnToSpread(target int) {
	if v.pageMode == PageDisplayContinuous {
		v.continuous.JumpToPage(target)
		return
	}
	if v.pageMode == PageDisplaySingle || !v.autoDetectSpreads {
		v.turnToSpreadPlain(target)
		return
	}
	v.turnToSpreadAuto(target)
}

// spreadResult carries turnToSpreadPlain's worker-goroutine fetch back to
// its UI-goroutine callback (see engineworker.Worker.Submit's any-typed
// result convention). Used only by the plain path -- the auto-detect
// path uses spread.go's spreadResolution instead (see
// view_autodetect.go).
type spreadResult struct {
	left, right                   image.Image
	hasRight                      bool
	leftFailed, rightFailed       bool
	leftAnimBytes, rightAnimBytes []byte
}

// turnToSpreadPlain is today's unmodified resolution: pure
// index-parity pairing via spreadFor, no wide-page detection. Never
// reads or writes curSpread/spreadAnchors -- those belong exclusively to
// the auto-detect path (see turnToSpreadAuto).
func (v *View) turnToSpreadPlain(target int) {
	if v.busy {
		return
	}
	total := v.state.PageCount()
	if target < 0 || target >= total {
		return
	}
	left, right, hasRight := spreadFor(v.pageMode, total, target)
	atEnd := v.landAtEnd
	v.landAtEnd = false

	v.busy = true
	v.worker.Submit(func() (any, error) {
		leftImg, err := v.state.SetCurrentPage(left)
		leftFailed := false
		if err != nil {
			if !errors.Is(err, comic.ErrPageLoadFailed) {
				return nil, err
			}
			leftFailed = true
		}
		leftAnimBytes, err := v.fetchAnimBytes(left)
		if err != nil {
			leftFailed = true
			leftAnimBytes = nil
		}

		var rightImg image.Image
		var rightAnimBytes []byte
		rightFailed := false
		if hasRight {
			rightImg, err = v.state.PeekPage(right)
			if err != nil {
				if !errors.Is(err, comic.ErrPageLoadFailed) {
					return nil, err
				}
				rightFailed = true
			}
			rightAnimBytes, err = v.fetchAnimBytes(right)
			if err != nil {
				rightFailed = true
				rightAnimBytes = nil
			}
		}
		if err := v.syncCurrentPageForSpread(target, left, right, hasRight, total); err != nil {
			return nil, err
		}
		return spreadResult{left: leftImg, right: rightImg, hasRight: hasRight, leftFailed: leftFailed, rightFailed: rightFailed,
			leftAnimBytes: leftAnimBytes, rightAnimBytes: rightAnimBytes}, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			v.busy = false
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			res := result.(spreadResult)
			v.pageArea.JumpToEdge(atEnd)
			v.showSpread(res.left, res.right, res.hasRight, false, res.leftFailed, res.rightFailed, res.leftAnimBytes, res.rightAnimBytes)
		})
	})
}

// syncCurrentPageForSpread corrects the Engine's persisted current page
// after a spread has been resolved (left, right, hasRight -- from
// spreadFor for the plain path, or resolveArbitrary/resolveFrom's
// spreadResolution for the auto-detect path).
func (v *View) syncCurrentPageForSpread(target, left, right int, hasRight bool, total int) error {
	desired := desiredCurrentPage(target, left, right, hasRight, total)
	if desired == left {
		return nil
	}
	_, err := v.state.SetCurrentPage(desired)
	if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
		return err
	}
	return nil
}

// nextPage/prevPage step from whatever's actually on screen. Single-page
// mode, and two-page mode with auto-detect off, recompute the current
// spread's boundary from v.state.CurrentPage() via spreadFor alone --
// exactly today's existing behavior, unchanged, since pure index-parity
// pairing never needs anything more than the current page number to
// know its neighbors. Two-page mode with auto-detect on can't do that
// (see view_autodetect.go's package doc), so it steps from
// spreadAnchors/curSpread directly instead. Advancing past the book's
// true last page shows the bars instead of doing nothing -- see
// showBarsOrContinueToNextIssue.
func (v *View) nextPage() {
	if v.pageMode == PageDisplayContinuous {
		v.continuousInput(v.continuous.NextPage(), true)
		return
	}
	if v.pageMode == PageDisplaySingle || !v.autoDetectSpreads {
		if v.busy {
			return
		}
		total := v.state.PageCount()
		left, right, hasRight := spreadFor(v.pageMode, total, v.state.CurrentPage())
		rightmost := left
		if hasRight {
			rightmost = right
		}
		target := rightmost + 1
		if target >= total {
			v.showBarsOrContinueToNextIssue()
			return
		}
		v.turnToSpreadPlain(target)
		return
	}
	v.nextPageAuto()
}

func (v *View) prevPage() {
	if v.pageMode == PageDisplayContinuous {
		v.continuousInput(v.continuous.PrevPage(), false)
		return
	}
	if v.pageMode == PageDisplaySingle || !v.autoDetectSpreads {
		if v.busy {
			return
		}
		total := v.state.PageCount()
		left, _, _ := spreadFor(v.pageMode, total, v.state.CurrentPage())
		if left <= 0 {
			v.showBarsOrContinueToPreviousIssue()
			return
		}
		v.landAtEnd = true
		v.turnToSpreadPlain(left - 1)
		return
	}
	v.prevPageAuto()
}

// seekPage jumps toward page (0-based): progressBar's onSeek callback,
// fired once a slider drag or tap completes (see progressbar.go), not on
// every intermediate position during a drag; also typedKey's Home/End
// handler (page 0 / v.state.PageCount()-1). turnToSpread resolves
// whatever spread contains page, so seeking to a mid-spread index in a
// two-page mode snaps to that spread's left/right pair.
func (v *View) seekPage(page int) {
	v.turnToSpread(page)
}

// closeComicThen clears the key handler and stops the bars-hide timer
// (before the async close, so the Reader stops responding to navigation
// input the instant an exit path is chosen, not after a round trip to
// the worker goroutine), stops and hides both animated-GIF widgets (an
// animated page's playback goroutine otherwise loops forever for a
// LoopCount==0 GIF and never exits on its own -- see showPageSlot, which
// also never reuses a widget instance across pages for the same reason),
// closes the current comic, then calls then regardless of whether
// that close reported an error (Engine.CloseComic clears its session
// either way -- see enginestate.State.CloseComic -- so there's always a
// clean slate to proceed from; a close failure just means the final
// checkpoint may not have made it to library.ydb, which dialog.ShowError
// surfaces without blocking navigation) -- shared by back() (returns to
// the Library view) and skipComic() (opens a neighboring comic instead).
func (v *View) closeComicThen(then func()) {
	v.closing = true
	v.win.Canvas().SetOnTypedKey(nil)
	if v.barsHideTimer != nil {
		v.barsHideTimer.Stop()
	}
	if v.cursorHideTimer != nil {
		v.cursorHideTimer.Stop()
	}
	if v.resizeDebounceTimer != nil {
		v.resizeDebounceTimer.Stop()
	}
	if v.shieldTimer != nil {
		v.shieldTimer.Stop()
	}
	if v.scrollbarHideTimer != nil {
		v.scrollbarHideTimer.Stop()
	}
	v.pageGIFLeft.Stop()
	v.pageGIFLeft.Hide()
	v.pageGIFRight.Stop()
	v.pageGIFRight.Hide()
	v.continuous.Release()
	v.forceShowCursor()
	v.worker.Submit(func() (any, error) {
		return nil, v.state.CloseComic()
	}, func(_ any, err error) {
		v.rawDispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
			}
			then()
			// After then() has swapped the window away, so nothing blanks
			// on screen: Fyne can keep the closed view reachable for a
			// while (its renderer cache, last-hovered object), and the
			// displayed pages are ~tens of MB each.
			v.pageImageLeft.Image = nil
			v.pageImageRight.Image = nil
		})
	})
}

// WindowFocusLost shows the click shield, so the click that refocuses
// the window doesn't act on the Reader.
func (v *View) WindowFocusLost() {
	if v.shieldTimer != nil {
		v.shieldTimer.Stop()
	}
	v.clickShield.Show()
}

// WindowFocusGained hides the shield after clickShieldGrace unless the
// activating click's press has landed on it (it then hides on release),
// so focus regained without a click doesn't eat the next one.
func (v *View) WindowFocusGained() {
	if v.shieldTimer != nil {
		v.shieldTimer.Stop()
	}
	v.shieldTimer = time.AfterFunc(clickShieldGrace, func() {
		v.dispatch(func() {
			if !v.clickShield.pressed {
				v.clickShield.Hide()
			}
		})
	})
}

// back closes the current comic and returns to the Library view.
// CloseThen closes the comic exactly like back(), then runs then instead
// of OnBack -- for the app opening a different file into the Reader.
func (v *View) CloseThen(then func()) {
	v.closeComicThen(then)
}

func (v *View) back() {
	v.closeComicThen(v.onBack)
}

// skipComic is prevBtn/nextBtn's tap handler (see newProgressBar):
// closes the current comic exactly like back() does, then -- once that
// finishes -- hands off to onSkip (Options.OnSkipPrevious/OnSkipNext),
// which owns finding and opening the neighboring comic
// (cmd/longbox-reader's onSkipComic).
func (v *View) skipComic(onSkip func()) {
	if onSkip == nil {
		return
	}
	v.closeComicThen(onSkip)
}
