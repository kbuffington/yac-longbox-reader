package reader

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestNewTopBar_SetsTitle(t *testing.T) {
	tb := newTopBar("Saga 01", false, func() {}, func(bool) {})

	if tb.titleLabel.Text != "Saga 01" {
		t.Errorf("titleLabel.Text = %q, want %q", tb.titleLabel.Text, "Saga 01")
	}
}

func TestTopBar_SettingsButton_InvokesOnSettings(t *testing.T) {
	_ = test.NewApp()
	var settingsCalled bool
	tb := newTopBar("", false, func() { settingsCalled = true }, func(bool) {})

	test.Tap(tb.settingsBtn)

	if !settingsCalled {
		t.Error("onSettings was not invoked")
	}
}

// TestTopBar_PagesDropdown_InvokesOnPagesChanged confirms the dropdown
// built by newTopBar is wired to onPagesChanged -- selecting "2 pages"
// (index 1) should report twoPage=true.
func TestTopBar_PagesDropdown_InvokesOnPagesChanged(t *testing.T) {
	_ = test.NewApp()
	var got bool
	called := false
	tb := newTopBar("", false, func() {}, func(twoPage bool) { called = true; got = twoPage })
	_ = test.NewTempWindow(t, tb)

	tb.pagesDropdown.Tapped(&fyne.PointEvent{})
	tb.pagesDropdown.rows[1].Tapped(&fyne.PointEvent{})

	if !called || !got {
		t.Errorf("onPagesChanged called = %v with %v, want true with true", called, got)
	}
}
