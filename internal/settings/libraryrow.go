package settings

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
	"longbox-reader/internal/firstrun"
)

// mutedTheme redirects widget.LowImportance's color lookup
// (theme.ColorNameDisabled) to theme.ColorNamePlaceHolder instead.
// ColorNameDisabled is deliberately very low contrast in both of Fyne's
// built-in themes (#e3e3e3 on light, #39393a on dark) -- meant for
// inactive controls, not secondary-but-still-legible text like a row's
// path. PlaceHolder's color (#888888 light / #b2b2b2 dark) is still
// visibly muted but stays readable. Duplicated from
// internal/library/tile.go's identically-named, unexported type rather
// than exported across the package boundary -- same precedent as
// internal/settings/toggle.go's toggleSwitch.
type mutedTheme struct {
	fyne.Theme
}

func (m mutedTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNameDisabled {
		return m.Theme.Color(theme.ColorNamePlaceHolder, variant)
	}
	return m.Theme.Color(name, variant)
}

// tightRowTheme additionally zeroes theme.SizeNameInnerPadding on top of
// mutedTheme's color redirect. Even with the name+path VBox's own
// inter-item spacing already at 0 (see layout.NewCustomPaddedVBoxLayout
// below), the gap between a row's title and path read as "still too much"
// per user feedback -- because each widget.Label independently reserves
// SizeNameInnerPadding *twice* in its own MinSize (once above its text,
// once below; see fyne's widget/richtext.go textRenderer.MinSize), on top
// of and unrelated to the VBox's own spacing. Zeroing it here collapses
// that intrinsic per-label padding instead.
//
// A single combined override (embedding mutedTheme, not nesting a second
// container.NewThemeOverride around it) is deliberate: each
// container.NewThemeOverride here anchors to theme.DefaultTheme()
// directly rather than chaining off its parent's override, so nesting two
// of them would silently drop whichever one's lookups the other doesn't
// itself override.
//
// Deliberately not applied to the name field while it's an editable
// widget.Entry (see newLibraryRow) -- zeroing an Entry's own inner
// padding would crowd its typed text against the input box's border,
// which nobody asked to fix.
type tightRowTheme struct {
	mutedTheme
}

func (t tightRowTheme) Size(name fyne.ThemeSizeName) float32 {
	if name == theme.SizeNameInnerPadding {
		return 0
	}
	return t.mutedTheme.Size(name)
}

// libraryRow is one row in the Settings dialog's library list: a bold
// name with a muted path tightly stacked below it (see
// layout.NewCustomPaddedVBoxLayout(0) for the VBox's own spacing, and
// tightRowTheme for why that alone wasn't enough), and two icon buttons
// on the right -- a document-create icon to rename the library in place,
// and a trash icon to delete it. There is deliberately no way to edit the
// path from here: per todo item 18, a relocated library is handled by
// adding the new folder and deleting the old entry, not by editing Dir in
// place.
//
// Rows are immutable once built -- Dialog.refreshLibraryList discards and
// recreates the whole list from current state on any change, including
// entering/leaving rename mode, rather than mutating a row in place.
//
// Item 18 also removed the older "radio dot to select which library is
// active" control entirely: the breadcrumb library switcher (item 14)
// already covers switching between already-configured libraries, so
// Settings' own list is management-only now (add/rename/delete) -- see
// Dialog's own doc comment and docs/superpowers/specs/2026-08-14-multi-
// library-config-design.md for the earlier (now superseded) dot-based
// design this replaced.
type libraryRow struct {
	widget.BaseWidget
	nameLabel *widget.Label // non-nil when not in rename mode
	nameEntry *widget.Entry // non-nil when in rename mode
	pathLabel *widget.Label
	editBtn   *widget.Button
	trashBtn  *widget.Button
	content   fyne.CanvasObject
}

// newLibraryRow builds one row for lib. When editingName is true, the
// name shows as an editable widget.Entry pre-filled with lib.Name instead
// of a label; pressing Enter invokes onRenameSubmit with the entry's
// current text (assigned directly as the Entry's OnSubmitted -- the
// caller decides what committing a rename means, see
// Dialog.finishEditingName). Giving the entry input focus is the caller's
// responsibility (see Dialog.refreshLibraryList), since only the caller
// holds the fyne.Window/Canvas needed to do that.
//
// onEdit is the document-create icon's tap handler, wired unconditionally
// -- tapping it while already editing this same row is harmless (Dialog.
// startEditingName just re-commits and re-focuses the same row). onDelete
// is the trash icon's tap handler.
func newLibraryRow(lib config.LibraryConfig, editingName bool, onEdit func(), onRenameSubmit func(newName string), onDelete func()) *libraryRow {
	pathLabel := widget.NewLabel(firstrun.DisplayPath(lib.Dir))
	pathLabel.Importance = widget.LowImportance

	r := &libraryRow{pathLabel: pathLabel}

	var body fyne.CanvasObject
	if editingName {
		entry := widget.NewEntry()
		entry.SetText(lib.Name)
		entry.OnSubmitted = onRenameSubmit
		r.nameEntry = entry

		mutedPath := container.NewThemeOverride(pathLabel, mutedTheme{theme.DefaultTheme()})
		body = container.New(layout.NewCustomPaddedVBoxLayout(0), entry, mutedPath)
	} else {
		label := widget.NewLabel(lib.Name)
		label.TextStyle = fyne.TextStyle{Bold: true}
		r.nameLabel = label

		stack := container.New(layout.NewCustomPaddedVBoxLayout(0), label, pathLabel)
		body = container.NewThemeOverride(stack, tightRowTheme{mutedTheme{theme.DefaultTheme()}})
	}

	editBtn := widget.NewButtonWithIcon("", theme.DocumentCreateIcon(), onEdit)
	editBtn.Importance = widget.LowImportance
	trashBtn := widget.NewButtonWithIcon("", theme.DeleteIcon(), onDelete)
	trashBtn.Importance = widget.LowImportance
	r.editBtn = editBtn
	r.trashBtn = trashBtn

	icons := container.NewHBox(editBtn, trashBtn)
	r.content = container.NewBorder(nil, nil, nil, icons, body)

	r.ExtendBaseWidget(r)
	return r
}

func (r *libraryRow) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(r.content)
}
