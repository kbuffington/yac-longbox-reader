package library

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
)

func TestNewLibraryStorageButton_InitialColors_LightMode(t *testing.T) {
	b := newLibraryStorageButton(false, func() {})

	if b.icon.Resource != b.lightIconRes {
		t.Error("icon.Resource is not lightIconRes, want light (constructed with dark=false)")
	}
	if b.bg.FillColor != color.Transparent {
		t.Errorf("bg.FillColor = %v, want transparent", b.bg.FillColor)
	}
}

func TestNewLibraryStorageButton_InitialColors_DarkMode(t *testing.T) {
	b := newLibraryStorageButton(true, func() {})

	if b.icon.Resource != b.darkIconRes {
		t.Error("icon.Resource is not darkIconRes, want dark (constructed with dark=true)")
	}
}

func TestLibraryStorageButton_Tapped_InvokesOnTapped(t *testing.T) {
	var called bool
	b := newLibraryStorageButton(false, func() { called = true })

	b.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onTapped was not called")
	}
}

func TestLibraryStorageButton_SetDark_SwapsIconResource(t *testing.T) {
	b := newLibraryStorageButton(false, func() {})

	b.SetDark(true)
	if b.icon.Resource != b.darkIconRes {
		t.Error("icon.Resource is not darkIconRes after SetDark(true)")
	}

	b.SetDark(false)
	if b.icon.Resource != b.lightIconRes {
		t.Error("icon.Resource is not lightIconRes after SetDark(false)")
	}
}

func TestLibraryStorageButton_Hover_ShowsAndHidesBorder(t *testing.T) {
	b := newLibraryStorageButton(false, func() {})

	b.MouseIn(nil)
	if b.bg.StrokeWidth == 0 {
		t.Error("bg.StrokeWidth = 0 while hovered, want a visible hover border")
	}

	b.MouseOut()
	if b.bg.StrokeWidth != 0 {
		t.Errorf("bg.StrokeWidth = %v after MouseOut, want 0", b.bg.StrokeWidth)
	}
}

func TestLibraryStorageButton_MinSize_IsNotCollapsed(t *testing.T) {
	b := newLibraryStorageButton(false, func() {})
	min := b.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real, explicitly set size", min)
	}
}
