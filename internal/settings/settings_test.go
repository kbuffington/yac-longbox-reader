package settings

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
)

func noopPick(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {}

func noopSave(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
}

func newWin(t *testing.T) fyne.Window {
	_ = test.NewApp()
	return test.NewTempWindow(t, widget.NewLabel(""))
}

// --- Construction / list rendering ---

func TestShow_MultiLibrary_RendersOneRowPerEntry(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[1].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	if got := len(d.libraryListContainer.Objects); got != 2 {
		t.Fatalf("libraryListContainer has %d rows, want 2", got)
	}
}

func TestShow_MultiLibrary_ActiveRowDotIsActive(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[1].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row0 := d.libraryListContainer.Objects[0].(*libraryRow)
	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	if row0.dot.active {
		t.Error("row0 (Image) dot.active = true, want false (Manga is active)")
	}
	if !row1.dot.active {
		t.Error("row1 (Manga) dot.active = false, want true (it's the active library)")
	}
}

func TestShow_MultiLibrary_SeedsPathNameFromActiveEntry(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[1].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	if want := `E:\Comics\Manga`; d.pathLabel.Text != want {
		t.Errorf("pathLabel.Text = %q, want %q", d.pathLabel.Text, want)
	}
	if d.nameEntry.Text != "Manga" {
		t.Errorf("nameEntry.Text = %q, want %q", d.nameEntry.Text, "Manga")
	}
}

func TestShow_MultiLibrary_SaveStartsEnabled(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	if d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = true, want false (libraries is non-empty)")
	}
}

func TestShow_EmptyLibraries_ShowsPlaceholderAndDisabledSave(t *testing.T) {
	win := newWin(t)

	d := Show(win, Options{PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	if got := len(d.libraryListContainer.Objects); got != 0 {
		t.Errorf("libraryListContainer has %d rows, want 0", got)
	}
	if d.pathLabel.Text != noLibrarySelected {
		t.Errorf("pathLabel.Text = %q, want %q", d.pathLabel.Text, noLibrarySelected)
	}
	if d.nameEntry.Text != "" {
		t.Errorf("nameEntry.Text = %q, want empty", d.nameEntry.Text)
	}
	if !d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = false, want true (libraries is empty)")
	}
}

func TestShow_SeedsHideDuplicateCheckFromCurrentValue(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, HideDuplicateSeriesNames: true, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	if !d.hideDuplicateCheck.Checked {
		t.Error("hideDuplicateCheck.Checked = false, want true (seeded from currentHideDuplicateSeriesNames)")
	}
}

func TestShow_SeedsHideFileExtensionsCheckFromCurrentValue(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, HideFileExtensions: true, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	if !d.hideExtensionsCheck.Checked {
		t.Error("hideExtensionsCheck.Checked = false, want true (seeded from currentHideFileExtensions)")
	}
}

func TestShow_SeedsBlackBackgroundToggleFromCurrentValue(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, BlackBackground: true, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	if !d.blackBackgroundToggle.Toggled {
		t.Error("blackBackgroundToggle.Toggled = false, want true (seeded from currentBlackBackground)")
	}
}

// --- Select flow (row body tap) ---

func TestSelectRow_LoadsEntryIntoForm_WithoutTouchingActiveOrSave(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.Tapped(&fyne.PointEvent{})

	if d.pathLabel.Text != `E:\Comics\Manga` {
		t.Errorf("pathLabel.Text = %q, want Manga's path", d.pathLabel.Text)
	}
	if d.nameEntry.Text != "Manga" {
		t.Errorf("nameEntry.Text = %q, want %q", d.nameEntry.Text, "Manga")
	}
	if d.activeDir != libraries[0].Dir {
		t.Errorf("activeDir = %q, want unchanged (%q) -- selecting a row must not activate it", d.activeDir, libraries[0].Dir)
	}
	if d.saveBtn.Disabled() {
		t.Error("saveBtn became disabled after selecting a row, want unchanged enabled state")
	}
}

func TestSelectRow_CommitsPendingEditOnPreviousRow(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	d.nameEntry.SetText("My Comics")
	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.Tapped(&fyne.PointEvent{})

	if d.libraries[0].Name != "My Comics" {
		t.Errorf("libraries[0].Name = %q, want %q (edit committed before switching)", d.libraries[0].Name, "My Comics")
	}
}

// --- Activate flow (radio dot tap) ---

func TestActivateRow_MovesActiveDot_WithoutTouchingForm(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	// activeDir = editingDir = Manga at construction
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[1].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row0 := d.libraryListContainer.Objects[0].(*libraryRow)
	row0.dot.Tapped(&fyne.PointEvent{})

	if d.activeDir != libraries[0].Dir {
		t.Errorf("activeDir = %q, want %q (Image, just activated)", d.activeDir, libraries[0].Dir)
	}
	if d.pathLabel.Text != `E:\Comics\Manga` || d.nameEntry.Text != "Manga" {
		t.Error("form fields changed after activating a row -- activate must not touch editingDir/the form")
	}
	if d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = true after activating a row, want false")
	}
}

// --- Add Library flow ---

func TestAddLibrary_ValidPick_AppendsSelectsAndActivates(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	var capturedOnChosen func(dir string)
	var gotStartDir string
	fakePick := func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
		gotStartDir = startDir
		capturedOnChosen = onChosen
	}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: fakePick, OnSave: noopSave, OnCancel: func() {}})
	test.Tap(d.addLibBtn)

	if gotStartDir != libraries[0].Dir {
		t.Errorf("startDir = %q, want the active library's dir %q", gotStartDir, libraries[0].Dir)
	}
	if capturedOnChosen == nil {
		t.Fatal("tapping Add Library did not call pickLibrary")
	}
	capturedOnChosen(`E:\Comics\Manga\.yacreaderlibrary`)

	if len(d.libraries) != 2 {
		t.Fatalf("len(d.libraries) = %d, want 2", len(d.libraries))
	}
	if d.libraries[1].Name != "Manga" {
		t.Errorf("new entry Name = %q, want %q (derived from the picked folder)", d.libraries[1].Name, "Manga")
	}
	if d.editingDir != `E:\Comics\Manga\.yacreaderlibrary` {
		t.Error("editingDir was not set to the new entry")
	}
	if d.activeDir != `E:\Comics\Manga\.yacreaderlibrary` {
		t.Error("activeDir was not set to the new entry")
	}
	if d.pathLabel.Text != `E:\Comics\Manga` || d.nameEntry.Text != "Manga" {
		t.Error("form was not loaded with the new entry")
	}
	if got := len(d.libraryListContainer.Objects); got != 2 {
		t.Errorf("libraryListContainer has %d rows after Add, want 2", got)
	}
}

// TestAddLibrary_UsesActiveDirAsStartDir_EvenWhenEditingDirDiffers is the
// regression test for a bug caught during spec review: Add Library must
// start the picker at d.activeDir, not d.editingDir -- confirmed here by
// diverging the two (select a different row without activating it) before
// tapping Add.
func TestAddLibrary_UsesActiveDirAsStartDir_EvenWhenEditingDirDiffers(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	var gotStartDir string
	fakePick := func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
		gotStartDir = startDir
	}

	// activeDir = editingDir = Image at construction
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: fakePick, OnSave: noopSave, OnCancel: func() {}})
	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.Tapped(&fyne.PointEvent{}) // selects (not activates) Manga -- editingDir now diverges from activeDir

	test.Tap(d.addLibBtn)

	if gotStartDir != libraries[0].Dir {
		t.Errorf("startDir = %q, want the active dir %q, not the merely-selected editingDir", gotStartDir, libraries[0].Dir)
	}
}

func TestAddLibrary_DuplicateDir_LeavesListUnchanged(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	var capturedOnChosen func(dir string)
	fakePick := func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
		capturedOnChosen = onChosen
	}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: fakePick, OnSave: noopSave, OnCancel: func() {}})
	test.Tap(d.addLibBtn)
	capturedOnChosen(libraries[0].Dir) // pick the folder that's already added

	if len(d.libraries) != 1 {
		t.Errorf("len(d.libraries) = %d, want 1 (duplicate rejected)", len(d.libraries))
	}
	if d.editingDir != libraries[0].Dir || d.activeDir != libraries[0].Dir {
		t.Error("editingDir/activeDir changed after a rejected duplicate pick")
	}
}

// --- Delete flow ---

func TestDeleteRow_NonSelectedRow_LeavesStateUntouched(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
		{Name: "Sandman", Dir: `D:\Comics\Sandman\.yacreaderlibrary`},
	}
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row2 := d.libraryListContainer.Objects[2].(*libraryRow)
	row2.trashBtn.Tapped(&fyne.PointEvent{})

	if len(d.libraries) != 2 {
		t.Fatalf("len(d.libraries) = %d, want 2", len(d.libraries))
	}
	if d.editingDir != libraries[0].Dir || d.activeDir != libraries[0].Dir {
		t.Error("editingDir/activeDir changed after deleting an unrelated row")
	}
}

func TestDeleteRow_EditingAndActiveRow_LastOne_ResetsToEmptyPlaceholder(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row0 := d.libraryListContainer.Objects[0].(*libraryRow)
	row0.trashBtn.Tapped(&fyne.PointEvent{})

	if len(d.libraries) != 0 {
		t.Fatalf("len(d.libraries) = %d, want 0", len(d.libraries))
	}
	if d.editingDir != "" || d.activeDir != "" {
		t.Errorf("editingDir=%q activeDir=%q, want both empty after deleting the last library", d.editingDir, d.activeDir)
	}
	if d.pathLabel.Text != noLibrarySelected {
		t.Errorf("pathLabel.Text = %q, want %q", d.pathLabel.Text, noLibrarySelected)
	}
	if d.nameEntry.Text != "" {
		t.Errorf("nameEntry.Text = %q, want empty", d.nameEntry.Text)
	}
	if !d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = false, want true (no libraries left)")
	}
}

func TestDeleteRow_EditingAndActiveRow_FallsBackBothToFirstRemaining(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	// editingDir = activeDir = Manga at construction
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[1].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.trashBtn.Tapped(&fyne.PointEvent{})

	if d.editingDir != libraries[0].Dir {
		t.Errorf("editingDir = %q, want %q (first remaining)", d.editingDir, libraries[0].Dir)
	}
	if d.activeDir != libraries[0].Dir {
		t.Errorf("activeDir = %q, want %q (first remaining)", d.activeDir, libraries[0].Dir)
	}
	if d.pathLabel.Text != `F:\Comics\Image` || d.nameEntry.Text != "Image" {
		t.Error("form was not reloaded with the fallback entry")
	}
	if d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = true, want false (one library remains)")
	}
}

// --- Save / Cancel ---

func TestSave_CommitsPendingEditAndInvokesOnSaveWithFinalState(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	var gotLibs []config.LibraryConfig
	var gotActive string
	onSave := func(libs []config.LibraryConfig, active string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
		gotLibs, gotActive = libs, active
	}

	// editingDir = activeDir = Manga at construction
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[1].Dir, PickLibrary: noopPick, OnSave: onSave, OnCancel: func() {}})
	d.nameEntry.SetText("My Manga")
	test.Tap(d.saveBtn)

	if len(gotLibs) != 2 || gotLibs[1].Name != "My Manga" {
		t.Errorf("onSave's libraries = %+v, want Manga's name updated to %q", gotLibs, "My Manga")
	}
	if gotActive != libraries[1].Dir {
		t.Errorf("onSave's activeDir = %q, want %q", gotActive, libraries[1].Dir)
	}
}

func TestSave_InvokesOnSaveWithCheckboxAndToggleValues(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	var gotHideDup, gotHideExt, gotBlack bool
	onSave := func(libs []config.LibraryConfig, active string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
		gotHideDup, gotHideExt, gotBlack = hideDuplicateSeriesNames, hideFileExtensions, blackBackground
	}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: onSave, OnCancel: func() {}})
	d.hideDuplicateCheck.SetChecked(true)
	d.hideExtensionsCheck.SetChecked(true)
	d.blackBackgroundToggle.SetToggled(true)
	test.Tap(d.saveBtn)

	if !gotHideDup || !gotHideExt || !gotBlack {
		t.Errorf("onSave(hideDup=%v, hideExt=%v, black=%v), want all true", gotHideDup, gotHideExt, gotBlack)
	}
}

func TestCancel_InvokesOnCancel(t *testing.T) {
	win := newWin(t)

	var called bool
	d := Show(win, Options{PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() { called = true }})
	test.Tap(d.cancelBtn)

	if !called {
		t.Error("tapping Cancel did not invoke onCancel")
	}
}
