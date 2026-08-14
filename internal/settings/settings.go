// Package settings implements the Library Settings dialog: displays the
// active library's path and friendly name, with an "Open Library" button
// (backed by internal/firstrun.PickLibrary in production) to change it.
package settings

import (
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
	"longbox-reader/internal/firstrun"
)

// noLibrarySelected is shown in the path label when no library is
// configured yet (first run, before "Open Library" has ever been used).
const noLibrarySelected = "No library selected"

// Dialog is the handle Show returns for a shown Settings dialog. Its
// unexported fields let tests read staged state and drive button taps
// directly, the same way internal/library/view_test.go reads a *View's
// fields.
type Dialog struct {
	win         fyne.Window
	pickLibrary func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func())
	onSave      func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool)
	onCancel    func()

	dialog                *dialog.CustomDialog
	pathLabel             *widget.Label
	nameEntry             *widget.Entry
	openLibBtn            *widget.Button
	hideDuplicateCheck    *widget.Check
	hideExtensionsCheck   *widget.Check
	blackBackgroundToggle *toggleSwitch
	saveBtn               *widget.Button
	cancelBtn             *widget.Button

	dir string // staged; "" until current.Dir or a fresh pick populates it
}

// Show builds and displays a modal Settings dialog over win.
//
// current/hasExisting describe the presently-active library, if any (zero
// value/false on first run): the dialog prepopulates its path display and
// name field from current when hasExisting is true, or shows a placeholder
// otherwise. currentHideDuplicateSeriesNames/currentHideFileExtensions seed
// their respective checkboxes' initial state; currentBlackBackground seeds
// the Black/White toggle's initial state (true = black).
//
// pickLibrary is firstrun.PickLibrary in production, injected so tests can
// fake the folder-picker without touching the real OS dialog. It's called
// with the currently staged dir as startDir, so the picker opens already
// browsing near the active library instead of wherever it last happened
// to be -- empty on first run, before anything is staged.
//
// onSave is called with the staged (name, dir, hideDuplicateSeriesNames,
// hideFileExtensions, blackBackground) when Save is pressed; the dialog
// does not persist or apply anything itself. onCancel is called when
// Cancel is pressed, unconditionally -- the caller decides what that
// means.
func Show(
	win fyne.Window,
	current config.LibraryConfig,
	hasExisting bool,
	currentHideDuplicateSeriesNames bool,
	currentHideFileExtensions bool,
	currentBlackBackground bool,
	pickLibrary func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()),
	onSave func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool),
	onCancel func(),
) *Dialog {
	d := &Dialog{win: win, pickLibrary: pickLibrary, onSave: onSave, onCancel: onCancel}

	pathText := noLibrarySelected
	nameText := ""
	if hasExisting {
		pathText = firstrun.DisplayPath(current.Dir)
		nameText = current.Name
		d.dir = current.Dir
	}
	d.pathLabel = widget.NewLabel(pathText)
	d.nameEntry = widget.NewEntry()
	d.nameEntry.SetText(nameText)

	d.hideExtensionsCheck = widget.NewCheck("Hide file extensions on issues", nil)
	d.hideExtensionsCheck.SetChecked(currentHideFileExtensions)

	d.hideDuplicateCheck = widget.NewCheck("Hide duplicate series names on issues", nil)
	d.hideDuplicateCheck.SetChecked(currentHideDuplicateSeriesNames)

	d.blackBackgroundToggle = newToggleSwitch(currentBlackBackground, nil)

	d.saveBtn = widget.NewButton("Save", func() {
		d.dialog.Hide()
		d.onSave(d.nameEntry.Text, d.dir, d.hideDuplicateCheck.Checked, d.hideExtensionsCheck.Checked, d.blackBackgroundToggle.Toggled)
	})
	if !hasExisting {
		d.saveBtn.Disable()
	}

	d.cancelBtn = widget.NewButton("Cancel", func() {
		d.dialog.Hide()
		d.onCancel()
	})

	d.openLibBtn = widget.NewButton("Open Library", func() {
		d.pickLibrary(d.win, d.dir, d.onLibraryPicked, func() {})
	})

	bgRow := container.NewHBox(widget.NewLabel("White"), d.blackBackgroundToggle, widget.NewLabel("Black"))
	content := widget.NewForm(
		widget.NewFormItem("Path", d.pathLabel),
		widget.NewFormItem("Name", d.nameEntry),
		widget.NewFormItem("", d.openLibBtn),
		widget.NewFormItem("", d.hideExtensionsCheck),
		widget.NewFormItem("", d.hideDuplicateCheck),
		widget.NewFormItem("Background color", bgRow),
	)

	d.dialog = dialog.NewCustomWithoutButtons("Settings", content, win)
	d.dialog.SetButtons([]fyne.CanvasObject{d.cancelBtn, d.saveBtn})
	d.dialog.Show()

	return d
}

// onLibraryPicked is pickLibrary's onChosen callback: a valid pick always
// overwrites the name field with the newly-picked folder's derived name,
// regardless of whatever was already typed there (see
// TestOpenLibrary_ValidPick_AlwaysResetsCustomName) -- there's no tracking
// of whether the current name was user-customized.
func (d *Dialog) onLibraryPicked(dir string) {
	d.dir = dir
	d.pathLabel.SetText(firstrun.DisplayPath(dir))
	d.nameEntry.SetText(filepath.Base(firstrun.DisplayPath(dir)))
	d.saveBtn.Enable()
}
