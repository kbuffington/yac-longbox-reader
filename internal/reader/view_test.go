package reader

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/engineworker"
)

// testPage returns real, decodable (1x1) PNG bytes -- canvas.Image
// decodes its Resource eagerly, even under Fyne's headless test driver,
// so a placeholder like []byte("page0") logs a "Fyne error: Failed to
// load image" on every showPage() call. Every call returns pixel-
// identical bytes since these tests only assert on page count/labels,
// never on image content.
func testPage() []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func testPages(n int) [][]byte {
	pages := make([][]byte, n)
	for i := range pages {
		pages[i] = testPage()
	}
	return pages
}

type fakeEngine struct {
	pages       [][]byte
	current     int
	nextErr     error
	prevErr     error
	seekErr     error
	closeErr    error
	closeCalled bool
}

func (f *fakeEngine) NextPage() ([]byte, error) {
	if f.nextErr != nil {
		return nil, f.nextErr
	}
	f.current++
	return f.pages[f.current], nil
}

func (f *fakeEngine) PrevPage() ([]byte, error) {
	if f.prevErr != nil {
		return nil, f.prevErr
	}
	f.current--
	return f.pages[f.current], nil
}

func (f *fakeEngine) SetCurrentPage(i int) ([]byte, error) {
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
// goroutine instead.
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage []byte, onBack func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, onBack, func(fn func()) { pending <- fn })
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

	if v.titleLabel.Text != "Saga 01" {
		t.Errorf("titleLabel.Text = %q, want %q", v.titleLabel.Text, "Saga 01")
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

// TestView_KeyF_TogglesFullScreenAndTitleBar covers the fullscreen
// toggle: F both flips the window's fullscreen state and hides/shows the
// title bar (back arrow, comic title, page count), matching the design
// spec's "fullscreen ... hiding the title bar too". Both are local
// window/UI state, no worker round trip needed.
func TestView_KeyF_TogglesFullScreenAndTitleBar(t *testing.T) {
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
	if v.titleBar.Visible() {
		t.Error("titleBar.Visible() = true while fullscreen, want hidden")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyF})
	if win.FullScreen() {
		t.Fatal("FullScreen() = true after second F, want false")
	}
	if !v.titleBar.Visible() {
		t.Error("titleBar.Visible() = false after exiting fullscreen, want visible")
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

// TestView_KeyUp_ShowsProgressBar confirms pressing Up re-shows the
// progress bar -- the title bar (back arrow, comic title) is unaffected;
// only the progress bar fades/auto-hides.
func TestView_KeyUp_ShowsProgressBar(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.progressBar.Hide() // simulate it having already auto-hidden

	win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyUp})

	if !v.progressBar.Visible() {
		t.Error("progressBar.Visible() = false after KeyUp, want true")
	}
	if !v.titleBar.Visible() {
		t.Error("titleBar.Visible() = false, want it unaffected by KeyUp")
	}
}

// TestView_ProgressBar_AutoHidesAfterDelay overrides the package-level
// progressBarHideDelay to a tiny duration so the test doesn't actually
// wait 3 real seconds -- drainOne blocks until the timer's dispatched
// hide arrives, so no explicit sleep is needed either.
func TestView_ProgressBar_AutoHidesAfterDelay(t *testing.T) {
	original := progressBarHideDelay
	progressBarHideDelay = 10 * time.Millisecond
	defer func() { progressBarHideDelay = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.showProgressBar()
	drainOne(t, pending)

	if v.progressBar.Visible() {
		t.Error("progressBar.Visible() = true after the hide delay elapsed, want false")
	}
	if !v.titleBar.Visible() {
		t.Error("titleBar.Visible() = false, want it unaffected by the progress bar's auto-hide")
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
