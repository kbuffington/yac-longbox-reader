// Package firstrun implements the folder-picker flow used by
// internal/settings' Settings dialog, both on first launch (no valid
// library configured yet) and later, via its "Open Library" button.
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

// DisplayPath returns dir's parent -- the actual library folder a user set
// up in YACReaderLibrary, as opposed to dir itself (the .yacreaderlibrary
// metadata folder inside it, which is what's actually persisted and passed
// to the Engine everywhere else). Used for display, and for deriving a
// library's default friendly name (filepath.Base of this).
func DisplayPath(dir string) string {
	return filepath.Dir(dir)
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
