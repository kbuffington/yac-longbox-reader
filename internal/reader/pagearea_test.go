package reader

import (
	"image"
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	xwidget "fyne.io/x/fyne/widget"
)

// newTestPageArea builds a pageArea with throwaway AnimatedGif widgets,
// for the many existing tests here that don't exercise animated-page
// behavior specifically (see TestPageArea_Layout_*Animated* for those).
func newTestPageArea(t *testing.T, left, right *canvas.Image, bgColor color.Color, onZoneTapped func(tapZone)) *pageArea {
	t.Helper()
	leftGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) (left) error = %v", err)
	}
	rightGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) (right) error = %v", err)
	}
	return newPageArea(left, right, leftGIF, rightGIF, bgColor, onZoneTapped)
}

func TestPageArea_TapLeftZone_InvokesOnZoneTappedWithLeft(t *testing.T) {
	var got []tapZone
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(zone tapZone) { got = append(got, zone) })
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	test.TapAt(p, fyne.NewPos(40, 50))

	if len(got) != 1 || got[0] != tapZoneLeft {
		t.Errorf("onZoneTapped calls = %v, want [tapZoneLeft]", got)
	}
}

func TestPageArea_TapCenterZone_InvokesOnZoneTappedWithCenter(t *testing.T) {
	var got []tapZone
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(zone tapZone) { got = append(got, zone) })
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	test.TapAt(p, fyne.NewPos(150, 50))

	if len(got) != 1 || got[0] != tapZoneCenter {
		t.Errorf("onZoneTapped calls = %v, want [tapZoneCenter]", got)
	}
}

func TestPageArea_TapRightZone_InvokesOnZoneTappedWithRight(t *testing.T) {
	var got []tapZone
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(zone tapZone) { got = append(got, zone) })
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	test.TapAt(p, fyne.NewPos(260, 50))

	if len(got) != 1 || got[0] != tapZoneRight {
		t.Errorf("onZoneTapped calls = %v, want [tapZoneRight]", got)
	}
}

// TestPageArea_InitialBackgroundColor confirms the letterbox background
// behind the page image starts at whatever color newPageArea was given
// -- the Reading Settings "Background color" toggle's initial state (see
// readingsettings.go).
func TestPageArea_InitialBackgroundColor(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})

	if p.bg.FillColor != color.Black {
		t.Errorf("bg.FillColor = %v, want %v", p.bg.FillColor, color.Black)
	}
}

func TestPageArea_Resize_FiresOnSizeChangedOnlyOnActualChange(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	var got []fyne.Size
	p.SetOnSizeChanged(func(size fyne.Size) { got = append(got, size) })
	_ = test.NewTempWindow(t, p)
	got = nil // discard whatever size the window's own initial layout produced

	p.Resize(fyne.NewSize(300, 100))
	if len(got) != 1 || got[0] != fyne.NewSize(300, 100) {
		t.Fatalf("after first Resize(300,100), got = %v, want exactly one call with (300,100)", got)
	}

	p.Resize(fyne.NewSize(300, 100)) // identical size again
	if len(got) != 1 {
		t.Errorf("after a same-size Resize, got = %v, want still just the one earlier call (no new firing)", got)
	}

	p.Resize(fyne.NewSize(400, 150))
	if len(got) != 2 || got[1] != fyne.NewSize(400, 150) {
		t.Fatalf("after a real size change, got = %v, want a second call with (400,150)", got)
	}
}

// TestPageArea_SetBackgroundColor_UpdatesRectangle covers live updates
// from the Reading Settings dialog: flipping the toggle applies
// immediately (see the design's "apply immediately" decision), so
// SetBackgroundColor must actually change the rendered rectangle, not
// just be accepted.
func TestPageArea_SetBackgroundColor_UpdatesRectangle(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})

	p.SetBackgroundColor(color.White)

	if p.bg.FillColor != color.White {
		t.Errorf("bg.FillColor = %v after SetBackgroundColor(White), want %v", p.bg.FillColor, color.White)
	}
}

// TestPageArea_DismissOverlay_StartsHiddenAndTogglesWithSetOverlayVisible
// covers the semi-transparent dismiss overlay's own lifecycle in
// isolation -- View.showBars/hideBars are what actually drive it in
// practice (see view_test.go).
func TestPageArea_DismissOverlay_StartsHiddenAndTogglesWithSetOverlayVisible(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})

	if p.dismissOverlay.Visible() {
		t.Error("dismissOverlay.Visible() = true at construction, want false")
	}

	p.SetOverlayVisible(true)
	if !p.dismissOverlay.Visible() {
		t.Error("dismissOverlay.Visible() = false after SetOverlayVisible(true), want true")
	}

	p.SetOverlayVisible(false)
	if p.dismissOverlay.Visible() {
		t.Error("dismissOverlay.Visible() = true after SetOverlayVisible(false), want false")
	}
}

// TestPageArea_Layout_RightHidden_LeftFillsFullWidth covers single-page
// display (and a two-page mode's dangling-single-page spread): with right
// hidden, left must fill the whole pageArea, matching today's single-image
// layout exactly.
func TestPageArea_Layout_RightHidden_LeftFillsFullWidth(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if got := left.Size(); got != fyne.NewSize(300, 100) {
		t.Errorf("left.Size() = %v, want (300, 100)", got)
	}
	if got := left.Position(); got != (fyne.Position{}) {
		t.Errorf("left.Position() = %v, want (0, 0)", got)
	}
}

// TestPageArea_Layout_RightVisible_SplitsWidthEvenly covers a two-page
// spread: left and right each get half the width, flush against each
// other (no gap).
func TestPageArea_Layout_RightVisible_SplitsWidthEvenly(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if got := left.Size(); got != fyne.NewSize(150, 100) {
		t.Errorf("left.Size() = %v, want (150, 100)", got)
	}
	if got := left.Position(); got != (fyne.Position{}) {
		t.Errorf("left.Position() = %v, want (0, 0)", got)
	}
	if got := right.Size(); got != fyne.NewSize(150, 100) {
		t.Errorf("right.Size() = %v, want (150, 100)", got)
	}
	if got := right.Position(); got != (fyne.NewPos(150, 0)) {
		t.Errorf("right.Position() = %v, want (150, 0)", got)
	}
}

// TestPageArea_Layout_RightVisible_LetterboxedImages_FlushAtSeam covers a
// real comic page's aspect ratio not matching its half of the window: a
// tall, narrow image (100x1000) contained within a 150x100 half is
// height-constrained, so canvas.Image's own ImageFillContain scales it
// down to 10x100 and, left to its default centering, would leave a
// letterbox gap on both sides -- including right at the seam between the
// two pages. pageSpreadLayout must instead push each image's own bounding
// box flush against the seam, so any leftover letterbox space lands on
// the spread's outer edges, and the two pages touch with no gap between
// them.
func TestPageArea_Layout_RightVisible_LetterboxedImages_FlushAtSeam(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 100, 1000))
	right := canvas.NewImageFromResource(nil)
	right.Image = image.NewRGBA(image.Rect(0, 0, 100, 1000))
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	// height-constrained contain-fit: scale = 100/1000 = 0.1, so the
	// displayed content is 10x100, not the full 150x100 half.
	wantSize := fyne.NewSize(10, 100)
	if got := left.Size(); got != wantSize {
		t.Fatalf("left.Size() = %v, want %v (contain-fit content size, not the full half)", got, wantSize)
	}
	if got := right.Size(); got != wantSize {
		t.Fatalf("right.Size() = %v, want %v", got, wantSize)
	}

	if got := left.Position().X; got != 140 {
		t.Errorf("left.Position().X = %v, want 140 (150 half width - 10 content width: flush against the seam)", got)
	}
	if got := right.Position().X; got != 150 {
		t.Errorf("right.Position().X = %v, want 150 (flush against the seam)", got)
	}

	if gap := right.Position().X - (left.Position().X + left.Size().Width); gap != 0 {
		t.Errorf("gap between left and right pages = %v, want 0 (flush, no space in between)", gap)
	}
}

// TestPageArea_Layout_RightVisible_UnequalCrop_BalancesOuterPadding covers
// unequally-cropped pages (see cropToContent): the seam shifts off
// midpoint so outer padding stays equal, without resizing either page.
func TestPageArea_Layout_RightVisible_UnequalCrop_BalancesOuterPadding(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 100, 1000)) // natural width 10 at height 100
	right := canvas.NewImageFromResource(nil)
	right.Image = image.NewRGBA(image.Rect(0, 0, 50, 1000)) // natural width 5 at height 100
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if got := left.Size(); got != fyne.NewSize(10, 100) {
		t.Fatalf("left.Size() = %v, want (10, 100) (own natural width, not coerced to match right)", got)
	}
	if got := right.Size(); got != fyne.NewSize(5, 100) {
		t.Fatalf("right.Size() = %v, want (5, 100) (own natural width, not coerced to match left)", got)
	}

	// (300 - 15) / 2 = 142.5 outer padding each side.
	wantLeftX := float32(142.5)
	if got := left.Position().X; got != wantLeftX {
		t.Errorf("left.Position().X = %v, want %v (seam shifted so the pair is centered)", got, wantLeftX)
	}

	leftOuterPadding := left.Position().X
	rightOuterPadding := float32(300) - (right.Position().X + right.Size().Width)
	if leftOuterPadding != rightOuterPadding {
		t.Errorf("outer padding: left = %v, right = %v, want equal", leftOuterPadding, rightOuterPadding)
	}

	if gap := right.Position().X - (left.Position().X + left.Size().Width); gap != 0 {
		t.Errorf("gap between left and right pages = %v, want 0 (still flush at the seam)", gap)
	}
}

// TestPageArea_Layout_RightVisible_SeamLine_FollowsShiftedBoundary
// confirms the seam divider tracks the actual boundary, not the raw
// geometric midpoint.
func TestPageArea_Layout_RightVisible_SeamLine_FollowsShiftedBoundary(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 100, 1000))
	right := canvas.NewImageFromResource(nil)
	right.Image = image.NewRGBA(image.Rect(0, 0, 50, 1000))
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	wantSeamX := left.Position().X + left.Size().Width
	if got := p.seamLine.Position().X; got != wantSeamX {
		t.Errorf("seamLine.Position().X = %v, want %v (at the shifted boundary, not the 150 midpoint)", got, wantSeamX)
	}
}

// TestPageArea_SeamLine_HiddenAtConstruction confirms the seam divider
// line doesn't flash visible before any layout has run -- same defensive
// reasoning as dismissOverlay's own construction-time Hide().
func TestPageArea_SeamLine_HiddenAtConstruction(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})

	if p.seamLine.Visible() {
		t.Error("seamLine.Visible() = true at construction, want false")
	}
}

// TestPageArea_Layout_RightHidden_SeamLineHidden covers single-page
// display (and a two-page mode's dangling-single-page spread): with only
// one page shown, there's no seam to mark.
func TestPageArea_Layout_RightHidden_SeamLineHidden(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if p.seamLine.Visible() {
		t.Error("seamLine.Visible() = true with right hidden, want false")
	}
}

// TestPageArea_Layout_RightVisible_SeamLineDrawnAtSeam covers the visible
// divider between two spread pages: a thin line shown exactly at the
// seam (x=half), spanning the full height.
func TestPageArea_Layout_RightVisible_SeamLineDrawnAtSeam(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if !p.seamLine.Visible() {
		t.Fatal("seamLine.Visible() = false with right visible, want true")
	}
	if got := p.seamLine.Position().X; got != 150 {
		t.Errorf("seamLine.Position().X = %v, want 150 (at the seam)", got)
	}
	if got := p.seamLine.Size().Height; got != 100 {
		t.Errorf("seamLine.Size().Height = %v, want 100 (full height)", got)
	}
}

// TestPageArea_Scrolled_InvokesOnScrolledWithDeltaY covers the mouse
// wheel wiring: pageArea implements fyne.Scrollable, and hitting it with
// a real scroll event (via test.Scroll's canvas-level hit-testing, same
// as test.TapAt above) invokes the installed callback with the event's
// vertical delta.
func TestPageArea_Scrolled_InvokesOnScrolledWithDeltaY(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	var called bool
	var got float32
	p.SetOnScrolled(func(deltaY float32) { called = true; got = deltaY })
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	test.Scroll(w.Canvas(), fyne.NewPos(150, 50), 0, 5)

	if !called || got != 5 {
		t.Errorf("onScrolled called = %v with deltaY = %v, want true with 5", called, got)
	}
}

// TestPageArea_Scrolled_NoCallbackInstalled_DoesNotPanic confirms
// onScrolled's zero value  is safe -- callers that don't care about
// scrolling don't have to install a no-op callback just to avoid a crash.
func TestPageArea_Scrolled_NoCallbackInstalled_DoesNotPanic(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})

	p.Scrolled(&fyne.ScrollEvent{Scrolled: fyne.NewDelta(0, 5)})
}

func TestPageArea_MouseMoved_InvokesOnMouseActivity(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	var called bool
	p.SetOnMouseActivity(func() { called = true })

	p.MouseMoved(nil)

	if !called {
		t.Error("onMouseActivity called = false after MouseMoved, want true")
	}
}

func TestPageArea_MouseIn_InvokesOnMouseActivity(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	var called bool
	p.SetOnMouseActivity(func() { called = true })

	p.MouseIn(nil)

	if !called {
		t.Error("onMouseActivity called = false after MouseIn, want true")
	}
}

func TestPageArea_MouseMoved_NoCallbackInstalled_DoesNotPanic(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})

	p.MouseIn(nil)
	p.MouseMoved(nil)
	p.MouseOut()
}

// TestPageArea_ShowMoreIndicator_TogglesIconVisibility covers the
// indicator's own show/hide lifecycle in isolation -- View.showSpread is
// what actually drives it in practice (see view_test.go).
func TestPageArea_ShowMoreIndicator_TogglesIconVisibility(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})

	if p.moreIcon.Visible() {
		t.Error("moreIcon.Visible() = true at construction, want false")
	}

	p.ShowMoreIndicator(true)
	if !p.moreIcon.Visible() {
		t.Error("moreIcon.Visible() = false after ShowMoreIndicator(true), want true")
	}

	p.ShowMoreIndicator(false)
	if p.moreIcon.Visible() {
		t.Error("moreIcon.Visible() = true after ShowMoreIndicator(false), want false")
	}
}

// TestPageArea_Layout_MoreIndicator_LeftAtHalfWidth_NotFullWidth confirms
// the branch-ordering fix from spec review: with the indicator showing,
// left must NOT take the full-width path (right is hidden in this state
// too, same as the plain single-page case, so the indicator check has to
// come first).
func TestPageArea_Layout_MoreIndicator_LeftAtHalfWidth_NotFullWidth(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.ShowMoreIndicator(true)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if got := left.Size(); got != fyne.NewSize(150, 100) {
		t.Errorf("left.Size() = %v, want (150, 100) (half width, not full 300 -- indicator branch must run before the full-width catch-all)", got)
	}
}

// TestPageArea_Layout_MoreIndicator_MatchesLeftsRenderedWidth covers the
// visual-balance requirement from design review: the indicator's
// placeholder box must mirror left's actual rendered (contain-fit)
// width, not the raw half-box, so a letterboxed left page doesn't leave
// the spread looking lopsided. Icon itself stays a fixed 48x48, centered
// within that box.
func TestPageArea_Layout_MoreIndicator_MatchesLeftsRenderedWidth(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 100, 1000)) // tall, narrow
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.ShowMoreIndicator(true)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	// Same height-constrained contain-fit math as
	// TestPageArea_Layout_RightVisible_LetterboxedImages_FlushAtSeam:
	// scale = 100/1000 = 0.1, so left's rendered content is 10x100, not
	// the full 150x100 half.
	wantLeftSize := fyne.NewSize(10, 100)
	if got := left.Size(); got != wantLeftSize {
		t.Fatalf("left.Size() = %v, want %v", got, wantLeftSize)
	}

	// The indicator's mirrored box is flush against the seam (x=150),
	// 10px wide (matching left's rendered width) -- the 48x48 icon is
	// centered within that box on both axes, even though the box itself
	// (10px) is narrower than the icon.
	wantIconX := float32(150) + (float32(10)-moreIndicatorIconSize)/2
	wantIconY := (float32(100) - moreIndicatorIconSize) / 2
	if got := p.moreIcon.Position(); got != fyne.NewPos(wantIconX, wantIconY) {
		t.Errorf("moreIcon.Position() = %v, want (%v, %v)", got, wantIconX, wantIconY)
	}
	if got := p.moreIcon.Size(); got != fyne.NewSize(moreIndicatorIconSize, moreIndicatorIconSize) {
		t.Errorf("moreIcon.Size() = %v, want (%v, %v)", got, moreIndicatorIconSize, moreIndicatorIconSize)
	}
}

// TestPageArea_Layout_MoreIndicator_SeamLineVisible confirms the seam
// divider stays shown in the indicator state, matching a normal pair's
// look (per design).
func TestPageArea_Layout_MoreIndicator_SeamLineVisible(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.ShowMoreIndicator(true)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if !p.seamLine.Visible() {
		t.Error("seamLine.Visible() = false with the indicator showing, want true")
	}
}

func TestPageArea_SetLoadErrors_TogglesCardVisibility(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})

	if p.leftError.Visible() || p.rightError.Visible() {
		t.Error("leftError/rightError visible at construction, want both hidden")
	}

	p.SetLoadErrors(true, false)
	if !p.leftError.Visible() || p.rightError.Visible() {
		t.Errorf("after SetLoadErrors(true, false): leftError.Visible()=%v rightError.Visible()=%v, want true, false",
			p.leftError.Visible(), p.rightError.Visible())
	}

	p.SetLoadErrors(false, true)
	if p.leftError.Visible() || !p.rightError.Visible() {
		t.Errorf("after SetLoadErrors(false, true): leftError.Visible()=%v rightError.Visible()=%v, want false, true",
			p.leftError.Visible(), p.rightError.Visible())
	}

	p.SetLoadErrors(false, false)
	if p.leftError.Visible() || p.rightError.Visible() {
		t.Error("after SetLoadErrors(false, false): want both hidden")
	}
}

func TestPageArea_Layout_RightHidden_LeftErrorCentersOverFullArea(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.SetLoadErrors(true, false)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	wantCenter := fyne.NewPos(150, 50)
	gotCenter := p.leftError.Position().Add(fyne.NewPos(p.leftError.Size().Width/2, p.leftError.Size().Height/2))
	if gotCenter != wantCenter {
		t.Errorf("leftError center = %v, want %v (centered over the full area)", gotCenter, wantCenter)
	}
}

// A failed left slot can legitimately coexist with a visible moreIcon --
// left failing doesn't prevent right from independently turning out wide.
func TestPageArea_Layout_MoreIndicator_LeftErrorCentersOverLeftHalf(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.ShowMoreIndicator(true)
	p.SetLoadErrors(true, false)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if !p.leftError.Visible() {
		t.Fatal("leftError not visible")
	}
	wantCenter := fyne.NewPos(75, 50) // centered over [0,150]x[0,100]
	gotCenter := p.leftError.Position().Add(fyne.NewPos(p.leftError.Size().Width/2, p.leftError.Size().Height/2))
	if gotCenter != wantCenter {
		t.Errorf("leftError center = %v, want %v (centered over the left half box)", gotCenter, wantCenter)
	}
}

// Locks in a real bug found in manual testing: layoutBalancedSpread's
// natural-width math shifted the seam off the true midpoint when one
// side failed, rendering the good page off-center.
func TestPageArea_Layout_OneSideFailed_UsesFixedHalfBoxNotNaturalWidth(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 100, 1000)) // narrow: natural width 10 at height 100
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.SetLoadErrors(false, true)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	// Contain-fit within a 150-wide half box: width=10, flush against
	// the true midpoint (x=150).
	wantLeftRightEdge := float32(150)
	if got := left.Position().X + left.Size().Width; got != wantLeftRightEdge {
		t.Errorf("left's right edge = %v, want %v (flush against the true-midpoint seam)", got, wantLeftRightEdge)
	}
	if got := left.Size().Width; got != 10 {
		t.Errorf("left.Size().Width = %v, want 10 (still its own contain-fit width, just within a fixed half box)", got)
	}

	wantSeamX := float32(150)
	if got := p.seamLine.Position().X; got != wantSeamX {
		t.Errorf("seamLine.Position().X = %v, want %v (true midpoint)", got, wantSeamX)
	}

	wantRightCenter := fyne.NewPos(225, 50) // centered over [150,300]x[0,100]
	gotRightCenter := p.rightError.Position().Add(fyne.NewPos(p.rightError.Size().Width/2, p.rightError.Size().Height/2))
	if gotRightCenter != wantRightCenter {
		t.Errorf("rightError center = %v, want %v (centered over the fixed right half box)", gotRightCenter, wantRightCenter)
	}
}

func TestPageArea_Layout_BothSidesFailed_EachHalfGetsItsOwnCard(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.SetLoadErrors(true, true)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	wantLeftCenter := fyne.NewPos(75, 50) // centered over [0,150]x[0,100]
	gotLeftCenter := p.leftError.Position().Add(fyne.NewPos(p.leftError.Size().Width/2, p.leftError.Size().Height/2))
	if gotLeftCenter != wantLeftCenter {
		t.Errorf("leftError center = %v, want %v", gotLeftCenter, wantLeftCenter)
	}

	wantRightCenter := fyne.NewPos(225, 50) // centered over [150,300]x[0,100]
	gotRightCenter := p.rightError.Position().Add(fyne.NewPos(p.rightError.Size().Width/2, p.rightError.Size().Height/2))
	if gotRightCenter != wantRightCenter {
		t.Errorf("rightError center = %v, want %v", gotRightCenter, wantRightCenter)
	}
}

// TestPageArea_Layout_LeftAnimated_PositionsGIFWidgetUsingImageBounds
// covers the core new mechanism: when leftGIF is the visible widget for
// the left slot (left itself hidden), pageSpreadLayout must still read
// aspect-ratio bounds from left.Image and apply the resulting position/
// size to leftGIF, not to left.
func TestPageArea_Layout_LeftAnimated_PositionsGIFWidgetUsingImageBounds(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 20, 10)) // 2:1 aspect
	left.Hide()
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	leftGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}
	rightGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}

	// newPageArea unconditionally Hide()s both GIF widgets at
	// construction, so Show() must come after, not before.
	p := newPageArea(left, right, leftGIF, rightGIF, color.Black, func(tapZone) {})
	leftGIF.Show()
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	// Single-page mode: leftGIF should fill the whole area, matching
	// TestPageArea_Layout_RightHidden_LeftFillsFullWidth's expectation for
	// the static-image equivalent.
	if got := leftGIF.Size(); got != fyne.NewSize(300, 100) {
		t.Errorf("leftGIF.Size() = %v, want (300, 100)", got)
	}
	if got := leftGIF.Position(); got != (fyne.Position{}) {
		t.Errorf("leftGIF.Position() = %v, want (0, 0)", got)
	}
}

// TestPageArea_Layout_RightAnimated_CountsAsVisibleForSpreadMode covers
// the mode-selection fix: a right slot showing rightGIF (not right
// itself) must still be treated as two-page mode, not single-page.
func TestPageArea_Layout_RightAnimated_CountsAsVisibleForSpreadMode(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	leftGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}
	rightGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}

	// newPageArea unconditionally Hide()s both GIF widgets at
	// construction, so Show() must come after, not before.
	p := newPageArea(left, right, leftGIF, rightGIF, color.Black, func(tapZone) {})
	rightGIF.Show()
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if !p.seamLine.Visible() {
		t.Error("seamLine.Visible() = false with rightGIF shown, want true (two-page mode)")
	}
}

// TestPageArea_SetLeftGIF_SwapsRenderedWidget covers the crash fix:
// pageArea must never keep showing/positioning a stale AnimatedGif
// instance after SetLeftGIF replaces it -- the whole point of swapping
// in a fresh widget per animated page (see View.showPageSlot) is that
// pageSpreadLayout picks up the *new* instance on its next Layout pass.
func TestPageArea_SetLeftGIF_SwapsRenderedWidget(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 20, 10))
	left.Hide()
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	firstGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}
	rightGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}

	p := newPageArea(left, right, firstGIF, rightGIF, color.Black, func(tapZone) {})
	firstGIF.Show()
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if p.spread.Objects[2] != fyne.CanvasObject(firstGIF) {
		t.Fatalf("spread.Objects[2] = %v, want firstGIF before any swap", p.spread.Objects[2])
	}

	secondGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}
	firstGIF.Hide()
	p.SetLeftGIF(secondGIF)
	secondGIF.Show()
	p.Resize(fyne.NewSize(300, 100))

	if p.leftGIF != secondGIF {
		t.Errorf("p.leftGIF = %v, want secondGIF after SetLeftGIF", p.leftGIF)
	}
	if p.spread.Objects[2] != fyne.CanvasObject(secondGIF) {
		t.Errorf("spread.Objects[2] = %v, want secondGIF after SetLeftGIF", p.spread.Objects[2])
	}
	if got := secondGIF.Size(); got != fyne.NewSize(300, 100) {
		t.Errorf("secondGIF.Size() = %v, want (300, 100) -- layout must position the new widget", got)
	}
}

// Manga mode mirrors the indicator spread: page in the right half flush
// against the seam, indicator box in the left half, left-pointing icon.
func TestPageArea_Layout_MoreIndicator_RightToLeft_Mirrored(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 100, 1000)) // renders 10x100
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.SetRightToLeft(true)
	p.ShowMoreIndicator(true)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if got := left.Position(); got != fyne.NewPos(150, 0) {
		t.Errorf("page Position() = %v, want (150, 0) (right half, flush against seam)", got)
	}
	wantIconX := float32(150-10) + (float32(10)-moreIndicatorIconSize)/2
	wantIconY := (float32(100) - moreIndicatorIconSize) / 2
	if got := p.moreIcon.Position(); got != fyne.NewPos(wantIconX, wantIconY) {
		t.Errorf("moreIcon.Position() = %v, want (%v, %v)", got, wantIconX, wantIconY)
	}
	if got, want := p.moreIcon.Resource.Name(), theme.ContentUndoIcon().Name(); got != want {
		t.Errorf("moreIcon resource = %q, want %q (left-pointing)", got, want)
	}
}

func TestPageArea_Layout_MoreIndicator_RightToLeft_LeftErrorCentersOverRightHalf(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.SetRightToLeft(true)
	p.ShowMoreIndicator(true)
	p.SetLoadErrors(true, false)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	wantCenter := fyne.NewPos(225, 50) // centered over [150,300]x[0,100]
	gotCenter := p.leftError.Position().Add(fyne.NewPos(p.leftError.Size().Width/2, p.leftError.Size().Height/2))
	if gotCenter != wantCenter {
		t.Errorf("leftError center = %v, want %v", gotCenter, wantCenter)
	}
}

func TestPageArea_SetRightToLeft_False_RestoresRedoIcon(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.SetRightToLeft(true)
	p.SetRightToLeft(false)
	if got, want := p.moreIcon.Resource.Name(), theme.ContentRedoIcon().Name(); got != want {
		t.Errorf("moreIcon resource = %q, want %q", got, want)
	}
}
