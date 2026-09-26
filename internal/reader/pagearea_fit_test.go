package reader

import (
	"image"
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
)

// newFitTestArea builds a 100x100 pageArea in fit mode showing left
// (w x h) alone, or with right (w x h) when rightW > 0.
func newFitTestArea(t *testing.T, fit FitMode, lw, lh, rw, rh int) (*pageArea, *canvas.Image, *canvas.Image) {
	t.Helper()
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, lw, lh))
	right := canvas.NewImageFromResource(nil)
	if rw > 0 {
		right.Image = image.NewRGBA(image.Rect(0, 0, rw, rh))
	} else {
		right.Hide()
	}
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	p.SetFitMode(fit)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(100, 100))
	p.Resize(fyne.NewSize(100, 100))
	p.Refresh()
	return p, left, right
}

func TestPageAreaFit_DefaultIsFitBoth(t *testing.T) {
	p := newTestPageArea(t, canvas.NewImageFromResource(nil), canvas.NewImageFromResource(nil), color.Black, func(tapZone) {})
	if p.fit != FitBoth {
		t.Errorf("fit = %v, want FitBoth", p.fit)
	}
}

func TestPageAreaFit_Height_WidePage_ScrollsHorizontally(t *testing.T) {
	p, left, _ := newFitTestArea(t, FitHeight, 300, 100, 0, 0)
	if !p.Overflows() {
		t.Fatal("Overflows() = false, want true")
	}
	if got := left.Position(); got != (fyne.Position{}) {
		t.Errorf("start position = %v, want (0,0)", got)
	}
	if !p.ScrollBy(50, false) {
		t.Fatal("ScrollBy(50) = false")
	}
	if got := left.Position(); got != fyne.NewPos(-50, 0) {
		t.Errorf("after ScrollBy(50), position = %v, want (-50,0)", got)
	}
	if !p.ScrollBy(500, false) {
		t.Fatal("ScrollBy(500) = false, want clamped move")
	}
	if got := left.Position(); got != fyne.NewPos(-200, 0) {
		t.Errorf("clamped position = %v, want (-200,0)", got)
	}
	if p.ScrollBy(10, false) {
		t.Error("ScrollBy at end edge = true, want false")
	}
}

func TestPageAreaFit_JumpToEdgeEnd(t *testing.T) {
	p, left, _ := newFitTestArea(t, FitHeight, 300, 100, 0, 0)
	p.JumpToEdge(true)
	p.Refresh()
	if got := left.Position(); got != fyne.NewPos(-200, 0) {
		t.Errorf("end edge position = %v, want (-200,0)", got)
	}
}

func TestPageAreaFit_RightToLeft_StartsAtRightEdge(t *testing.T) {
	p, left, _ := newFitTestArea(t, FitHeight, 300, 100, 0, 0)
	p.SetRightToLeft(true)
	p.JumpToEdge(false)
	p.Refresh()
	if got := left.Position(); got != fyne.NewPos(-200, 0) {
		t.Errorf("manga start position = %v, want (-200,0)", got)
	}
}

func TestPageAreaFit_Width_TallPage_ScrollsVertically(t *testing.T) {
	p, left, _ := newFitTestArea(t, FitWidth, 100, 300, 0, 0)
	if got := left.Size(); got != fyne.NewSize(100, 300) {
		t.Errorf("size = %v, want (100,300)", got)
	}
	p.ScrollBy(120, false)
	if got := left.Position(); got != fyne.NewPos(0, -120) {
		t.Errorf("position = %v, want (0,-120)", got)
	}
}

func TestPageAreaFit_Width_TwoPages_HalfWidthEach(t *testing.T) {
	_, left, right := newFitTestArea(t, FitWidth, 50, 200, 50, 100)
	if got := left.Size(); got != fyne.NewSize(50, 200) {
		t.Errorf("left size = %v", got)
	}
	if got := right.Position(); got != fyne.NewPos(50, 50) {
		t.Errorf("right position = %v, want (50,50)", got)
	}
}

func TestPageAreaFit_Resize_KeepsFractionalOffset(t *testing.T) {
	p, left, _ := newFitTestArea(t, FitHeight, 300, 100, 0, 0)
	p.ScrollBy(100, false) // halfway: max = 200
	p.Resize(fyne.NewSize(100, 50))
	// content 150 wide, max 50 -> offset 25
	if got := left.Position(); got != fyne.NewPos(-25, 0) {
		t.Errorf("after resize position = %v, want (-25,0)", got)
	}
}

func TestPageAreaFit_FitsViewport_NoOverflow(t *testing.T) {
	p, _, _ := newFitTestArea(t, FitHeight, 50, 100, 0, 0)
	if p.Overflows() {
		t.Error("Overflows() = true, want false")
	}
	if p.ScrollBy(10, false) {
		t.Error("ScrollBy = true, want false")
	}
}

func TestPageAreaFit_MoreIndicator_IconInPhantomSlot(t *testing.T) {
	p, left, _ := newFitTestArea(t, FitHeight, 50, 100, 0, 0)
	p.ShowMoreIndicator(true)
	p.Refresh()
	if got := left.Position(); got != (fyne.Position{}) {
		t.Errorf("left position = %v, want (0,0)", got)
	}
	wantX := 50 + (50-moreIndicatorIconSize)/2
	if got := p.moreIcon.Position().X; got != wantX {
		t.Errorf("icon x = %v, want %v", got, wantX)
	}
}

func TestPageAreaFit_Scrollbar_TracksOffset(t *testing.T) {
	p, _, _ := newFitTestArea(t, FitWidth, 100, 200, 0, 0) // content 200, view 100
	p.ShowScrollbar()
	if !p.scrollThumb.Visible() {
		t.Fatal("thumb hidden after ShowScrollbar")
	}
	track := 100 - 2*scrollThumbInset
	wantLen := track * 100 / 200
	if got := p.scrollThumb.Size(); !near(got.Height, wantLen) || got.Width != scrollThumbWidth {
		t.Errorf("thumb size = %v, want (%v,%v)", got, scrollThumbWidth, wantLen)
	}
	if got := p.scrollThumb.Position(); !near(got.Y, scrollThumbInset) || got.X != 100-scrollThumbInset-scrollThumbWidth {
		t.Errorf("thumb at top = %v", got)
	}
	p.ScrollBy(1000, false)
	if got := p.scrollThumb.Position().Y; !near(got, scrollThumbInset+track-wantLen) {
		t.Errorf("thumb y at bottom = %v, want %v", got, scrollThumbInset+track-wantLen)
	}
}

func TestPageAreaFit_Scrollbar_NotShownWithoutVerticalOverflow(t *testing.T) {
	p, _, _ := newFitTestArea(t, FitWidth, 200, 100, 0, 0) // fits
	p.ShowScrollbar()
	if p.scrollThumb.Visible() {
		t.Error("thumb shown for a page that fits")
	}
	h, _, _ := newFitTestArea(t, FitHeight, 300, 100, 0, 0) // horizontal overflow
	h.ShowScrollbar()
	if h.scrollThumb.Visible() {
		t.Error("thumb shown for horizontal overflow")
	}
}

func TestPageAreaFit_Scrollbar_HideFadesOut(t *testing.T) {
	p, _, _ := newFitTestArea(t, FitWidth, 100, 400, 0, 0)
	p.ShowScrollbar()
	p.HideScrollbar() // test driver runs the fade to completion
	if p.scrollThumb.Visible() {
		t.Error("thumb visible after HideScrollbar")
	}
}
