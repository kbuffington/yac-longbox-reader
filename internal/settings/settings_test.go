package settings

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
)

func noopPick(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {}

func noopSave(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool, selectNextUnreadInFolder bool) {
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

// --- Rename flow (document-create icon tap + Entry submit) ---

func TestStartEditingName_SwitchesRowIntoRenameMode(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.editBtn.Tapped(&fyne.PointEvent{})

	row1 = d.libraryListContainer.Objects[1].(*libraryRow)
	if row1.nameEntry == nil || row1.nameEntry.Text != "Manga" {
		t.Fatalf("row1.nameEntry = %+v, want a prefilled entry showing %q", row1.nameEntry, "Manga")
	}
	if d.renamingEntry != row1.nameEntry {
		t.Error("d.renamingEntry does not point at the rebuilt row's entry")
	}
	if d.activeDir != libraries[0].Dir {
		t.Errorf("activeDir = %q, want unchanged (%q) -- editing a row's name must not activate it", d.activeDir, libraries[0].Dir)
	}
}

func TestStartEditingName_SwitchingRow_CommitsPendingRenameOnPreviousRow(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row0 := d.libraryListContainer.Objects[0].(*libraryRow)
	row0.editBtn.Tapped(&fyne.PointEvent{})
	d.renamingEntry.SetText("My Comics") // typed but never submitted with Enter
	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.editBtn.Tapped(&fyne.PointEvent{})

	if d.libraries[0].Name != "My Comics" {
		t.Errorf("libraries[0].Name = %q, want %q (pending edit committed before switching)", d.libraries[0].Name, "My Comics")
	}
	row1 = d.libraryListContainer.Objects[1].(*libraryRow)
	if row1.nameEntry == nil {
		t.Error("row1 is not in rename mode after tapping its edit icon")
	}
}

func TestFinishEditingName_EnterCommitsAndExitsRenameMode(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row0 := d.libraryListContainer.Objects[0].(*libraryRow)
	row0.editBtn.Tapped(&fyne.PointEvent{})
	row0 = d.libraryListContainer.Objects[0].(*libraryRow)
	row0.nameEntry.OnSubmitted("My Comics")

	if d.libraries[0].Name != "My Comics" {
		t.Errorf("libraries[0].Name = %q, want %q", d.libraries[0].Name, "My Comics")
	}
	row0 = d.libraryListContainer.Objects[0].(*libraryRow)
	if row0.nameEntry != nil {
		t.Error("row0 still in rename mode after Enter, want back to a label")
	}
	if d.renamingEntry != nil {
		t.Error("d.renamingEntry not cleared after finishing a rename")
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
	if d.activeDir != `E:\Comics\Manga\.yacreaderlibrary` {
		t.Error("activeDir was not set to the new entry")
	}
	if got := len(d.libraryListContainer.Objects); got != 2 {
		t.Errorf("libraryListContainer has %d rows after Add, want 2", got)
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
	if d.activeDir != libraries[0].Dir {
		t.Error("activeDir changed after a rejected duplicate pick")
	}
}

// --- Delete flow ---

func TestDeleteRow_NonActiveRow_LeavesActiveDirUntouched(t *testing.T) {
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
	if d.activeDir != libraries[0].Dir {
		t.Error("activeDir changed after deleting an unrelated row")
	}
}

func TestDeleteRow_LastLibrary_DisablesSave(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row0 := d.libraryListContainer.Objects[0].(*libraryRow)
	row0.trashBtn.Tapped(&fyne.PointEvent{})

	if len(d.libraries) != 0 {
		t.Fatalf("len(d.libraries) = %d, want 0", len(d.libraries))
	}
	if d.activeDir != "" {
		t.Errorf("activeDir = %q, want empty after deleting the last library", d.activeDir)
	}
	if !d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = false, want true (no libraries left)")
	}
}

func TestDeleteRow_ActiveLibrary_FallsBackToFirstRemaining(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	// activeDir = Manga at construction
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[1].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.trashBtn.Tapped(&fyne.PointEvent{})

	if d.activeDir != libraries[0].Dir {
		t.Errorf("activeDir = %q, want %q (first remaining)", d.activeDir, libraries[0].Dir)
	}
	if d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = true, want false (one library remains)")
	}
}

func TestDeleteRow_RowBeingRenamed_ClearsRenameState(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.editBtn.Tapped(&fyne.PointEvent{})
	row1 = d.libraryListContainer.Objects[1].(*libraryRow)
	row1.trashBtn.Tapped(&fyne.PointEvent{})

	if d.editingNameDir != "" {
		t.Errorf("editingNameDir = %q, want empty after deleting the row being renamed", d.editingNameDir)
	}
	if d.renamingEntry != nil {
		t.Error("renamingEntry not cleared after deleting the row being renamed")
	}
}

// --- Save / Cancel ---

func TestSave_CommitsPendingRenameAndInvokesOnSaveWithFinalState(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	var gotLibs []config.LibraryConfig
	var gotActive string
	onSave := func(libs []config.LibraryConfig, active string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool, selectNextUnreadInFolder bool) {
		gotLibs, gotActive = libs, active
	}

	// activeDir = Manga at construction
	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[1].Dir, PickLibrary: noopPick, OnSave: onSave, OnCancel: func() {}})
	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.editBtn.Tapped(&fyne.PointEvent{})
	d.renamingEntry.SetText("My Manga") // typed but never submitted with Enter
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

	var gotHideDup, gotHideExt, gotBlack, gotSelectNextUnread bool
	onSave := func(libs []config.LibraryConfig, active string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool, selectNextUnreadInFolder bool) {
		gotHideDup, gotHideExt, gotBlack, gotSelectNextUnread = hideDuplicateSeriesNames, hideFileExtensions, blackBackground, selectNextUnreadInFolder
	}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, PickLibrary: noopPick, OnSave: onSave, OnCancel: func() {}})
	d.hideDuplicateCheck.SetChecked(true)
	d.hideExtensionsCheck.SetChecked(true)
	d.blackBackgroundToggle.SetToggled(true)
	d.selectNextUnreadCheck.SetChecked(true)
	test.Tap(d.saveBtn)

	if !gotHideDup || !gotHideExt || !gotBlack || !gotSelectNextUnread {
		t.Errorf("onSave(hideDup=%v, hideExt=%v, black=%v, selectNextUnread=%v), want all true", gotHideDup, gotHideExt, gotBlack, gotSelectNextUnread)
	}
}

// TestSelectNextUnreadCheck_SeededFromOptions confirms the checkbox
// starts checked when the setting is already on.
func TestSelectNextUnreadCheck_SeededFromOptions(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	d := Show(win, Options{Libraries: libraries, ActiveDir: libraries[0].Dir, SelectNextUnreadInFolder: true, PickLibrary: noopPick, OnSave: noopSave, OnCancel: func() {}})

	if !d.selectNextUnreadCheck.Checked {
		t.Error("selectNextUnreadCheck.Checked = false, want true (seeded from SelectNextUnreadInFolder)")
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
