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
	xwidget "fyne.io/x/fyne/widget"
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
// "page can't load" card -- same visual treatment as continueIndicator.
const (
	pageLoadErrorIconSize     float32 = 48
	pageLoadErrorPadding      float32 = 16
	pageLoadErrorGap          float32 = 10
	pageLoadErrorCornerRadius float32 = 8
)

var pageLoadErrorLabel = "Page can not be loaded"

// pageLoadError is the inline card shown when a page fails to decode --
// one instance per slot, positioned by pageSpreadLayout.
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

// setVisible avoids repeating ShowMoreIndicator's if/else shape.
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
	leftGIF, rightGIF     *xwidget.AnimatedGif
	spread                *fyne.Container
	seamLine              *canvas.Rectangle
	moreIcon              *widget.Icon
	leftError, rightError *pageLoadError
	bg                    *canvas.Rectangle
	dismissOverlay        *canvas.Rectangle
	onZoneTapped          func(zone tapZone)
	onScrolled            func(deltaY float32)
	onMouseActivity       func()
	onSizeChanged         func(size fyne.Size)
	// rightToLeft mirrors the more-indicator spread for manga mode.
	rightToLeft bool

	// Fit viewport (see fit_layout.go): offset scrolls the overflow axis;
	// target is an in-flight animation's end; frac keeps position across
	// geometry changes; pendingEdge is resolved on the next Layout, once
	// the new content size is known.
	fit            FitMode
	offset, target float32
	maxOffset      float32
	frac           float32
	pendingEdge    fitEdge
	scrollAnim     *fyne.Animation

	// scrollThumb is fit width's transient position indicator (see
	// ShowScrollbar); thumbFade is its in-flight fade-out.
	scrollThumb *canvas.Rectangle
	thumbFade   *fyne.Animation
}

// fitEdge is a reading-order scroll edge JumpToEdge lands on.
type fitEdge int

const (
	edgeNone fitEdge = iota
	edgeStart
	edgeEnd
)

func newPageArea(left, right *canvas.Image, leftGIF, rightGIF *xwidget.AnimatedGif, bgColor color.Color, onZoneTapped func(zone tapZone)) *pageArea {
	p := &pageArea{
		left:           left,
		right:          right,
		leftGIF:        leftGIF,
		rightGIF:       rightGIF,
		seamLine:       canvas.NewRectangle(pageSpreadSeamColor),
		moreIcon:       widget.NewIcon(theme.ContentRedoIcon()),
		leftError:      newPageLoadError(),
		rightError:     newPageLoadError(),
		bg:             canvas.NewRectangle(bgColor),
		dismissOverlay: canvas.NewRectangle(pageAreaDismissOverlayColor),
		onZoneTapped:   onZoneTapped,
		fit:            FitBoth,
		pendingEdge:    edgeStart,
		scrollThumb:    canvas.NewRectangle(scrollThumbColor),
	}
	p.scrollThumb.CornerRadius = scrollThumbWidth / 2
	p.scrollThumb.Hide()
	p.seamLine.Hide()
	p.moreIcon.Hide()
	p.dismissOverlay.Hide()
	p.leftGIF.Hide()
	p.rightGIF.Hide()
	p.ExtendBaseWidget(p)
	return p
}

func (p *pageArea) CreateRenderer() fyne.WidgetRenderer {
	p.spread = container.New(pageSpreadLayout{area: p}, p.left, p.right, p.leftGIF, p.rightGIF, p.seamLine, p.moreIcon, p.leftError, p.rightError)
	return widget.NewSimpleRenderer(container.NewStack(p.bg, p.spread, container.NewWithoutLayout(p.scrollThumb), p.dismissOverlay))
}

// SetLeftGIF/SetRightGIF swap that slot's AnimatedGif widget for a
// freshly-constructed instance (see View.showPageSlot) -- never reused
// across pages. Reusing a single instance across LoadResource calls
// while its previous Start()'s background goroutine might still be
// running is unsafe: fyne.io/x/fyne's AnimatedGif provides no
// synchronization between Stop() (fire-and-forget) and a subsequent
// LoadResource(), so that goroutine's in-flight loop can read g.src
// fields LoadResource has already swapped to a different (possibly
// differently-sized) GIF, panicking with an index-out-of-range that
// kills the whole process. A fresh instance's own goroutine only ever
// touches its own private state, so even if it briefly outlives being
// swapped out here, it can't race with anything. Guarded against
// CreateRenderer not having run yet (p.spread nil) -- the field
// assignment alone is enough in that case, since CreateRenderer reads
// p.leftGIF/p.rightGIF fresh whenever it does run.
func (p *pageArea) SetLeftGIF(g *xwidget.AnimatedGif) {
	p.leftGIF = g
	if p.spread != nil {
		p.spread.Objects[2] = g
		p.spread.Refresh()
	}
}

func (p *pageArea) SetRightGIF(g *xwidget.AnimatedGif) {
	p.rightGIF = g
	if p.spread != nil {
		p.spread.Objects[3] = g
		p.spread.Refresh()
	}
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

// SetRightToLeft mirrors the more-indicator spread for manga mode: the
// lone page moves to the right half and the icon points left.
func (p *pageArea) SetRightToLeft(rtl bool) {
	p.rightToLeft = rtl
	if rtl {
		p.moreIcon.SetResource(theme.ContentUndoIcon())
	} else {
		p.moreIcon.SetResource(theme.ContentRedoIcon())
	}
	if p.spread != nil {
		p.spread.Refresh()
	}
}

// SetLoadErrors shows/hides each slot's inline "page can't load" card.
func (p *pageArea) SetLoadErrors(left, right bool) {
	setVisible(p.leftError, left)
	setVisible(p.rightError, right)
}

// pageSpreadLayout lays out pageArea's two page-image slots plus the seam
// line between them. With right visible, both get their own natural
// width at full height, touching at the seam (see layoutBalancedSpread);
// the seam sits at exact midpoint only when both widths match. With
// right hidden, left fills the whole area (single-page mode, or a
// two-page mode's dangling last page). area's rightToLeft mirrors the
// more-indicator branch for manga mode; area's fit other than FitBoth
// routes to layoutFit instead (nil area = FitBoth, left-to-right).
type pageSpreadLayout struct {
	area *pageArea
}

func (pageSpreadLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(0, 0)
}

// activeSlot returns gif if it's the currently visible widget for this
// slot, else img -- exactly one of the two is ever visible at once (see
// View.showPageSlot in view.go).
func activeSlot(img *canvas.Image, gif *xwidget.AnimatedGif) fyne.CanvasObject {
	if gif.Visible() {
		return gif
	}
	return img
}

func (l pageSpreadLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	left, right := objects[0].(*canvas.Image), objects[1].(*canvas.Image)
	leftGIF, rightGIF := objects[2].(*xwidget.AnimatedGif), objects[3].(*xwidget.AnimatedGif)
	seam, moreIcon := objects[4].(*canvas.Rectangle), objects[5].(*widget.Icon)
	leftError, rightError := objects[6].(*pageLoadError), objects[7].(*pageLoadError)

	leftObj := activeSlot(left, leftGIF)
	rightObj := activeSlot(right, rightGIF)
	rightVisible := right.Visible() || rightGIF.Visible()

	if l.area != nil && l.area.fit != FitBoth {
		l.area.layoutFit(fitObjects{leftObj, rightObj, left, right, seam, moreIcon, leftError, rightError}, rightVisible, size)
		return
	}

	if moreIcon.Visible() {
		half := size.Width / 2
		halfSize := fyne.NewSize(half, size.Height)
		// Page half and icon half; the lone page is always the left slot.
		pageX, iconX := float32(0), half
		rtl := l.area != nil && l.area.rightToLeft
		if rtl {
			pageX, iconX = half, 0
		}
		leftSize := layoutFlushAgainstSeam(leftObj, left, fyne.NewPos(pageX, 0), halfSize, !rtl)

		seam.Show()
		seam.Move(fyne.NewPos(half, 0))
		seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))

		// moreIcon mirrors the page's rendered width (leftSize), flush
		// against the seam; leftError centers over the full half box
		// instead -- deliberately different.
		iconBoxX := iconX
		if rtl {
			iconBoxX = half - leftSize.Width
		}
		centerIn(moreIcon, fyne.NewPos(iconBoxX, 0), fyne.NewSize(leftSize.Width, size.Height), fyne.NewSize(moreIndicatorIconSize, moreIndicatorIconSize))
		if leftError.Visible() {
			centerIn(leftError, fyne.NewPos(pageX, 0), halfSize, leftError.MinSize())
		}
		return
	}

	if !rightVisible {
		seam.Hide()
		leftObj.Move(fyne.NewPos(0, 0))
		leftObj.Resize(size)
		if leftError.Visible() {
			centerIn(leftError, fyne.NewPos(0, 0), size, leftError.MinSize())
		}
		return
	}

	if leftError.Visible() || rightError.Visible() {
		// A failed slot has no aspect ratio to negotiate width against --
		// layoutBalancedSpread's natural-width math squeezes the good
		// page into a narrow column instead. Use the same fixed-half-box
		// treatment as the moreIcon branch above.
		half := size.Width / 2
		layoutFlushAgainstSeam(leftObj, left, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), true)
		layoutFlushAgainstSeam(rightObj, right, fyne.NewPos(half, 0), fyne.NewSize(half, size.Height), false)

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

	seamX := layoutBalancedSpread(leftObj, rightObj, left, right, size.Width, size.Height)

	seam.Show()
	seam.Move(fyne.NewPos(seamX, 0))
	seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))
}

// centerIn positions obj's own MinSize centered within the given box.
func centerIn(obj fyne.CanvasObject, boxPos fyne.Position, boxSize, objSize fyne.Size) {
	x := boxPos.X + (boxSize.Width-objSize.Width)/2
	y := boxPos.Y + (boxSize.Height-objSize.Height)/2
	obj.Move(fyne.NewPos(x, y))
	obj.Resize(objSize)
}

// layoutFlushAgainstSeam contain-fits dims' bounds into box and pushes
// obj (the slot's actually-visible widget -- a *canvas.Image or an
// *xwidget.AnimatedGif) flush against the seam side (right edge for the
// left page, seamSide=true; left edge for the right page, seamSide=false),
// so any letterbox leftover lands on the outer edge instead of splitting
// around obj. dims is always the slot's *canvas.Image, whose .Image field
// carries real-or-placeholder bounds even when obj is actually the GIF
// widget -- see View.showPageSlot.
func layoutFlushAgainstSeam(obj fyne.CanvasObject, dims *canvas.Image, boxPos fyne.Position, boxSize fyne.Size, seamSide bool) fyne.Size {
	displaySize := containFitSize(dims.Image, boxSize.Width, boxSize.Height)

	x := boxPos.X
	if seamSide {
		x = boxPos.X + boxSize.Width - displaySize.Width
	}
	y := boxPos.Y + (boxSize.Height-displaySize.Height)/2
	obj.Move(fyne.NewPos(x, y))
	obj.Resize(displaySize)
	return displaySize
}

// layoutBalancedSpread lays out leftObj/rightObj (each slot's actually-
// visible widget) at their own natural (full-height) widths, using
// leftDims/rightDims (always the *canvas.Image) for aspect-ratio math --
// see layoutFlushAgainstSeam's doc comment for why dims and obj can
// differ. Returns the seam x position, shifted off totalWidth's midpoint
// so the leftover space splits evenly as outer padding on both sides.
// Keeps border-cropped pages (see cropToContent) from looking lopsided
// without coercing either page's width. Falls back to scaling both down
// together (by the same factor) if their combined natural width can't fit.
func layoutBalancedSpread(leftObj, rightObj fyne.CanvasObject, leftDims, rightDims *canvas.Image, totalWidth, boxHeight float32) float32 {
	fallback := totalWidth / 2
	leftWidth := naturalWidthAtHeight(leftDims.Image, boxHeight, fallback)
	rightWidth := naturalWidthAtHeight(rightDims.Image, boxHeight, fallback)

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

	leftObj.Move(fyne.NewPos(outerPadding, y))
	leftObj.Resize(fyne.NewSize(leftWidth, height))

	rightObj.Move(fyne.NewPos(seamX, y))
	rightObj.Resize(fyne.NewSize(rightWidth, height))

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

func (p *pageArea) SetOnSizeChanged(f func(size fyne.Size)) {
	p.onSizeChanged = f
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

// Resize overrides widget.BaseWidget's default so an actual size change
// (not e.g. a same-size layout re-run) can notify onSizeChanged --
// pageArea is the sole layer that determines the window's content size
// (see newView's doc comment), so Fyne already calls this on every
// window resize.
func (p *pageArea) Resize(size fyne.Size) {
	changed := size != p.Size()
	p.BaseWidget.Resize(size)
	if changed && p.onSizeChanged != nil {
		p.onSizeChanged(size)
	}
}

func (p *pageArea) Tapped(e *fyne.PointEvent) {
	p.onZoneTapped(zoneAt(e.Position.X, p.Size().Width))
}

// zoneAt maps a tap's x to its third of width.
func zoneAt(x, width float32) tapZone {
	third := width / 3
	switch {
	case x < third:
		return tapZoneLeft
	case x < third*2:
		return tapZoneCenter
	default:
		return tapZoneRight
	}
}
