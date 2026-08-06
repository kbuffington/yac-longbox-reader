package reader

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestNewTopBar_SetsTitle(t *testing.T) {
	tb := newTopBar("Saga 01", PageDisplaySingle, func() {}, func(PageDisplayMode) {})

	if tb.titleLabel.Text != "Saga 01" {
		t.Errorf("titleLabel.Text = %q, want %q", tb.titleLabel.Text, "Saga 01")
	}
}

func TestTopBar_SettingsButton_InvokesOnSettings(t *testing.T) {
	_ = test.NewApp()
	var settingsCalled bool
	tb := newTopBar("", PageDisplaySingle, func() { settingsCalled = true }, func(PageDisplayMode) {})

	test.Tap(tb.settingsBtn)

	if !settingsCalled {
		t.Error("onSettings was not invoked")
	}
}

// TestNewTopBar_SeedsDropdownFromInitialMode confirms the dropdown's
// initial selection matches whichever PageDisplayMode newTopBar was
// constructed with, for all three options.
func TestNewTopBar_SeedsDropdownFromInitialMode(t *testing.T) {
	cases := []struct {
		mode      PageDisplayMode
		wantIndex int
	}{
		{PageDisplaySingle, 0},
		{PageDisplayTwoPage, 1},
		{PageDisplayTwoPageCover, 2},
	}
	for _, c := range cases {
		tb := newTopBar("", c.mode, func() {}, func(PageDisplayMode) {})
		if tb.pagesDropdown.Selected != c.wantIndex {
			t.Errorf("newTopBar(mode=%d).pagesDropdown.Selected = %d, want %d", c.mode, tb.pagesDropdown.Selected, c.wantIndex)
		}
	}
}

// TestTopBar_PagesDropdown_InvokesOnPagesChanged confirms the dropdown
// built by newTopBar is wired to onPagesChanged -- selecting "2 pages"
// (index 1) should report PageDisplayTwoPage.
func TestTopBar_PagesDropdown_InvokesOnPagesChanged(t *testing.T) {
	_ = test.NewApp()
	var got PageDisplayMode
	called := false
	tb := newTopBar("", PageDisplaySingle, func() {}, func(mode PageDisplayMode) { called = true; got = mode })
	_ = test.NewTempWindow(t, tb)

	tb.pagesDropdown.Tapped(&fyne.PointEvent{})
	tb.pagesDropdown.rows[1].Tapped(&fyne.PointEvent{})

	if !called || got != PageDisplayTwoPage {
		t.Errorf("onPagesChanged called = %v with %v, want true with PageDisplayTwoPage", called, got)
	}
}

// TestTopBar_PagesDropdown_ThirdOption_SelectsTwoPageCover covers the new
// "2 pages, first is cover" option added alongside "1 page"/"2 pages".
func TestTopBar_PagesDropdown_ThirdOption_SelectsTwoPageCover(t *testing.T) {
	_ = test.NewApp()
	var got PageDisplayMode
	called := false
	tb := newTopBar("", PageDisplaySingle, func() {}, func(mode PageDisplayMode) { called = true; got = mode })
	_ = test.NewTempWindow(t, tb)

	if len(tb.pagesDropdown.Options) != 3 {
		t.Fatalf("pagesDropdown.Options = %v, want 3 options", tb.pagesDropdown.Options)
	}

	tb.pagesDropdown.Tapped(&fyne.PointEvent{})
	tb.pagesDropdown.rows[2].Tapped(&fyne.PointEvent{})

	if !called || got != PageDisplayTwoPageCover {
		t.Errorf("onPagesChanged called = %v with %v, want true with PageDisplayTwoPageCover", called, got)
	}
}
