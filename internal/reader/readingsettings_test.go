package reader

import (
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestShowReadingSettings_SeedsToggleFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, true, func(bool) {})

	if !d.toggle.Toggled {
		t.Error("toggle.Toggled = false, want true (seeded from backgroundWhite=true)")
	}
}

// TestShowReadingSettings_ToggleChange_AppliesImmediately covers the
// "apply immediately" decision: flipping the toggle calls onChanged
// right away, with no Save button to press first.
func TestShowReadingSettings_ToggleChange_AppliesImmediately(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	var got bool
	d := showReadingSettings(win, false, func(white bool) { called = true; got = white })

	test.Tap(d.toggle)

	if !called || !got {
		t.Errorf("onChanged called = %v with %v, want true with true", called, got)
	}
}
