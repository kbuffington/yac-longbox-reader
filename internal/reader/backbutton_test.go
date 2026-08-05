package reader

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
)

func TestNewBackButton_InitialColors_BarVisibleBlackBackgroundWhiteIcon(t *testing.T) {
	b := newBackButton(false, func() {})

	if b.bg.FillColor != color.Black {
		t.Errorf("bg.FillColor = %v, want black (starts with the bar visible)", b.bg.FillColor)
	}
	if b.icon.Resource != b.whiteIconRes {
		t.Error("icon.Resource is not whiteIconRes, want white (starts with the bar visible)")
	}
}

func TestBackButton_Tapped_InvokesOnBack(t *testing.T) {
	var called bool
	b := newBackButton(false, func() { called = true })

	b.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onBack was not called")
	}
}

// TestBackButton_BarHidden_PageWhite_UsesWhiteBackgroundBlackIcon covers
// the "blends with the page" scheme: once the black bar has auto-hidden,
// the button's own background should match the page's current
// background color (white here), with the icon in the opposite color
// for contrast.
func TestBackButton_BarHidden_PageWhite_UsesWhiteBackgroundBlackIcon(t *testing.T) {
	b := newBackButton(true, func() {})
	b.SetBarVisible(false)

	if b.bg.FillColor != color.White {
		t.Errorf("bg.FillColor = %v, want white (matches page background)", b.bg.FillColor)
	}
	if b.icon.Resource != b.blackIconRes {
		t.Error("icon.Resource is not blackIconRes, want black (opposite of page background)")
	}
}

func TestBackButton_BarHidden_PageBlack_UsesBlackBackgroundWhiteIcon(t *testing.T) {
	b := newBackButton(false, func() {})
	b.SetBarVisible(false)

	if b.bg.FillColor != color.Black {
		t.Errorf("bg.FillColor = %v, want black (matches page background)", b.bg.FillColor)
	}
	if b.icon.Resource != b.whiteIconRes {
		t.Error("icon.Resource is not whiteIconRes, want white (opposite of page background)")
	}
}

// TestBackButton_SetPageBackgroundWhite_OnlyMattersWhileBarHidden
// confirms the page-background color only drives the button's own
// scheme once the bar has hidden -- while the bar is visible, the
// button always stays black/white regardless of the page color.
func TestBackButton_SetPageBackgroundWhite_OnlyMattersWhileBarHidden(t *testing.T) {
	b := newBackButton(false, func() {})

	b.SetPageBackgroundWhite(true)

	if b.bg.FillColor != color.Black {
		t.Errorf("bg.FillColor = %v while bar visible, want black regardless of page background", b.bg.FillColor)
	}
}

// TestBackButton_Hover_WhileBarHidden_ShowsBorder covers the discoverability
// affordance: once the button's own fill blends into the page background,
// hovering must draw a visible border so it doesn't look inert.
func TestBackButton_Hover_WhileBarHidden_ShowsBorder(t *testing.T) {
	b := newBackButton(true, func() {})
	b.SetBarVisible(false)

	b.MouseIn(nil)

	if b.bg.StrokeWidth == 0 {
		t.Error("bg.StrokeWidth = 0 while hovered with the bar hidden, want a visible hover border")
	}

	b.MouseOut()

	if b.bg.StrokeWidth != 0 {
		t.Errorf("bg.StrokeWidth = %v after MouseOut, want 0", b.bg.StrokeWidth)
	}
}

// TestBackButton_Hover_WhileBarVisible_ShowsBorder confirms the hover
// border isn't specific to the page-blending scheme -- it's the only
// hover feedback this widget gives at all (there's no separate hover
// tint on the fill), so it needs to show up in both color schemes.
func TestBackButton_Hover_WhileBarVisible_ShowsBorder(t *testing.T) {
	b := newBackButton(false, func() {})

	b.MouseIn(nil)

	if b.bg.StrokeWidth == 0 {
		t.Error("bg.StrokeWidth = 0 while hovered with the bar visible, want a visible hover border")
	}

	b.MouseOut()

	if b.bg.StrokeWidth != 0 {
		t.Errorf("bg.StrokeWidth = %v after MouseOut, want 0", b.bg.StrokeWidth)
	}
}

func TestBackButton_MinSize_IsNotCollapsed(t *testing.T) {
	b := newBackButton(false, func() {})
	min := b.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real, explicitly set size", min)
	}
}
