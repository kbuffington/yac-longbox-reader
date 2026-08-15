package reader

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

func TestSkipButton_Enabled_Tapped_InvokesOnTapped(t *testing.T) {
	var called bool
	b := newSkipButton(theme.MediaSkipNextIcon(), true, func() { called = true })

	b.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onTapped was not called")
	}
}

func TestSkipButton_Disabled_Tapped_DoesNotInvokeOnTapped(t *testing.T) {
	var called bool
	b := newSkipButton(theme.MediaSkipNextIcon(), false, func() { called = true })

	b.Tapped(&fyne.PointEvent{})

	if called {
		t.Error("onTapped was called for a disabled button, want no-op")
	}
}

func TestSkipButton_Enabled_IconIsFullyOpaque(t *testing.T) {
	b := newSkipButton(theme.MediaSkipNextIcon(), true, func() {})

	if b.icon.Translucency != 0 {
		t.Errorf("icon.Translucency = %v while enabled, want 0", b.icon.Translucency)
	}
}

func TestSkipButton_Disabled_IconIsDimmed(t *testing.T) {
	b := newSkipButton(theme.MediaSkipNextIcon(), false, func() {})

	if b.icon.Translucency == 0 {
		t.Error("icon.Translucency = 0 while disabled, want a dimmed (>0) value")
	}
}

func TestSkipButton_SetEnabled_UpdatesTranslucency(t *testing.T) {
	b := newSkipButton(theme.MediaSkipNextIcon(), true, func() {})

	b.Disable()
	if b.icon.Translucency == 0 {
		t.Error("icon.Translucency = 0 after Disable(), want a dimmed (>0) value")
	}

	b.Enable()
	if b.icon.Translucency != 0 {
		t.Errorf("icon.Translucency = %v after Enable(), want 0", b.icon.Translucency)
	}
}

func TestSkipButton_Hover_ShowsAndHidesFillWhenEnabled(t *testing.T) {
	b := newSkipButton(theme.MediaSkipNextIcon(), true, func() {})

	b.MouseIn(nil)
	if b.bg.FillColor == color.Transparent {
		t.Error("bg.FillColor = transparent while hovered and enabled, want a visible hover fill")
	}

	b.MouseOut()
	if b.bg.FillColor != color.Transparent {
		t.Errorf("bg.FillColor = %v after MouseOut, want transparent", b.bg.FillColor)
	}
}

func TestSkipButton_Hover_NoFillWhenDisabled(t *testing.T) {
	b := newSkipButton(theme.MediaSkipNextIcon(), false, func() {})

	b.MouseIn(nil)
	if b.bg.FillColor != color.Transparent {
		t.Error("bg.FillColor != transparent while hovered but disabled, want no hover fill")
	}
}

func TestSkipButton_MinSize_IsNotCollapsed(t *testing.T) {
	b := newSkipButton(theme.MediaSkipNextIcon(), true, func() {})

	min := b.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real, explicitly set size", min)
	}
}
