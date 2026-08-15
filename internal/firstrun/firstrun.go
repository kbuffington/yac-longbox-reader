// Package firstrun implements the folder-picker flow used by
// internal/settings' Settings dialog, both on first launch (no valid
// library configured yet) and later, via its "Add Library" button.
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
// modern IFileOpenDialog with FOS_PICKFOLDERS, expecting the
// user to choose the comics library folder they set up in
// YACReaderLibrary (resolved and validated by resolveLibraryDir -- either
// the folder itself is a .yacreaderlibrary directory, or it contains one
// as a nested subfolder). startDir, if non-empty, is where the dialog
// starts browsing (e.g. the currently active library's directory, so
// switching to a sibling library doesn't mean navigating from scratch);
// pass "" to let the dialog fall back to its own default.
// onChosen is called with the resolved .yacreaderlibrary directory's OS
// path if valid; onCancelled is called if the user dismisses the dialog
// without choosing, or chooses an invalid folder (after an error dialog
// explains why). win is used only for that error dialog -- the native
// picker itself isn't attached to a parent window here, so unlike a
// typical modal it doesn't block input to win while open.
//
// zenity.SelectFile blocks the calling goroutine until the user responds;
// called here directly from a button's OnTapped handler (Fyne's single UI
// goroutine), which is fine -- same as any native modal, this is expected
// to block until the dialog closes, and nothing else needs to run on that
// goroutine in the meantime.
func PickLibrary(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
	dir, err := zenity.SelectFile(zenity.Title("Select your comics library folder"), zenity.Directory(), zenity.Filename(startDir))
	if err != nil {
		if !errors.Is(err, zenity.ErrCanceled) {
			dialog.ShowError(err, win)
		}
		onCancelled()
		return
	}
	resolved, err := resolveLibraryDir(dir)
	if err != nil {
		dialog.ShowError(err, win)
		onCancelled()
		return
	}
	onChosen(resolved)
}

// DisplayPath returns dir's parent -- the actual library folder a user set
// up in YACReaderLibrary, as opposed to dir itself (the .yacreaderlibrary
// metadata folder inside it, which is what's actually persisted and passed
// to the Engine everywhere else). Used for display, and for deriving a
// library's default friendly name (filepath.Base of this).
func DisplayPath(dir string) string {
	return filepath.Dir(dir)
}

// resolveLibraryDir resolves picked folder to the actual 
// .yacreaderlibrary directory this app stores/passes to the Engine 
// everywhere else. Two shapes are accepted:
// picked already being a .yacreaderlibrary folder itself (library.ydb
// directly inside it), or picked being that
// library's parent folder (library.ydb inside picked's own
// .yacreaderlibrary subfolder -- the common case, since users otherwise
// have to know to open a hidden dot-folder that most file pickers don't
// even show by default). Neither existing is an error.
func resolveLibraryDir(picked string) (string, error) {
	if _, err := os.Stat(filepath.Join(picked, "library.ydb")); err == nil {
		return picked, nil
	}
	nested := filepath.Join(picked, ".yacreaderlibrary")
	if _, err := os.Stat(filepath.Join(nested, "library.ydb")); err == nil {
		return nested, nil
	}
	return "", fmt.Errorf("%q doesn't look like a comics library folder (no library.ydb found directly inside it, or inside a .yacreaderlibrary subfolder)", picked)
}
