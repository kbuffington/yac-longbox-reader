// Package firstrun implements the folder-picker flow used both on first
// launch (no valid library configured yet) and from the Library view's
// settings gear (switching libraries).
package firstrun

import (
	"fmt"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
)

// PickLibrary opens a folder picker over win, expecting the user to choose
// a .yacreaderlibrary directory (validated by checking library.ydb exists
// inside it). onChosen is called with the chosen directory's OS path if
// valid; onCancelled is called if the user dismisses the dialog without
// choosing, or chooses an invalid folder (after an error dialog explains
// why).
func PickLibrary(win fyne.Window, onChosen func(dir string), onCancelled func()) {
	dialog.NewFolderOpen(func(uri fyne.ListableURI, err error) {
		if err != nil {
			dialog.ShowError(err, win)
			onCancelled()
			return
		}
		if uri == nil {
			onCancelled()
			return
		}
		dir := uri.Path()
		if err := validate(dir); err != nil {
			dialog.ShowError(err, win)
			onCancelled()
			return
		}
		onChosen(dir)
	}, win).Show()
}

// validate reports an error if dir doesn't look like a .yacreaderlibrary
// directory (no library.ydb file inside it).
func validate(dir string) error {
	dbPath := filepath.Join(dir, "library.ydb")
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("%q doesn't look like a .yacreaderlibrary folder (no library.ydb inside it)", dir)
	}
	return nil
}
