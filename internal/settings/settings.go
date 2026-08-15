// Package settings implements the Library Settings dialog: a list of
// configured libraries (add/rename/delete, and which one is staged to
// become active), plus per-app settings that apply regardless of which
// library is active (hide-duplicate-series-names, hide-file-extensions,
// background color).
package settings

import (
	"fmt"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
	"longbox-reader/internal/firstrun"
)

// noLibrarySelected is shown in the path label when no library is
// configured yet (first run, or every library has been deleted from the
// staged list before Save).
const noLibrarySelected = "No library selected"

// Dialog is the handle Show returns for a shown Settings dialog. Its
// unexported fields let tests read staged state and drive button/row taps
// directly, the same way internal/library/view_test.go reads a *View's
// fields.
type Dialog struct {
	win              fyne.Window
	pickLibrary      func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func())
	onSave           func(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool)
	onCancel         func()
	onRemoveBookmark func(config.Bookmark)

	dialog                *dialog.CustomDialog
	pathLabel             *widget.Label
	nameEntry             *widget.Entry
	addLibBtn             *widget.Button
	hideDuplicateCheck    *widget.Check
	hideExtensionsCheck   *widget.Check
	blackBackgroundToggle *toggleSwitch
	editBookmarksBtn      *widget.Button
	saveBtn               *widget.Button
	cancelBtn             *widget.Button
	libraryListContainer  *fyne.Container

	libraries  []config.LibraryConfig // staged; local copy, mutated by Add/Delete/rename
	editingDir string                 // Dir of the entry loaded into pathLabel/nameEntry
	activeDir  string                 // Dir of the entry staged to become active on Save
	bookmarks  []config.Bookmark      // for the Edit Bookmarks dialog -- see openBookmarks
}

// Options groups Show's construction-time configuration -- win stays its
// own positional parameter since it's a required collaborator, not
// configuration, same split library.New/reader.New's own Options
// structs use.
type Options struct {
	// Libraries/ActiveDir describe the presently-configured state:
	// Libraries is copied into the dialog's own staged list (Add/Delete/
	// rename only affect that copy until Save), and ActiveDir seeds both
	// editingDir (which entry's Path/Name show in the form) and activeDir
	// (which entry is staged to become active). An empty Libraries slice
	// means first run -- the list renders empty and Save starts disabled.
	Libraries []config.LibraryConfig
	ActiveDir string
	// HideDuplicateSeriesNames/HideFileExtensions/BlackBackground are
	// those settings' current values, seeding their respective controls'
	// initial state.
	HideDuplicateSeriesNames bool
	HideFileExtensions       bool
	BlackBackground          bool
	// Bookmarks feeds the Edit Bookmarks dialog (see openBookmarks) --
	// every configured bookmark, across every library.
	Bookmarks []config.Bookmark
	// PickLibrary is firstrun.PickLibrary in production, injected so
	// tests can fake the folder-picker without touching the real OS
	// dialog. Add Library calls it with activeDir (not editingDir) as
	// startDir, so the picker opens already browsing near the currently-
	// active library regardless of which row merely happens to be
	// selected for viewing.
	PickLibrary func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func())
	// OnSave is called with the staged (libraries, activeDir,
	// hideDuplicateSeriesNames, hideFileExtensions, blackBackground) when
	// Save is pressed; the dialog does not persist or apply anything
	// itself. OnCancel is called when Cancel is pressed, unconditionally
	// -- the caller decides what that means.
	OnSave   func(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool)
	OnCancel func()
	// OnRemoveBookmark is called immediately when a bookmark's X is
	// tapped in the Edit Bookmarks dialog -- removal isn't staged behind
	// this dialog's own Save/Cancel, matching the toolbar bookmark
	// toggle's own immediate-apply behavior (see internal/library's
	// bookmarkButton).
	OnRemoveBookmark func(config.Bookmark)
}

// Show builds and displays a modal Settings dialog over win. See
// Options' own field comments for what each configures.
//
// Viewing/renaming a library (tapping its row body) and staging it as
// active (tapping its radio dot) are independent actions -- see
// libraryRow's doc comment and
// docs/superpowers/specs/2026-08-14-multi-library-config-design.md's
// Interaction flows section for why.
func Show(win fyne.Window, opts Options) *Dialog {
	d := &Dialog{
		win:              win,
		pickLibrary:      opts.PickLibrary,
		onSave:           opts.OnSave,
		onCancel:         opts.OnCancel,
		onRemoveBookmark: opts.OnRemoveBookmark,
		libraries:        append([]config.LibraryConfig(nil), opts.Libraries...),
		editingDir:       opts.ActiveDir,
		activeDir:        opts.ActiveDir,
		bookmarks:        opts.Bookmarks,
	}

	d.pathLabel = widget.NewLabel(noLibrarySelected)
	d.nameEntry = widget.NewEntry()
	d.loadEditingFields()

	d.hideExtensionsCheck = widget.NewCheck("Hide file extensions on issues", nil)
	d.hideExtensionsCheck.SetChecked(opts.HideFileExtensions)

	d.hideDuplicateCheck = widget.NewCheck("Hide duplicate series names on issues", nil)
	d.hideDuplicateCheck.SetChecked(opts.HideDuplicateSeriesNames)

	d.blackBackgroundToggle = newToggleSwitch(opts.BlackBackground, nil)

	d.saveBtn = widget.NewButton("Save", func() {
		d.commitEditingName()
		d.dialog.Hide()
		d.onSave(d.libraries, d.activeDir, d.hideDuplicateCheck.Checked, d.hideExtensionsCheck.Checked, d.blackBackgroundToggle.Toggled)
	})
	if len(d.libraries) == 0 {
		d.saveBtn.Disable()
	}

	d.cancelBtn = widget.NewButton("Cancel", func() {
		d.dialog.Hide()
		d.onCancel()
	})

	d.addLibBtn = widget.NewButton("Add Library", func() {
		d.pickLibrary(d.win, d.activeDir, d.onLibraryPicked, func() {})
	})

	d.editBookmarksBtn = widget.NewButton("Edit Bookmarks", func() {
		d.openBookmarks()
	})

	d.libraryListContainer = container.NewVBox()
	d.refreshLibraryList()

	bgRow := container.NewHBox(widget.NewLabel("White"), d.blackBackgroundToggle, widget.NewLabel("Black"))
	content := widget.NewForm(
		widget.NewFormItem("Libraries", container.NewVBox(d.libraryListContainer, d.addLibBtn)),
		widget.NewFormItem("Path", d.pathLabel),
		widget.NewFormItem("Name", d.nameEntry),
		widget.NewFormItem("", d.hideExtensionsCheck),
		widget.NewFormItem("", d.hideDuplicateCheck),
		widget.NewFormItem("Background color", bgRow),
		widget.NewFormItem("", d.editBookmarksBtn),
	)

	d.dialog = dialog.NewCustomWithoutButtons("Settings", content, win)
	d.dialog.SetButtons([]fyne.CanvasObject{d.cancelBtn, d.saveBtn})
	d.dialog.Show()

	return d
}

// openBookmarks is editBookmarksBtn's tap handler: shows the Edit
// Bookmarks dialog (see bookmarksdialog.go) over d.libraries (the
// staged list -- so a library just renamed in this same Settings
// session, even before Save, resolves to its fresh name here) and
// d.bookmarks. Removing a bookmark there calls d.onRemoveBookmark
// immediately; this dialog doesn't refresh its own d.bookmarks in
// response, since nothing it currently shows depends on the bookmarks
// list.
func (d *Dialog) openBookmarks() {
	ShowBookmarks(d.win, d.libraries, d.bookmarks, d.onRemoveBookmark)
}

// commitEditingName writes d.nameEntry.Text into whichever entry in
// d.libraries matches d.editingDir. A no-op if d.editingDir doesn't match
// any entry (e.g. the list is currently empty, or the matching entry was
// just deleted).
func (d *Dialog) commitEditingName() {
	for i := range d.libraries {
		if d.libraries[i].Dir == d.editingDir {
			d.libraries[i].Name = d.nameEntry.Text
			return
		}
	}
}

// loadEditingFields populates d.pathLabel/d.nameEntry from whichever
// entry in d.libraries matches d.editingDir, or shows the empty
// placeholder if none matches (d.editingDir == "", i.e. the list is
// empty).
func (d *Dialog) loadEditingFields() {
	for _, lib := range d.libraries {
		if lib.Dir == d.editingDir {
			d.pathLabel.SetText(firstrun.DisplayPath(lib.Dir))
			d.nameEntry.SetText(lib.Name)
			return
		}
	}
	d.pathLabel.SetText(noLibrarySelected)
	d.nameEntry.SetText("")
}

// selectRow is the Select flow: commits any in-progress edit, then loads
// dir's entry into the form. Wired as onSelect for each row's body. Does
// not touch d.activeDir -- see Dialog's doc comment.
func (d *Dialog) selectRow(dir string) {
	d.commitEditingName()
	d.editingDir = dir
	d.loadEditingFields()
	d.refreshLibraryList()
}

// activateRow is the Activate flow: stages dir as the library that
// becomes active on Save. Wired as onActivate for each row's radio dot.
// Does not touch d.editingDir/the form fields -- see Dialog's doc
// comment.
func (d *Dialog) activateRow(dir string) {
	d.activeDir = dir
	d.saveBtn.Enable()
	d.refreshLibraryList()
}

// deleteRow is the Delete flow: removes dir's entry from d.libraries,
// then independently falls back d.editingDir and d.activeDir if either
// pointed at the deleted entry -- the two can coincide or differ, and are
// handled independently either way.
func (d *Dialog) deleteRow(dir string) {
	for i, lib := range d.libraries {
		if lib.Dir == dir {
			d.libraries = append(d.libraries[:i], d.libraries[i+1:]...)
			break
		}
	}
	if d.editingDir == dir {
		if len(d.libraries) > 0 {
			d.editingDir = d.libraries[0].Dir
		} else {
			d.editingDir = ""
		}
		d.loadEditingFields()
	}
	if d.activeDir == dir {
		if len(d.libraries) > 0 {
			d.activeDir = d.libraries[0].Dir
		} else {
			d.activeDir = ""
		}
	}
	if len(d.libraries) == 0 {
		d.saveBtn.Disable()
	}
	d.refreshLibraryList()
}

// refreshLibraryList rebuilds d.libraryListContainer's rows from
// d.libraries/d.editingDir/d.activeDir. Rows are immutable once built
// (see libraryRow's doc comment), so any change to the list or either
// piece of staged selection state means discarding and recreating every
// row rather than mutating one in place.
//
// The trailing Refresh() is load-bearing, not defensive: rebuilding while
// still inside the tapped row's own event handler (e.g. activateRow,
// called from libraryRowDot.Tapped) discards that row out from under the
// in-flight event, and without an explicit Refresh() the new dot's color
// doesn't actually repaint on screen until some unrelated later redraw
// nudges the canvas -- confirmed via manual GUI testing, same class of
// undocumented Fyne refresh-propagation gap as container.ThemeOverride's
// (see CLAUDE.md's Fyne theming notes).
func (d *Dialog) refreshLibraryList() {
	d.libraryListContainer.RemoveAll()
	for _, lib := range d.libraries {
		lib := lib
		row := newLibraryRow(lib, lib.Dir == d.activeDir, lib.Dir == d.editingDir,
			func() { d.activateRow(lib.Dir) },
			func() { d.selectRow(lib.Dir) },
			func() { d.deleteRow(lib.Dir) },
		)
		d.libraryListContainer.Add(row)
	}
	d.libraryListContainer.Refresh()
}

// onLibraryPicked is pickLibrary's onChosen callback for Add Library. A
// duplicate Dir (already in d.libraries) is rejected with an error
// dialog, staged state left untouched. A valid new pick is appended, then
// staged as both editingDir and activeDir -- a freshly added library is
// immediately ready to rename and becomes the one that'll go active on
// Save, matching the single-library dialog's old "a fresh pick
// immediately stages and enables Save" behavior.
func (d *Dialog) onLibraryPicked(dir string) {
	for _, lib := range d.libraries {
		if lib.Dir == dir {
			dialog.ShowError(fmt.Errorf("%q is already added", firstrun.DisplayPath(dir)), d.win)
			return
		}
	}
	name := filepath.Base(firstrun.DisplayPath(dir))
	d.libraries = append(d.libraries, config.LibraryConfig{Name: name, Dir: dir})
	d.editingDir = dir
	d.activeDir = dir
	d.loadEditingFields()
	d.saveBtn.Enable()
	d.refreshLibraryList()
}
