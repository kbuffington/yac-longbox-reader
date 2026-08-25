package reader

import (
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestShowReadingSettings_SeedsToggleFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, true, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if !d.toggle.Toggled {
		t.Error("toggle.Toggled = false, want true (seeded from backgroundBlack=true)")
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
	d := showReadingSettings(win, false, func(black bool) { called = true; got = black }, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	test.Tap(d.toggle)

	if !called || !got {
		t.Errorf("onChanged called = %v with %v, want true with true", called, got)
	}
}

func TestShowReadingSettings_SeedsAutoDetectCheckFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, true, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if !d.autoDetectCheck.Checked {
		t.Error("autoDetectCheck.Checked = false, want true (seeded from autoDetectSpreads=true)")
	}
}

// TestShowReadingSettings_SeedingAutoDetectCheck_DoesNotFireOnChanged
// guards a real Fyne footgun: widget.Check.SetChecked fires OnChanged as
// a side effect whenever the new value differs from the current one --
// seeding must set the Checked field directly (see toggleSwitch's own
// construction-time seeding for precedent), not call SetChecked, or
// every dialog open would spuriously re-persist the setting.
func TestShowReadingSettings_SeedingAutoDetectCheck_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	showReadingSettings(win, false, func(bool) {}, true, func(bool) { called = true }, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if called {
		t.Error("onAutoDetectChanged was called during construction/seeding, want it to only fire on real user interaction")
	}
}

func TestShowReadingSettings_AutoDetectCheckChange_AppliesImmediately(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	var got bool
	d := showReadingSettings(win, false, func(bool) {}, false, func(auto bool) { called = true; got = auto }, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	test.Tap(d.autoDetectCheck)

	if !called || !got {
		t.Errorf("onAutoDetectChanged called = %v with %v, want true with true", called, got)
	}
}

func TestShowReadingSettings_SeedsDetectBordersCheckFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, true, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if !d.detectBordersCheck.Checked {
		t.Error("detectBordersCheck.Checked = false, want true (seeded from detectBorders=true)")
	}
}

func TestShowReadingSettings_SeedingDetectBordersCheck_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, true, func(bool) { called = true }, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if called {
		t.Error("onDetectBordersChanged was called during construction/seeding, want it to only fire on real user interaction")
	}
}

func TestShowReadingSettings_DetectBordersCheckChange_AppliesImmediately(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	var got bool
	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(detect bool) { called = true; got = detect }, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	test.Tap(d.detectBordersCheck)

	if !called || !got {
		t.Errorf("onDetectBordersChanged called = %v with %v, want true with true", called, got)
	}
}

func TestShowReadingSettings_SeedsSensitivityToggleFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, true, func(bool) {}, true, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if !d.sensitivityToggle.Toggled {
		t.Error("sensitivityToggle.Toggled = false, want true (seeded from borderSensitive=true)")
	}
}

func TestShowReadingSettings_SeedingSensitivityToggle_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, true, func(bool) {}, true, func(bool) { called = true }, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if called {
		t.Error("onBorderSensitivityChanged was called during construction/seeding, want it to only fire on real user interaction")
	}
}

func TestShowReadingSettings_SensitivityToggleChange_AppliesImmediately(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	var got bool
	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, true, func(bool) {}, false, func(sensitive bool) { called = true; got = sensitive }, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	test.Tap(d.sensitivityToggle)

	if !called || !got {
		t.Errorf("onBorderSensitivityChanged called = %v with %v, want true with true", called, got)
	}
}

// TestShowReadingSettings_SensitivityToggle_DisabledWhenDetectBordersOff
// confirms the toggle starts disabled -- not just off -- whenever
// detectBorders is off at construction time, since the sensitivity
// setting is meaningless without border detection also on.
func TestShowReadingSettings_SensitivityToggle_DisabledWhenDetectBordersOff(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if !d.sensitivityToggle.Disabled() {
		t.Error("sensitivityToggle.Disabled() = false, want true (detectBorders is off)")
	}
}

func TestShowReadingSettings_SensitivityToggle_EnabledWhenDetectBordersOn(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, true, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if d.sensitivityToggle.Disabled() {
		t.Error("sensitivityToggle.Disabled() = true, want false (detectBorders is on)")
	}
}

// TestShowReadingSettings_TogglingDetectBordersCheck_UpdatesSensitivityToggleEnabledState
// covers the live-update requirement: the sensitivity toggle's
// disabled state must track the checkbox within the same dialog
// session, not just at construction time.
func TestShowReadingSettings_TogglingDetectBordersCheck_UpdatesSensitivityToggleEnabledState(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if !d.sensitivityToggle.Disabled() {
		t.Fatal("setup: sensitivityToggle.Disabled() = false, want true before enabling detectBorders")
	}

	test.Tap(d.detectBordersCheck)

	if d.sensitivityToggle.Disabled() {
		t.Error("sensitivityToggle.Disabled() = true after enabling detectBorders, want false")
	}

	test.Tap(d.detectBordersCheck)

	if !d.sensitivityToggle.Disabled() {
		t.Error("sensitivityToggle.Disabled() = false after disabling detectBorders again, want true")
	}
}

func TestShowReadingSettings_SeedsShowProgressRingCheckFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, true, func(bool) {}, false, func(bool) {}, false, func(bool) {})

	if !d.showProgressRingCheck.Checked {
		t.Error("showProgressRingCheck.Checked = false, want true (seeded from showProgressRing=true)")
	}
}

func TestShowReadingSettings_SeedingShowProgressRingCheck_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, true, func(bool) { called = true }, false, func(bool) {}, false, func(bool) {})

	if called {
		t.Error("onShowProgressRingChanged was called during construction/seeding, want it to only fire on real user interaction")
	}
}

func TestShowReadingSettings_ShowProgressRingCheckChange_AppliesImmediately(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	var got bool
	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(show bool) { called = true; got = show }, false, func(bool) {}, false, func(bool) {})

	test.Tap(d.showProgressRingCheck)

	if !called || !got {
		t.Errorf("onShowProgressRingChanged called = %v with %v, want true with true", called, got)
	}
}

func TestShowReadingSettings_SeedsShowPageNumberCheckFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, true, func(bool) {}, false, func(bool) {})

	if !d.showPageNumberCheck.Checked {
		t.Error("showPageNumberCheck.Checked = false, want true (seeded from showPageNumber=true)")
	}
}

func TestShowReadingSettings_SeedingShowPageNumberCheck_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, true, func(bool) { called = true }, false, func(bool) {})

	if called {
		t.Error("onShowPageNumberChanged was called during construction/seeding, want it to only fire on real user interaction")
	}
}

func TestShowReadingSettings_ShowPageNumberCheckChange_AppliesImmediately(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	var got bool
	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(show bool) { called = true; got = show }, false, func(bool) {})

	test.Tap(d.showPageNumberCheck)

	if !called || !got {
		t.Errorf("onShowPageNumberChanged called = %v with %v, want true with true", called, got)
	}
}

func TestShowReadingSettings_SeedsContinueToNextIssueCheckFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, true, func(bool) {})

	if !d.continueToNextIssueCheck.Checked {
		t.Error("continueToNextIssueCheck.Checked = false, want true (seeded from continueToNextIssue=true)")
	}
}

func TestShowReadingSettings_SeedingContinueToNextIssueCheck_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, true, func(bool) { called = true })

	if called {
		t.Error("onContinueToNextIssueChanged was called during construction/seeding, want it to only fire on real user interaction")
	}
}

func TestShowReadingSettings_ContinueToNextIssueCheckChange_AppliesImmediately(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	var got bool
	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(bool) {}, false, func(continueToNext bool) { called = true; got = continueToNext })

	test.Tap(d.continueToNextIssueCheck)

	if !called || !got {
		t.Errorf("onContinueToNextIssueChanged called = %v with %v, want true with true", called, got)
	}
}
