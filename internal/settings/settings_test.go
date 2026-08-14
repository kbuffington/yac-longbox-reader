package settings

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
)

func noopPick(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {}

func TestShow_HasExisting_PrepopulatesFromCurrent(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	d := Show(win, current, true, false, false, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {}, func() {})

	if d.nameEntry.Text != "Image" {
		t.Errorf("nameEntry.Text = %q, want %q", d.nameEntry.Text, "Image")
	}
	wantPath := `F:\Comics\Image`
	if d.pathLabel.Text != wantPath {
		t.Errorf("pathLabel.Text = %q, want %q", d.pathLabel.Text, wantPath)
	}
	if d.dir != current.Dir {
		t.Errorf("d.dir = %q, want %q", d.dir, current.Dir)
	}
	if d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = true, want false (hasExisting is true)")
	}
}

func TestShow_NoExisting_ShowsPlaceholderAndDisabledSave(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := Show(win, config.LibraryConfig{}, false, false, false, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {}, func() {})

	if d.pathLabel.Text != "No library selected" {
		t.Errorf("pathLabel.Text = %q, want %q", d.pathLabel.Text, "No library selected")
	}
	if d.nameEntry.Text != "" {
		t.Errorf("nameEntry.Text = %q, want empty", d.nameEntry.Text)
	}
	if !d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = false, want true (hasExisting is false, nothing staged yet)")
	}
}

func TestOpenLibrary_ValidPick_UpdatesStagedStateAndEnablesSave(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var capturedOnChosen func(dir string)
	fakePick := func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
		capturedOnChosen = onChosen
	}

	d := Show(win, config.LibraryConfig{}, false, false, false, false, fakePick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {}, func() {})
	test.Tap(d.openLibBtn)

	if capturedOnChosen == nil {
		t.Fatal("tapping Open Library did not call pickLibrary")
	}
	capturedOnChosen(`F:\Comics\Saga\.yacreaderlibrary`)

	if d.dir != `F:\Comics\Saga\.yacreaderlibrary` {
		t.Errorf("d.dir = %q, want the picked dir", d.dir)
	}
	if want := `F:\Comics\Saga`; d.pathLabel.Text != want {
		t.Errorf("pathLabel.Text = %q, want %q", d.pathLabel.Text, want)
	}
	if want := "Saga"; d.nameEntry.Text != want {
		t.Errorf("nameEntry.Text = %q, want %q (derived from the picked folder)", d.nameEntry.Text, want)
	}
	if d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = true after a valid pick, want false")
	}
}

// TestOpenLibrary_ValidPick_AlwaysResetsCustomName is the regression test
// for a deliberate behavior: even if the name field already holds a
// user-customized value, re-picking a folder always overwrites it with
// the newly-picked folder's derived name -- there's no tracking of
// whether a name was "customized" to preserve it selectively.
func TestOpenLibrary_ValidPick_AlwaysResetsCustomName(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "My Custom Name", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	var capturedOnChosen func(dir string)
	fakePick := func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
		capturedOnChosen = onChosen
	}

	d := Show(win, current, true, false, false, false, fakePick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {}, func() {})
	test.Tap(d.openLibBtn)
	capturedOnChosen(`F:\Comics\Saga\.yacreaderlibrary`)

	if want := "Saga"; d.nameEntry.Text != want {
		t.Errorf("nameEntry.Text = %q after re-pick, want %q (always reset, not kept)", d.nameEntry.Text, want)
	}
}

// TestOpenLibrary_PassesCurrentDirAsStartDir confirms the folder picker
// is asked to start browsing at the already-active library's location
// (d.dir, seeded from current.Dir), rather than wherever it happens to
// have last been -- e.g. switching to a sibling library shouldn't
// require navigating from scratch.
func TestOpenLibrary_PassesCurrentDirAsStartDir(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	var gotStartDir string
	fakePick := func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
		gotStartDir = startDir
	}

	d := Show(win, current, true, false, false, false, fakePick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {}, func() {})
	test.Tap(d.openLibBtn)

	if gotStartDir != current.Dir {
		t.Errorf("startDir = %q, want %q (the currently active library's dir)", gotStartDir, current.Dir)
	}
}

// TestOpenLibrary_NoExisting_StartDirIsEmpty confirms first run (nothing
// staged yet) passes an empty startDir, letting the picker fall back to
// its own default rather than being pointed at a meaningless location.
func TestOpenLibrary_NoExisting_StartDirIsEmpty(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var gotStartDir string
	sawCall := false
	fakePick := func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
		gotStartDir, sawCall = startDir, true
	}

	d := Show(win, config.LibraryConfig{}, false, false, false, false, fakePick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {}, func() {})
	test.Tap(d.openLibBtn)

	if !sawCall {
		t.Fatal("tapping Open Library did not call pickLibrary")
	}
	if gotStartDir != "" {
		t.Errorf("startDir = %q, want empty", gotStartDir)
	}
}

func TestSave_InvokesOnSaveWithStagedValues(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	var gotName, gotDir string
	var called bool
	onSave := func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
		called = true
		gotName, gotDir = name, dir
	}

	d := Show(win, current, true, false, false, false, noopPick, onSave, func() {})
	test.Tap(d.saveBtn)

	if !called {
		t.Fatal("tapping Save did not invoke onSave")
	}
	if gotName != "Image" || gotDir != current.Dir {
		t.Errorf("onSave(%q, %q), want (%q, %q)", gotName, gotDir, "Image", current.Dir)
	}
}

// TestSave_RenameOnly_InvokesOnSaveWithUnchangedDir is the regression
// test for the rename-only path: editing just the name field, without
// ever tapping "Open Library", must still pass the already-active dir
// through to onSave (relies on Show seeding d.dir from current.Dir at
// construction).
func TestSave_RenameOnly_InvokesOnSaveWithUnchangedDir(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	var gotName, gotDir string
	d := Show(win, current, true, false, false, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
		gotName, gotDir = name, dir
	}, func() {})
	d.nameEntry.SetText("My Comics")
	test.Tap(d.saveBtn)

	if gotName != "My Comics" || gotDir != current.Dir {
		t.Errorf("onSave(%q, %q), want (%q, %q)", gotName, gotDir, "My Comics", current.Dir)
	}
}

func TestShow_SeedsHideDuplicateCheckFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	d := Show(win, current, true, true, false, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {}, func() {})

	if !d.hideDuplicateCheck.Checked {
		t.Error("hideDuplicateCheck.Checked = false, want true (seeded from currentHideDuplicateSeriesNames)")
	}
}

func TestSave_InvokesOnSaveWithHideDuplicateCheckedValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	var gotHide bool
	d := Show(win, current, true, false, false, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
		gotHide = hideDuplicateSeriesNames
	}, func() {})
	d.hideDuplicateCheck.SetChecked(true)
	test.Tap(d.saveBtn)

	if !gotHide {
		t.Error("onSave's hideDuplicateSeriesNames = false, want true after checking the box before Save")
	}
}

func TestShow_SeedsHideFileExtensionsCheckFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	d := Show(win, current, true, false, true, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {}, func() {})

	if !d.hideExtensionsCheck.Checked {
		t.Error("hideExtensionsCheck.Checked = false, want true (seeded from currentHideFileExtensions)")
	}
}

func TestSave_InvokesOnSaveWithHideFileExtensionsCheckedValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	var gotHide bool
	d := Show(win, current, true, false, false, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
		gotHide = hideFileExtensions
	}, func() {})
	d.hideExtensionsCheck.SetChecked(true)
	test.Tap(d.saveBtn)

	if !gotHide {
		t.Error("onSave's hideFileExtensions = false, want true after checking the box before Save")
	}
}

func TestShow_SeedsBlackBackgroundToggleFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	d := Show(win, current, true, false, false, true, noopPick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {}, func() {})

	if !d.blackBackgroundToggle.Toggled {
		t.Error("blackBackgroundToggle.Toggled = false, want true (seeded from currentBlackBackground)")
	}
}

func TestSave_InvokesOnSaveWithBlackBackgroundToggledValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	current := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}

	var gotBlack bool
	d := Show(win, current, true, false, false, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
		gotBlack = blackBackground
	}, func() {})
	d.blackBackgroundToggle.SetToggled(true)
	test.Tap(d.saveBtn)

	if !gotBlack {
		t.Error("onSave's blackBackground = false, want true after toggling before Save")
	}
}

func TestCancel_InvokesOnCancel(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	d := Show(win, config.LibraryConfig{}, false, false, false, false, noopPick, func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {}, func() { called = true })
	test.Tap(d.cancelBtn)

	if !called {
		t.Error("tapping Cancel did not invoke onCancel")
	}
}
