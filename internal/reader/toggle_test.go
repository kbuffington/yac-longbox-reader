package reader

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// toggleRenderer returns sw's renderer, cast to its concrete type, for
// tests that need to inspect its rendered colors directly.
func toggleRenderer(sw *toggleSwitch) *toggleSwitchRenderer {
	return test.WidgetRenderer(sw).(*toggleSwitchRenderer)
}

func TestNewToggleSwitch_InitialState(t *testing.T) {
	_ = test.NewApp()

	onToggle := newToggleSwitch(true, nil)
	if !onToggle.Toggled {
		t.Errorf("Toggled = false, want true (constructed with true)")
	}

	offToggle := newToggleSwitch(false, nil)
	if offToggle.Toggled {
		t.Errorf("Toggled = true, want false (constructed with false)")
	}
}

func TestToggleSwitch_Tapped_FlipsStateAndFiresOnChanged(t *testing.T) {
	_ = test.NewApp()

	var got []bool
	sw := newToggleSwitch(false, func(v bool) { got = append(got, v) })
	w := test.NewTempWindow(t, sw)
	w.Resize(fyne.NewSize(80, 40))
	sw.Resize(fyne.NewSize(80, 40))

	sw.Tapped(&fyne.PointEvent{})

	if !sw.Toggled {
		t.Error("Toggled = false after Tapped, want true")
	}
	if len(got) != 1 || got[0] != true {
		t.Errorf("OnChanged calls = %v, want [true]", got)
	}

	sw.Tapped(&fyne.PointEvent{})

	if sw.Toggled {
		t.Error("Toggled = true after second Tapped, want false")
	}
	if len(got) != 2 || got[1] != false {
		t.Errorf("OnChanged calls = %v, want [true false]", got)
	}
}

func TestToggleSwitch_SetToggled_SameValue_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()

	called := false
	sw := newToggleSwitch(true, func(v bool) { called = true })

	sw.SetToggled(true)

	if called {
		t.Error("OnChanged was called for SetToggled with the already-current value")
	}
}

func TestToggleSwitch_SetToggled_DifferentValue_UpdatesAndFiresOnChanged(t *testing.T) {
	_ = test.NewApp()

	var got bool
	called := false
	sw := newToggleSwitch(false, func(v bool) { called = true; got = v })

	sw.SetToggled(true)

	if !sw.Toggled {
		t.Error("Toggled = false after SetToggled(true), want true")
	}
	if !called || !got {
		t.Errorf("OnChanged called = %v with %v, want true with true", called, got)
	}
}

// TestToggleSwitch_Disabled_RendersDistinctColors guards a real gap: the
// widget already blocks interaction while Disabled() (see Tapped/
// TypedRune/FocusGained's existing checks), but its renderer painted
// the exact same colors either way -- a disabled control that looks
// identical to an enabled one reads as a bug, not a feature, to anyone
// looking at it (e.g. the Reading Settings "Border sensitivity" toggle,
// disabled whenever "Detect page borders" is off).
func TestToggleSwitch_Disabled_RendersDistinctColors(t *testing.T) {
	_ = test.NewApp()

	sw := newToggleSwitch(true, nil)
	enabledColor := toggleRenderer(sw).bg.FillColor

	sw.Disable()

	if got := toggleRenderer(sw).bg.FillColor; got == enabledColor {
		t.Errorf("bg.FillColor while disabled = %v, want different from the enabled color %v", got, enabledColor)
	}
}

// TestToggleSwitch_Disabled_MouseIn_DoesNotShowHover confirms a
// disabled toggle doesn't hint interactivity via hover feedback --
// mirrors Tapped/TypedRune/FocusGained's existing Disabled() guard.
func TestToggleSwitch_Disabled_MouseIn_DoesNotShowHover(t *testing.T) {
	_ = test.NewApp()

	sw := newToggleSwitch(false, nil)
	sw.Disable()

	sw.MouseIn(nil)

	if sw.hovered {
		t.Error("hovered = true after MouseIn on a disabled toggle, want false")
	}
}
