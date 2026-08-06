package reader

import (
	"image"
	"image/color"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/engineworker"
)

// testPage returns a real, tiny (1x1) decoded image -- the Engine now
// hands View already-decoded pixels (see engine/comic.Session), so
// tests no longer need to round-trip through PNG encode/decode the way
// they did when Engine returned raw bytes. Every call returns a
// pixel-identical image since these tests only assert on page count/
// labels, never on image content.
func testPage() image.Image {
	return image.NewRGBA(image.Rect(0, 0, 1, 1))
}

func testPages(n int) []image.Image {
	pages := make([]image.Image, n)
	for i := range pages {
		pages[i] = testPage()
	}
	return pages
}

type fakeEngine struct {
	pages       []image.Image
	current     int
	nextErr     error
	prevErr     error
	seekErr     error
	closeErr    error
	closeCalled bool
}

func (f *fakeEngine) NextPage() (image.Image, error) {
	if f.nextErr != nil {
		return nil, f.nextErr
	}
	f.current++
	return f.pages[f.current], nil
}

func (f *fakeEngine) PrevPage() (image.Image, error) {
	if f.prevErr != nil {
		return nil, f.prevErr
	}
	f.current--
	return f.pages[f.current], nil
}

func (f *fakeEngine) SetCurrentPage(i int) (image.Image, error) {
	if f.seekErr != nil {
		return nil, f.seekErr
	}
	f.current = i
	return f.pages[f.current], nil
}

func (f *fakeEngine) PageCount() int   { return len(f.pages) }
func (f *fakeEngine) CurrentPage() int { return f.current }
func (f *fakeEngine) CloseComic() error {
	f.closeCalled = true
	return f.closeErr
}

// newTestView builds a View wired to a channel-based dispatch, same
// reasoning as internal/library's identically-named helper: Fyne's test
// driver doesn't marshal fyne.Do the way the real desktop driver does, so
// tests route dispatch through a channel drained on the test's own
// goroutine instead. backgroundWhite defaults to false (black) and
// onBackgroundColorChanged to nil -- see newTestViewWithBackground for
// tests that need to control or observe those.
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, onBack, false, nil, false, nil, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithBackground is newTestView plus explicit control over the
// background-color constructor param and its change callback, for tests
// that exercise the Reading Settings background-color feature.
func newTestViewWithBackground(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, backgroundWhite bool, onBackgroundColorChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, func() {}, backgroundWhite, onBackgroundColorChanged, false, nil, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithPages is newTestView plus explicit control over the
// twoPageMode constructor param and its change callback, for tests that
// exercise the pages-per-screen dropdown.
func newTestViewWithPages(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, twoPageMode bool, onPagesPerScreenChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, func() {}, false, nil, twoPageMode, onPagesPerScreenChanged, func(fn func()) { pending <- fn })
	return v, pending
}

func drainOne(t *testing.T, pending chan func()) {
	t.Helper()
	select {
	case fn := <-pending:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("expected a dispatched UI update, got none within 2s")
	}
}

func TestView_ShowsFirstPageAndTitle(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(2), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	comic := yacreader.Comic{Title: "Saga 01"}
	v, _ := newTestView(win, worker, engine, comic, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	if v.topBar.titleLabel.Text != "Saga 01" {
		t.Errorf("topBar.titleLabel.Text = %q, want %q", v.topBar.titleLabel.Text, "Saga 01")
	}
	if v.progressBar.currentLabel.Text != "1" {
		t.Errorf("progressBar.currentLabel.Text = %q, want %q", v.progressBar.currentLabel.Text, "1")
	}
	if v.progressBar.totalLabel.Text != "2" {
		t.Errorf("progressBar.totalLabel.Text = %q, want %q", v.progressBar.totalLabel.Text, "2")
	}
}

func TestView_NextPage_UpdatesProgressBar(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.nextPage()
	drainOne(t, pending)

	if v.progressBar.currentLabel.Text != "2" {
		t.Errorf("progressBar.currentLabel.Text = %q, want %q", v.progressBar.currentLabel.Text, "2")
	}
	if v.progressBar.slider.Value != 1 {
		t.Errorf("progressBar.slider.Value = %v, want 1", v.progressBar.slider.Value)
	}
}

func TestView_PrevPage_UpdatesProgressBar(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(2), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.prevPage()
	drainOne(t, pending)

	if v.progressBar.currentLabel.Text != "1" {
		t.Errorf("progressBar.currentLabel.Text = %q, want %q", v.progressBar.currentLabel.Text, "1")
	}
}

// TestView_DraggingSlider_SeeksAndUpdatesProgressBar is the end-to-end
// integration test for the drag-to-seek path: invoking the slider's
// OnSeek callback directly simulates a completed drag or tap (see
// seekslider_test.go for the geometry that leads to OnSeek firing in a
// real interaction), exercising progressBar's onSeek -> View.seekPage ->
// the worker -> Engine.SetCurrentPage -> showPage round trip exactly as
// a real drag would.
func TestView_DraggingSlider_SeeksAndUpdatesProgressBar(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(5), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.progressBar.slider.OnSeek(3)
	drainOne(t, pending)

	if engine.current != 3 {
		t.Errorf("engine.current = %d, want 3 (seek should reach the Engine)", engine.current)
	}
	if v.progressBar.currentLabel.Text != "4" {
		t.Errorf("progressBar.currentLabel.Text = %q, want %q", v.progressBar.currentLabel.Text, "4")
	}
}

func TestView_NextPage_WhileBusy_SecondCallIgnored(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.nextPage() // busy = true, submitted to the worker
	v.nextPage() // should be ignored: busy is still true
	drainOne(t, pending)

	if engine.current != 1 {
		t.Errorf("engine.current = %d, want 1 (second nextPage() while busy should have been ignored)", engine.current)
	}
}

func TestView_Back_ClosesComicThenCallsOnBack(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	backCalled := false
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() { backCalled = true })
	win.SetContent(v.CanvasObject())

	v.back()
	drainOne(t, pending)

	if !engine.closeCalled {
		t.Error("CloseComic() was not called")
	}
	if !backCalled {
		t.Error("onBack callback was not invoked")
	}
}

func TestView_Back_ClearsKeyHandler(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	if win.Canvas().OnTypedKey() == nil {
		t.Fatal("OnTypedKey() = nil before back(), want the Reader's key handler installed")
	}

	v.back()
	drainOne(t, pending)

	if win.Canvas().OnTypedKey() != nil {
		t.Error("OnTypedKey() != nil after back(), want it cleared so Library doesn't inherit Reader's key handling")
	}
}

func TestView_KeyBindings_NavigateAndBack(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	backCalled := false
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() { backCalled = true })
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyRight})
	drainOne(t, pending)
	if v.progressBar.currentLabel.Text != "2" {
		t.Fatalf("after KeyRight, progressBar.currentLabel.Text = %q, want %q", v.progressBar.currentLabel.Text, "2")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeySpace})
	drainOne(t, pending)
	if v.progressBar.currentLabel.Text != "3" {
		t.Fatalf("after KeySpace, progressBar.currentLabel.Text = %q, want %q", v.progressBar.currentLabel.Text, "3")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyLeft})
	drainOne(t, pending)
	if v.progressBar.currentLabel.Text != "2" {
		t.Fatalf("after KeyLeft, progressBar.currentLabel.Text = %q, want %q", v.progressBar.currentLabel.Text, "2")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyEscape})
	drainOne(t, pending)
	if !backCalled {
		t.Error("KeyEscape should trigger back navigation")
	}
}

// TestView_KeyHomeEnd_JumpsToFirstAndLastPage covers the Home/End
// bindings: jump straight to the first/last page rather than stepping
// one page at a time.
func TestView_KeyHomeEnd_JumpsToFirstAndLastPage(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(5), current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyEnd})
	drainOne(t, pending)
	if engine.current != 4 {
		t.Fatalf("after KeyEnd, engine.current = %d, want 4 (last page index)", engine.current)
	}
	if v.progressBar.currentLabel.Text != "5" {
		t.Fatalf("after KeyEnd, progressBar.currentLabel.Text = %q, want %q", v.progressBar.currentLabel.Text, "5")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyHome})
	drainOne(t, pending)
	if engine.current != 0 {
		t.Fatalf("after KeyHome, engine.current = %d, want 0 (first page index)", engine.current)
	}
	if v.progressBar.currentLabel.Text != "1" {
		t.Fatalf("after KeyHome, progressBar.currentLabel.Text = %q, want %q", v.progressBar.currentLabel.Text, "1")
	}
}

// TestView_KeyF_TogglesFullScreen covers the fullscreen toggle. F never
// touches topBar/progressBar visibility -- both bars are governed solely
// by the show/hide interaction (Enter/Return, a center-zone tap, Escape,
// or any tap while shown -- see TestView_KeyEnter_TogglesBars,
// TestView_TapCenterZone_WhileHidden_ShowsBars), the same in fullscreen
// or windowed mode.
func TestView_KeyF_TogglesFullScreen(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyF})
	if !win.FullScreen() {
		t.Fatal("FullScreen() = false after F, want true")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyF})
	if win.FullScreen() {
		t.Fatal("FullScreen() = true after second F, want false")
	}
}

// TestView_Escape_WhileFullScreen_ExitsFullScreenNotBack covers the
// design spec's "Escape's behavior depends on state: while fullscreen,
// it exits fullscreen first ... pressed again ... it returns to the
// Library view."
func TestView_Escape_WhileFullScreen_ExitsFullScreenNotBack(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	backCalled := false
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() { backCalled = true })
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()
	handler(&fyne.KeyEvent{Name: fyne.KeyF})
	if !win.FullScreen() {
		t.Fatal("setup: FullScreen() = false after F, want true")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyEscape})

	if win.FullScreen() {
		t.Error("FullScreen() = true after Escape while fullscreen, want false (exit fullscreen, not back)")
	}
	if backCalled {
		t.Error("onBack was called on the Escape that should only have exited fullscreen")
	}
}

// TestView_Bars_AutoHideAfterDelay overrides the package-level
// progressBarHideDelay to a tiny duration so the test doesn't actually
// wait 3 real seconds -- drainOne blocks until the timer's dispatched
// hide arrives, so no explicit sleep is needed either. Both bars share
// the same timer, so both must hide together.
func TestView_Bars_AutoHideAfterDelay(t *testing.T) {
	original := progressBarHideDelay
	progressBarHideDelay = 10 * time.Millisecond
	defer func() { progressBarHideDelay = original }()

	originalAutoHide := autoHideBarsEnabled
	autoHideBarsEnabled = true
	defer func() { autoHideBarsEnabled = originalAutoHide }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.showBars()
	drainOne(t, pending)

	if v.progressBar.Visible() {
		t.Error("progressBar.Visible() = true after the hide delay elapsed, want false")
	}
	if v.topBar.Visible() {
		t.Error("topBar.Visible() = true after the hide delay elapsed, want false")
	}
}

// TestView_ShowBars_ResizesToCurrentWindowSize_AfterHiddenDuringResize is
// the regression test for a real layout bug: container.NewBorder skips
// resizing its top/bottom/left/right children while they're Hidden (see
// layout.NewBorderLayout's Layout implementation) -- so if topBar/
// progressBar were hidden at the moment the window resized (e.g. an F
// fullscreen toggle after they'd already auto-hidden), they kept
// whatever stale width they'd last been resized to. Showing them again
// afterward would then draw them either short of the window's new right
// edge (window grew) or overflowing past it (window shrank), because
// nothing had ever told the Border to recompute their size for the
// window's current dimensions. showBars must force that recomputation
// itself.
func TestView_ShowBars_ResizesToCurrentWindowSize_AfterHiddenDuringResize(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(400, 400))
	v.container.Refresh()

	v.topBar.Hide()
	v.progressBar.Hide()

	// Simulate an F fullscreen toggle: the window resizes while both
	// bars are hidden.
	win.Resize(fyne.NewSize(800, 600))

	v.showBars()

	wantWidth := v.container.Size().Width
	if w := v.topBar.Size().Width; w != wantWidth {
		t.Errorf("topBar.Size().Width = %v after showBars() following a resize while hidden, want %v (the window's current width)", w, wantWidth)
	}
	if w := v.progressBar.Size().Width; w != wantWidth {
		t.Errorf("progressBar.Size().Width = %v after showBars() following a resize while hidden, want %v (the window's current width)", w, wantWidth)
	}
}

// TestView_ProgressBar_OverlaysWithoutShrinkingPageImage is the
// regression test for a real layout bug: the progress bar originally
// shared the same container.NewBorder as the page image, so Border
// layout reserved space for it whenever it was Visible(), shrinking the
// image's height every time the bar faded in and growing it back when
// it faded out. The bar must instead float over the image (its own
// Stack layer, positioned by an inner Border with only a bottom child),
// so the image's size never depends on the progress bar's visibility.
func TestView_ProgressBar_OverlaysWithoutShrinkingPageImage(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(400, 400))

	v.progressBar.Hide()
	v.container.Refresh()
	hiddenHeight := v.pageImage.Size().Height

	v.progressBar.Show()
	v.container.Refresh()
	shownHeight := v.pageImage.Size().Height

	if shownHeight != hiddenHeight {
		t.Errorf("pageImage height = %v while progress bar shown, want %v (unchanged from hidden) -- the bar should overlay, not reserve layout space", shownHeight, hiddenHeight)
	}
}

// TestView_TopBar_OverlaysWithoutShrinkingPageImage is topBar's
// counterpart to TestView_ProgressBar_OverlaysWithoutShrinkingPageImage:
// before this package's overlay-bar restructuring, the title bar shared
// a container.NewBorder with the page image directly, so toggling its
// visibility (originally only via fullscreen) resized the image. Now
// that the top bar shows/hides together with the progress bar on every
// Enter/tap/Escape cycle, not just on fullscreen toggle, that old bug
// would otherwise resurface far more often.
func TestView_TopBar_OverlaysWithoutShrinkingPageImage(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(400, 400))

	v.topBar.Hide()
	v.container.Refresh()
	hiddenHeight := v.pageImage.Size().Height

	v.topBar.Show()
	v.container.Refresh()
	shownHeight := v.pageImage.Size().Height

	if shownHeight != hiddenHeight {
		t.Errorf("pageImage height = %v while top bar shown, want %v (unchanged from hidden) -- the bar should overlay, not reserve layout space", shownHeight, hiddenHeight)
	}
}

// TestView_InitialBackgroundColor_FromConstructorParam confirms New's
// backgroundWhite param seeds pageArea's letterbox background --
// defaulting to black is enforced by the caller (cmd/longbox-reader's
// Config.ReaderBackgroundWhite zero value), not by View itself.
func TestView_InitialBackgroundColor_FromConstructorParam(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithBackground(win, worker, engine, yacreader.Comic{}, testPage(), true, nil)

	if v.pageArea.bg.FillColor != color.White {
		t.Errorf("pageArea.bg.FillColor = %v, want white (backgroundWhite=true passed to New)", v.pageArea.bg.FillColor)
	}
}

// TestView_SetBackgroundWhite_UpdatesPageAreaAndCallsCallback covers the
// Reading Settings toggle's effect (see readingsettings.go/topbar.go's
// settings cog): applying immediately means the page area's letterbox
// color must change right away, and the change must be reported back to
// the caller (main.go persists it to config.json) via
// onBackgroundColorChanged.
func TestView_SetBackgroundWhite_UpdatesPageAreaAndCallsCallback(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var called bool
	var gotWhite bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithBackground(win, worker, engine, yacreader.Comic{}, testPage(), false, func(white bool) {
		called = true
		gotWhite = white
	})

	v.setBackgroundWhite(true)

	if v.pageArea.bg.FillColor != color.White {
		t.Errorf("pageArea.bg.FillColor = %v after setBackgroundWhite(true), want white", v.pageArea.bg.FillColor)
	}
	if !called || !gotWhite {
		t.Errorf("onBackgroundColorChanged called = %v with %v, want true with true", called, gotWhite)
	}
}

// TestView_BackButton_Tapped_TriggersBack confirms the always-visible
// back button (see backbutton.go) is wired to the same back() path as
// the old in-bar button was -- closing the comic and calling onBack.
func TestView_BackButton_Tapped_TriggersBack(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	backCalled := false
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() { backCalled = true })
	win.SetContent(v.CanvasObject())

	v.backButton.Tapped(&fyne.PointEvent{})
	drainOne(t, pending)

	if !engine.closeCalled || !backCalled {
		t.Errorf("closeCalled = %v, backCalled = %v, want both true", engine.closeCalled, backCalled)
	}
}

// TestView_BackButton_TracksBarVisibility_AcrossShowAndAutoHide is the
// integration test for the sync between View's shared bars timer and
// backButton's color scheme: while topBar/progressBar are visible, the
// back button matches them (black/white) regardless of the page
// background; once they auto-hide, it switches to blending with the
// page's own background color. Also confirms the button itself never
// hides, unlike the two fading bars.
func TestView_BackButton_TracksBarVisibility_AcrossShowAndAutoHide(t *testing.T) {
	original := progressBarHideDelay
	progressBarHideDelay = 10 * time.Millisecond
	defer func() { progressBarHideDelay = original }()

	originalAutoHide := autoHideBarsEnabled
	autoHideBarsEnabled = true
	defer func() { autoHideBarsEnabled = originalAutoHide }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithBackground(win, worker, engine, yacreader.Comic{}, testPage(), true, nil)
	win.SetContent(v.CanvasObject())

	if v.backButton.bg.FillColor != color.White {
		t.Errorf("backButton.bg.FillColor = %v immediately after construction, want white (menus start hidden, matching the white page background)", v.backButton.bg.FillColor)
	}

	v.showBars()
	drainOne(t, pending) // the auto-hide timer fires and hides both bars

	if v.backButton.bg.FillColor != color.White {
		t.Errorf("backButton.bg.FillColor = %v after bars auto-hid, want white (matches the page's white background)", v.backButton.bg.FillColor)
	}
	if !v.backButton.Visible() {
		t.Error("backButton.Visible() = false after bars auto-hid, want true -- it never hides")
	}
}

// TestView_SetBackgroundWhite_SyncsBackButtonPageColor confirms a
// Reading Settings background-color change also updates backButton's
// own page-matching scheme, not just pageArea's letterbox color.
func TestView_SetBackgroundWhite_SyncsBackButtonPageColor(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithBackground(win, worker, engine, yacreader.Comic{}, testPage(), false, nil)
	win.SetContent(v.CanvasObject())

	v.setBackgroundWhite(true)
	v.backButton.SetBarVisible(false) // simulate the bars having already faded

	if v.backButton.bg.FillColor != color.White {
		t.Errorf("backButton.bg.FillColor = %v, want white after setBackgroundWhite(true) while bars hidden", v.backButton.bg.FillColor)
	}
}

// TestView_TwoPageMode_SeedsDropdownAndInvokesCallback confirms New's
// twoPageMode param seeds topBar's dropdown to the right option, and
// that changing the selection reports back through
// onPagesPerScreenChanged -- the same round trip
// TestView_SetBackgroundWhite_UpdatesPageAreaAndCallsCallback covers for
// the background-color toggle.
func TestView_TwoPageMode_SeedsDropdownAndInvokesCallback(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var called bool
	var got bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithPages(win, worker, engine, yacreader.Comic{}, testPage(), true, func(twoPage bool) {
		called = true
		got = twoPage
	})
	win.SetContent(v.CanvasObject())

	if v.topBar.pagesDropdown.Selected != 1 {
		t.Errorf("topBar.pagesDropdown.Selected = %d, want 1 (twoPageMode=true seeds index 1)", v.topBar.pagesDropdown.Selected)
	}

	v.topBar.pagesDropdown.Tapped(&fyne.PointEvent{})
	v.topBar.pagesDropdown.rows[0].Tapped(&fyne.PointEvent{})

	if !called || got {
		t.Errorf("onPagesPerScreenChanged called = %v with %v, want true with false", called, got)
	}
}

// TestView_MenusStartHidden confirms the reader opens with topBar,
// progressBar, and the page overlay all hidden -- Enter/Return or a
// center-zone tap is the only way to bring them up, from the very first
// frame (see newView's v.hideBars() call).
func TestView_MenusStartHidden(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	if v.topBar.Visible() {
		t.Error("topBar.Visible() = true immediately after newView, want false")
	}
	if v.progressBar.Visible() {
		t.Error("progressBar.Visible() = true immediately after newView, want false")
	}
	if v.pageArea.dismissOverlay.Visible() {
		t.Error("pageArea.dismissOverlay.Visible() = true immediately after newView, want false")
	}
}

// TestView_KeyEnter_TogglesBars covers the Enter/Return binding that
// replaces the old KeyUp show trigger: shows the menus (plus the
// dismiss overlay) if hidden, hides them again if already shown.
func TestView_KeyEnter_TogglesBars(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if !v.topBar.Visible() || !v.progressBar.Visible() || !v.pageArea.dismissOverlay.Visible() {
		t.Fatal("bars/overlay not all shown after KeyReturn while hidden")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if v.topBar.Visible() || v.progressBar.Visible() || v.pageArea.dismissOverlay.Visible() {
		t.Error("bars/overlay not all hidden after a second KeyReturn (toggle)")
	}
}

// TestView_TapCenterZone_WhileHidden_ShowsBars mirrors
// TestView_KeyEnter_TogglesBars for the tap trigger.
func TestView_TapCenterZone_WhileHidden_ShowsBars(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageAreaTapped(tapZoneCenter)

	if !v.topBar.Visible() || !v.progressBar.Visible() {
		t.Error("bars not shown after a center-zone tap while hidden")
	}
	if engine.current != 0 {
		t.Errorf("engine.current = %d after a center-zone tap, want unchanged 0 (no page turn)", engine.current)
	}
}

// TestView_TapLeftAndRightZone_WhileHidden_TurnsPage confirms the
// left/right thirds still navigate pages when the menus are hidden --
// pageArea's click zones shrank from halves to thirds, but this
// behavior itself is unchanged.
func TestView_TapLeftAndRightZone_WhileHidden_TurnsPage(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageAreaTapped(tapZoneRight)
	drainOne(t, pending)
	if engine.current != 2 {
		t.Fatalf("engine.current = %d after right-zone tap, want 2 (next page)", engine.current)
	}

	v.pageAreaTapped(tapZoneLeft)
	drainOne(t, pending)
	if engine.current != 1 {
		t.Fatalf("engine.current = %d after left-zone tap, want 1 (prev page)", engine.current)
	}
}

// TestView_TapAnyZone_WhileShown_HidesBarsWithoutPageTurn confirms that
// once the menus are up, a tap anywhere on the page area just dismisses
// them -- no page turn on that same click, regardless of which zone was
// tapped.
func TestView_TapAnyZone_WhileShown_HidesBarsWithoutPageTurn(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.showBars()
	v.pageAreaTapped(tapZoneRight)

	if v.topBar.Visible() || v.progressBar.Visible() {
		t.Error("bars still shown after a tap while shown, want hidden")
	}
	if engine.current != 1 {
		t.Errorf("engine.current = %d after a right-zone tap while shown, want unchanged 1 (no page turn)", engine.current)
	}
}

// TestView_KeyEscape_MenusShownAndFullscreen_Precedence covers the
// resolved precedence: menus shown takes priority over fullscreen, which
// takes priority over back -- one Escape resolves one concern at a time.
func TestView_KeyEscape_MenusShownAndFullscreen_Precedence(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	backCalled := false
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() { backCalled = true })
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()
	handler(&fyne.KeyEvent{Name: fyne.KeyF})
	if !win.FullScreen() {
		t.Fatal("setup: FullScreen() = false after F, want true")
	}
	v.showBars()

	handler(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if v.topBar.Visible() {
		t.Error("topBar.Visible() = true after first Escape, want false (hides menus first)")
	}
	if !win.FullScreen() {
		t.Error("FullScreen() = false after first Escape, want still true (menus took priority)")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if win.FullScreen() {
		t.Error("FullScreen() = true after second Escape, want false (exits fullscreen)")
	}
	if backCalled {
		t.Error("onBack called after second Escape, want not yet (fullscreen took priority over back)")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyEscape})
	// v.back() dispatches its onBack call asynchronously via the worker
	// (see View.back) -- drainOne runs that dispatched closure, same as
	// every other test here that exercises a path through the worker
	// (e.g. TestView_KeyBindings_NavigateAndBack's own KeyEscape case).
	// Without this, backCalled can never become true and the assertion
	// below fails every run.
	drainOne(t, pending)
	if !backCalled {
		t.Error("onBack not called after third Escape, want true (back to Library)")
	}
}
