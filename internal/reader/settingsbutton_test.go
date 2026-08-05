package reader

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
)

func TestSettingsButton_Tapped_InvokesOnTapped(t *testing.T) {
	var called bool
	b := newSettingsButton(func() { called = true })

	b.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onTapped was not called")
	}
}

func TestSettingsButton_Hover_ShowsAndHidesBorder(t *testing.T) {
	b := newSettingsButton(func() {})

	b.MouseIn(nil)

	if b.bg.StrokeWidth == 0 {
		t.Error("bg.StrokeWidth = 0 while hovered, want a visible hover border")
	}

	b.MouseOut()

	if b.bg.StrokeWidth != 0 {
		t.Errorf("bg.StrokeWidth = %v after MouseOut, want 0", b.bg.StrokeWidth)
	}
}

func TestSettingsButton_Background_IsTransparentWhenNotHovered(t *testing.T) {
	b := newSettingsButton(func() {})

	if b.bg.FillColor != color.Transparent {
		t.Errorf("bg.FillColor = %v, want transparent (topBar's own black bg shows through)", b.bg.FillColor)
	}
}

func TestSettingsButton_MinSize_IsNotCollapsed(t *testing.T) {
	b := newSettingsButton(func() {})
	min := b.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real, explicitly set size", min)
	}
}
