package reader

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
)

func TestPageArea_TapLeftHalf_InvokesOnLeft(t *testing.T) {
	var leftCalled, rightCalled bool
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func() { leftCalled = true }, func() { rightCalled = true })
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(200, 100))
	p.Resize(fyne.NewSize(200, 100))

	test.TapAt(p, fyne.NewPos(40, 50))

	if !leftCalled || rightCalled {
		t.Errorf("leftCalled = %v, rightCalled = %v, want left only", leftCalled, rightCalled)
	}
}

func TestPageArea_TapRightHalf_InvokesOnRight(t *testing.T) {
	var leftCalled, rightCalled bool
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func() { leftCalled = true }, func() { rightCalled = true })
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(200, 100))
	p.Resize(fyne.NewSize(200, 100))

	test.TapAt(p, fyne.NewPos(160, 50))

	if leftCalled || !rightCalled {
		t.Errorf("leftCalled = %v, rightCalled = %v, want right only", leftCalled, rightCalled)
	}
}

// TestPageArea_InitialBackgroundColor confirms the letterbox background
// behind the page image starts at whatever color newPageArea was given
// -- the Reading Settings "Background color" toggle's initial state (see
// readingsettings.go).
func TestPageArea_InitialBackgroundColor(t *testing.T) {
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func() {}, func() {})

	if p.bg.FillColor != color.Black {
		t.Errorf("bg.FillColor = %v, want %v", p.bg.FillColor, color.Black)
	}
}

// TestPageArea_SetBackgroundColor_UpdatesRectangle covers live updates
// from the Reading Settings dialog: flipping the toggle applies
// immediately (see the design's "apply immediately" decision), so
// SetBackgroundColor must actually change the rendered rectangle, not
// just be accepted.
func TestPageArea_SetBackgroundColor_UpdatesRectangle(t *testing.T) {
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func() {}, func() {})

	p.SetBackgroundColor(color.White)

	if p.bg.FillColor != color.White {
		t.Errorf("bg.FillColor = %v after SetBackgroundColor(White), want %v", p.bg.FillColor, color.White)
	}
}
