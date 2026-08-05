// Package firstrun implements the folder-picker flow used by
// internal/settings' Settings dialog, both on first launch (no valid
// library configured yet) and later, via its "Open Library" button.
package firstrun

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"github.com/ncruces/zenity"
)

// PickLibrary opens the OS's native folder-browse dialog (on Windows, the
// modern IFileOpenDialog with FOS_PICKFOLDERS -- a real "Select Folder"
// dialog, not the older SHBrowseForFolder tree-view style), expecting the
// user to choose a .yacreaderlibrary directory (validated by checking
// library.ydb exists inside it). startDir, if non-empty, is where the
// dialog starts browsing (e.g. the currently active library's directory,
// so switching to a sibling library doesn't mean navigating from
// scratch); pass "" to let the dialog fall back to its own default.
// onChosen is called with the chosen directory's OS path if valid;
// onCancelled is called if the user dismisses the dialog without
// choosing, or chooses an invalid folder (after an error dialog explains
// why). win is used only for that error dialog -- the native picker
// itself isn't attached to a parent window here, so unlike a typical
// modal it doesn't block input to win while open.
//
// zenity.SelectFile blocks the calling goroutine until the user responds;
// called here directly from a button's OnTapped handler (Fyne's single UI
// goroutine), which is fine -- same as any native modal, this is expected
// to block until the dialog closes, and nothing else needs to run on that
// goroutine in the meantime.
func PickLibrary(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
	dir, err := zenity.SelectFile(zenity.Title("Select your .yacreaderlibrary folder"), zenity.Directory(), zenity.Filename(startDir))
	if err != nil {
		if !errors.Is(err, zenity.ErrCanceled) {
			dialog.ShowError(err, win)
		}
		onCancelled()
		return
	}
	if err := validate(dir); err != nil {
		dialog.ShowError(err, win)
		onCancelled()
		return
	}
	onChosen(dir)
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
