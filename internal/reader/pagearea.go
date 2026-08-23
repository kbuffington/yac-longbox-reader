package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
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

// pageSpreadSeamColor is the thin divider line drawn at the seam between
// a two-page spread's left and right pages
var pageSpreadSeamColor = color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x15}

// pageSpreadSeamLineWidth is the seam divider's thickness -- a 1pt
// hairline, matching this package's other fixed-width outlines
const pageSpreadSeamLineWidth float32 = 1

// moreIndicatorIconSize is the "more content" icon's fixed width/height
// in a right-wide-page indicator spread -- medium-sized (not a tiny
// glyph) per design review.
const moreIndicatorIconSize float32 = 48

// pageArea wraps up to two page images (left, right -- right used only in
// a two-page spread, see spread.go) with three equal-width, full-height
// tap zones: tapping reports which one (tapZoneLeft/Center/Right) via
// onZoneTapped. pageArea itself stays a stateless geometry sensor with
// no knowledge of whether the menus are currently shown -- that
// state-dependent interpretation (previous/next page vs. show vs.
// dismiss) lives entirely in View.pageAreaTapped (see view.go), so
// there's exactly one place tracking that state instead of two that
// could drift out of sync. It's likewise stateless about single- vs.
// two-page display: View owns both canvas.Image objects and toggles
// right's Show()/Hide() directly (see View.showSpread) -- pageSpreadLayout
// (below) just lays out whichever of the two is currently visible.
//
// A background rectangle sits behind the images so the letterbox gaps
// left by canvas.Image's ImageFillContain (whenever a page's aspect
// ratio doesn't match its half/whole of the window) show a deliberate
// color rather than whatever happens to be behind the canvas -- see
// SetBackgroundColor, driven by the Reading Settings dialog
// (readingsettings.go). dismissOverlay is the semi-transparent layer
// described above -- toggled by SetOverlayVisible, in lockstep with the
// menus themselves (View.showBars/hideBars).
type pageArea struct {
	widget.BaseWidget
	left, right     *canvas.Image
	seamLine        *canvas.Rectangle
	moreIcon        *widget.Icon
	bg              *canvas.Rectangle
	dismissOverlay  *canvas.Rectangle
	onZoneTapped    func(zone tapZone)
	onScrolled      func(deltaY float32)
	onMouseActivity func()
}

func newPageArea(left, right *canvas.Image, bgColor color.Color, onZoneTapped func(zone tapZone)) *pageArea {
	p := &pageArea{
		left:           left,
		right:          right,
		seamLine:       canvas.NewRectangle(pageSpreadSeamColor),
		moreIcon:       widget.NewIcon(theme.ContentRedoIcon()),
		bg:             canvas.NewRectangle(bgColor),
		dismissOverlay: canvas.NewRectangle(pageAreaDismissOverlayColor),
		onZoneTapped:   onZoneTapped,
	}
	p.seamLine.Hide()
	p.moreIcon.Hide()
	p.dismissOverlay.Hide()
	p.ExtendBaseWidget(p)
	return p
}

func (p *pageArea) CreateRenderer() fyne.WidgetRenderer {
	spread := container.New(pageSpreadLayout{}, p.left, p.right, p.seamLine, p.moreIcon)
	return widget.NewSimpleRenderer(container.NewStack(p.bg, spread, p.dismissOverlay))
}

// ShowMoreIndicator shows/hides the "more content on the next page"
// icon -- called from View.showSpread whenever a resolved spread has
// showMore=true (see spread.go's spreadResolution).
func (p *pageArea) ShowMoreIndicator(show bool) {
	if show {
		p.moreIcon.Show()
	} else {
		p.moreIcon.Hide()
	}
}

// pageSpreadLayout lays out pageArea's two page-image slots plus the seam
// divider line between them: when the second (right) object is visible,
// left and right each get half the available width, flush against each
// other with no gap -- an open book, not letterboxed halves -- and the
// seam line is shown at the midpoint. When right is hidden (single-page
// mode, or a two-page mode's dangling-single-page spread -- see
// spread.go), left gets the full width, matching single-page display
// exactly (including canvas.Image's own centering within it -- see
// layoutFlushAgainstSeam's doc comment for why the two-page case can't
// rely on that same default centering).
type pageSpreadLayout struct{}

func (pageSpreadLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(0, 0)
}

func (pageSpreadLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	left, right, seam, moreIcon := objects[0].(*canvas.Image), objects[1].(*canvas.Image), objects[2].(*canvas.Rectangle), objects[3].(*widget.Icon)

	if moreIcon.Visible() {
		half := size.Width / 2
		leftSize := layoutFlushAgainstSeam(left, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), true)

		seam.Show()
		seam.Move(fyne.NewPos(half, 0))
		seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))

		iconX := half + (leftSize.Width-moreIndicatorIconSize)/2
		iconY := (size.Height - moreIndicatorIconSize) / 2
		moreIcon.Move(fyne.NewPos(iconX, iconY))
		moreIcon.Resize(fyne.NewSize(moreIndicatorIconSize, moreIndicatorIconSize))
		return
	}

	if !right.Visible() {
		seam.Hide()
		left.Move(fyne.NewPos(0, 0))
		left.Resize(size)
		return
	}
	half := size.Width / 2
	layoutFlushAgainstSeam(left, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), true)
	layoutFlushAgainstSeam(right, fyne.NewPos(half, 0), fyne.NewSize(size.Width-half, size.Height), false)

	seam.Show()
	seam.Move(fyne.NewPos(half, 0))
	seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))
}

// layoutFlushAgainstSeam positions img within box (at boxPos) so the two
// pages of a spread touch with no gap at the seam between them, even
// when a page's aspect ratio doesn't exactly match half the window's --
// the common case, since canvas.Image's ImageFillContain sizing always
// leaves letterbox space on the narrower dimension, and left to its own
// default centering that space would split evenly on both sides of each
// image, opening a visible gap right at the seam. Instead, img's own
// bounding box is shrunk to exactly its contain-fit content size and
// pushed against the seam-side edge of box (the right edge for the left
// page, seamSide=true; the left edge for the right page, seamSide=false)
// -- so any leftover letterbox space lands on the spread's outer edges
// instead. img.Image being nil (nothing decoded yet) falls back to
// filling all of box, matching this layout's own pre-fix behavior.
func layoutFlushAgainstSeam(img *canvas.Image, boxPos fyne.Position, boxSize fyne.Size, seamSide bool) fyne.Size {
	displaySize := boxSize
	if img.Image != nil {
		bounds := img.Image.Bounds()
		imgW, imgH := float32(bounds.Dx()), float32(bounds.Dy())
		if imgW > 0 && imgH > 0 {
			if scaledWidth := imgW * (boxSize.Height / imgH); scaledWidth <= boxSize.Width {
				displaySize = fyne.NewSize(scaledWidth, boxSize.Height) // height-constrained
			} else {
				displaySize = fyne.NewSize(boxSize.Width, imgH*(boxSize.Width/imgW)) // width-constrained
			}
		}
	}

	x := boxPos.X
	if seamSide {
		x = boxPos.X + boxSize.Width - displaySize.Width
	}
	y := boxPos.Y + (boxSize.Height-displaySize.Height)/2
	img.Move(fyne.NewPos(x, y))
	img.Resize(displaySize)
	return displaySize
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

func (p *pageArea) SetOnScrolled(f func(deltaY float32)) {
	p.onScrolled = f
}

// Scrolled implements fyne.Scrollable, making pageArea a valid target
// for Fyne's mouse-wheel hit-testing. A nil onScrolled (nothing
// installed) is a safe no-op.
func (p *pageArea) Scrolled(e *fyne.ScrollEvent) {
	if p.onScrolled != nil {
		p.onScrolled(e.Scrolled.DY)
	}
}

func (p *pageArea) SetOnMouseActivity(f func()) {
	p.onMouseActivity = f
}

// MouseIn/MouseMoved report mouse activity over pageArea; MouseOut does
// nothing. Implements desktop.Hoverable.
func (p *pageArea) MouseIn(*desktop.MouseEvent) {
	if p.onMouseActivity != nil {
		p.onMouseActivity()
	}
}

func (p *pageArea) MouseMoved(*desktop.MouseEvent) {
	if p.onMouseActivity != nil {
		p.onMouseActivity()
	}
}

func (p *pageArea) MouseOut() {}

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
