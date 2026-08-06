package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// tapZone identifies which third of pageArea's width a tap landed in --
// see pageArea.Tapped and View.pageAreaTapped, which interprets a zone
// differently depending on whether the reader's menus are currently
// shown (see view.go).
type tapZone int

const (
	tapZoneLeft tapZone = iota
	tapZoneCenter
	tapZoneRight
)

// pageAreaDismissOverlayColor is the semi-transparent dark layer shown
// over the page art while the menus are up, signaling that a tap now
// dismisses them rather than turning a page -- literal, not
// theme-derived, same as progressBarRed/backgroundColor elsewhere in
// this package. ~40% black (A: 0x66 of 0xff).
var pageAreaDismissOverlayColor = color.NRGBA{A: 0x66}

// pageArea wraps the page image with three equal-width, full-height tap
// zones: tapping reports which one (tapZoneLeft/Center/Right) via
// onZoneTapped. pageArea itself stays a stateless geometry sensor with
// no knowledge of whether the menus are currently shown -- that
// state-dependent interpretation (previous/next page vs. show vs.
// dismiss) lives entirely in View.pageAreaTapped (see view.go), so
// there's exactly one place tracking that state instead of two that
// could drift out of sync.
//
// A background rectangle sits behind the image so the letterbox gaps
// left by canvas.Image's ImageFillContain (whenever the page's aspect
// ratio doesn't match the window's) show a deliberate color rather than
// whatever happens to be behind the canvas -- see SetBackgroundColor,
// driven by the Reading Settings dialog (readingsettings.go).
// dismissOverlay is the semi-transparent layer described above --
// toggled by SetOverlayVisible, in lockstep with the menus themselves
// (View.showBars/hideBars).
type pageArea struct {
	widget.BaseWidget
	image          *canvas.Image
	bg             *canvas.Rectangle
	dismissOverlay *canvas.Rectangle
	onZoneTapped   func(zone tapZone)
}

func newPageArea(image *canvas.Image, bgColor color.Color, onZoneTapped func(zone tapZone)) *pageArea {
	p := &pageArea{
		image:          image,
		bg:             canvas.NewRectangle(bgColor),
		dismissOverlay: canvas.NewRectangle(pageAreaDismissOverlayColor),
		onZoneTapped:   onZoneTapped,
	}
	p.dismissOverlay.Hide()
	p.ExtendBaseWidget(p)
	return p
}

func (p *pageArea) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(p.bg, p.image, p.dismissOverlay))
}

// SetBackgroundColor updates the letterbox background color, applying
// immediately -- the Reading Settings dialog has no Save/Cancel staging.
func (p *pageArea) SetBackgroundColor(c color.Color) {
	p.bg.FillColor = c
	p.bg.Refresh()
}

// SetOverlayVisible shows/hides the semi-transparent dismiss overlay --
// called from View.showBars/hideBars in lockstep with the menus
// themselves.
func (p *pageArea) SetOverlayVisible(visible bool) {
	if visible {
		p.dismissOverlay.Show()
	} else {
		p.dismissOverlay.Hide()
	}
}

func (p *pageArea) Tapped(e *fyne.PointEvent) {
	third := p.Size().Width / 3
	switch {
	case e.Position.X < third:
		p.onZoneTapped(tapZoneLeft)
	case e.Position.X < third*2:
		p.onZoneTapped(tapZoneCenter)
	default:
		p.onZoneTapped(tapZoneRight)
	}
}
