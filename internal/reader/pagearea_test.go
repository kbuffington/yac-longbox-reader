package reader

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
)

func TestPageArea_TapLeftZone_InvokesOnZoneTappedWithLeft(t *testing.T) {
	var got []tapZone
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(zone tapZone) { got = append(got, zone) })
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
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(zone tapZone) { got = append(got, zone) })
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
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(zone tapZone) { got = append(got, zone) })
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
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(tapZone) {})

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
	p := newPageArea(img, color.Black, func(tapZone) {})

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
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(tapZone) {})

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
