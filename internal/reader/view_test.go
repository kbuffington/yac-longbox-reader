package reader

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/comic"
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

func testWidePage() image.Image { return image.NewRGBA(image.Rect(0, 0, 20, 10)) }
func testTallPage() image.Image { return image.NewRGBA(image.Rect(0, 0, 10, 20)) }

// testBorderedPage returns a 30x30 image: a white background with a
// 10x10 black square at (10,10)-(20,20). cropToContent detects that
// square as content and, padded by borderPadding (5), crops to
// testBorderedPageCropped -- hand-verified against borders.go's
// algorithm; borders_test.go covers the detection algorithm itself in
// depth, this is only used to confirm showSpread's crop *gating*.
func testBorderedPage() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 30, 30))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(10, 10, 20, 20), &image.Uniform{color.Black}, image.Point{}, draw.Src)
	return img
}

var testBorderedPageCropped = image.Rect(5, 5, 25, 25)

// testSensitiveDiffPage returns the same 40x40 image as borders_test.go's
// TestCropToContent_Sensitive_RequiresStricterMatch_CropsLess: a white
// background, a 10,12-30,28 black content rect, and one borderline-gray
// pixel at (15,5) -- inside Standard's color tolerance (so Standard
// crops normally) but outside Sensitive's (so Sensitive stops early).
// Used here only to confirm showSpread forwards View's borderSensitive
// field to cropToContent correctly; the algorithm itself is
// borders_test.go's job.
func testSensitiveDiffPage() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(10, 12, 30, 28), &image.Uniform{color.Black}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(15, 5, 16, 6), &image.Uniform{color.NRGBA{237, 237, 237, 255}}, image.Point{}, draw.Src)
	return img
}

var (
	testSensitiveDiffPageStandard  = image.Rect(5, 7, 35, 33)
	testSensitiveDiffPageSensitive = image.Rect(5, 0, 35, 33)
)

type fakeEngine struct {
	pages          []image.Image
	current        int
	nextErr        error
	prevErr        error
	seekErr        error
	peekErr        error
	markReadErr    error
	closeErr       error
	closeCalled    bool
	markReadCalled bool

	// animated maps a page index to whether it's a GIF page; animBytes
	// gives that page's raw bytes when animated is true. animBytesErr,
	// if set, is returned by AnimatedPageBytes for any index.
	animated     map[int]bool
	animBytes    map[int][]byte
	animBytesErr error

	// setDisplayCapCalls/lastDisplayCapW/lastDisplayCapH record
	// SetDisplayCap's call count and most recent arguments, for tests
	// asserting on View's resize-debounce wiring.
	setDisplayCapCalls int
	lastDisplayCapW    int
	lastDisplayCapH    int
}

func (f *fakeEngine) IsAnimatedPage(i int) bool { return f.animated[i] }

func (f *fakeEngine) AnimatedPageBytes(i int) ([]byte, error) {
	if f.animBytesErr != nil {
		return nil, f.animBytesErr
	}
	return f.animBytes[i], nil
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

// SetCurrentPage mirrors the real Engine's own auto-mark-read-on-last-
// page behavior (engine/comic.Session.SetCurrentPage calls
// s.progress.SetRead(s.hash, true) internally whenever
// i == s.PageCount()-1) at the level markReadCalled observes -- needed
// so a wide page shown alone via the auto-detect path's resolveFrom
// (hasRight=false, so the explicit MarkRead() fallback never fires for
// it) still registers as read once it's actually the true last page and
// actually reached.
func (f *fakeEngine) SetCurrentPage(i int) (image.Image, error) {
	if f.seekErr != nil {
		if errors.Is(f.seekErr, comic.ErrPageLoadFailed) {
			f.current = i // load failures still advance position -- see engine/comic.Session.SetCurrentPage
		}
		return nil, f.seekErr
	}
	f.current = i
	if i == len(f.pages)-1 {
		f.markReadCalled = true
	}
	return f.pages[f.current], nil
}

// PeekPage deliberately does not touch f.current -- mirrors
// engine/comic.Session.PeekPage's "display only, no navigation" contract.
func (f *fakeEngine) PeekPage(i int) (image.Image, error) {
	if f.peekErr != nil {
		return nil, f.peekErr
	}
	return f.pages[i], nil
}

func (f *fakeEngine) PageCount() int   { return len(f.pages) }
func (f *fakeEngine) CurrentPage() int { return f.current }
func (f *fakeEngine) MarkRead() error {
	f.markReadCalled = true
	return f.markReadErr
}
func (f *fakeEngine) CloseComic() error {
	f.closeCalled = true
	return f.closeErr
}

func (f *fakeEngine) SetDisplayCap(w, h int) {
	f.setDisplayCapCalls++
	f.lastDisplayCapW = w
	f.lastDisplayCapH = h
}

// newTestView builds a View wired to a channel-based dispatch, same
// reasoning as internal/library's identically-named helper: Fyne's test
// driver doesn't marshal fyne.Do the way the real desktop driver does, so
// tests route dispatch through a channel drained on the test's own
// goroutine instead. backgroundBlack defaults to true (black) and
// onBackgroundColorChanged to nil -- see newTestViewWithBackground for
// tests that need to control or observe those.
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, onBack func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          firstPage,
		OnBack:             onBack,
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		FitMode:            FitBoth, // window-contain, as these tests predate fit modes
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// testToggleFullScreen stands in for the real onToggleFullScreen callback
// (cmd/longbox-reader's application.toggleFullScreen, which additionally
// works around a real-glfw-driver fullscreen-restore quirk that Fyne's
// headless test driver doesn't exhibit) -- a plain toggle is all these
// tests need to exercise typedKey's F/Escape handling.
func testToggleFullScreen(win fyne.Window) func() {
	return func() { win.SetFullScreen(!win.FullScreen()) }
}

// newTestViewWithBackground is newTestView plus explicit control over the
// background-color constructor param and its change callback, for tests
// that exercise the Reading Settings background-color feature.
func newTestViewWithBackground(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, backgroundBlack bool, onBackgroundColorChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:                firstPage,
		OnBack:                   func() {},
		BackgroundBlack:          backgroundBlack,
		OnBackgroundColorChanged: onBackgroundColorChanged,
		PageMode:                 PageDisplaySingle,
		OnToggleFullScreen:       testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithPages is newTestView plus explicit control over the
// pageMode constructor param and its change callback, for tests that
// exercise the pages-per-screen dropdown or two-page-spread rendering.
// Two-page modes route their initial render through turnToSpread's async
// worker round trip (see newView), so callers passing a non-single mode
// must drainOne(t, pending) once before asserting on the initial display.
func newTestViewWithPages(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, pageMode PageDisplayMode, onPageDisplayModeChanged func(PageDisplayMode)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:                firstPage,
		OnBack:                   func() {},
		BackgroundBlack:          true,
		PageMode:                 pageMode,
		OnPageDisplayModeChanged: onPageDisplayModeChanged,
		OnToggleFullScreen:       testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithAutoDetect is newTestView plus explicit control over
// pageMode and autoDetectSpreads, for tests exercising the auto-detect
// path. Two-page modes route their initial render through the worker
// (same as newTestViewWithPages), so callers must drainOne(t, pending)
// once before asserting on the initial display.
func newTestViewWithAutoDetect(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, pageMode PageDisplayMode, autoDetectSpreads bool) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          firstPage,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           pageMode,
		AutoDetectSpreads:  autoDetectSpreads,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithDetectBorders is newTestView plus explicit control
// over the detectBorders constructor param and its change callback,
// for tests exercising the "Detect page borders" feature.
func newTestViewWithDetectBorders(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, detectBorders bool, onDetectBordersChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:              firstPage,
		OnBack:                 func() {},
		BackgroundBlack:        true,
		PageMode:               PageDisplaySingle,
		DetectBorders:          detectBorders,
		OnDetectBordersChanged: onDetectBordersChanged,
		OnToggleFullScreen:     testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithBorderSensitivity is newTestView plus explicit control
// over both detectBorders and borderSensitive (and the latter's change
// callback), for tests exercising the "Border sensitivity" feature --
// meaningless without detectBorders also on, so both are set together.
func newTestViewWithBorderSensitivity(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, detectBorders, borderSensitive bool, onBorderSensitivityChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:                  firstPage,
		OnBack:                     func() {},
		BackgroundBlack:            true,
		PageMode:                   PageDisplaySingle,
		DetectBorders:              detectBorders,
		BorderSensitive:            borderSensitive,
		OnBorderSensitivityChanged: onBorderSensitivityChanged,
		OnToggleFullScreen:         testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithProgressRing is newTestView plus explicit control over
// the showProgressRing constructor param and its change callback, for
// tests exercising the "Show circular progress bar" feature.
func newTestViewWithProgressRing(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, showProgressRing bool, onShowProgressRingChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:                 firstPage,
		OnBack:                    func() {},
		BackgroundBlack:           true,
		PageMode:                  PageDisplaySingle,
		ShowProgressRing:          showProgressRing,
		OnShowProgressRingChanged: onShowProgressRingChanged,
		OnToggleFullScreen:        testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithPageNumber is newTestView plus explicit control over the
// showPageNumber constructor param and its change callback, for tests
// exercising the "Always show page number" feature.
func newTestViewWithPageNumber(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, showPageNumber bool, onShowPageNumberChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:               firstPage,
		OnBack:                  func() {},
		BackgroundBlack:         true,
		PageMode:                PageDisplaySingle,
		ShowProgressRing:        true,
		ShowPageNumber:          showPageNumber,
		OnShowPageNumberChanged: onShowPageNumberChanged,
		OnToggleFullScreen:      testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithRingAndPageNumber is newTestView plus explicit,
// independent control over both the showProgressRing and showPageNumber
// constructor params -- for tests exercising the two settings' decoupled
// visibility (e.g. ring off, page number still on).
func newTestViewWithRingAndPageNumber(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, showProgressRing, showPageNumber bool) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          firstPage,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		ShowProgressRing:   showProgressRing,
		ShowPageNumber:     showPageNumber,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithNeighboringComics is newTestView plus explicit control
// over the HasPreviousComic/HasNextComic constructor params, for tests
// exercising progressBar's skip-to-previous/skip-to-next-comic buttons'
// initial enabled state.
func newTestViewWithNeighboringComics(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, hasPrevious, hasNext bool) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          firstPage,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		HasPreviousComic:   hasPrevious,
		HasNextComic:       hasNext,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithNeighborCovers is newTestView plus explicit control
// over HasPreviousComic/HasNextComic and PreviousCoverPath/
// NextCoverPath together, for tests exercising progressBar's neighbor-
// cover-thumbnail show/hide behavior.
func newTestViewWithNeighborCovers(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, prevCoverPath, nextCoverPath string) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          firstPage,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		HasPreviousComic:   prevCoverPath != "",
		HasNextComic:       nextCoverPath != "",
		PreviousCoverPath:  prevCoverPath,
		NextCoverPath:      nextCoverPath,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithRead is newTestView plus explicit control over the
// Read constructor param, for tests exercising the "opened already
// read" initial-bars-shown behavior.
func newTestViewWithRead(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, read bool) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          firstPage,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		Read:               read,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithSkipComic is newTestView plus explicit control over
// OnSkipPrevious/OnSkipNext (both buttons start enabled, via
// HasPreviousComic/HasNextComic), for tests exercising the skip-to-
// previous/skip-to-next-comic buttons' tap behavior.
func newTestViewWithSkipComic(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, onSkipPrevious, onSkipNext func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          firstPage,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		HasPreviousComic:   true,
		HasNextComic:       true,
		OnSkipPrevious:     onSkipPrevious,
		OnSkipNext:         onSkipNext,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithContinueToNextIssue is newTestView plus explicit
// control over Auto-continue/HasNextComic/OnSkipNext.
func newTestViewWithContinueToNextIssue(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, pageMode PageDisplayMode, autoDetect bool, continueToNextIssue, hasNext bool, onSkipNext func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:           firstPage,
		OnBack:              func() {},
		BackgroundBlack:     true,
		PageMode:            pageMode,
		AutoDetectSpreads:   autoDetect,
		ContinueToNextIssue: continueToNextIssue,
		HasNextComic:        hasNext,
		OnSkipNext:          onSkipNext,
		OnToggleFullScreen:  testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithCursorVisibility is newTestView plus explicit control
// over the OnSetCursorVisible callback, for tests that exercise the
// fullscreen cursor auto-hide feature.
func newTestViewWithCursorVisibility(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, onSetCursorVisible func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          firstPage,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		OnToggleFullScreen: testToggleFullScreen(win),
		OnSetCursorVisible: onSetCursorVisible,
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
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

func TestView_TurnToSpreadPlain_LeftLoadFailure_ShowsErrorNotDialog(t *testing.T) {
	_ = test.NewApp()
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3), seekErr: comic.ErrPageLoadFailed}
	v, pending := newTestView(win, worker, engine, testPage(), func() {})

	v.turnToSpreadPlain(1)
	drainOne(t, pending)

	if !v.pageArea.leftError.Visible() {
		t.Error("leftError not visible after a load-failure navigation")
	}
	if v.busy {
		t.Error("v.busy = true after the navigation completed, want false (must not get stuck)")
	}
	if engine.current != 1 {
		t.Errorf("engine.current = %d, want 1 (position still advances on a load failure)", engine.current)
	}
}

// Can't assert dialog.ShowError was called (no test hook) -- only that
// the inline-card path was NOT taken.
func TestView_TurnToSpreadPlain_NonLoadFailure_StillShowsDialog(t *testing.T) {
	_ = test.NewApp()
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	wantErr := errors.New("boom")
	engine := &fakeEngine{pages: testPages(3), seekErr: wantErr}
	v, pending := newTestView(win, worker, engine, testPage(), func() {})

	v.turnToSpreadPlain(1)
	drainOne(t, pending)

	if v.pageArea.leftError.Visible() {
		t.Error("leftError visible for a non-load-failure error, want it to stay hidden (popup path instead)")
	}
	if v.busy {
		t.Error("v.busy = true after the navigation completed, want false")
	}
	if engine.current != 0 {
		t.Errorf("engine.current = %d, want 0 (a non-load failure must not advance position)", engine.current)
	}
}

func TestView_ShowSpread_LoadErrors_DrivePageAreaCard(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	v.showSpread(nil, testPage(), true, false, true, false, nil, nil)

	if !v.pageArea.leftError.Visible() || v.pageArea.rightError.Visible() {
		t.Errorf("leftError.Visible()=%v rightError.Visible()=%v, want true, false",
			v.pageArea.leftError.Visible(), v.pageArea.rightError.Visible())
	}
}

func TestView_New_FirstPageFailed_ShowsErrorImmediately(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          nil,
		FirstPageFailed:    true,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, nil, engine, opts, func(fn func()) { pending <- fn })

	if !v.pageArea.leftError.Visible() {
		t.Error("leftError not visible immediately after construction with FirstPageFailed=true")
	}
}

// TestView_Construction_AutoDetectOn_WideFirstPage_ShowsAlone confirms
// the auto-detect path is actually wired up: opening a comic whose first
// spread's naive pair has a wide right-hand page renders the indicator
// state immediately, without needing any navigation first.
func TestView_Construction_AutoDetectOn_WideFirstPage_ShowsAlone(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testWidePage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	if v.pageImageRight.Visible() {
		t.Error("pageImageRight.Visible() = true, want false (right, page index 1, is wide -- indicator expected instead)")
	}
}

// TestView_AutoDetectSpreads_WorkedExample reproduces the design doc's
// full worked example through real Next/Prev navigation: page index 3
// (1-based page 4) is a wide double-page spread. Also confirms the
// anchor stack reconstructs the exact same spreads going back as were
// shown going forward.
func TestView_AutoDetectSpreads_WorkedExample(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testWidePage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // newView's construction-time turnToSpread

	if v.curSpread.left != 0 || v.curSpread.right != 1 || !v.curSpread.hasRight {
		t.Fatalf("initial curSpread = %+v, want left=0 right=1 hasRight=true", v.curSpread)
	}

	v.nextPage()
	drainOne(t, pending)
	if v.curSpread.left != 2 || v.curSpread.right != 3 || v.curSpread.hasRight || !v.curSpread.showMore {
		t.Fatalf("after 1st Next, curSpread = %+v, want left=2 right=3 hasRight=false showMore=true", v.curSpread)
	}

	v.nextPage()
	drainOne(t, pending)
	if v.curSpread.left != 3 || v.curSpread.hasRight || v.curSpread.showMore {
		t.Fatalf("after 2nd Next, curSpread = %+v, want left=3 hasRight=false showMore=false", v.curSpread)
	}

	v.nextPage()
	drainOne(t, pending)
	if v.curSpread.left != 4 || v.curSpread.right != 5 || !v.curSpread.hasRight {
		t.Fatalf("after 3rd Next, curSpread = %+v, want left=4 right=5 hasRight=true", v.curSpread)
	}

	// Walk all the way back via Prev; each spread must match exactly
	// what Next showed on the way forward.
	v.prevPage()
	drainOne(t, pending)
	if v.curSpread.left != 3 || v.curSpread.hasRight || v.curSpread.showMore {
		t.Fatalf("after 1st Prev, curSpread = %+v, want left=3 hasRight=false showMore=false", v.curSpread)
	}

	v.prevPage()
	drainOne(t, pending)
	if v.curSpread.left != 2 || v.curSpread.right != 3 || v.curSpread.hasRight || !v.curSpread.showMore {
		t.Fatalf("after 2nd Prev, curSpread = %+v, want left=2 right=3 hasRight=false showMore=true", v.curSpread)
	}

	v.prevPage()
	drainOne(t, pending)
	if v.curSpread.left != 0 || v.curSpread.right != 1 || !v.curSpread.hasRight {
		t.Fatalf("after 3rd Prev, curSpread = %+v, want left=0 right=1 hasRight=true", v.curSpread)
	}
}

// TestView_AutoDetectSpreads_MarkRead_DeferredLastPage guards the exact
// bug caught in spec review round 1: a wide page deferred by the "more"
// indicator, which then turns out to be the book's true last page, must
// still get marked read once actually reached -- the buggy first-draft
// anchor formula ("rightmost + 1") would have pushed past total and made
// this page permanently unreachable.
func TestView_AutoDetectSpreads_MarkRead_DeferredLastPage(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testWidePage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	v.nextPage() // -> left=2, right=3 deferred (showMore)
	drainOne(t, pending)
	if engine.markReadCalled {
		t.Fatal("markReadCalled = true after landing on the indicator spread, want false (true last page not reached yet)")
	}

	v.nextPage() // -> left=3, the deferred wide page, which IS total-1
	drainOne(t, pending)
	if v.curSpread.left != 3 {
		t.Fatalf("curSpread.left = %d after 2nd Next, want 3 (must not skip past the deferred last page)", v.curSpread.left)
	}
	if !engine.markReadCalled {
		t.Error("markReadCalled = false after reaching the deferred true last page, want true")
	}
}

// TestView_AutoDetectSpreads_MarkRead_OrdinaryFinalPair guards against
// regressing the base two-page-spread design's existing MarkRead
// fallback while this code is restructured for auto-detect: an ordinary
// final pair (neither page wide) still needs it, since
// SetCurrentPage(left) alone can't auto-mark (left is always < total-1
// for a pair).
func TestView_AutoDetectSpreads_MarkRead_OrdinaryFinalPair(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[2], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	if v.curSpread.left != 2 || v.curSpread.right != 3 || !v.curSpread.hasRight {
		t.Fatalf("initial curSpread = %+v, want left=2 right=3 hasRight=true", v.curSpread)
	}
	if !engine.markReadCalled {
		t.Error("markReadCalled = false for a final full pair, want true (base design's existing fallback)")
	}
	if engine.current != 3 {
		t.Errorf("engine.current = %d, want 3 (the true last page, not the pair's lower member 2)", engine.current)
	}
}

// TestView_TurnToSpreadAuto_SeekToRightMemberOfMidPair_StaysCurrent is
// the auto-detect path's counterpart to
// TestView_SeekPage_TwoPageMode_RightMemberOfMidPair_StaysCurrent: an
// explicit seek to a pair's right (odd) member must stick, not snap
// back to the pair's left member.
func TestView_TurnToSpreadAuto_SeekToRightMemberOfMidPair_StaysCurrent(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial spread (0,1)

	v.seekPage(3) // right member of mid-book pair (2,3), not the final pair
	drainOne(t, pending)

	if engine.current != 3 {
		t.Errorf("engine.current = %d after seekPage(3), want 3 (the seek target, not snapped to the spread's left page)", engine.current)
	}
}

// TestView_NextPageAuto_ReachesFinalPair_ShowsTrueLastPageAsCurrent tests
// arriving at the spread containing the book's true last page via
// ordinary forward navigation (nextPageAuto's anchor-stack stepping, not
// an explicit seek) must still show that true last page as current on
// both progress bars.
func TestView_NextPageAuto_ReachesFinalPair_ShowsTrueLastPageAsCurrent(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial spread (0,1)

	v.nextPage() // -> spread (2,3)
	drainOne(t, pending)
	if engine.current != 2 {
		t.Fatalf("setup: engine.current = %d after 1st nextPage(), want 2", engine.current)
	}

	v.nextPage() // -> spread (4,5), the final full pair
	drainOne(t, pending)

	if engine.current != 5 {
		t.Errorf("engine.current = %d after reaching the final pair via ordinary forward navigation, want 5 (the true last page, not 4)", engine.current)
	}
	if !engine.markReadCalled {
		t.Error("markReadCalled = false after reaching the final pair, want true")
	}
	if v.progressBar.currentLabel.Text != "6" {
		t.Errorf("progressBar.currentLabel.Text = %q, want %q (1-based true last page)", v.progressBar.currentLabel.Text, "6")
	}
	if v.progressRing.fraction != 1.0 {
		t.Errorf("progressRing.fraction = %v, want 1.0 (fully read)", v.progressRing.fraction)
	}
}

// TestView_AutoDetectSpreads_PrevPage_NoStackHistory_FallsBack covers a
// Prev pressed right after a fresh jump (no anchor-stack history yet):
// falls back to resolveArbitrary on left-1 rather than doing nothing.
func TestView_AutoDetectSpreads_PrevPage_NoStackHistory_FallsBack(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[2], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // lands on (2,3), no stack history before it

	v.prevPage()
	drainOne(t, pending)

	if v.curSpread.left != 0 || v.curSpread.right != 1 || !v.curSpread.hasRight {
		t.Fatalf("curSpread after fallback Prev = %+v, want left=0 right=1 hasRight=true", v.curSpread)
	}
}

// TestView_AutoDetectSpreads_PrevPage_AtBookStart_NoOp confirms there's
// truly nothing before the book's first page.
func TestView_AutoDetectSpreads_PrevPage_AtBookStart_NoOp(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	v.prevPage() // no-op: already at the book's start

	select {
	case <-pending:
		t.Fatal("expected no dispatched work from Prev at the book's start, got one")
	default:
	}
}

// TestView_SetSpreadAutoDetect_ReflowsImmediately mirrors
// TestView_SetPageDisplayMode's "no need to turn a page first" behavior
// for the new checkbox: enabling auto-detect mid-read immediately
// reflows the current position under the new setting.
func TestView_SetSpreadAutoDetect_ReflowsImmediately(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testWidePage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	pending := make(chan func(), 8)
	var gotChange bool
	opts := Options{
		FirstPage:                 pages[0],
		OnBack:                    func() {},
		PageMode:                  PageDisplayTwoPage,
		OnSpreadAutoDetectChanged: func(auto bool) { gotChange = auto },
		OnToggleFullScreen:        testToggleFullScreen(win),
	}
	v := newView(win, worker, engine, opts, func(fn func()) { pending <- fn })
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // plain-path construction, auto-detect starts off: shows (0,1) normally

	if !v.pageImageRight.Visible() {
		t.Fatal("setup: right not visible before enabling auto-detect, want the plain (0,1) pair shown")
	}

	v.setSpreadAutoDetect(true)
	drainOne(t, pending)

	if !gotChange {
		t.Error("onSpreadAutoDetectChanged was not called with true")
	}
	if v.curSpread.left != 0 || v.curSpread.hasRight || !v.curSpread.showMore {
		t.Fatalf("curSpread after enabling auto-detect = %+v, want left=0 hasRight=false showMore=true (page index 1 is wide)", v.curSpread)
	}
	if v.pageImageRight.Visible() {
		t.Error("right still visible after enabling auto-detect, want hidden (indicator shown instead)")
	}
}

// TestView_ShowSpread_CropsLeftPage_WhenDetectBordersOn confirms
// showSpread applies cropToContent to the left page image when the
// "Detect page borders" setting is on.
func TestView_ShowSpread_CropsLeftPage_WhenDetectBordersOn(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithDetectBorders(win, worker, engine, testBorderedPage(), true, nil)
	win.SetContent(v.CanvasObject())

	if got := v.pageImageLeft.Image.Bounds(); got != testBorderedPageCropped {
		t.Errorf("pageImageLeft.Image.Bounds() = %v, want %v (cropped)", got, testBorderedPageCropped)
	}
}

// TestView_ShowSpread_LeavesLeftPageUncropped_WhenDetectBordersOff
// confirms the page is displayed at full size when the setting is off.
func TestView_ShowSpread_LeavesLeftPageUncropped_WhenDetectBordersOff(t *testing.T) {
	_ = test.NewApp()
	page := testBorderedPage()
	engine := &fakeEngine{pages: []image.Image{page}, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithDetectBorders(win, worker, engine, page, false, nil)
	win.SetContent(v.CanvasObject())

	if got := v.pageImageLeft.Image.Bounds(); got != page.Bounds() {
		t.Errorf("pageImageLeft.Image.Bounds() = %v, want %v (unchanged)", got, page.Bounds())
	}
}

// TestView_ShowSpread_CropsRightPage_WhenHasRightAndDetectBordersOn
// confirms both halves of a two-page spread are cropped independently.
func TestView_ShowSpread_CropsRightPage_WhenHasRightAndDetectBordersOn(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testBorderedPage(), testBorderedPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          pages[0],
		OnBack:             func() {},
		PageMode:           PageDisplayTwoPage,
		DetectBorders:      true,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, engine, opts, func(fn func()) { pending <- fn })
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial turnToSpread from opening in two-page mode

	if got := v.pageImageRight.Image.Bounds(); got != testBorderedPageCropped {
		t.Errorf("pageImageRight.Image.Bounds() = %v, want %v (cropped)", got, testBorderedPageCropped)
	}
}

// TestView_ShowSpread_ShowMoreCase_RightStaysHiddenWhenDetectBordersOn
// guards against a naive gate that crops right regardless of hasRight:
// the deferred "more content" page must never be displayed (or need
// cropping) even when the setting is on.
func TestView_ShowSpread_ShowMoreCase_RightStaysHiddenWhenDetectBordersOn(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithDetectBorders(win, worker, engine, testBorderedPage(), true, nil)
	win.SetContent(v.CanvasObject())

	v.showSpread(testBorderedPage(), testBorderedPage(), false, true, false, false, nil, nil)

	if v.pageImageRight.Image != nil {
		t.Error("pageImageRight.Image != nil for the showMore case, want nil (right is deferred, never displayed)")
	}
	if v.pageImageRight.Visible() {
		t.Error("pageImageRight.Visible() = true for the showMore case, want false")
	}
}

// TestView_ShowSpread_BorderSensitivity_AffectsCropAmount confirms
// showSpread actually forwards v.borderSensitive to cropToContent
// (rather than always using Standard) -- Standard crops the test page
// all the way to its real content, Sensitive stops early at the
// borderline-gray pixel, leaving more of the page visible. The
// algorithm's own behavior is borders_test.go's job; this only checks
// the View-level plumbing passes the right value through.
func TestView_ShowSpread_BorderSensitivity_AffectsCropAmount(t *testing.T) {
	_ = test.NewApp()

	standardEngine := &fakeEngine{pages: testPages(1), current: 0}
	standardWorker := engineworker.New()
	defer standardWorker.Close()
	standardWin := test.NewTempWindow(t, widget.NewLabel(""))
	standardView, _ := newTestViewWithBorderSensitivity(standardWin, standardWorker, standardEngine, testSensitiveDiffPage(), true, false, nil)
	standardWin.SetContent(standardView.CanvasObject())

	if got := standardView.pageImageLeft.Image.Bounds(); got != testSensitiveDiffPageStandard {
		t.Errorf("Standard: pageImageLeft.Image.Bounds() = %v, want %v", got, testSensitiveDiffPageStandard)
	}

	sensitiveEngine := &fakeEngine{pages: testPages(1), current: 0}
	sensitiveWorker := engineworker.New()
	defer sensitiveWorker.Close()
	sensitiveWin := test.NewTempWindow(t, widget.NewLabel(""))
	sensitiveView, _ := newTestViewWithBorderSensitivity(sensitiveWin, sensitiveWorker, sensitiveEngine, testSensitiveDiffPage(), true, true, nil)
	sensitiveWin.SetContent(sensitiveView.CanvasObject())

	if got := sensitiveView.pageImageLeft.Image.Bounds(); got != testSensitiveDiffPageSensitive {
		t.Errorf("Sensitive: pageImageLeft.Image.Bounds() = %v, want %v (should crop less than Standard)", got, testSensitiveDiffPageSensitive)
	}
}

// TestView_SetDetectBorders_ReflowsImmediately mirrors
// TestView_SetSpreadAutoDetect_ReflowsImmediately for the new checkbox:
// enabling border detection mid-read immediately reflows the current
// page under the new setting.
func TestView_SetDetectBorders_ReflowsImmediately(t *testing.T) {
	_ = test.NewApp()
	page := testBorderedPage()
	engine := &fakeEngine{pages: []image.Image{page}, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	var gotChange bool
	v, pending := newTestViewWithDetectBorders(win, worker, engine, page, false, func(detect bool) { gotChange = detect })
	win.SetContent(v.CanvasObject())

	v.setDetectBorders(true)
	drainOne(t, pending)

	if !gotChange {
		t.Error("onDetectBordersChanged was not called with true")
	}
	if got := v.pageImageLeft.Image.Bounds(); got != testBorderedPageCropped {
		t.Errorf("pageImageLeft.Image.Bounds() = %v after enabling detect-borders, want %v (cropped)", got, testBorderedPageCropped)
	}
}

func TestView_ShowsFirstPage_SeedsProgressBar(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(2), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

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
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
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
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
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
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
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
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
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
	v, pending := newTestView(win, worker, engine, testPage(), func() { backCalled = true })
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

func TestView_PrevButtonTapped_ClosesComicThenInvokesOnSkipPrevious(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var skipPreviousCalled, skipNextCalled bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithSkipComic(win, worker, engine, testPage(),
		func() { skipPreviousCalled = true }, func() { skipNextCalled = true })
	win.SetContent(v.CanvasObject())

	v.progressBar.prevBtn.Tapped(&fyne.PointEvent{})
	drainOne(t, pending)

	if !engine.closeCalled {
		t.Error("CloseComic() was not called")
	}
	if !skipPreviousCalled {
		t.Error("OnSkipPrevious was not invoked")
	}
	if skipNextCalled {
		t.Error("OnSkipNext was invoked, want only OnSkipPrevious")
	}
}

func TestView_NextButtonTapped_ClosesComicThenInvokesOnSkipNext(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var skipPreviousCalled, skipNextCalled bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithSkipComic(win, worker, engine, testPage(),
		func() { skipPreviousCalled = true }, func() { skipNextCalled = true })
	win.SetContent(v.CanvasObject())

	v.progressBar.nextBtn.Tapped(&fyne.PointEvent{})
	drainOne(t, pending)

	if !engine.closeCalled {
		t.Error("CloseComic() was not called")
	}
	if !skipNextCalled {
		t.Error("OnSkipNext was not invoked")
	}
	if skipPreviousCalled {
		t.Error("OnSkipPrevious was invoked, want only OnSkipNext")
	}
}

// TestView_SkipComic_NilCallback_IsNoOp confirms tapping a skip button
// with no Options.OnSkipPrevious/OnSkipNext configured (the zero value,
// e.g. every other newTestView* helper) does nothing rather than
// panicking on a nil call -- skipButton's own Disabled() guard already
// prevents this in production (a button with nothing to skip to starts
// disabled), but View.skipComic guards independently too.
func TestView_SkipComic_NilCallback_IsNoOp(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.skipComic(nil)

	if engine.closeCalled {
		t.Error("CloseComic() was called for a nil skip callback, want no-op")
	}
}

// TestView_KeyBackspace_GoesBackToLibrary confirms Backspace closes the
// comic and returns to the Library view immediately -- unlike Escape,
// which first dismisses menus/exits fullscreen before going back (see
// TestView_KeyEscape_MenusShownAndFullscreen_Precedence), Backspace
// mirrors the always-visible back button's own unconditional behavior
// (see TestView_BackButton_Tapped_TriggersBack): it goes back regardless
// of whatever else is currently shown, which is why this test
// deliberately shows the bars first.
func TestView_KeyBackspace_GoesBackToLibrary(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	backCalled := false
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, testPage(), func() { backCalled = true })
	win.SetContent(v.CanvasObject())
	v.showBars()

	handler := win.Canvas().OnTypedKey()
	handler(&fyne.KeyEvent{Name: fyne.KeyBackspace})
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
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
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
	v, pending := newTestView(win, worker, engine, testPage(), func() { backCalled = true })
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
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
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
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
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
	v, _ := newTestView(win, worker, engine, testPage(), func() { backCalled = true })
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
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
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

func TestView_CursorHides_AfterDelayWhileFullScreenAndBarsHidden(t *testing.T) {
	original := cursorHideDelay
	cursorHideDelay = 10 * time.Millisecond
	defer func() { cursorHideDelay = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var calls []bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithCursorVisibility(win, worker, engine, testPage(), func(visible bool) { calls = append(calls, visible) })
	win.SetContent(v.CanvasObject())

	win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyF})
	drainOne(t, pending)

	if len(calls) == 0 || calls[len(calls)-1] != false {
		t.Errorf("onSetCursorVisible calls = %v, want the last call to be false", calls)
	}
}

func TestView_CursorDoesNotHide_WhenNotFullScreen(t *testing.T) {
	original := cursorHideDelay
	cursorHideDelay = 10 * time.Millisecond
	defer func() { cursorHideDelay = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var calls []bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithCursorVisibility(win, worker, engine, testPage(), func(visible bool) { calls = append(calls, visible) })
	win.SetContent(v.CanvasObject())

	select {
	case fn := <-pending:
		fn()
		t.Fatalf("onSetCursorVisible was called = %v while never fullscreen, want no call", calls)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestView_CursorDoesNotHide_WhileBarsVisible(t *testing.T) {
	original := cursorHideDelay
	cursorHideDelay = 10 * time.Millisecond
	defer func() { cursorHideDelay = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var calls []bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithCursorVisibility(win, worker, engine, testPage(), func(visible bool) { calls = append(calls, visible) })
	win.SetContent(v.CanvasObject())

	win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyF})
	v.showBars()

	select {
	case fn := <-pending:
		fn()
		t.Fatalf("onSetCursorVisible was called = %v while bars visible, want no call", calls)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestView_CursorMouseActivity_RevealsCursor(t *testing.T) {
	original := cursorHideDelay
	cursorHideDelay = 10 * time.Millisecond
	defer func() { cursorHideDelay = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var calls []bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithCursorVisibility(win, worker, engine, testPage(), func(visible bool) { calls = append(calls, visible) })
	win.SetContent(v.CanvasObject())

	win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyF})
	drainOne(t, pending)
	if len(calls) == 0 || calls[len(calls)-1] != false {
		t.Fatalf("setup: onSetCursorVisible calls = %v, want the cursor already hidden", calls)
	}

	v.pageArea.MouseMoved(nil)

	if calls[len(calls)-1] != true {
		t.Errorf("onSetCursorVisible calls = %v, want the last call to be true after mouse activity", calls)
	}
}

func TestView_CursorForcedVisible_OnExitFullScreen(t *testing.T) {
	original := cursorHideDelay
	cursorHideDelay = 10 * time.Millisecond
	defer func() { cursorHideDelay = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var calls []bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithCursorVisibility(win, worker, engine, testPage(), func(visible bool) { calls = append(calls, visible) })
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()
	handler(&fyne.KeyEvent{Name: fyne.KeyF})
	drainOne(t, pending)
	if len(calls) == 0 || calls[len(calls)-1] != false {
		t.Fatalf("setup: onSetCursorVisible calls = %v, want the cursor already hidden", calls)
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyEscape})

	if calls[len(calls)-1] != true {
		t.Errorf("onSetCursorVisible calls = %v, want the last call to be true after exiting fullscreen", calls)
	}
}

func TestView_CursorForcedVisible_OnBack(t *testing.T) {
	original := cursorHideDelay
	cursorHideDelay = 10 * time.Millisecond
	defer func() { cursorHideDelay = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var calls []bool
	var backCalled bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          testPage(),
		OnBack:             func() { backCalled = true },
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		OnToggleFullScreen: testToggleFullScreen(win),
		OnSetCursorVisible: func(visible bool) { calls = append(calls, visible) },
	}
	v := newView(win, worker, engine, opts, func(fn func()) { pending <- fn })
	win.SetContent(v.CanvasObject())

	win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyF})
	drainOne(t, pending)
	if len(calls) == 0 || calls[len(calls)-1] != false {
		t.Fatalf("setup: onSetCursorVisible calls = %v, want the cursor already hidden", calls)
	}

	v.back()

	if calls[len(calls)-1] != true {
		t.Errorf("onSetCursorVisible calls = %v, want the last call to be true immediately on back()", calls)
	}
	drainOne(t, pending) // let the async CloseComic round trip finish so onBack fires and worker.Close doesn't race it
	if !backCalled {
		t.Error("onBack was not called")
	}
}

// TestView_ShowBars_AnimatesSlideProgressToOne confirms showBars drives
// barsSlideProgress to fully-shown (1). Fyne's test driver ticks
// animations synchronously to completion inside Start() (see
// fyne.io/fyne/v2/test/driver.go's StartAnimation), so this is
// deterministic here even though the real glfw driver spreads it over
// barsSlideInDuration.
func TestView_ShowBars_AnimatesSlideProgressToOne(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.showBars()

	if v.barsSlideProgress != 1 {
		t.Errorf("barsSlideProgress = %v after showBars(), want 1", v.barsSlideProgress)
	}
}

func TestView_HideBars_AnimatesSlideProgressToZero(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.showBars()
	v.hideBars()

	if v.barsSlideProgress != 0 {
		t.Errorf("barsSlideProgress = %v after hideBars(), want 0", v.barsSlideProgress)
	}
}

// TestView_ShowBars_PositionsTopBarFlushWithTopEdge confirms the real
// topBar widget (not the pure-math barsSlideLayout tests' fixed-size
// stand-ins) actually ends up in its fully-shown position after
// showBars(), and TestView_HideBars_PositionsTopBarAboveTopEdge below
// confirms the fully-hidden one after hideBars().
func TestView_ShowBars_PositionsTopBarFlushWithTopEdge(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(400, 400))

	v.showBars()

	if got := v.topBar.Position().Y; got != 0 {
		t.Errorf("topBar.Position().Y = %v after showBars(), want 0", got)
	}
}

func TestView_HideBars_PositionsTopBarAboveTopEdge(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(400, 400))

	v.showBars()
	v.hideBars()

	wantY := -v.topBar.MinSize().Height
	if got := v.topBar.Position().Y; got != wantY {
		t.Errorf("topBar.Position().Y = %v after hideBars(), want %v (fully above the top edge)", got, wantY)
	}
}

// TestView_ShowBars_ResizesToCurrentWindowSize_AfterHiddenDuringResize is
// the regression test for a real layout bug: container.NewBorder skips
// resizing its top/bottom/left/right children while they're Hidden so if topBar/
// progressBar were hidden at the moment the window resized , they'd keep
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
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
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
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(400, 400))

	v.progressBar.Hide()
	v.container.Refresh()
	hiddenHeight := v.pageImageLeft.Size().Height

	v.progressBar.Show()
	v.container.Refresh()
	shownHeight := v.pageImageLeft.Size().Height

	if shownHeight != hiddenHeight {
		t.Errorf("pageImageLeft height = %v while progress bar shown, want %v (unchanged from hidden) -- the bar should overlay, not reserve layout space", shownHeight, hiddenHeight)
	}
}

// TestView_SkipButtons_ReflectHasPreviousAndHasNextComicAtConstruction
// confirms Options.HasPreviousComic/HasNextComic thread through newView
// into progressBar's prevBtn/nextBtn initial enabled state. This only
// checks View passes its constructor params through rather than defaults.
func TestView_SkipButtons_ReflectHasPreviousAndHasNextComicAtConstruction(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithNeighboringComics(win, worker, engine, testPage(), false, true)

	if !v.progressBar.prevBtn.Disabled() {
		t.Error("prevBtn.Disabled() = false, want true (HasPreviousComic was false)")
	}
	if v.progressBar.nextBtn.Disabled() {
		t.Error("nextBtn.Disabled() = true, want false (HasNextComic was true)")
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
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(400, 400))

	v.topBar.Hide()
	v.container.Refresh()
	hiddenHeight := v.pageImageLeft.Size().Height

	v.topBar.Show()
	v.container.Refresh()
	shownHeight := v.pageImageLeft.Size().Height

	if shownHeight != hiddenHeight {
		t.Errorf("pageImageLeft height = %v while top bar shown, want %v (unchanged from hidden) -- the bar should overlay, not reserve layout space", shownHeight, hiddenHeight)
	}
}

// TestView_InitialBackgroundColor_FromConstructorParam confirms New's
// backgroundBlack param seeds pageArea's letterbox background --
// defaulting to black for a brand new install is enforced by the caller
// (cmd/longbox-reader's main() seeding Config.ReaderBackgroundBlack to
// true), not by View itself.
func TestView_InitialBackgroundColor_FromConstructorParam(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithBackground(win, worker, engine, testPage(), false, nil)

	if v.pageArea.bg.FillColor != color.White {
		t.Errorf("pageArea.bg.FillColor = %v, want white (backgroundBlack=false passed to New)", v.pageArea.bg.FillColor)
	}
}

// TestView_SetBackgroundBlack_UpdatesPageAreaAndCallsCallback covers the
// Reading Settings toggle's effect (see readingsettings.go/topbar.go's
// settings cog): applying immediately means the page area's letterbox
// color must change right away, and the change must be reported back to
// the caller (main.go persists it to config.json) via
// onBackgroundColorChanged.
func TestView_SetBackgroundBlack_UpdatesPageAreaAndCallsCallback(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var called bool
	var gotBlack bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithBackground(win, worker, engine, testPage(), true, func(black bool) {
		called = true
		gotBlack = black
	})

	v.setBackgroundBlack(false)

	if v.pageArea.bg.FillColor != color.White {
		t.Errorf("pageArea.bg.FillColor = %v after setBackgroundBlack(false), want white", v.pageArea.bg.FillColor)
	}
	if !called || gotBlack {
		t.Errorf("onBackgroundColorChanged called = %v with %v, want true with false", called, gotBlack)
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
	v, pending := newTestView(win, worker, engine, testPage(), func() { backCalled = true })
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
	v, pending := newTestViewWithBackground(win, worker, engine, testPage(), false, nil)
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

// TestView_SetBackgroundBlack_SyncsBackButtonPageColor confirms a
// Reading Settings background-color change also updates backButton's
// own page-matching scheme, not just pageArea's letterbox color.
func TestView_SetBackgroundBlack_SyncsBackButtonPageColor(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithBackground(win, worker, engine, testPage(), true, nil)
	win.SetContent(v.CanvasObject())

	v.setBackgroundBlack(false)
	v.backButton.SetBarVisible(false) // simulate the bars having already faded

	if v.backButton.bg.FillColor != color.White {
		t.Errorf("backButton.bg.FillColor = %v, want white after setBackgroundBlack(false) while bars hidden", v.backButton.bg.FillColor)
	}
}

// TestView_PageDisplayMode_SeedsDropdownAndInvokesCallback confirms New's
// pageMode param seeds topBar's dropdown to the right option, and that
// changing the selection reports back through onPageDisplayModeChanged --
// the same round trip
// TestView_SetBackgroundBlack_UpdatesPageAreaAndCallsCallback covers for
// the background-color toggle.
func TestView_PageDisplayMode_SeedsDropdownAndInvokesCallback(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var called bool
	var got PageDisplayMode
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithPages(win, worker, engine, testPage(), PageDisplayTwoPage, func(mode PageDisplayMode) {
		called = true
		got = mode
	})
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // settles the initial turnToSpread triggered by opening in a two-page mode

	if v.topBar.pagesDropdown.Selected != 1 {
		t.Errorf("topBar.pagesDropdown.Selected = %d, want 1 (pageMode=PageDisplayTwoPage seeds index 1)", v.topBar.pagesDropdown.Selected)
	}

	v.topBar.pagesDropdown.Choose(0)
	drainOne(t, pending) // settles setPageDisplayMode's reflow turnToSpread call

	if !called || got != PageDisplaySingle {
		t.Errorf("onPageDisplayModeChanged called = %v with %v, want true with PageDisplaySingle", called, got)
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
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	if v.topBar.Visible() {
		t.Error("topBar.Visible() = true immediately after newView, want false")
	}
	if v.progressBar.Visible() {
		t.Error("progressBar.Visible() = true immediately after newView, want false")
	}
	if v.coverPanel.Visible() {
		t.Error("coverPanel.Visible() = true immediately after newView, want false")
	}
	if v.pageArea.dismissOverlay.Visible() {
		t.Error("pageArea.dismissOverlay.Visible() = true immediately after newView, want false")
	}
}

// TestView_OpenedRead_MenusStartShown is TestView_MenusStartHidden's
// counterpart for a comic that's already marked read when opened: the
// bars start shown instead, so the reader conveys that this issue has
// already been finished.
func TestView_OpenedRead_MenusStartShown(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithRead(win, worker, engine, testPage(), true)
	win.SetContent(v.CanvasObject())

	if !v.topBar.Visible() {
		t.Error("topBar.Visible() = false immediately after newView for a read comic, want true")
	}
	if !v.progressBar.Visible() {
		t.Error("progressBar.Visible() = false immediately after newView for a read comic, want true")
	}
}

// TestView_NeighborCovers_StartHiddenEvenWithNeighbors confirms
// prevCover/nextCover start hidden right along with the rest of the
// bars, even when there are real neighbors to show -- a cover that
// showed immediately at construction (before hideBars' own deferred
// Hide() catches up to it) used to flash visible for a frame every time
// the Reader opened, since a cover overflowing above progressBar's own
// short bounds stays onscreen while progressBar itself is merely
// mid-slide rather than actually Hidden. See
// neighborCover.SetBarsVisible's own doc comment.
func TestView_NeighborCovers_StartHiddenEvenWithNeighbors(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithNeighborCovers(win, worker, engine, testPage(), "prev-path", "next-path")
	win.SetContent(v.CanvasObject())

	if v.progressBar.prevCover.Visible() {
		t.Error("prevCover.Visible() = true immediately after newView, want false")
	}
	if v.progressBar.nextCover.Visible() {
		t.Error("nextCover.Visible() = true immediately after newView, want false")
	}
}

// TestView_ShowBars_ShowsNeighborCovers confirms showBars shows
// prevCover/nextCover along with the rest of the bars, for neighbors
// that actually exist.
func TestView_ShowBars_ShowsNeighborCovers(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithNeighborCovers(win, worker, engine, testPage(), "prev-path", "next-path")
	win.SetContent(v.CanvasObject())

	v.showBars()

	if !v.progressBar.prevCover.Visible() {
		t.Error("prevCover.Visible() = false after showBars(), want true")
	}
	if !v.progressBar.nextCover.Visible() {
		t.Error("nextCover.Visible() = false after showBars(), want true")
	}
}

// TestView_HideBars_HidesNeighborCovers confirms hideBars hides
// prevCover/nextCover again, immediately -- not deferred the way
// topBar/progressBar's own Hide() is (see neighborCover.SetBarsVisible's
// own doc comment for why that distinction matters).
func TestView_HideBars_HidesNeighborCovers(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithNeighborCovers(win, worker, engine, testPage(), "prev-path", "next-path")
	win.SetContent(v.CanvasObject())
	v.showBars()

	v.hideBars()

	if v.progressBar.prevCover.Visible() {
		t.Error("prevCover.Visible() = true after hideBars(), want false")
	}
	if v.progressBar.nextCover.Visible() {
		t.Error("nextCover.Visible() = true after hideBars(), want false")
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
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if !v.topBar.Visible() || !v.progressBar.Visible() || !v.coverPanel.Visible() || !v.pageArea.dismissOverlay.Visible() {
		t.Fatal("bars/overlay not all shown after KeyReturn while hidden")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if v.topBar.Visible() || v.progressBar.Visible() || v.coverPanel.Visible() || v.pageArea.dismissOverlay.Visible() {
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
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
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
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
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
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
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

// TestView_PageAreaTapped_ContinueToNextIssueOn_RightZoneTap_SkipsToNext
// confirms a normal right-zone tap, not just the right-arrow key, also
// continues once the bars are already up at the book's true last page.
func TestView_PageAreaTapped_ContinueToNextIssueOn_RightZoneTap_SkipsToNext(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	v.nextPage() // reveals bars at the last page, same as a first right-arrow press
	if !v.topBar.Visible() {
		t.Fatal("setup: bars not visible after reaching the last page")
	}

	v.pageAreaTapped(tapZoneRight)
	drainOne(t, pending) // skipComic closes the comic on the worker before calling onSkipNext

	if !skipped {
		t.Error("onSkipNext was not called on a right-zone tap with bars already shown at the last page")
	}
}

// TestView_PageAreaTapped_ContinueToNextIssueOn_MidBook_JustDismisses
// confirms the right-zone-continues behavior only fires at the book's
// true last page -- mid-book, a tap while shown is still a plain dismiss.
func TestView_PageAreaTapped_ContinueToNextIssueOn_MidBook_JustDismisses(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	v.showBars()

	v.pageAreaTapped(tapZoneRight)

	if v.topBar.Visible() {
		t.Error("topBar.Visible() = true after a right-zone tap while shown mid-book, want dismissed")
	}
	if skipped {
		t.Error("onSkipNext was called mid-book, want only at the true last page")
	}
	if engine.current != 1 {
		t.Errorf("engine.current = %d after the tap, want unchanged 1 (dismiss only, no page turn)", engine.current)
	}
}

// TestView_PageAreaTapped_ContinueToPreviousIssueOn_LeftZoneTap_SkipsToPrevious
// mirrors the right-zone case: a left-zone tap, not just the left-arrow
// key, also continues once the bars are already up at page 0.
func TestView_PageAreaTapped_ContinueToPreviousIssueOn_LeftZoneTap_SkipsToPrevious(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	v.prevPage() // reveals bars at page 0, same as a first left-arrow press
	if !v.topBar.Visible() {
		t.Fatal("setup: bars not visible after reaching page 0")
	}

	v.pageAreaTapped(tapZoneLeft)
	drainOne(t, pending) // skipComic closes the comic on the worker before calling onSkipPrevious

	if !skipped {
		t.Error("onSkipPrevious was not called on a left-zone tap with bars already shown at page 0")
	}
}

// TestView_PageAreaTapped_ContinueToPreviousIssueOn_MidBook_JustDismisses
// confirms the left-zone-continues behavior only fires at page 0 --
// mid-book, a tap while shown is still a plain dismiss.
func TestView_PageAreaTapped_ContinueToPreviousIssueOn_MidBook_JustDismisses(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	v.showBars()

	v.pageAreaTapped(tapZoneLeft)

	if v.topBar.Visible() {
		t.Error("topBar.Visible() = true after a left-zone tap while shown mid-book, want dismissed")
	}
	if skipped {
		t.Error("onSkipPrevious was called mid-book, want only at page 0")
	}
	if engine.current != 1 {
		t.Errorf("engine.current = %d after the tap, want unchanged 1 (dismiss only, no page turn)", engine.current)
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
	v, pending := newTestView(win, worker, engine, testPage(), func() { backCalled = true })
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

// TestView_TwoPageMode_NextPrev_JumpFullSpread confirms Next/Prev move a
// whole spread at a time (not one page) once a two-page mode is active,
// and that pageArea's right image slot is shown/hidden to match.
func TestView_TwoPageMode_NextPrev_JumpFullSpread(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(6), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithPages(win, worker, engine, testPage(), PageDisplayTwoPage, nil)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial turnToSpread from opening in two-page mode

	if !v.pageImageRight.Visible() {
		t.Fatal("pageImageRight.Visible() = false for the opening spread (0,1), want true")
	}

	v.nextPage()
	drainOne(t, pending)
	if engine.current != 2 {
		t.Errorf("engine.current = %d after nextPage() from spread (0,1), want 2 (jumped a full spread, not 1)", engine.current)
	}

	v.prevPage()
	drainOne(t, pending)
	// prevPage's plain-mode branch derives its target as (current
	// spread's left - 1) -- here that's 2-1=1, which is spread (0,1)'s
	// own right member, not its left. Per desiredCurrentPage, an
	// explicit target sticks rather than being coerced to left, so
	// current lands on 1 ("page 2", 1-based), not 0 -- a single Prev
	// press moving the progress indicator back by exactly one page,
	// matching how far the user actually asked to go.
	if engine.current != 1 {
		t.Errorf("engine.current = %d after prevPage() back from spread (2,3), want 1", engine.current)
	}
}

// TestView_SeekPage_TwoPageMode_RightMemberOfMidPair_StaysCurrent
// confirms dragging the slider to a mid-spread index (e.g. the
// right-hand page of a pair) keeps that exact page as the persisted
// current page, rather than silently snapping down to the spread's left
// page.
func TestView_SeekPage_TwoPageMode_RightMemberOfMidPair_StaysCurrent(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(6), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithPages(win, worker, engine, testPage(), PageDisplayTwoPage, nil)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial turnToSpread from opening in two-page mode

	v.seekPage(3) // page index 3 is the right-hand page of spread (2,3)
	drainOne(t, pending)

	if engine.current != 3 {
		t.Errorf("engine.current = %d after seekPage(3), want 3 (the seek target, not snapped to the spread's left page)", engine.current)
	}
	if !v.pageImageRight.Visible() {
		t.Error("pageImageRight.Visible() = false after seeking into a full spread, want true")
	}
}

// TestView_TwoPageCoverMode_FinalFullPair_MarksRead covers the auto-
// mark-read fallback: cover mode with an odd total page count (5) means
// the final spread is a normal pair (3,4), not a dangling single page,
// so engine/comic.Session's own last-page check (which fires only when
// the persisted current page itself is the last index) can't catch it on
// its own -- turnToSpread's desiredCurrentPage-driven correction (a
// follow-up SetCurrentPage(right) when right==total-1) must, which also
// means both progress bars show the true last page (4), not the pair's
// lower member (3).
func TestView_TwoPageCoverMode_FinalFullPair_MarksRead(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(5), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithPages(win, worker, engine, testPage(), PageDisplayTwoPageCover, nil)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial turnToSpread: page 0 alone (cover)

	if engine.markReadCalled {
		t.Fatal("MarkRead() called after opening on the cover page, want not yet")
	}

	v.seekPage(4) // jumps straight into the final spread (3,4)
	drainOne(t, pending)

	if engine.current != 4 {
		t.Fatalf("engine.current = %d after seekPage(4), want 4 (the true last page of the final pair)", engine.current)
	}
	if !engine.markReadCalled {
		t.Error("markReadCalled = false for a final full-pair spread, want true")
	}
}

// TestView_TwoPageCoverMode_ForwardNavToFinalPair_ShowsTrueLastPageAsCurrent
// covers the other half of the same fix: arriving at the spread
// containing the book's true last page via ordinary forward navigation
// (Next, not an explicit seek -- so the raw target equals the pair's
// left member, 3, not its right member, 4) must still show the true
// last page (4, "page 5" 1-based) as current on both progress bars, not
// 3 -- since this is also the moment the comic gets marked read.
func TestView_TwoPageCoverMode_ForwardNavToFinalPair_ShowsTrueLastPageAsCurrent(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(5), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithPages(win, worker, engine, testPage(), PageDisplayTwoPageCover, nil)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // opening: page 0 alone (cover)

	v.nextPage() // -> spread (1,2)
	drainOne(t, pending)
	if engine.current != 1 {
		t.Fatalf("setup: engine.current = %d after 1st nextPage(), want 1", engine.current)
	}

	v.nextPage() // -> spread (3,4), the final full pair
	drainOne(t, pending)

	if engine.current != 4 {
		t.Errorf("engine.current = %d after reaching the final pair via ordinary forward navigation, want 4 (the true last page, not 3)", engine.current)
	}
	if !engine.markReadCalled {
		t.Error("markReadCalled = false after reaching the final pair, want true")
	}
	if v.progressBar.currentLabel.Text != "5" {
		t.Errorf("progressBar.currentLabel.Text = %q, want %q (1-based true last page)", v.progressBar.currentLabel.Text, "5")
	}
	if v.progressRing.fraction != 1.0 {
		t.Errorf("progressRing.fraction = %v, want 1.0 (fully read)", v.progressRing.fraction)
	}
}

// TestView_SetPageDisplayMode_ReflowsCurrentDisplayImmediately confirms
// switching the dropdown mid-read redisplays the current page's spread
// under the new mode right away, without waiting for the next page turn.
func TestView_SetPageDisplayMode_ReflowsCurrentDisplayImmediately(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(4), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	if v.pageImageRight.Visible() {
		t.Fatal("pageImageRight.Visible() = true in single-page mode, want false")
	}

	v.setPageDisplayMode(PageDisplayTwoPage)
	drainOne(t, pending)

	// Reflowing to spread (0,1) targets page 1 (where the reader already
	// was) -- per desiredCurrentPage, that target sticks rather than
	// being coerced down to the spread's left page, so the progress
	// indicator doesn't jump backward just from switching display modes
	// in place.
	if engine.current != 1 {
		t.Errorf("engine.current = %d after switching to two-page mode from page 1, want 1 (stays where the reader was)", engine.current)
	}
	if !v.pageImageRight.Visible() {
		t.Error("pageImageRight.Visible() = false after switching to two-page mode, want true (spread (0,1) has a right page)")
	}
}

// TestView_NextPage_AtLastPage_IsNoOp confirms Next at the comic's last
// page no longer round-trips to the Engine for an out-of-range error
// (which used to surface as an error dialog) -- it's a silent no-op.
// TestView_NextPage_AtLastPage_ShowsBars confirms nextPage() no longer
// silently does nothing once there's no next page left to turn to: it
// shows the bars instead (same as tapping the center zone or pressing
// Enter -- see showBars), giving visible feedback that the book has no
// further page, and surfacing the skip-to-next-comic control. The page
// itself still doesn't change -- there's nothing to advance to.
func TestView_NextPage_AtLastPage_ShowsBars(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	if v.topBar.Visible() || v.progressBar.Visible() {
		t.Fatal("setup: bars visible before nextPage() at the last page, want hidden")
	}

	v.nextPage()

	if v.busy {
		t.Error("busy = true after nextPage() at the last page, want false (no worker call was submitted)")
	}
	if engine.current != 2 {
		t.Errorf("engine.current = %d after nextPage() at the last page, want unchanged 2", engine.current)
	}
	if !v.topBar.Visible() {
		t.Error("topBar.Visible() = false after nextPage() at the last page, want true")
	}
	if !v.progressBar.Visible() {
		t.Error("progressBar.Visible() = false after nextPage() at the last page, want true")
	}
}

// TestView_NextPageAuto_AtLastPage_ShowsBars is
// TestView_NextPage_AtLastPage_ShowsBars's auto-detect-spreads
// counterpart: nextPageAuto has its own separate "nothing further to
// advance to" check (newAnchor >= total), so it needs its own coverage.
func TestView_NextPageAuto_AtLastPage_ShowsBars(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial spread (0,1)

	v.nextPage() // -> spread (2,3), the final pair
	drainOne(t, pending)
	if v.topBar.Visible() || v.progressBar.Visible() {
		t.Fatal("setup: bars visible after reaching the final pair, want still hidden")
	}

	v.nextPage() // already at the true last page -- nothing further to advance to

	if v.busy {
		t.Error("busy = true after nextPage() at the last page, want false (no worker call was submitted)")
	}
	if !v.topBar.Visible() {
		t.Error("topBar.Visible() = false after nextPage() at the last page, want true")
	}
	if !v.progressBar.Visible() {
		t.Error("progressBar.Visible() = false after nextPage() at the last page, want true")
	}
}

// TestView_NextPage_ContinueToNextIssueOff_NeverSkips confirms the
// setting is opt-in.
func TestView_NextPage_ContinueToNextIssueOff_NeverSkips(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, false, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())

	v.nextPage()
	v.nextPage()

	if skipped {
		t.Error("onSkipNext was called with Auto-continue to next issue off, want never called")
	}
}

// TestView_NextPage_ContinueToNextIssueOn_FirstPress_OnlyShowsBars: the
// first press just shows bars; onSkipNext waits for a second press.
func TestView_NextPage_ContinueToNextIssueOn_FirstPress_OnlyShowsBars(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	if v.topBar.Visible() {
		t.Fatal("setup: bars visible before nextPage(), want hidden")
	}

	v.nextPage()

	if !v.topBar.Visible() {
		t.Error("topBar.Visible() = false after the first nextPage() at the last page, want true")
	}
	if skipped {
		t.Error("onSkipNext was called on the first nextPage() at the last page, want only the second press to skip")
	}
}

// TestView_NextPage_ContinueToNextIssueOn_SecondPress_SkipsToNext is the
// core of the feature.
func TestView_NextPage_ContinueToNextIssueOn_SecondPress_SkipsToNext(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	v.nextPage() // first press: shows bars only

	v.nextPage()         // second press: should skip
	drainOne(t, pending) // skipComic closes the comic on the worker before calling onSkipNext

	if !skipped {
		t.Error("onSkipNext was not called on the second nextPage() at the last page with Auto-continue to next issue on")
	}
}

// TestView_NextPage_ContinueToNextIssueOn_NoNextComic_DoesNotSkip: the
// last issue in a folder is left alone.
func TestView_NextPage_ContinueToNextIssueOn_NoNextComic_DoesNotSkip(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, false, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	v.nextPage() // first press: shows bars only

	v.nextPage() // second press: still nothing to skip to

	if skipped {
		t.Error("onSkipNext was called with no next comic in the folder, want never called")
	}
}

// TestView_NextPageAuto_ContinueToNextIssueOn_SecondPress_SkipsToNext is
// the auto-detect-spreads counterpart.
func TestView_NextPageAuto_ContinueToNextIssueOn_SecondPress_SkipsToNext(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithContinueToNextIssue(win, worker, engine, pages[0], PageDisplayTwoPage, true, true, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial spread (0,1)

	v.nextPage() // -> spread (2,3), the final pair
	drainOne(t, pending)
	v.nextPage() // first press at the true last page: shows bars only
	if skipped {
		t.Fatal("setup: onSkipNext was called on the first press, want only the second press to skip")
	}

	v.nextPage()         // second press: should skip
	drainOne(t, pending) // skipComic closes the comic on the worker before calling onSkipNext

	if !skipped {
		t.Error("onSkipNext was not called on the second nextPage() at the last page with Auto-continue to next issue on")
	}
}

func TestView_NextPageAuto_ContinueToNextIssueOff_NeverSkips(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithContinueToNextIssue(win, worker, engine, pages[0], PageDisplayTwoPage, true, false, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial spread (0,1)

	v.nextPage() // -> spread (2,3), the final pair
	drainOne(t, pending)
	v.nextPage()
	v.nextPage()

	if skipped {
		t.Error("onSkipNext was called with Auto-continue to next issue off, want never called")
	}
}

func TestView_ContinueIndicator_FirstPressAtEnd_Shows(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() {})
	win.SetContent(v.CanvasObject())

	v.nextPage() // first press at the last page: shows bars + the hint

	if !v.continueIndicator.Visible() {
		t.Error("continueIndicator.Visible() = false after the first nextPage() at the last page, want true")
	}
}

func TestView_ContinueIndicator_SettingOff_NeverShows(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, false, true, func() {})
	win.SetContent(v.CanvasObject())

	v.nextPage()

	if v.continueIndicator.Visible() {
		t.Error("continueIndicator.Visible() = true with Auto-continue to next issue off, want false")
	}
}

func TestView_ContinueIndicator_NoNextComic_NeverShows(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, false, func() {})
	win.SetContent(v.CanvasObject())

	v.nextPage()

	if v.continueIndicator.Visible() {
		t.Error("continueIndicator.Visible() = true with no next comic, want false")
	}
}

func TestView_ContinueIndicator_NotAtLastPage_Hidden(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(5), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() {})
	win.SetContent(v.CanvasObject())

	v.showBars()

	if v.continueIndicator.Visible() {
		t.Error("continueIndicator.Visible() = true mid-book, want false (not at the true last page)")
	}
}

func TestView_ContinueIndicator_HideBars_Hides(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() {})
	win.SetContent(v.CanvasObject())
	v.nextPage() // shows bars + the hint
	if !v.continueIndicator.Visible() {
		t.Fatal("setup: continueIndicator not visible after reaching the last page")
	}

	v.hideBars()

	if v.continueIndicator.Visible() {
		t.Error("continueIndicator.Visible() = true after hideBars(), want false")
	}
}

// TestView_ContinueIndicator_BarsAlreadyShownAtEnd_StillShows covers
// bars already open before reaching the end.
func TestView_ContinueIndicator_BarsAlreadyShownAtEnd_StillShows(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() {})
	win.SetContent(v.CanvasObject())
	v.showBars() // bars opened well before reaching the end
	v.nextPage() // -> page 1
	drainOne(t, pending)
	v.nextPage() // -> page 2, the true last page, bars already shown
	drainOne(t, pending)

	if !v.continueIndicator.Visible() {
		t.Error("continueIndicator.Visible() = false after reaching the last page with bars already shown, want true")
	}
}

// newTestViewWithContinueToPreviousIssue mirrors
// newTestViewWithContinueToNextIssue for the backward direction --
// continueBetweenIssues is the same Options.ContinueToNextIssue field
// (one setting governs both directions).
func newTestViewWithContinueToPreviousIssue(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, pageMode PageDisplayMode, autoDetect bool, continueBetweenIssues, hasPrevious bool, onSkipPrevious func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:           firstPage,
		OnBack:              func() {},
		BackgroundBlack:     true,
		PageMode:            pageMode,
		AutoDetectSpreads:   autoDetect,
		ContinueToNextIssue: continueBetweenIssues,
		HasPreviousComic:    hasPrevious,
		OnSkipPrevious:      onSkipPrevious,
		OnToggleFullScreen:  testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

func TestView_PrevPage_ContinueToPreviousIssueOff_NeverSkips(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, false, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())

	v.prevPage()
	v.prevPage()

	if skipped {
		t.Error("onSkipPrevious was called with Auto-continue between issues off, want never called")
	}
}

// TestView_PrevPage_ContinueToPreviousIssueOn_FirstPress_OnlyShowsBars:
// the first press just shows bars; onSkipPrevious waits for a second
// press.
func TestView_PrevPage_ContinueToPreviousIssueOn_FirstPress_OnlyShowsBars(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	if v.topBar.Visible() {
		t.Fatal("setup: bars visible before prevPage(), want hidden")
	}

	v.prevPage()

	if !v.topBar.Visible() {
		t.Error("topBar.Visible() = false after the first prevPage() at page 0, want true")
	}
	if skipped {
		t.Error("onSkipPrevious was called on the first prevPage() at page 0, want only the second press to skip")
	}
}

// TestView_PrevPage_ContinueToPreviousIssueOn_SecondPress_SkipsToPrevious
// is the core of the feature.
func TestView_PrevPage_ContinueToPreviousIssueOn_SecondPress_SkipsToPrevious(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	v.prevPage() // first press: shows bars only

	v.prevPage()         // second press: should skip
	drainOne(t, pending) // skipComic closes the comic on the worker before calling onSkipPrevious

	if !skipped {
		t.Error("onSkipPrevious was not called on the second prevPage() at page 0 with Auto-continue between issues on")
	}
}

// TestView_PrevPage_ContinueToPreviousIssueOn_NoPreviousComic_DoesNotSkip:
// the first issue in a folder is left alone.
func TestView_PrevPage_ContinueToPreviousIssueOn_NoPreviousComic_DoesNotSkip(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, false, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	v.prevPage() // first press: shows bars only

	v.prevPage() // second press: still nothing to skip to

	if skipped {
		t.Error("onSkipPrevious was called with no previous comic in the folder, want never called")
	}
}

// TestView_PrevPageAuto_ContinueToPreviousIssueOn_SecondPress_SkipsToPrevious
// is the auto-detect-spreads counterpart.
func TestView_PrevPageAuto_ContinueToPreviousIssueOn_SecondPress_SkipsToPrevious(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithContinueToPreviousIssue(win, worker, engine, pages[0], PageDisplayTwoPage, true, true, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial spread (0,1)

	// Navigate forward first so backward navigation pops spreadAnchors'
	// history (resolveFrom, whose target always equals left) rather than
	// falling to turnToSpreadAuto's fresh-jump fallback (resolveArbitrary,
	// where target can legitimately differ from left) -- only the former
	// is guaranteed to leave CurrentPage() at the pair's lower page.
	v.nextPage() // -> spread (2,3), the final pair
	drainOne(t, pending)

	v.prevPage() // pop back to spread (0,1)
	drainOne(t, pending)
	v.prevPage() // first press at page 0: shows bars only
	if skipped {
		t.Fatal("setup: onSkipPrevious was called on the first press, want only the second press to skip")
	}

	v.prevPage()         // second press: should skip
	drainOne(t, pending) // skipComic closes the comic on the worker before calling onSkipPrevious

	if !skipped {
		t.Error("onSkipPrevious was not called on the second prevPage() at page 0 with Auto-continue between issues on")
	}
}

func TestView_PrevPageAuto_ContinueToPreviousIssueOff_NeverSkips(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()
	var skipped bool

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithContinueToPreviousIssue(win, worker, engine, pages[0], PageDisplayTwoPage, true, false, true, func() { skipped = true })
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial spread (0,1)

	v.nextPage() // -> spread (2,3), the final pair
	drainOne(t, pending)
	v.prevPage() // pop back to spread (0,1)
	drainOne(t, pending)
	v.prevPage()
	v.prevPage()

	if skipped {
		t.Error("onSkipPrevious was called with Auto-continue between issues off, want never called")
	}
}

func TestView_ContinuePrevIndicator_FirstPressAtStart_Shows(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() {})
	win.SetContent(v.CanvasObject())
	if v.continuePrevIndicator.Visible() {
		t.Fatal("setup: continuePrevIndicator.Visible() = true immediately after construction (an unread comic hides bars on open), want false")
	}

	v.prevPage() // first press at page 0: shows bars + the hint

	if !v.continuePrevIndicator.Visible() {
		t.Error("continuePrevIndicator.Visible() = false after the first prevPage() at page 0, want true")
	}
}

// TestView_CanContinueToPreviousIssue_TopBarStaleVisible_NotFooledByAnimation
// is the regression test for a real race found in GUI testing: animateBars
// only calls topBar.Hide() once its slide-out animation visually completes
// (barsSlideOutDuration, ~250ms on the real glfw driver -- Fyne's test
// driver ticks animations synchronously to completion instead, so this
// can't be reproduced by simply calling hideBars() in a test; topBar.Show()
// simulates the real driver's mid-animation window directly). If
// canContinueToPreviousIssue trusted topBar.Visible() during that window,
// opening an unread comic in TwoPageCover+auto-detect mode -- which starts
// at page 0, so this is the common case, not an edge case -- could
// incorrectly show "Continue to previous issue" on a book nobody has
// touched yet.
func TestView_CanContinueToPreviousIssue_TopBarStaleVisible_NotFooledByAnimation(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() {})
	win.SetContent(v.CanvasObject())
	v.topBar.Show() // simulate topBar.Visible() still stale-true mid-hide-animation

	if v.canContinueToPreviousIssue() {
		t.Error("canContinueToPreviousIssue() = true with topBar stale-visible mid-hide-animation, want false")
	}
}

// TestView_CanContinueToNextIssue_TopBarStaleVisible_NotFooledByAnimation
// mirrors the previous-issue case -- the same pre-existing race applies to
// the next-issue indicator too, just triggered less often in practice
// since a fresh open rarely lands exactly on the true last page.
func TestView_CanContinueToNextIssue_TopBarStaleVisible_NotFooledByAnimation(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToNextIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() {})
	win.SetContent(v.CanvasObject())
	v.topBar.Show() // simulate topBar.Visible() still stale-true mid-hide-animation

	if v.canContinueToNextIssue() {
		t.Error("canContinueToNextIssue() = true with topBar stale-visible mid-hide-animation, want false")
	}
}

func TestView_ContinuePrevIndicator_SettingOff_NeverShows(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, false, true, func() {})
	win.SetContent(v.CanvasObject())

	v.prevPage()

	if v.continuePrevIndicator.Visible() {
		t.Error("continuePrevIndicator.Visible() = true with Auto-continue between issues off, want false")
	}
}

func TestView_ContinuePrevIndicator_NoPreviousComic_NeverShows(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, false, func() {})
	win.SetContent(v.CanvasObject())

	v.prevPage()

	if v.continuePrevIndicator.Visible() {
		t.Error("continuePrevIndicator.Visible() = true with no previous comic, want false")
	}
}

func TestView_ContinuePrevIndicator_NotAtFirstPage_Hidden(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(5), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() {})
	win.SetContent(v.CanvasObject())

	v.showBars()

	if v.continuePrevIndicator.Visible() {
		t.Error("continuePrevIndicator.Visible() = true mid-book, want false (not at page 0)")
	}
}

func TestView_ContinuePrevIndicator_HideBars_Hides(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() {})
	win.SetContent(v.CanvasObject())
	v.prevPage() // shows bars + the hint
	if !v.continuePrevIndicator.Visible() {
		t.Fatal("setup: continuePrevIndicator not visible after reaching page 0")
	}

	v.hideBars()

	if v.continuePrevIndicator.Visible() {
		t.Error("continuePrevIndicator.Visible() = true after hideBars(), want false")
	}
}

// TestView_ContinuePrevIndicator_BarsAlreadyShownAtStart_StillShows
// covers bars already open before reaching page 0.
func TestView_ContinuePrevIndicator_BarsAlreadyShownAtStart_StillShows(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithContinueToPreviousIssue(win, worker, engine, testPage(), PageDisplaySingle, false, true, true, func() {})
	win.SetContent(v.CanvasObject())
	v.showBars() // bars opened well before reaching page 0
	v.prevPage() // -> page 1
	drainOne(t, pending)
	v.prevPage() // -> page 0, bars already shown
	drainOne(t, pending)

	if !v.continuePrevIndicator.Visible() {
		t.Error("continuePrevIndicator.Visible() = false after reaching page 0 with bars already shown, want true")
	}
}

// TestView_ShowsFirstPage_SeedsProgressRingFraction confirms showSpread
// seeds progressRing's fill fraction from the same (currentPage+1)/total
// convention progressBar's labels already use.
func TestView_ShowsFirstPage_SeedsProgressRingFraction(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(4), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	want := 1.0 / 4.0
	if math.Abs(v.progressRing.fraction-want) > 0.0001 {
		t.Errorf("progressRing.fraction = %v, want ~%v (page 1 of 4)", v.progressRing.fraction, want)
	}
}

func TestView_NextPage_UpdatesProgressRingFraction(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(4), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.nextPage()
	drainOne(t, pending)

	want := 2.0 / 4.0
	if math.Abs(v.progressRing.fraction-want) > 0.0001 {
		t.Errorf("progressRing.fraction = %v, want ~%v (page 2 of 4)", v.progressRing.fraction, want)
	}
}

// TestView_LastPage_ProgressRingFractionIsOne confirms reaching the last
// page fills the ring completely, per design.
func TestView_LastPage_ProgressRingFractionIsOne(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.nextPage()
	drainOne(t, pending)

	if math.Abs(v.progressRing.fraction-1.0) > 0.0001 {
		t.Errorf("progressRing.fraction = %v, want 1.0 on the last page", v.progressRing.fraction)
	}
}

func TestView_ProgressRing_InitialVisibility_FromConstructorParam(t *testing.T) {
	_ = test.NewApp()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	vOn, _ := newTestViewWithProgressRing(win, worker, engine, testPage(), true, nil)
	if !vOn.progressRing.Visible() {
		t.Error("progressRing.Visible() = false with showProgressRing=true, want true")
	}

	win2 := test.NewTempWindow(t, widget.NewLabel(""))
	engine2 := &fakeEngine{pages: testPages(1), current: 0}
	worker2 := engineworker.New()
	defer worker2.Close()
	vOff, _ := newTestViewWithProgressRing(win2, worker2, engine2, testPage(), false, nil)
	if vOff.progressRing.Visible() {
		t.Error("progressRing.Visible() = true with showProgressRing=false, want false")
	}
}

func TestView_SetShowProgressRing_TogglesVisibilityAndCallsCallback(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var called bool
	var gotShow bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithProgressRing(win, worker, engine, testPage(), false, func(show bool) { called = true; gotShow = show })

	v.setShowProgressRing(true)

	if !v.progressRing.Visible() {
		t.Error("progressRing.Visible() = false after setShowProgressRing(true), want true")
	}
	if !called || !gotShow {
		t.Errorf("onShowProgressRingChanged called = %v with %v, want true with true", called, gotShow)
	}
}

// TestView_SetShowProgressRing_WhileBarsShown_StaysHiddenUntilDismissed
// is the regression test for a real interaction: Reading Settings (where
// this toggle lives) can only be opened while topBar is already shown,
// so turning the ring on from there must not immediately show it behind
// the still-open bars -- it should only reappear once hideBars runs,
// same as any other case of the setting being on.
func TestView_SetShowProgressRing_WhileBarsShown_StaysHiddenUntilDismissed(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithProgressRing(win, worker, engine, testPage(), false, nil)
	win.SetContent(v.CanvasObject())
	v.showBars()

	v.setShowProgressRing(true)
	if v.progressRing.Visible() {
		t.Error("progressRing.Visible() = true after setShowProgressRing(true) while bars are shown, want false")
	}

	v.hideBars()
	if !v.progressRing.Visible() {
		t.Error("progressRing.Visible() = false after hideBars(), want true (the setting is now on)")
	}
}

// TestView_SetBackgroundBlack_SyncsProgressRingColor confirms a Reading
// Settings background-color change also updates progressRing's own
// contrast color, not just pageArea's letterbox color and backButton.
func TestView_SetBackgroundBlack_SyncsProgressRingColor(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithBackground(win, worker, engine, testPage(), true, nil)

	v.setBackgroundBlack(false)

	if !v.progressRing.pageWhite {
		t.Error("progressRing.pageWhite = false after setBackgroundBlack(false), want true")
	}
}

// TestView_ProgressRing_HidesWhileBarsShown_ReappearsOnHide confirms the
// ring steps out of the way while the full progress bar (and topBar) are
// shown -- both would otherwise show page position redundantly -- then
// comes back once they're dismissed.
func TestView_ProgressRing_HidesWhileBarsShown_ReappearsOnHide(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithProgressRing(win, worker, engine, testPage(), true, nil)
	win.SetContent(v.CanvasObject())

	if !v.progressRing.Visible() {
		t.Fatal("setup: progressRing.Visible() = false right after construction, want true (menus start hidden)")
	}

	v.showBars()
	if v.progressRing.Visible() {
		t.Error("progressRing.Visible() = true after showBars(), want false (the full progress bar shows position instead)")
	}

	v.hideBars()
	if !v.progressRing.Visible() {
		t.Error("progressRing.Visible() = false after hideBars(), want true (reappears once the bars are dismissed)")
	}
}

// TestView_ProgressRing_SettingOff_StaysHiddenAcrossBarsToggle confirms
// hideBars doesn't override a user's "Show circular progress bar"
// setting being off -- it only restores the ring to whatever that
// setting says, not unconditionally to visible.
func TestView_ProgressRing_SettingOff_StaysHiddenAcrossBarsToggle(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithProgressRing(win, worker, engine, testPage(), false, nil)
	win.SetContent(v.CanvasObject())

	v.showBars()
	v.hideBars()

	if v.progressRing.Visible() {
		t.Error("progressRing.Visible() = true after hideBars(), want false (ShowProgressRing setting is off)")
	}
}

func TestView_PageNumber_InitialVisibility_FromConstructorParam(t *testing.T) {
	_ = test.NewApp()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	vOn, _ := newTestViewWithPageNumber(win, worker, engine, testPage(), true, nil)
	if !vOn.progressRing.pageText.Visible() {
		t.Error("progressRing.pageText.Visible() = false with showPageNumber=true, want true")
	}

	win2 := test.NewTempWindow(t, widget.NewLabel(""))
	engine2 := &fakeEngine{pages: testPages(1), current: 0}
	worker2 := engineworker.New()
	defer worker2.Close()
	vOff, _ := newTestViewWithPageNumber(win2, worker2, engine2, testPage(), false, nil)
	if vOff.progressRing.pageText.Visible() {
		t.Error("progressRing.pageText.Visible() = true with showPageNumber=false, want false")
	}
}

func TestView_SetShowPageNumber_TogglesVisibilityAndCallsCallback(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var called bool
	var gotShow bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithPageNumber(win, worker, engine, testPage(), false, func(show bool) { called = true; gotShow = show })

	v.setShowPageNumber(true)

	if !v.progressRing.pageText.Visible() {
		t.Error("progressRing.pageText.Visible() = false after setShowPageNumber(true), want true")
	}
	if !called || !gotShow {
		t.Errorf("onShowPageNumberChanged called = %v with %v, want true with true", called, gotShow)
	}
}

// TestView_ProgressRingOff_PageNumberOn_ShowsWidgetWithTextOnly and
// TestView_ProgressRingOn_PageNumberOff_ShowsWidgetWithRingOnly are the
// actual "decoupled" feature: the ring widget itself is shown whenever
// *either* setting is on (see showProgressRingWanted), with the circle
// and text each independently visible/hidden per their own setting --
// so a reader can have just the ring, just the number, both, or neither.
func TestView_ProgressRingOff_PageNumberOn_ShowsWidgetWithTextOnly(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithRingAndPageNumber(win, worker, engine, testPage(), false, true)
	win.SetContent(v.CanvasObject())

	if !v.progressRing.Visible() {
		t.Error("progressRing.Visible() = false with showProgressRing=false, showPageNumber=true, want true (widget shown for the text)")
	}
	if v.progressRing.image.Visible() {
		t.Error("progressRing.image.Visible() = true with showProgressRing=false, want false")
	}
	if !v.progressRing.pageText.Visible() {
		t.Error("progressRing.pageText.Visible() = false with showPageNumber=true, want true")
	}
}

func TestView_ProgressRingOn_PageNumberOff_ShowsWidgetWithRingOnly(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithRingAndPageNumber(win, worker, engine, testPage(), true, false)
	win.SetContent(v.CanvasObject())

	if !v.progressRing.Visible() {
		t.Error("progressRing.Visible() = false with showProgressRing=true, showPageNumber=false, want true (widget shown for the ring)")
	}
	if !v.progressRing.image.Visible() {
		t.Error("progressRing.image.Visible() = false with showProgressRing=true, want true")
	}
	if v.progressRing.pageText.Visible() {
		t.Error("progressRing.pageText.Visible() = true with showPageNumber=false, want false")
	}
}

// TestView_SetShowProgressRing_Off_KeepsPageNumberVisible_WhenSettingOn
// confirms flipping "Show circular progress bar" off from Reading
// Settings doesn't take the page number down with it, when "Always show
// page number" is independently on.
func TestView_SetShowProgressRing_Off_KeepsPageNumberVisible_WhenSettingOn(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithRingAndPageNumber(win, worker, engine, testPage(), true, true)
	win.SetContent(v.CanvasObject())

	v.setShowProgressRing(false)

	if !v.progressRing.Visible() {
		t.Error("progressRing.Visible() = false after setShowProgressRing(false) with showPageNumber still on, want true")
	}
	if v.progressRing.image.Visible() {
		t.Error("progressRing.image.Visible() = true after setShowProgressRing(false), want false")
	}
	if !v.progressRing.pageText.Visible() {
		t.Error("progressRing.pageText.Visible() = false after setShowProgressRing(false) with showPageNumber still on, want true")
	}
}

// TestView_ScrollDown_TurnsToNextPage covers the mouse-wheel-to-page-
// turn feature: negative deltaY means the user scrolled down which
// per design advances forward.
func TestView_ScrollDown_TurnsToNextPage(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageAreaScrolled(-5)
	drainOne(t, pending)

	if engine.current != 1 {
		t.Errorf("engine.current = %d, want 1 (scroll down should turn to the next page)", engine.current)
	}
}

// TestView_ScrollUp_TurnsToPreviousPage is ScrollDown's mirror: positive
// deltaY (scrolled up) goes back.
func TestView_ScrollUp_TurnsToPreviousPage(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageAreaScrolled(5)
	drainOne(t, pending)

	if engine.current != 0 {
		t.Errorf("engine.current = %d, want 0 (scroll up should turn to the previous page)", engine.current)
	}
}

// TestView_ScrollZeroDeltaY_IsNoOp covers a horizontal-only scroll
// (DY == 0), which shouldn't turn a page in either direction.
func TestView_ScrollZeroDeltaY_IsNoOp(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageAreaScrolled(0)

	select {
	case <-pending:
		t.Fatal("expected no dispatched work from a zero-DY scroll, got one")
	default:
	}
	if engine.current != 1 {
		t.Errorf("engine.current = %d after zero-DY scroll, want unchanged 1", engine.current)
	}
}

// TestView_ScrollWhileBusy_SecondScrollIgnored mirrors
// TestView_NextPage_WhileBusy_SecondCallIgnored via scroll: nextPage/
// prevPage's own v.busy guard already covers a scroll landing while a
// turn is still in flight, without needing the cooldown timer at all.
func TestView_ScrollWhileBusy_SecondScrollIgnored(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageAreaScrolled(-5) // busy = true, submitted to the worker
	v.pageAreaScrolled(-5) // should be ignored: busy is still true
	drainOne(t, pending)

	if engine.current != 1 {
		t.Errorf("engine.current = %d, want 1 (second scroll while busy should have been ignored)", engine.current)
	}
}

// TestView_ScrollAgain_WithinCooldown_Ignored covers the pacing
// requirement: continuous wheel spin generates many Scrolled events in
// quick succession, and scrollPageTurnCooldown throttles how often those
// actually turn a page -- a stricter, independent guard from v.busy
// (which only prevents overlapping in-flight requests, and wouldn't by
// itself stop a fast page turn, e.g. a cache hit, from being immediately
// followed by another).
func TestView_ScrollAgain_WithinCooldown_Ignored(t *testing.T) {
	original := scrollPageTurnCooldown
	scrollPageTurnCooldown = 50 * time.Millisecond
	defer func() { scrollPageTurnCooldown = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(5), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageAreaScrolled(-5)
	drainOne(t, pending)
	if engine.current != 1 {
		t.Fatalf("setup: engine.current = %d after first scroll, want 1", engine.current)
	}

	v.pageAreaScrolled(-5) // immediately again, well within the cooldown

	select {
	case <-pending:
		t.Fatal("expected no dispatched work from a second scroll within the cooldown window, got one")
	default:
	}
	if engine.current != 1 {
		t.Errorf("engine.current = %d after throttled second scroll, want unchanged 1", engine.current)
	}
}

// TestView_ScrollAgain_AfterCooldown_IsProcessed confirms the cooldown
// actually lifts once it elapses, rather than permanently latching.
func TestView_ScrollAgain_AfterCooldown_IsProcessed(t *testing.T) {
	original := scrollPageTurnCooldown
	scrollPageTurnCooldown = 10 * time.Millisecond
	defer func() { scrollPageTurnCooldown = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(5), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageAreaScrolled(-5)
	drainOne(t, pending)

	time.Sleep(scrollPageTurnCooldown + 20*time.Millisecond)

	v.pageAreaScrolled(-5)
	drainOne(t, pending)

	if engine.current != 2 {
		t.Errorf("engine.current = %d, want 2 (a scroll after the cooldown elapsed should turn another page)", engine.current)
	}
}

// TestView_RapidResizes_CollapseToSingleSetDisplayCap confirms the
// debounce actually collapses a burst of resizes (e.g. a drag-resize)
// into one Engine.SetDisplayCap call carrying only the final settled
// size, not one call per intermediate frame.
func TestView_RapidResizes_CollapseToSingleSetDisplayCap(t *testing.T) {
	original := resizeDebounceDelay
	resizeDebounceDelay = 20 * time.Millisecond
	defer func() { resizeDebounceDelay = original }()

	_ = test.NewApp()
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, pending := newTestView(win, worker, engine, testPage(), func() {})

	v.pageArea.Resize(fyne.NewSize(300, 200))
	v.pageArea.Resize(fyne.NewSize(310, 205))
	v.pageArea.Resize(fyne.NewSize(320, 210))

	drainOne(t, pending)

	if engine.setDisplayCapCalls != 1 {
		t.Fatalf("SetDisplayCap called %d times, want 1 (rapid resizes must collapse into one)", engine.setDisplayCapCalls)
	}
	if engine.lastDisplayCapW != 320 || engine.lastDisplayCapH != 210 {
		t.Errorf("SetDisplayCap(%d, %d), want (320, 210) (the final settled size)", engine.lastDisplayCapW, engine.lastDisplayCapH)
	}
}

// TestView_CloseComicThen_StopsResizeDebounceTimer is the regression
// test for a real, easily-reachable bug: without stopping
// resizeDebounceTimer, resizing the window and then immediately backing
// out of the comic within the debounce window leaves the timer pending.
// It fires after CloseComic has already cleared enginestate.State's
// session, and SetDisplayCap's pass-through has no nil-guard (matching
// this codebase's established convention that Session methods assume an
// open comic is the caller's responsibility) -- so the stale callback
// would panic on a nil session if closeComicThen didn't Stop() it, the
// same way it already stops barsHideTimer/cursorHideTimer.
func TestView_CloseComicThen_StopsResizeDebounceTimer(t *testing.T) {
	original := resizeDebounceDelay
	resizeDebounceDelay = 20 * time.Millisecond
	defer func() { resizeDebounceDelay = original }()

	_ = test.NewApp()
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, pending := newTestView(win, worker, engine, testPage(), func() {})

	v.pageArea.Resize(fyne.NewSize(300, 200)) // schedules a pending debounce timer

	v.closeComicThen(func() {})
	drainOne(t, pending) // the CloseComic dispatch itself

	// Long enough for the debounce timer to have fired if it wasn't
	// stopped -- if it fires, onPageAreaResized's v.dispatch lands here.
	time.Sleep(resizeDebounceDelay + 20*time.Millisecond)

	select {
	case <-pending:
		t.Fatal("resizeDebounceTimer fired after closeComicThen -- must be stopped, else a stale SetDisplayCap call could panic on a nil session")
	default:
	}
}

// TestView_TwoPageCoverMode_AutoDetect_NavigateBackToStart_CoverStaysAlone
// is the end-to-end regression test for the resolveFrom bug: in
// two-page-cover mode with auto-detect on, paging forward past the
// first few spreads and then all the way back with Prev must land back
// on the cover page (index 0) shown alone -- not paired with page 1 --
// exactly reproducing the "go past the first few pages, arrow back to
// the beginning" scenario that surfaced the bug.
func TestView_TwoPageCoverMode_AutoDetect_NavigateBackToStart_CoverStaysAlone(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{
		testTallPage(), testTallPage(), testTallPage(),
		testTallPage(), testTallPage(), testTallPage(), testTallPage(),
	}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[0], PageDisplayTwoPageCover, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // opening: page 0 alone (cover)

	v.nextPage() // -> spread (1,2)
	drainOne(t, pending)
	v.nextPage() // -> spread (3,4)
	drainOne(t, pending)
	if v.curSpread.left != 3 || v.curSpread.right != 4 || !v.curSpread.hasRight {
		t.Fatalf("setup: curSpread = %+v after 2 nextPage() calls, want left=3 right=4 hasRight=true", v.curSpread)
	}

	v.prevPage() // -> back to spread (1,2)
	drainOne(t, pending)
	v.prevPage() // -> back to the cover, alone
	drainOne(t, pending)

	if v.curSpread.left != 0 || v.curSpread.hasRight {
		t.Errorf("curSpread = %+v after navigating back to the start, want left=0 hasRight=false (the cover, alone)", v.curSpread)
	}
	if v.pageImageRight.Visible() {
		t.Error("pageImageRight.Visible() = true after navigating back to the cover, want false")
	}
	if engine.current != 0 {
		t.Errorf("engine.current = %d, want 0", engine.current)
	}
}

// newTestViewWithManga is newTestView plus manga mode, pageMode,
// autoDetectSpreads, and the manga change callback.
func newTestViewWithManga(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, pageMode PageDisplayMode, autoDetect, manga bool, onChanged func(bool, MangaScope)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          firstPage,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           pageMode,
		AutoDetectSpreads:  autoDetect,
		MangaMode:          manga,
		OnMangaModeChanged: onChanged,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

func TestView_Manga_LeftKeyAdvances_RightKeyGoesBack(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithManga(win, worker, engine, engine.pages[1], PageDisplaySingle, false, true, nil)
	win.SetContent(v.CanvasObject())

	v.typedKey(&fyne.KeyEvent{Name: fyne.KeyLeft})
	drainOne(t, pending)
	if engine.current != 2 {
		t.Fatalf("Left in manga: current = %d, want 2", engine.current)
	}
	v.typedKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	drainOne(t, pending)
	if engine.current != 1 {
		t.Fatalf("Right in manga: current = %d, want 1", engine.current)
	}
	v.typedKey(&fyne.KeyEvent{Name: fyne.KeySpace})
	drainOne(t, pending)
	if engine.current != 2 {
		t.Fatalf("Space in manga: current = %d, want 2 (still forward)", engine.current)
	}
}

func TestView_Manga_TapZonesFlip(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithManga(win, worker, engine, engine.pages[1], PageDisplaySingle, false, true, nil)
	win.SetContent(v.CanvasObject())

	v.pageAreaTapped(tapZoneLeft)
	drainOne(t, pending)
	if engine.current != 2 {
		t.Fatalf("left tap in manga: current = %d, want 2", engine.current)
	}
	v.pageAreaTapped(tapZoneRight)
	drainOne(t, pending)
	if engine.current != 1 {
		t.Fatalf("right tap in manga: current = %d, want 1", engine.current)
	}
}

func TestView_Manga_TwoPageSpread_EarlierPageOnRight(t *testing.T) {
	_ = test.NewApp()
	pages := testPages(4)
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithManga(win, worker, engine, pages[0], PageDisplayTwoPage, false, true, nil)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	if v.pageImageRight.Image != pages[0] || v.pageImageLeft.Image != pages[1] {
		t.Error("manga spread: want page 0 on the right, page 1 on the left")
	}
}

func TestView_Manga_AutoDetectSpread_EarlierPageOnRight(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithManga(win, worker, engine, pages[0], PageDisplayTwoPage, true, true, nil)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	if v.pageImageRight.Image != pages[0] || v.pageImageLeft.Image != pages[1] {
		t.Error("manga auto-detect spread: want page 0 on the right, page 1 on the left")
	}
}

func TestView_Manga_InitialStateAppliedToChrome(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, true, nil)

	if !v.topBar.mangaBtn.active {
		t.Error("mangaBtn not active")
	}
	if !v.progressBar.rightToLeft {
		t.Error("progressBar not RTL")
	}
	if v.continuePrevIndicator.label.Text != continueNextLabel {
		t.Errorf("left-edge indicator label = %q, want next-issue label", v.continuePrevIndicator.label.Text)
	}
}

func TestView_MangaDialog_FolderScope_TogglesAndReports(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	var gotOn bool
	var gotScope MangaScope = -1
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, false, func(on bool, s MangaScope) { gotOn, gotScope = on, s })
	win.SetContent(v.CanvasObject())

	v.openMangaDialog()
	if v.mangaDialog == nil {
		t.Fatal("mangaDialog nil after open")
	}
	test.Tap(v.mangaDialog.folderBtn)

	if !v.mangaMode || !gotOn || gotScope != MangaScopeFolder {
		t.Errorf("after folder pick: mangaMode=%v cb=(%v,%v), want true/(true,Folder)", v.mangaMode, gotOn, gotScope)
	}
	if v.mangaDialog != nil {
		t.Error("mangaDialog not cleared after choice")
	}
	if !v.topBar.mangaBtn.active || !v.progressBar.rightToLeft {
		t.Error("chrome not updated after enabling")
	}
}

func TestView_MangaDialog_Cancel_NoChange(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	called := false
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, false, func(bool, MangaScope) { called = true })
	win.SetContent(v.CanvasObject())

	v.openMangaDialog()
	test.Tap(v.mangaDialog.cancelBtn)
	if v.mangaMode || called {
		t.Error("Cancel changed state or fired callback")
	}
}

func TestView_MangaDialog_Open_SwallowsPageKeys(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, false, nil)
	win.SetContent(v.CanvasObject())

	v.openMangaDialog()
	v.typedKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	if v.busy {
		t.Error("page turn started while manga dialog open")
	}
	v.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if v.mangaDialog != nil {
		t.Error("Escape didn't close manga dialog")
	}
}

func TestView_Manga_SetsPageAreaRightToLeft(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, true, nil)

	if !v.pageArea.rightToLeft {
		t.Error("pageArea.rightToLeft = false with manga mode on")
	}
	v.setMangaMode(false, MangaScopeComic)
	if v.pageArea.rightToLeft {
		t.Error("pageArea.rightToLeft still true after disabling")
	}
}

func TestView_Manga_ProgressRingLeftAndCounterClockwise(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, true, nil)
	win.SetContent(v.CanvasObject())
	win.Resize(fyne.NewSize(800, 600))

	if !v.progressRing.counterClockwise {
		t.Error("progressRing not counter-clockwise in manga mode")
	}
	if x := v.progressRing.Position().X; x != progressRingSideInset {
		t.Errorf("ring X = %v, want %v (left side)", x, progressRingSideInset)
	}

	v.setMangaMode(false, MangaScopeComic)
	if v.progressRing.counterClockwise {
		t.Error("progressRing still counter-clockwise after disabling")
	}
	if x := v.progressRing.Position().X; x <= 400 {
		t.Errorf("ring X = %v after disabling, want right side", x)
	}
}

func TestView_MangaComicOnly_SkipsPromptAndUsesComicScope(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	var gotScope MangaScope = -1
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, false, func(_ bool, s MangaScope) { gotScope = s })
	v.mangaComicOnly = true
	win.SetContent(v.CanvasObject())

	v.openMangaDialog()

	if v.mangaDialog != nil {
		t.Error("mangaDialog shown, want no prompt")
	}
	if !v.mangaMode || gotScope != MangaScopeComic {
		t.Errorf("mangaMode = %v, scope = %v; want true, MangaScopeComic", v.mangaMode, gotScope)
	}
}

// TestView_Closing_DropsLateCallbacks: work dispatched after the close
// starts (e.g. a first layout's spread turn) must not run against the
// closed session, but the close's own completion still does.
func TestView_Closing_DropsLateCallbacks(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, false, nil)
	win.SetContent(v.CanvasObject())

	closed := false
	v.CloseThen(func() { closed = true })
	late := false
	v.dispatch(func() { late = true })

	drainIdle(t, pending)
	if !closed {
		t.Fatal("close completion never ran")
	}
	if late {
		t.Error("callback dispatched after close started ran, want dropped")
	}
}
