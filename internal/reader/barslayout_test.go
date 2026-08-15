package reader

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
)

// fixedSizeRect is a canvas.Rectangle wrapper whose MinSize is pinned
// rather than computed, so these tests can assert on known bar heights
// instead of whatever a real topBar/progressBar happens to measure to.
type fixedSizeRect struct {
	*canvas.Rectangle
	min fyne.Size
}

func newFixedSizeRect(min fyne.Size) *fixedSizeRect {
	return &fixedSizeRect{Rectangle: canvas.NewRectangle(nil), min: min}
}

func (f *fixedSizeRect) MinSize() fyne.Size { return f.min }

func TestBarsSlideLayout_ProgressZero_BarsFullyOffscreen(t *testing.T) {
	top := newFixedSizeRect(fyne.NewSize(100, 20))
	bottom := newFixedSizeRect(fyne.NewSize(100, 30))
	center := newFixedSizeRect(fyne.NewSize(100, 10))
	l := barsSlideLayout{progress: func() float32 { return 0 }}

	l.Layout([]fyne.CanvasObject{top, bottom, center}, fyne.NewSize(100, 200))

	if got := top.Position().Y; got != -20 {
		t.Errorf("top.Position().Y = %v, want -20 (fully above the top edge)", got)
	}
	if got := bottom.Position().Y; got != 200 {
		t.Errorf("bottom.Position().Y = %v, want 200 (fully below the bottom edge)", got)
	}
}

func TestBarsSlideLayout_ProgressOne_BarsFullyInPlace(t *testing.T) {
	top := newFixedSizeRect(fyne.NewSize(100, 20))
	bottom := newFixedSizeRect(fyne.NewSize(100, 30))
	center := newFixedSizeRect(fyne.NewSize(100, 10))
	l := barsSlideLayout{progress: func() float32 { return 1 }}

	l.Layout([]fyne.CanvasObject{top, bottom, center}, fyne.NewSize(100, 200))

	if got := top.Position().Y; got != 0 {
		t.Errorf("top.Position().Y = %v, want 0 (flush with the top edge)", got)
	}
	if got := bottom.Position().Y; got != 170 {
		t.Errorf("bottom.Position().Y = %v, want 170 (200-30, flush with the bottom edge)", got)
	}
}

func TestBarsSlideLayout_ProgressHalf_BarsHalfwayAcross(t *testing.T) {
	top := newFixedSizeRect(fyne.NewSize(100, 20))
	bottom := newFixedSizeRect(fyne.NewSize(100, 30))
	center := newFixedSizeRect(fyne.NewSize(100, 10))
	l := barsSlideLayout{progress: func() float32 { return 0.5 }}

	l.Layout([]fyne.CanvasObject{top, bottom, center}, fyne.NewSize(100, 200))

	if got := top.Position().Y; got != -10 {
		t.Errorf("top.Position().Y = %v, want -10 (halfway between -20 and 0)", got)
	}
	if got := bottom.Position().Y; got != 185 {
		t.Errorf("bottom.Position().Y = %v, want 185 (halfway between 200 and 170)", got)
	}
}

// TestBarsSlideLayout_CenterFillsSpaceBetweenBars_RegardlessOfProgress
// confirms coverPanel (the third object) always fills the space between
// the bars' fully-shown positions, not their current animated ones -- it
// isn't part of the slide itself (see showBars/hideBars), it just
// shouldn't visually reflow while the bars animate past it.
func TestBarsSlideLayout_CenterFillsSpaceBetweenBars_RegardlessOfProgress(t *testing.T) {
	top := newFixedSizeRect(fyne.NewSize(100, 20))
	bottom := newFixedSizeRect(fyne.NewSize(100, 30))
	center := newFixedSizeRect(fyne.NewSize(100, 10))

	for _, progress := range []float32{0, 0.5, 1} {
		l := barsSlideLayout{progress: func() float32 { return progress }}
		l.Layout([]fyne.CanvasObject{top, bottom, center}, fyne.NewSize(100, 200))

		if got := center.Position().Y; got != 20 {
			t.Errorf("progress=%v: center.Position().Y = %v, want 20 (topBar's height)", progress, got)
		}
		if got := center.Size().Height; got != 150 {
			t.Errorf("progress=%v: center.Size().Height = %v, want 150 (200-20-30)", progress, got)
		}
	}
}

func TestBarsSlideLayout_Layout_ResizesBarsToFullWidth(t *testing.T) {
	top := newFixedSizeRect(fyne.NewSize(100, 20))
	bottom := newFixedSizeRect(fyne.NewSize(100, 30))
	center := newFixedSizeRect(fyne.NewSize(100, 10))
	l := barsSlideLayout{progress: func() float32 { return 0 }}

	l.Layout([]fyne.CanvasObject{top, bottom, center}, fyne.NewSize(800, 200))

	if got := top.Size().Width; got != 800 {
		t.Errorf("top.Size().Width = %v, want 800 (the container's current width, regardless of Hidden state)", got)
	}
	if got := bottom.Size().Width; got != 800 {
		t.Errorf("bottom.Size().Width = %v, want 800", got)
	}
}
