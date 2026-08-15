package settings

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestNewLibraryRowDot_Active_FillsWithAccentColor(t *testing.T) {
	_ = test.NewApp()
	d := newLibraryRowDot(true, func() {})
	if d.circle.FillColor != libraryRowActiveColor {
		t.Errorf("circle.FillColor = %v, want %v (active)", d.circle.FillColor, libraryRowActiveColor)
	}
}

func TestNewLibraryRowDot_Inactive_TransparentFill(t *testing.T) {
	_ = test.NewApp()
	d := newLibraryRowDot(false, func() {})
	if d.circle.FillColor != color.Transparent {
		t.Errorf("circle.FillColor = %v, want transparent (inactive)", d.circle.FillColor)
	}
}

func TestLibraryRowDot_Tapped_InvokesOnTapped(t *testing.T) {
	_ = test.NewApp()
	var called bool
	d := newLibraryRowDot(false, func() { called = true })

	d.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onTapped was not called")
	}
}

func TestLibraryRowDot_MinSize_IsNotCollapsed(t *testing.T) {
	_ = test.NewApp()
	d := newLibraryRowDot(false, func() {})
	min := d.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real, explicitly set size", min)
	}
}
