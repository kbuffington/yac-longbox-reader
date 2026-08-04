package reader

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// pageArea wraps the page image with left/right click zones for page
// turning: tapping the left half calls onLeft (previous page), the right
// half onRight (next page) -- the spec's "left/right click zones" nav,
// alongside the arrow-key/spacebar bindings View wires separately. Also
// reports mouse movement (onMouseMove) so View can show/reset the
// auto-hiding page-count label.
type pageArea struct {
	widget.BaseWidget
	image       *canvas.Image
	onLeft      func()
	onRight     func()
	onMouseMove func()
}

func newPageArea(image *canvas.Image, onLeft, onRight, onMouseMove func()) *pageArea {
	p := &pageArea{image: image, onLeft: onLeft, onRight: onRight, onMouseMove: onMouseMove}
	p.ExtendBaseWidget(p)
	return p
}

func (p *pageArea) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(p.image)
}

func (p *pageArea) Tapped(e *fyne.PointEvent) {
	if e.Position.X < p.Size().Width/2 {
		p.onLeft()
	} else {
		p.onRight()
	}
}

func (p *pageArea) MouseIn(*desktop.MouseEvent)    { p.onMouseMove() }
func (p *pageArea) MouseMoved(*desktop.MouseEvent) { p.onMouseMove() }
func (p *pageArea) MouseOut()                      {}
