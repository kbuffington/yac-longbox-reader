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
	if v.pageLabel.Text != "Page 1 of 2" {
		t.Errorf("pageLabel.Text = %q, want %q", v.pageLabel.Text, "Page 1 of 2")
	}
}

func TestView_NextPage_UpdatesPageLabel(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.nextPage()
	drainOne(t, pending)

	if v.pageLabel.Text != "Page 2 of 3" {
		t.Errorf("pageLabel.Text = %q, want %q", v.pageLabel.Text, "Page 2 of 3")
	}
}

func TestView_PrevPage_UpdatesPageLabel(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(2), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.prevPage()
	drainOne(t, pending)

	if v.pageLabel.Text != "Page 1 of 2" {
		t.Errorf("pageLabel.Text = %q, want %q", v.pageLabel.Text, "Page 1 of 2")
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
	if v.pageLabel.Text != "Page 2 of 3" {
		t.Fatalf("after KeyRight, pageLabel.Text = %q, want %q", v.pageLabel.Text, "Page 2 of 3")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeySpace})
	drainOne(t, pending)
	if v.pageLabel.Text != "Page 3 of 3" {
		t.Fatalf("after KeySpace, pageLabel.Text = %q, want %q", v.pageLabel.Text, "Page 3 of 3")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyLeft})
	drainOne(t, pending)
	if v.pageLabel.Text != "Page 2 of 3" {
		t.Fatalf("after KeyLeft, pageLabel.Text = %q, want %q", v.pageLabel.Text, "Page 2 of 3")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyEscape})
	drainOne(t, pending)
	if !backCalled {
		t.Error("KeyEscape should trigger back navigation")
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

// TestView_MouseMoved_ShowsPageLabel confirms mouse movement over the
// page area re-shows the page-count label -- the title bar (back arrow,
// comic title) is unaffected; only the page indicator fades/auto-hides.
func TestView_MouseMoved_ShowsPageLabel(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageLabel.Hide() // simulate it having already auto-hidden

	v.mouseMoved()

	if !v.pageLabel.Visible() {
		t.Error("pageLabel.Visible() = false after mouseMoved(), want true")
	}
	if !v.titleBar.Visible() {
		t.Error("titleBar.Visible() = false, want it unaffected by mouseMoved()")
	}
}

// TestView_PageLabel_AutoHidesAfterDelay overrides the package-level
// pageLabelHideDelay to a tiny duration so the test doesn't actually
// wait 3 real seconds -- drainOne blocks until the timer's dispatched
// hide arrives, so no explicit sleep is needed either.
func TestView_PageLabel_AutoHidesAfterDelay(t *testing.T) {
	original := pageLabelHideDelay
	pageLabelHideDelay = 10 * time.Millisecond
	defer func() { pageLabelHideDelay = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.mouseMoved()
	drainOne(t, pending)

	if v.pageLabel.Visible() {
		t.Error("pageLabel.Visible() = true after the hide delay elapsed, want false")
	}
	if !v.titleBar.Visible() {
		t.Error("titleBar.Visible() = false, want it unaffected by the page label's auto-hide")
	}
}
