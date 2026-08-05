package reader

import (
	"testing"

	"fyne.io/fyne/v2/test"
)

func TestNewTopBar_SetsTitle(t *testing.T) {
	tb := newTopBar("Saga 01", func() {})

	if tb.titleLabel.Text != "Saga 01" {
		t.Errorf("titleLabel.Text = %q, want %q", tb.titleLabel.Text, "Saga 01")
	}
}

func TestTopBar_SettingsButton_InvokesOnSettings(t *testing.T) {
	_ = test.NewApp()
	var settingsCalled bool
	tb := newTopBar("", func() { settingsCalled = true })

	test.Tap(tb.settingsBtn)

	if !settingsCalled {
		t.Error("onSettings was not invoked")
	}
}
