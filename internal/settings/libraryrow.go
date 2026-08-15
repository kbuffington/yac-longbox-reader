package settings

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
	"longbox-reader/internal/firstrun"
)

// libraryRowActiveColor fills the radio dot when a row is the staged-active
// library. Matches internal/library/tile.go's progressBarFillColor -- this
// app's existing reading-progress accent red -- reused deliberately as a
// "selected" signal, not a danger/destructive one. Duplicated here rather
// than exported across the package boundary, same precedent as
// internal/settings/toggle.go's toggleSwitch (itself duplicated from
// internal/reader).
var libraryRowActiveColor = color.NRGBA{R: 0xbe, G: 0x0e, B: 0x14, A: 0xff}

const libraryRowDotSize float32 = 14

// libraryRowDot is the small tappable radio-style indicator on the left of
// a libraryRow -- filled when its library is the staged-active one, an
// empty ring otherwise. A separate widget (rather than part of libraryRow's
// own Tapped) so tapping it fires onTapped without also firing the row
// body's own tap handler -- see libraryRow's doc comment.
type libraryRowDot struct {
	widget.BaseWidget
	active   bool
	onTapped func()

	circle *canvas.Circle
}

func newLibraryRowDot(active bool, onTapped func()) *libraryRowDot {
	d := &libraryRowDot{
		active:   active,
		onTapped: onTapped,
		circle:   canvas.NewCircle(color.Transparent),
	}
	d.applyColor()
	d.ExtendBaseWidget(d)
	return d
}

func (d *libraryRowDot) applyColor() {
	if d.active {
		d.circle.FillColor = libraryRowActiveColor
		d.circle.StrokeColor = libraryRowActiveColor
	} else {
		d.circle.FillColor = color.Transparent
		d.circle.StrokeColor = theme.Color(theme.ColorNameDisabled)
	}
	d.circle.StrokeWidth = 2
}

func (d *libraryRowDot) Tapped(_ *fyne.PointEvent) {
	if d.onTapped != nil {
		d.onTapped()
	}
}

func (d *libraryRowDot) CreateRenderer() fyne.WidgetRenderer {
	return &libraryRowDotRenderer{dot: d}
}

type libraryRowDotRenderer struct {
	dot *libraryRowDot
}

func (r *libraryRowDotRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.dot.circle}
}

func (r *libraryRowDotRenderer) MinSize() fyne.Size {
	return fyne.NewSize(libraryRowDotSize, libraryRowDotSize)
}

func (r *libraryRowDotRenderer) Layout(size fyne.Size) {
	d := size.Width
	if size.Height < d {
		d = size.Height
	}
	r.dot.circle.Resize(fyne.NewSize(d, d))
	r.dot.circle.Move(fyne.NewPos((size.Width-d)/2, (size.Height-d)/2))
}

func (r *libraryRowDotRenderer) Refresh() {
	r.dot.applyColor()
	r.dot.circle.Refresh()
	r.Layout(r.dot.Size())
	canvas.Refresh(r.dot)
}

func (r *libraryRowDotRenderer) Destroy() {}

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

// libraryRowEditingBackgroundColor subtly highlights whichever row's
// Path/Name are currently loaded into the dialog's shared form fields --
// independent of libraryRowActiveColor, since viewing/renaming a library
// and staging it as active are two separate actions (see the design doc).
var libraryRowEditingBackgroundColor = color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0x28}

// libraryRow is one row in the Settings dialog's library list. Rows are
// immutable once built -- Dialog.refreshLibraryList discards and recreates
// the whole list from current state on any change, rather than mutating
// rows in place, so this widget has no Set* methods.
//
// Three independent tap targets, matching the design doc's Interaction
// flows section: the radio dot calls onActivate, the row body (name/path)
// calls onSelect, and the trash icon calls onDelete -- none of the three
// also triggers either of the others. This split exists because "view/
// rename a library" and "stage it as active" must stay independent:
// otherwise renaming a library that isn't currently active would always
// also stage it active, and Save would then unnecessarily reopen it.
type libraryRow struct {
	widget.BaseWidget
	onSelect func()

	dot       *libraryRowDot
	nameLabel *widget.Label
	pathLabel *widget.Label
	trashBtn  *widget.Button
	bg        *canvas.Rectangle
}

func newLibraryRow(lib config.LibraryConfig, active, editing bool, onActivate, onSelect, onDelete func()) *libraryRow {
	nameLabel := widget.NewLabel(lib.Name)
	nameLabel.TextStyle = fyne.TextStyle{Bold: true}
	pathLabel := widget.NewLabel(firstrun.DisplayPath(lib.Dir))
	pathLabel.Importance = widget.LowImportance

	trashBtn := widget.NewButtonWithIcon("", theme.DeleteIcon(), onDelete)
	trashBtn.Importance = widget.LowImportance

	bg := canvas.NewRectangle(color.Transparent)
	if editing {
		bg.FillColor = libraryRowEditingBackgroundColor
	}

	r := &libraryRow{
		onSelect:  onSelect,
		dot:       newLibraryRowDot(active, onActivate),
		nameLabel: nameLabel,
		pathLabel: pathLabel,
		trashBtn:  trashBtn,
		bg:        bg,
	}
	r.ExtendBaseWidget(r)
	return r
}

func (r *libraryRow) Tapped(_ *fyne.PointEvent) {
	if r.onSelect != nil {
		r.onSelect()
	}
}

func (r *libraryRow) CreateRenderer() fyne.WidgetRenderer {
	mutedPath := container.NewThemeOverride(r.pathLabel, mutedTheme{theme.DefaultTheme()})
	body := container.NewVBox(r.nameLabel, mutedPath)
	layout := container.NewBorder(nil, nil, r.dot, r.trashBtn, body)
	return &libraryRowRenderer{bg: r.bg, layout: layout}
}

type libraryRowRenderer struct {
	bg     *canvas.Rectangle
	layout *fyne.Container
}

func (rr *libraryRowRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{rr.bg, rr.layout}
}

func (rr *libraryRowRenderer) MinSize() fyne.Size {
	return rr.layout.MinSize()
}

func (rr *libraryRowRenderer) Layout(size fyne.Size) {
	rr.bg.Resize(size)
	rr.bg.Move(fyne.NewPos(0, 0))
	rr.layout.Resize(size)
	rr.layout.Move(fyne.NewPos(0, 0))
}

func (rr *libraryRowRenderer) Refresh() {
	rr.Layout(rr.layout.Size())
	canvas.Refresh(rr.bg)
}

func (rr *libraryRowRenderer) Destroy() {}
