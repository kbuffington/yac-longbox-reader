package library

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
)

func TestNewLibrarySettingsButton_InitialColors_LightMode(t *testing.T) {
	b := newLibrarySettingsButton(false, func() {})

	if b.icon.Resource != b.lightIconRes {
		t.Error("icon.Resource is not lightIconRes, want light (constructed with dark=false)")
	}
	if b.bg.FillColor != color.Transparent {
		t.Errorf("bg.FillColor = %v, want transparent", b.bg.FillColor)
	}
}

func TestNewLibrarySettingsButton_InitialColors_DarkMode(t *testing.T) {
	b := newLibrarySettingsButton(true, func() {})

	if b.icon.Resource != b.darkIconRes {
		t.Error("icon.Resource is not darkIconRes, want dark (constructed with dark=true)")
	}
	if b.bg.FillColor != color.Transparent {
		t.Errorf("bg.FillColor = %v, want transparent", b.bg.FillColor)
	}
}

func TestLibrarySettingsButton_Tapped_InvokesOnTapped(t *testing.T) {
	var called bool
	b := newLibrarySettingsButton(false, func() { called = true })

	b.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onTapped was not called")
	}
}

// TestLibrarySettingsButton_SetDark_SwapsIconResource is the regression
// test for the illegible-in-black-mode gear icon: widget.Button always
// paints its own theme-colored background chip regardless of surrounding
// theme overrides (see internal/reader's settingsButton/backButton for
// the identical, already-fixed problem in the Reading Settings bar), so
// this button is a custom widget whose icon must swap to a literal
// near-white resource once View.blackBackground turns the Library's
// background solid black.
func TestLibrarySettingsButton_SetDark_SwapsIconResource(t *testing.T) {
	b := newLibrarySettingsButton(false, func() {})

	b.SetDark(true)
	if b.icon.Resource != b.darkIconRes {
		t.Error("icon.Resource is not darkIconRes after SetDark(true)")
	}

	b.SetDark(false)
	if b.icon.Resource != b.lightIconRes {
		t.Error("icon.Resource is not lightIconRes after SetDark(false)")
	}
}

func TestLibrarySettingsButton_Hover_ShowsAndHidesBorder(t *testing.T) {
	b := newLibrarySettingsButton(false, func() {})

	b.MouseIn(nil)

	if b.bg.StrokeWidth == 0 {
		t.Error("bg.StrokeWidth = 0 while hovered, want a visible hover border")
	}

	b.MouseOut()

	if b.bg.StrokeWidth != 0 {
		t.Errorf("bg.StrokeWidth = %v after MouseOut, want 0", b.bg.StrokeWidth)
	}
}

func TestLibrarySettingsButton_MinSize_IsNotCollapsed(t *testing.T) {
	b := newLibrarySettingsButton(false, func() {})
	min := b.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real, explicitly set size", min)
	}
}
