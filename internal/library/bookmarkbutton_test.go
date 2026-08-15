package library

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
)

func TestNewBookmarkButton_InitialColors_LightMode(t *testing.T) {
	b := newBookmarkButton(false, func() {})

	if b.icon.Resource != b.lightIconRes {
		t.Error("icon.Resource is not lightIconRes, want light (constructed with dark=false, unbookmarked)")
	}
	if b.bg.FillColor != color.Transparent {
		t.Errorf("bg.FillColor = %v, want transparent", b.bg.FillColor)
	}
}

func TestNewBookmarkButton_InitialColors_DarkMode(t *testing.T) {
	b := newBookmarkButton(true, func() {})

	if b.icon.Resource != b.darkIconRes {
		t.Error("icon.Resource is not darkIconRes, want dark (constructed with dark=true, unbookmarked)")
	}
}

func TestBookmarkButton_Tapped_InvokesOnTapped(t *testing.T) {
	var called bool
	b := newBookmarkButton(false, func() { called = true })

	b.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onTapped was not called")
	}
}

func TestBookmarkButton_SetDark_SwapsIconResource(t *testing.T) {
	b := newBookmarkButton(false, func() {})

	b.SetDark(true)
	if b.icon.Resource != b.darkIconRes {
		t.Error("icon.Resource is not darkIconRes after SetDark(true)")
	}

	b.SetDark(false)
	if b.icon.Resource != b.lightIconRes {
		t.Error("icon.Resource is not lightIconRes after SetDark(false)")
	}
}

// TestBookmarkButton_SetBookmarked_UsesBookmarkedIconRegardlessOfDark
// confirms the bookmarked (red) icon takes priority over the dark/light
// choice -- it's a fixed color either way, not itself theme-adaptive.
func TestBookmarkButton_SetBookmarked_UsesBookmarkedIconRegardlessOfDark(t *testing.T) {
	b := newBookmarkButton(true, func() {})

	b.SetBookmarked(true)
	if b.icon.Resource != b.bookmarkedIconRes {
		t.Error("icon.Resource is not bookmarkedIconRes after SetBookmarked(true)")
	}

	b.SetBookmarked(false)
	if b.icon.Resource != b.darkIconRes {
		t.Error("icon.Resource is not darkIconRes after SetBookmarked(false) (still dark=true)")
	}
}

func TestBookmarkButton_Hover_ShowsAndHidesBorder(t *testing.T) {
	b := newBookmarkButton(false, func() {})

	b.MouseIn(nil)
	if b.bg.StrokeWidth == 0 {
		t.Error("bg.StrokeWidth = 0 while hovered, want a visible hover border")
	}

	b.MouseOut()
	if b.bg.StrokeWidth != 0 {
		t.Errorf("bg.StrokeWidth = %v after MouseOut, want 0", b.bg.StrokeWidth)
	}
}

func TestBookmarkButton_MinSize_IsNotCollapsed(t *testing.T) {
	b := newBookmarkButton(false, func() {})
	min := b.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real, explicitly set size", min)
	}
}

func TestHexColor(t *testing.T) {
	got := hexColor(color.NRGBA{R: 0xbe, G: 0x0e, B: 0x14, A: 0xff})
	want := "#be0e14"
	if got != want {
		t.Errorf("hexColor() = %q, want %q", got, want)
	}
}
