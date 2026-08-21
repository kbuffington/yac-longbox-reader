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
	"longbox-reader/internal/dialogshell"
	"longbox-reader/internal/firstrun"
)

// Dialog is the handle Show returns for a shown Settings dialog. Its
// unexported fields let tests read staged state and drive button/row taps
// directly, the same way internal/library/view_test.go reads a *View's
// fields.
type Dialog struct {
	win              fyne.Window
	pickLibrary      func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func())
	onSave           func(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool, selectNextUnreadInFolder bool)
	onCancel         func()
	onRemoveBookmark func(config.Bookmark)

	dialog                *dialogshell.Shell
	addLibBtn             *widget.Button
	hideDuplicateCheck    *widget.Check
	hideExtensionsCheck   *widget.Check
	selectNextUnreadCheck *widget.Check
	blackBackgroundToggle *toggleSwitch
	editBookmarksBtn      *widget.Button
	saveBtn               *widget.Button
	cancelBtn             *widget.Button
	libraryListContainer  *fyne.Container

	libraries      []config.LibraryConfig // staged; local copy, mutated by Add/Delete/rename
	editingNameDir string                 // Dir of the row currently showing its inline rename Entry, "" if none
	renamingEntry  *widget.Entry          // the in-progress rename Entry for editingNameDir; refreshed by refreshLibraryList
	activeDir      string                 // Dir staged to become active on Save -- see Options.ActiveDir's doc comment
	bookmarks      []config.Bookmark      // for the Edit Bookmarks dialog -- see openBookmarks
}

// Options groups Show's construction-time configuration -- win stays its
// own positional parameter since it's a required collaborator, not
// configuration, same split library.New/reader.New's own Options
// structs use.
type Options struct {
	// Libraries/ActiveDir describe the presently-configured state:
	// Libraries is copied into the dialog's own staged list (Add/Delete/
	// rename only affect that copy until Save), and ActiveDir seeds
	// activeDir, the library Save will report as active. This dialog no
	// longer offers a way to change which library is active by itself
	// (see Dialog's doc comment) -- activeDir only ever changes here as a
	// side effect of Add Library (the newly added entry becomes staged
	// active, so Save opens it immediately) or of deleting the
	// currently-active entry (falls back to the first remaining one). An
	// empty Libraries slice means first run -- the list renders empty and
	// Save starts disabled.
	Libraries []config.LibraryConfig
	ActiveDir string
	// HideDuplicateSeriesNames/HideFileExtensions/BlackBackground/
	// SelectNextUnreadInFolder are those settings' current values,
	// seeding their respective controls' initial state.
	HideDuplicateSeriesNames bool
	HideFileExtensions       bool
	BlackBackground          bool
	SelectNextUnreadInFolder bool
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
	// hideDuplicateSeriesNames, hideFileExtensions, blackBackground,
	// selectNextUnreadInFolder) when Save is pressed; the dialog does not
	// persist or apply anything itself. OnCancel is called when Cancel is
	// pressed, unconditionally -- the caller decides what that means.
	OnSave   func(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool, selectNextUnreadInFolder bool)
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
// The library list is management-only (add/rename/delete) -- there is no
// control here to change which library is active. That's the breadcrumb
// library switcher's job (item 14); an earlier design used a per-row
// radio dot for this instead, removed in item 18 once the switcher made
// it redundant. Renaming (the document-create icon) and deleting (the
// trash icon) are independent per-row actions -- see libraryRow's doc
// comment.
func Show(win fyne.Window, opts Options) *Dialog {
	d := &Dialog{
		win:              win,
		pickLibrary:      opts.PickLibrary,
		onSave:           opts.OnSave,
		onCancel:         opts.OnCancel,
		onRemoveBookmark: opts.OnRemoveBookmark,
		libraries:        append([]config.LibraryConfig(nil), opts.Libraries...),
		activeDir:        opts.ActiveDir,
		bookmarks:        opts.Bookmarks,
	}

	d.hideExtensionsCheck = widget.NewCheck("Hide file extensions on issues", nil)
	d.hideExtensionsCheck.SetChecked(opts.HideFileExtensions)

	d.hideDuplicateCheck = widget.NewCheck("Hide duplicate series names on issues", nil)
	d.hideDuplicateCheck.SetChecked(opts.HideDuplicateSeriesNames)

	d.selectNextUnreadCheck = widget.NewCheck("Select next unread in folder", nil)
	d.selectNextUnreadCheck.SetChecked(opts.SelectNextUnreadInFolder)

	d.blackBackgroundToggle = newToggleSwitch(opts.BlackBackground, nil)

	d.saveBtn = widget.NewButton("Save", func() {
		d.applyPendingRename()
		d.dialog.Hide()
		d.onSave(d.libraries, d.activeDir, d.hideDuplicateCheck.Checked, d.hideExtensionsCheck.Checked, d.blackBackgroundToggle.Toggled, d.selectNextUnreadCheck.Checked)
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
		widget.NewFormItem("", d.hideExtensionsCheck),
		widget.NewFormItem("", d.hideDuplicateCheck),
		widget.NewFormItem("", d.selectNextUnreadCheck),
		widget.NewFormItem("Background color", bgRow),
		widget.NewFormItem("", d.editBookmarksBtn),
	)

	d.dialog = dialogshell.New("Settings", content, win)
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

// setLibraryName writes name into whichever entry in d.libraries matches
// dir. A no-op if dir doesn't match any entry (e.g. it was just deleted).
func (d *Dialog) setLibraryName(dir, name string) {
	for i := range d.libraries {
		if d.libraries[i].Dir == dir {
			d.libraries[i].Name = name
			return
		}
	}
}

// applyPendingRename commits whatever text is currently sitting in the
// in-progress rename Entry (if any) into d.libraries, without leaving
// rename mode. Called before Save and before switching which row is being
// renamed, so an edit typed but not confirmed with Enter is never
// silently lost.
func (d *Dialog) applyPendingRename() {
	if d.editingNameDir == "" || d.renamingEntry == nil {
		return
	}
	d.setLibraryName(d.editingNameDir, d.renamingEntry.Text)
}

// startEditingName is the document-create icon's tap handler: commits any
// rename already in progress on a different row, then switches dir's row
// into inline rename mode. Does not touch d.activeDir -- see Dialog's doc
// comment.
func (d *Dialog) startEditingName(dir string) {
	d.applyPendingRename()
	d.editingNameDir = dir
	d.refreshLibraryList()
}

// finishEditingName is the inline rename Entry's OnSubmitted handler
// (Enter): commits newName into dir's entry and exits rename mode.
func (d *Dialog) finishEditingName(dir, newName string) {
	d.setLibraryName(dir, newName)
	d.editingNameDir = ""
	d.refreshLibraryList()
}

// deleteRow is the Delete flow: removes dir's entry from d.libraries,
// then independently drops any in-progress rename and falls back
// d.activeDir if either pointed at the deleted entry -- the two can
// coincide or differ, and are handled independently either way.
func (d *Dialog) deleteRow(dir string) {
	for i, lib := range d.libraries {
		if lib.Dir == dir {
			d.libraries = append(d.libraries[:i], d.libraries[i+1:]...)
			break
		}
	}
	if d.editingNameDir == dir {
		d.editingNameDir = ""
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
// d.libraries/d.editingNameDir. Rows are immutable once built (see
// libraryRow's doc comment), so any change to the list or to which row is
// being renamed means discarding and recreating every row rather than
// mutating one in place. Also refreshes d.renamingEntry (the in-progress
// rename row's Entry, or nil if none) and gives it input focus, since
// entering rename mode always means the row -- and its Entry -- was just
// rebuilt from scratch.
//
// The trailing Refresh() is load-bearing, not defensive: rebuilding while
// still inside the tapped row's own event handler discards that row out
// from under the in-flight event, and without an explicit Refresh() the
// rebuilt list doesn't actually repaint on screen until some unrelated
// later redraw nudges the canvas -- confirmed via manual GUI testing, same
// class of undocumented Fyne refresh-propagation gap as container.
// ThemeOverride's (see CLAUDE.md's Fyne theming notes).
func (d *Dialog) refreshLibraryList() {
	d.libraryListContainer.RemoveAll()
	d.renamingEntry = nil
	for _, lib := range d.libraries {
		lib := lib
		editing := lib.Dir == d.editingNameDir
		row := newLibraryRow(lib, editing,
			func() { d.startEditingName(lib.Dir) },
			func(newName string) { d.finishEditingName(lib.Dir, newName) },
			func() { d.deleteRow(lib.Dir) },
		)
		if editing {
			d.renamingEntry = row.nameEntry
		}
		d.libraryListContainer.Add(row)
	}
	d.libraryListContainer.Refresh()
	if d.renamingEntry != nil {
		d.win.Canvas().Focus(d.renamingEntry)
	}
}

// onLibraryPicked is pickLibrary's onChosen callback for Add Library. A
// duplicate Dir (already in d.libraries) is rejected with an error
// dialog, staged state left untouched. A valid new pick is appended and
// staged as activeDir -- a freshly added library becomes the one that'll
// go active on Save, matching the single-library dialog's old "a fresh
// pick immediately stages and enables Save" behavior. It is not put into
// rename mode automatically; Add Library derives a reasonable default
// name from the picked folder (see filepath.Base below) and the
// document-create icon is right there if that needs changing.
func (d *Dialog) onLibraryPicked(dir string) {
	for _, lib := range d.libraries {
		if lib.Dir == dir {
			dialog.ShowError(fmt.Errorf("%q is already added", firstrun.DisplayPath(dir)), d.win)
			return
		}
	}
	name := filepath.Base(firstrun.DisplayPath(dir))
	d.libraries = append(d.libraries, config.LibraryConfig{Name: name, Dir: dir})
	d.activeDir = dir
	d.saveBtn.Enable()
	d.refreshLibraryList()
}
