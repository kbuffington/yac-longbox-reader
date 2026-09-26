package reader

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestMangaButton_TapCallsOnTapped(t *testing.T) {
	_ = test.NewApp()
	called := false
	b := newMangaButton(false, func() { called = true })
	b.Tapped(&fyne.PointEvent{})
	if !called {
		t.Error("onTapped not called")
	}
}

func TestMangaButton_ActiveFillsRed(t *testing.T) {
	_ = test.NewApp()
	b := newMangaButton(false, nil)
	test.NewTempWindow(t, b)
	if b.bg.FillColor == progressBarRed {
		t.Error("inactive button filled red")
	}
	b.SetActive(true)
	if b.bg.FillColor != progressBarRed {
		t.Errorf("active FillColor = %v, want progressBarRed", b.bg.FillColor)
	}
	b.SetActive(false)
	if b.bg.FillColor == progressBarRed {
		t.Error("deactivated button still red")
	}
}

func TestTopBar_HasMangaButton(t *testing.T) {
	_ = test.NewApp()
	tb := newTopBar(topBarOptions{Mode: PageDisplaySingle, Fit: FitHeight, OnSettings: func() {}, OnPagesChanged: func(PageDisplayMode) {}, OnFitChanged: func(FitMode) {}})
	if tb.mangaBtn == nil {
		t.Fatal("topBar.mangaBtn is nil")
	}
}
