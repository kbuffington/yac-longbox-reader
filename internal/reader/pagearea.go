package reader

import (
	"image"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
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
var pageSpreadSeamColor = color.NRGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x22}

// pageSpreadSeamLineWidth is the seam divider's thickness -- a 1pt
// hairline, matching this package's other fixed-width outlines
const pageSpreadSeamLineWidth float32 = 1

// moreIndicatorIconSize is the "more content" icon's fixed width/height
// in a right-wide-page indicator spread -- medium-sized (not a tiny
// glyph) per design review.
const moreIndicatorIconSize float32 = 48

// pageLoadErrorIconSize/Padding/Gap/CornerRadius size the inline
// "page can't load" card -- same visual treatment as continueIndicator
// (translucent rounded card, forced-white content via overlayBarColors),
// centered over the failed slot's own box instead of edge-anchored.
const (
	pageLoadErrorIconSize     float32 = 48
	pageLoadErrorPadding      float32 = 16
	pageLoadErrorGap          float32 = 10
	pageLoadErrorCornerRadius float32 = 8
)

var pageLoadErrorLabel = "Page can not be loaded"

// pageLoadError is the inline card shown in place of a page's image when
// that page failed to decode -- one instance per slot (pageArea's
// leftError/rightError), positioned by pageSpreadLayout.
type pageLoadError struct {
	widget.BaseWidget
	bg      *canvas.Rectangle
	icon    *widget.Icon
	label   *widget.Label
	content fyne.CanvasObject
}

func newPageLoadError() *pageLoadError {
	e := &pageLoadError{
		bg:    canvas.NewRectangle(continueIndicatorBgColor),
		icon:  widget.NewIcon(theme.ErrorIcon()),
		label: widget.NewLabel(pageLoadErrorLabel),
	}
	e.bg.CornerRadius = pageLoadErrorCornerRadius
	e.label.Alignment = fyne.TextAlignCenter
	iconBox := container.NewGridWrap(fyne.NewSize(pageLoadErrorIconSize, pageLoadErrorIconSize), e.icon)
	inner := container.New(layout.NewCustomPaddedVBoxLayout(pageLoadErrorGap), container.NewCenter(iconBox), e.label)
	padded := container.New(layout.NewCustomPaddedLayout(
		pageLoadErrorPadding, pageLoadErrorPadding, pageLoadErrorPadding, pageLoadErrorPadding), inner)
	e.content = container.NewThemeOverride(container.NewStack(e.bg, padded), overlayBarColors{theme.DefaultTheme()})
	e.ExtendBaseWidget(e)
	e.Hide()
	return e
}

func (e *pageLoadError) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(e.content)
}

// setVisible is the same if Show() else Hide() shape as the existing
// ShowMoreIndicator body, generalized so SetLoadErrors doesn't repeat it
// twice (ShowMoreIndicator itself is untouched -- this is a new shared
// helper for the two new setters, not a refactor of existing code).
func setVisible(obj fyne.CanvasObject, visible bool) {
	if visible {
		obj.Show()
	} else {
		obj.Hide()
	}
}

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
	left, right           *canvas.Image
	seamLine              *canvas.Rectangle
	moreIcon              *widget.Icon
	leftError, rightError *pageLoadError
	bg                    *canvas.Rectangle
	dismissOverlay        *canvas.Rectangle
	onZoneTapped          func(zone tapZone)
	onScrolled            func(deltaY float32)
	onMouseActivity       func()
}

func newPageArea(left, right *canvas.Image, bgColor color.Color, onZoneTapped func(zone tapZone)) *pageArea {
	p := &pageArea{
		left:           left,
		right:          right,
		seamLine:       canvas.NewRectangle(pageSpreadSeamColor),
		moreIcon:       widget.NewIcon(theme.ContentRedoIcon()),
		leftError:      newPageLoadError(),
		rightError:     newPageLoadError(),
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
	spread := container.New(pageSpreadLayout{}, p.left, p.right, p.seamLine, p.moreIcon, p.leftError, p.rightError)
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

// SetLoadErrors shows/hides each slot's inline "page can't load" card --
// called from View.showSpread whenever a resolved spread has a failed
// slot (see spread.go's spreadResolution.leftFailed/rightFailed).
func (p *pageArea) SetLoadErrors(left, right bool) {
	setVisible(p.leftError, left)
	setVisible(p.rightError, right)
}

// pageSpreadLayout lays out pageArea's two page-image slots plus the seam
// line between them. With right visible, both get their own natural
// width at full height, touching at the seam (see layoutBalancedSpread);
// the seam sits at exact midpoint only when both widths match. With
// right hidden, left fills the whole area (single-page mode, or a
// two-page mode's dangling last page).
type pageSpreadLayout struct{}

func (pageSpreadLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(0, 0)
}

func (pageSpreadLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	left, right, seam, moreIcon := objects[0].(*canvas.Image), objects[1].(*canvas.Image), objects[2].(*canvas.Rectangle), objects[3].(*widget.Icon)
	leftError, rightError := objects[4].(*pageLoadError), objects[5].(*pageLoadError)

	if moreIcon.Visible() {
		half := size.Width / 2
		leftSize := layoutFlushAgainstSeam(left, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), true)

		seam.Show()
		seam.Move(fyne.NewPos(half, 0))
		seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))

		// moreIcon mirrors left's own rendered width (leftSize, from
		// layoutFlushAgainstSeam's return value above), not the raw
		// half-box -- preserves the existing
		// TestPageArea_Layout_MoreIndicator_MatchesLeftsRenderedWidth
		// behavior exactly. leftError, by contrast, centers over the full
		// half box (see TestPageArea_Layout_MoreIndicator_LeftErrorCentersOverLeftHalf) --
		// the two use different boxes deliberately.
		centerIn(moreIcon, fyne.NewPos(half, 0), fyne.NewSize(leftSize.Width, size.Height), fyne.NewSize(moreIndicatorIconSize, moreIndicatorIconSize))
		if leftError.Visible() {
			centerIn(leftError, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), leftError.MinSize())
		}
		return
	}

	if !right.Visible() {
		seam.Hide()
		left.Move(fyne.NewPos(0, 0))
		left.Resize(size)
		if leftError.Visible() {
			centerIn(leftError, fyne.NewPos(0, 0), size, leftError.MinSize())
		}
		return
	}

	if leftError.Visible() || rightError.Visible() {
		// A failed slot has no real aspect ratio to negotiate against, so
		// layoutBalancedSpread's natural-width math (meant for two real
		// pages) squeezes the successfully-decoded side into a narrow
		// column next to a phantom half-width box standing in for the
		// failed one. Fall back to the same fixed-half-box, flush-to-seam
		// treatment the moreIcon branch above already uses instead --
		// right for "one real page + one indicator" regardless of which
		// side is which.
		half := size.Width / 2
		layoutFlushAgainstSeam(left, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), true)
		layoutFlushAgainstSeam(right, fyne.NewPos(half, 0), fyne.NewSize(half, size.Height), false)

		seam.Show()
		seam.Move(fyne.NewPos(half, 0))
		seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))

		if leftError.Visible() {
			centerIn(leftError, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), leftError.MinSize())
		}
		if rightError.Visible() {
			centerIn(rightError, fyne.NewPos(half, 0), fyne.NewSize(half, size.Height), rightError.MinSize())
		}
		return
	}

	seamX := layoutBalancedSpread(left, right, size.Width, size.Height)

	seam.Show()
	seam.Move(fyne.NewPos(seamX, 0))
	seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))
}

// centerIn positions obj's own MinSize centered within the box described
// by boxPos/boxSize -- shared by moreIcon's placement (mirrored box:
// left's rendered width, at the seam) and both error cards' placement.
func centerIn(obj fyne.CanvasObject, boxPos fyne.Position, boxSize, objSize fyne.Size) {
	x := boxPos.X + (boxSize.Width-objSize.Width)/2
	y := boxPos.Y + (boxSize.Height-objSize.Height)/2
	obj.Move(fyne.NewPos(x, y))
	obj.Resize(objSize)
}

// layoutFlushAgainstSeam contain-fits img into box and pushes it flush
// against the seam side (right edge for the left page, seamSide=true;
// left edge for the right page, seamSide=false), so any letterbox
// leftover lands on the outer edge instead of splitting around img.
func layoutFlushAgainstSeam(img *canvas.Image, boxPos fyne.Position, boxSize fyne.Size, seamSide bool) fyne.Size {
	displaySize := containFitSize(img.Image, boxSize.Width, boxSize.Height)

	x := boxPos.X
	if seamSide {
		x = boxPos.X + boxSize.Width - displaySize.Width
	}
	y := boxPos.Y + (boxSize.Height-displaySize.Height)/2
	img.Move(fyne.NewPos(x, y))
	img.Resize(displaySize)
	return displaySize
}

// layoutBalancedSpread lays out left and right at their own natural
// (full-height) widths -- neither scaled to match the other -- and
// returns the seam x position, shifted off totalWidth's midpoint so the
// leftover space splits evenly as outer padding on both sides. Keeps
// border-cropped pages (see cropToContent) from looking lopsided without
// coercing either page's width. Falls back to scaling both down together
// (by the same factor) if their combined natural width can't fit.
func layoutBalancedSpread(left, right *canvas.Image, totalWidth, boxHeight float32) float32 {
	fallback := totalWidth / 2
	leftWidth := naturalWidthAtHeight(left.Image, boxHeight, fallback)
	rightWidth := naturalWidthAtHeight(right.Image, boxHeight, fallback)

	height := boxHeight
	if sum := leftWidth + rightWidth; sum > totalWidth && sum > 0 {
		scale := totalWidth / sum
		leftWidth *= scale
		rightWidth *= scale
		height *= scale
	}

	outerPadding := (totalWidth - leftWidth - rightWidth) / 2
	y := (boxHeight - height) / 2
	seamX := outerPadding + leftWidth

	left.Move(fyne.NewPos(outerPadding, y))
	left.Resize(fyne.NewSize(leftWidth, height))

	right.Move(fyne.NewPos(seamX, y))
	right.Resize(fyne.NewSize(rightWidth, height))

	return seamX
}

// naturalWidthAtHeight returns img's width scaled to exactly boxHeight,
// aspect preserved, uncapped. Returns fallback for a nil/degenerate img.
func naturalWidthAtHeight(img image.Image, boxHeight, fallback float32) float32 {
	if img == nil {
		return fallback
	}
	b := img.Bounds()
	imgW, imgH := float32(b.Dx()), float32(b.Dy())
	if imgW <= 0 || imgH <= 0 {
		return fallback
	}
	return imgW * (boxHeight / imgH)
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
