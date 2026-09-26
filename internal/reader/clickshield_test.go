package reader

import (
	"testing"
	"time"

	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/engineworker"
)

func TestClickShield_PressReleaseHides(t *testing.T) {
	s := newClickShield()
	s.Show()
	s.MouseDown(&desktop.MouseEvent{})
	if !s.Visible() || !s.pressed {
		t.Fatal("shield hidden or unpressed after MouseDown")
	}
	s.MouseUp(&desktop.MouseEvent{})
	if s.Visible() {
		t.Error("shield visible after MouseUp")
	}
	s.Tapped(nil) // no-op
}

func newShieldTestView(t *testing.T) (*View, chan func()) {
	t.Helper()
	original := clickShieldGrace
	clickShieldGrace = 10 * time.Millisecond
	t.Cleanup(func() { clickShieldGrace = original })
	_ = test.NewApp()
	worker := engineworker.New()
	t.Cleanup(worker.Close)
	win := test.NewTempWindow(t, widget.NewLabel(""))
	return newTestView(win, worker, &fakeEngine{pages: testPages(3)}, testPage(), func() {})
}

func TestView_ClickShield_HiddenInitially(t *testing.T) {
	v, _ := newShieldTestView(t)
	if v.clickShield.Visible() {
		t.Error("shield visible at construction")
	}
}

func TestView_ClickShield_FocusRegainedWithoutClick_HidesAfterGrace(t *testing.T) {
	v, pending := newShieldTestView(t)
	v.WindowFocusLost()
	if !v.clickShield.Visible() {
		t.Fatal("shield hidden after WindowFocusLost")
	}
	v.WindowFocusGained()
	drainOne(t, pending)
	if v.clickShield.Visible() {
		t.Error("shield still visible after grace with no press")
	}
}

func TestView_ClickShield_ActivatingClick_SwallowedUntilRelease(t *testing.T) {
	v, pending := newShieldTestView(t)
	v.WindowFocusLost()
	v.WindowFocusGained()
	v.clickShield.MouseDown(&desktop.MouseEvent{})
	drainOne(t, pending)
	if !v.clickShield.Visible() {
		t.Fatal("shield hidden mid-press")
	}
	v.clickShield.MouseUp(&desktop.MouseEvent{})
	if v.clickShield.Visible() {
		t.Error("shield visible after release")
	}
}
