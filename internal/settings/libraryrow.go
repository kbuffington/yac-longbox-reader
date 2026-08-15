package settings

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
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
