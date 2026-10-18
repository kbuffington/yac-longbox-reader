package reader

import (
	"image"
	"math"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/engineworker"
)

// newFitTestView opens n w x h pages in single-page mode at fit, sized
// 100x100, with a short continuousEdgeGap.
func newFitTestView(t *testing.T, fit FitMode, n, w, h int, manga bool) (*View, *fakeEngine, chan func()) {
	t.Helper()
	original := continuousEdgeGap
	continuousEdgeGap = 30 * time.Millisecond
	t.Cleanup(func() { continuousEdgeGap = original })

	_ = test.NewApp()
	worker := engineworker.New()
	t.Cleanup(worker.Close)
	win := test.NewTempWindow(t, widget.NewLabel(""))
	pages := make([]image.Image, n)
	for i := range pages {
		pages[i] = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	engine := &fakeEngine{pages: pages}
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          pages[0],
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           PageDisplaySingle,
		FitMode:            fit,
		MangaMode:          manga,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, engine, opts, func(fn func()) { pending <- fn })
	v.pageArea.Resize(fyne.NewSize(100, 100))
	return v, engine, pending
}

func key(v *View, name fyne.KeyName) { v.typedKey(&fyne.KeyEvent{Name: name}) }

func waitEdgeGap() { time.Sleep(continuousEdgeGap + 10*time.Millisecond) }

func assertLeftPos(t *testing.T, v *View, x, y float32) {
	t.Helper()
	if got := v.pageImageLeft.Position(); !near(got.X, x) || !near(got.Y, y) {
		t.Errorf("left page position = %v, want (%v,%v)", got, x, y)
	}
}

func near(a, b float32) bool {
	return math.Abs(float64(a-b)) < 0.01
}

func TestViewFit_Height_RightPansThenTurnsOnFreshPress(t *testing.T) {
	v, engine, pending := newFitTestView(t, FitHeight, 3, 300, 100, false)

	key(v, fyne.KeyRight)
	assertLeftPos(t, v, -66, 0)
	key(v, fyne.KeyRight)
	key(v, fyne.KeyRight)
	key(v, fyne.KeyRight)
	assertLeftPos(t, v, -200, 0)
	key(v, fyne.KeyRight) // key repeat into the edge: swallowed
	if engine.current != 0 || v.busy {
		t.Fatalf("turned on a non-fresh edge press (current=%d busy=%v)", engine.current, v.busy)
	}

	waitEdgeGap()
	key(v, fyne.KeyRight)
	drainOne(t, pending)
	if engine.current != 1 {
		t.Fatalf("current = %d, want 1", engine.current)
	}
	assertLeftPos(t, v, 0, 0)
}

func TestViewFit_Height_BackwardTurnLandsAtEndEdge(t *testing.T) {
	v, engine, pending := newFitTestView(t, FitHeight, 3, 300, 100, false)
	v.seekPage(1)
	drainOne(t, pending)
	assertLeftPos(t, v, 0, 0)

	waitEdgeGap()
	key(v, fyne.KeyLeft)
	drainOne(t, pending)
	if engine.current != 0 {
		t.Fatalf("current = %d, want 0", engine.current)
	}
	assertLeftPos(t, v, -200, 0)
}

func TestViewFit_Height_Manga_StartsRightAndPansLeft(t *testing.T) {
	v, _, _ := newFitTestView(t, FitHeight, 3, 300, 100, true)
	assertLeftPos(t, v, -200, 0)
	key(v, fyne.KeyLeft)
	assertLeftPos(t, v, -134, 0)
	key(v, fyne.KeySpace) // forward = leftward in manga
	assertLeftPos(t, v, -68, 0)
}

func TestViewFit_Height_TapZonesMatchArrowKeys(t *testing.T) {
	v, _, _ := newFitTestView(t, FitHeight, 3, 300, 100, false)
	v.pageAreaTapped(tapZoneRight)
	assertLeftPos(t, v, -66, 0)
	v.pageAreaTapped(tapZoneLeft)
	assertLeftPos(t, v, 0, 0)
}

func TestViewFit_Height_WheelPansForward(t *testing.T) {
	v, engine, _ := newFitTestView(t, FitHeight, 3, 300, 100, false)
	v.pageAreaScrolled(-continuousWheelNotchDY)
	assertLeftPos(t, v, -15, 0)
	if engine.current != 0 {
		t.Errorf("current = %d, want 0", engine.current)
	}
}

func TestViewFit_Height_FittingPageTurnsImmediately(t *testing.T) {
	v, engine, pending := newFitTestView(t, FitHeight, 3, 50, 100, false)
	key(v, fyne.KeyRight)
	drainOne(t, pending)
	key(v, fyne.KeyRight) // no gap needed when nothing overflows
	drainOne(t, pending)
	if engine.current != 2 {
		t.Errorf("current = %d, want 2", engine.current)
	}
}

func TestViewFit_Width_DownScrollsThenTurns_UpLandsAtBottom(t *testing.T) {
	v, engine, pending := newFitTestView(t, FitWidth, 3, 100, 300, false)
	key(v, fyne.KeyDown)
	assertLeftPos(t, v, 0, -66)
	key(v, fyne.KeyPageDown)
	assertLeftPos(t, v, 0, -132)
	key(v, fyne.KeySpace)
	key(v, fyne.KeyDown)
	assertLeftPos(t, v, 0, -200)

	waitEdgeGap()
	key(v, fyne.KeyDown)
	drainOne(t, pending)
	if engine.current != 1 {
		t.Fatalf("current = %d, want 1", engine.current)
	}
	assertLeftPos(t, v, 0, 0)

	waitEdgeGap()
	key(v, fyne.KeyUp)
	drainOne(t, pending)
	if engine.current != 0 {
		t.Fatalf("current = %d, want 0", engine.current)
	}
	assertLeftPos(t, v, 0, -200)
}

func TestViewFit_Width_RightScrollsThenTurns_LeftScrollsBack(t *testing.T) {
	v, engine, pending := newFitTestView(t, FitWidth, 3, 100, 300, false)
	key(v, fyne.KeyRight)
	assertLeftPos(t, v, 0, -66)
	key(v, fyne.KeyLeft)
	assertLeftPos(t, v, 0, 0)
	v.pageAreaTapped(tapZoneRight)
	assertLeftPos(t, v, 0, -66)
	key(v, fyne.KeyRight)
	key(v, fyne.KeyRight)
	key(v, fyne.KeyRight)
	assertLeftPos(t, v, 0, -200)
	if engine.current != 0 {
		t.Fatalf("current = %d, want 0 before the edge", engine.current)
	}

	waitEdgeGap()
	key(v, fyne.KeyRight)
	drainOne(t, pending)
	if engine.current != 1 {
		t.Errorf("current = %d, want 1", engine.current)
	}
}

func TestViewFit_Width_Manga_LeftScrollsDown(t *testing.T) {
	v, _, _ := newFitTestView(t, FitWidth, 3, 100, 300, true)
	key(v, fyne.KeyLeft)
	assertLeftPos(t, v, 0, -66)
	key(v, fyne.KeyRight)
	assertLeftPos(t, v, 0, 0)
}

func TestViewFit_SetFitMode_ReportsUpdatesCapAndReflows(t *testing.T) {
	v, engine, pending := newFitTestView(t, FitHeight, 3, 300, 100, false)
	var got FitMode = -1
	v.onFitModeChanged = func(f FitMode) { got = f }
	calls := engine.setDisplayCapCalls

	v.topBar.fitDropdown.Choose(int(FitWidth))
	drainOne(t, pending)

	if got != FitWidth {
		t.Errorf("onFitModeChanged got %d, want FitWidth", got)
	}
	if engine.setDisplayCapCalls != calls+1 || engine.lastDisplayCapW != 100 || engine.lastDisplayCapH != 100*continuousCapHeightFactor {
		t.Errorf("SetDisplayCap calls=%d (%d,%d), want one more with (100,%d)", engine.setDisplayCapCalls, engine.lastDisplayCapW, engine.lastDisplayCapH, 100*continuousCapHeightFactor)
	}
	if got := v.pageImageLeft.Size(); !near(got.Width, 100) || !near(got.Height, 100.0/3) {
		t.Errorf("left size = %v, want fit-width (100,33.3)", got)
	}
}

func TestViewFit_DisplayCapPerFit(t *testing.T) {
	v, _, _ := newFitTestView(t, FitHeight, 1, 10, 10, false)
	size := fyne.NewSize(800, 600)
	cases := []struct {
		fit  FitMode
		w, h int
	}{
		{FitHeight, 600 * continuousCapHeightFactor, 600},
		{FitWidth, 800, 800 * continuousCapHeightFactor},
		{FitBoth, 800, 600},
	}
	for _, c := range cases {
		v.fitMode = c.fit
		if w, h := v.displayCapFor(size); w != c.w || h != c.h {
			t.Errorf("displayCapFor(fit=%d) = (%d,%d), want (%d,%d)", c.fit, w, h, c.w, c.h)
		}
	}
}

func TestViewFit_DropdownHiddenInContinuous(t *testing.T) {
	v, _, pending := newFitTestView(t, FitHeight, 3, 10, 10, false)
	v.setPageDisplayMode(PageDisplayContinuous)
	drainIdle(t, pending)
	if v.topBar.fitDropdown.Visible() {
		t.Error("fit dropdown visible in continuous mode")
	}
	v.setPageDisplayMode(PageDisplaySingle)
	drainIdle(t, pending)
	if !v.topBar.fitDropdown.Visible() {
		t.Error("fit dropdown hidden after leaving continuous mode")
	}
}

func TestViewFit_Width_ScrollShowsThumbThenHides(t *testing.T) {
	original := scrollbarHideDelay
	scrollbarHideDelay = 20 * time.Millisecond
	t.Cleanup(func() { scrollbarHideDelay = original })
	v, _, pending := newFitTestView(t, FitWidth, 3, 100, 300, false)

	key(v, fyne.KeyDown)
	if !v.pageArea.scrollThumb.Visible() {
		t.Fatal("thumb hidden while scrolling")
	}
	drainOne(t, pending) // hide timer
	if v.pageArea.scrollThumb.Visible() {
		t.Error("thumb still visible after scrollbarHideDelay")
	}
}

// DisplayCapFor is what main.go pushes before a comic opens, so it must
// match the cap the View itself pushes later.
func TestDisplayCapFor_MatchesView(t *testing.T) {
	size := fyne.NewSize(1200, 900)
	cases := []struct {
		mode PageDisplayMode
		fit  FitMode
		w, h int
	}{
		{PageDisplaySingle, FitHeight, 900 * continuousCapHeightFactor, 900},
		{PageDisplaySingle, FitWidth, 1200, 1200 * continuousCapHeightFactor},
		{PageDisplaySingle, FitBoth, 1200, 900},
		{PageDisplayContinuous, FitHeight, 600, 600 * continuousCapHeightFactor},
	}
	for _, c := range cases {
		if w, h := DisplayCapFor(size, c.mode, c.fit, ContinuousWidthHalf); w != c.w || h != c.h {
			t.Errorf("DisplayCapFor(mode=%d, fit=%d) = (%d,%d), want (%d,%d)", c.mode, c.fit, w, h, c.w, c.h)
		}
	}
}
