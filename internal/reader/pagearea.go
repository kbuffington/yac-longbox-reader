package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// pageArea wraps the page image with left/right click zones for page
// turning: tapping the left half calls onLeft (previous page), the right
// half onRight (next page) -- the spec's "left/right click zones" nav,
// alongside the arrow-key/spacebar bindings View wires separately. A
// background rectangle sits behind the image so the letterbox gaps left
// by canvas.Image's ImageFillContain (whenever the page's aspect ratio
// doesn't match the window's) show a deliberate color rather than
// whatever happens to be behind the canvas -- see SetBackgroundColor,
// driven by the Reading Settings dialog (readingsettings.go).
type pageArea struct {
	widget.BaseWidget
	image   *canvas.Image
	bg      *canvas.Rectangle
	onLeft  func()
	onRight func()
}

func newPageArea(image *canvas.Image, bgColor color.Color, onLeft, onRight func()) *pageArea {
	p := &pageArea{image: image, bg: canvas.NewRectangle(bgColor), onLeft: onLeft, onRight: onRight}
	p.ExtendBaseWidget(p)
	return p
}

func (p *pageArea) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(p.bg, p.image))
}

// SetBackgroundColor updates the letterbox background color, applying
// immediately -- the Reading Settings dialog has no Save/Cancel staging.
func (p *pageArea) SetBackgroundColor(c color.Color) {
	p.bg.FillColor = c
	p.bg.Refresh()
}

func (p *pageArea) Tapped(e *fyne.PointEvent) {
	if e.Position.X < p.Size().Width/2 {
		p.onLeft()
	} else {
		p.onRight()
	}
}
