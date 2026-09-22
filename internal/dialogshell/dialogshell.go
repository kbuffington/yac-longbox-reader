// Package dialogshell provides a modal dialog shell built directly on
// widget.NewModalPopUp, replacing Fyne's dialog.CustomDialog chrome --
// whose title/button layout can't be restyled through its own public
// API -- with a larger, clearly-separated title and a right-aligned
// button row. See docs/superpowers/specs/2026-08-19-dialog-shell-design.md.
package dialogshell

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// TitleTextSize is the shell's title font size -- larger than the
// theme's default text size, so a dialog's title reads clearly as a
// title rather than blending in with its body content.
const TitleTextSize float32 = 18

// outerPadding surrounds the whole dialog, replacing the padding Fyne's
// own dialogLayout used to supply. titleBottomPadding separates the
// title from the content below it; buttonsTopPadding separates the
// button row from the content above it; buttonGap separates adjacent
// buttons. Starting values, not final --
// see the design doc's Verification section: adjust after looking at a
// real screenshot.
const (
	outerPadding       float32 = 20
	titleBottomPadding float32 = 16
	buttonsTopPadding  float32 = 16
	buttonGap          float32 = 8
)

// sizedTextTheme redirects widget.Label's text-size lookup
// (theme.SizeNameText) to a fixed textSize, leaving every other lookup
// -- including color, which is what keeps the title theme-reactive
// across a light/dark switch -- unchanged. Same shape as
// internal/settings/bookmarksdialog.go's sizedTextTheme, duplicated
// rather than shared across the package boundary per this codebase's
// established precedent for small helper types (the shared-package
// exception made for internal/dialogshell itself doesn't extend to
// unrelated helpers like this one).
type sizedTextTheme struct {
	fyne.Theme
	textSize float32
}

func (t sizedTextTheme) Size(name fyne.ThemeSizeName) float32 {
	if name == theme.SizeNameText {
		return t.textSize
	}
	return t.Theme.Size(name)
}

// Shell is the handle New returns for a shown dialog.
type Shell struct {
	popup      *widget.PopUp
	titleLabel *widget.Label
	buttonsRow *fyne.Container
}

// New builds and returns a Shell showing title and content over win, but
// does not display it -- call SetButtons (optional) and then Show.
// Mirrors dialog.NewCustomWithoutButtons(title, content, win)'s exact
// argument order, so migrating a call site from that Fyne built-in is a
// near drop-in swap.
func New(title string, content fyne.CanvasObject, win fyne.Window) *Shell {
	titleLabel := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	sizedTitle := container.NewThemeOverride(titleLabel, sizedTextTheme{theme.DefaultTheme(), TitleTextSize})
	titleRow := container.New(layout.NewCustomPaddedLayout(0, titleBottomPadding, 0, 0), sizedTitle)

	buttonsRow := container.New(layout.NewCustomPaddedHBoxLayout(buttonGap))
	buttonsAligned := container.NewBorder(nil, nil, nil, buttonsRow)
	buttonsWrap := container.New(layout.NewCustomPaddedLayout(buttonsTopPadding, 0, 0, 0), buttonsAligned)

	body := container.NewBorder(titleRow, buttonsWrap, nil, nil, content)
	outer := container.New(layout.NewCustomPaddedLayout(outerPadding, outerPadding, outerPadding, outerPadding), body)

	return &Shell{
		popup:      widget.NewModalPopUp(outer, win.Canvas()),
		titleLabel: titleLabel,
		buttonsRow: buttonsRow,
	}
}

// SetButtons sets the row of buttons shown right-aligned at the bottom.
func (s *Shell) SetButtons(buttons []fyne.CanvasObject) {
	s.buttonsRow.RemoveAll()
	for _, b := range buttons {
		s.buttonsRow.Add(b)
	}
	s.buttonsRow.Refresh()
}

// Title returns the dialog's title text.
func (s *Shell) Title() string { return s.titleLabel.Text }

// Show displays the dialog.
func (s *Shell) Show() {
	s.popup.Show()
}

// Hide dismisses the dialog.
func (s *Shell) Hide() {
	s.popup.Hide()
}
