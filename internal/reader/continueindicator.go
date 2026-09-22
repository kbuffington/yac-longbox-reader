// Package reader's continueIndicator is a small overlay hint, shown at
// the book's true first/last page when "Auto-continue between issues"
// is on (see View.syncContinueIndicator), confirming one more press in
// that direction will open the neighboring comic. View keeps one
// instance per edge (continueIndicator on the right, continuePrevIndicator
// on the left).
package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// continueIndicatorSide selects which edge to hug, which icon to show,
// and which label text to use (see navigateIconForSide/labelForSide).
type continueIndicatorSide int

const (
	continueIndicatorRight continueIndicatorSide = iota
	continueIndicatorLeft
)

const (
	continueIndicatorIconSize     float32 = 28
	continueIndicatorPadding      float32 = 12
	continueIndicatorGap          float32 = 6
	continueIndicatorCornerRadius float32 = 8
	continueIndicatorEdgeMargin   float32 = 0
)

// continueIndicatorBgColor is literal black at ~75% opacity, not
// theme-derived -- same as pageAreaDismissOverlayColor/progressBarRed.
var continueIndicatorBgColor = color.NRGBA{A: 0xc0}

type continueIndicator struct {
	widget.BaseWidget
	side    continueIndicatorSide
	bg      *canvas.Rectangle
	label   *widget.Label
	icon    *widget.Icon
	content fyne.CanvasObject
}

// newContinueIndicator builds a continueIndicator for side, starting
// hidden. The line break is a literal "\n", not word-wrapping, so it
// always lands after "to" regardless of window size/font.
func newContinueIndicator(side continueIndicatorSide) *continueIndicator {
	c := &continueIndicator{
		side:  side,
		bg:    canvas.NewRectangle(continueIndicatorBgColor),
		label: widget.NewLabel(labelForSide(side)),
		icon:  widget.NewIcon(navigateIconForSide(side)),
	}
	// Square on the edge side, rounded on the inward side -- a flush tab,
	// not a floating card.
	if side == continueIndicatorLeft {
		c.bg.TopRightCornerRadius = continueIndicatorCornerRadius
		c.bg.BottomRightCornerRadius = continueIndicatorCornerRadius
	} else {
		c.bg.TopLeftCornerRadius = continueIndicatorCornerRadius
		c.bg.BottomLeftCornerRadius = continueIndicatorCornerRadius
	}
	c.label.Alignment = fyne.TextAlignCenter

	iconBox := container.NewGridWrap(fyne.NewSize(continueIndicatorIconSize, continueIndicatorIconSize), c.icon)
	inner := container.New(layout.NewCustomPaddedVBoxLayout(continueIndicatorGap),
		c.label, container.NewCenter(iconBox))
	padded := container.New(layout.NewCustomPaddedLayout(
		continueIndicatorPadding, continueIndicatorPadding, continueIndicatorPadding, continueIndicatorPadding),
		inner)
	stacked := container.NewStack(c.bg, padded)
	// overlayBarColors forces white text/icon so it reads against black.
	c.content = container.NewThemeOverride(stacked, overlayBarColors{theme.DefaultTheme()})

	c.ExtendBaseWidget(c)
	c.Hide()
	return c
}

func navigateIconForSide(side continueIndicatorSide) fyne.Resource {
	if side == continueIndicatorLeft {
		return theme.NavigateBackIcon()
	}
	return theme.NavigateNextIcon()
}

const (
	continueNextLabel = "Continue to\nnext issue"
	continuePrevLabel = "Continue to\nprevious issue"
)

func labelForSide(side continueIndicatorSide) string {
	if side == continueIndicatorLeft {
		return continuePrevLabel
	}
	return continueNextLabel
}

// SetNext sets whether this indicator announces the next issue (true) or
// the previous one -- flipped per edge in manga mode.
func (c *continueIndicator) SetNext(next bool) {
	if next {
		c.label.SetText(continueNextLabel)
	} else {
		c.label.SetText(continuePrevLabel)
	}
}

func (c *continueIndicator) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(c.content)
}

// edgeCenterLayout positions its single child vertically centered and
// flush against the given side's edge, inset by margin -- like
// progressring.go's bottomCornerLayout, but vertically centered.
type edgeCenterLayout struct {
	side   continueIndicatorSide
	margin float32
}

func (l edgeCenterLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.NewSize(0, 0)
	}
	return objects[0].MinSize()
}

func (l edgeCenterLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 0 {
		return
	}
	obj := objects[0]
	objSize := obj.MinSize()
	obj.Resize(objSize)

	x := size.Width - l.margin - objSize.Width
	if l.side == continueIndicatorLeft {
		x = l.margin
	}
	y := (size.Height - objSize.Height) / 2
	obj.Move(fyne.NewPos(x, y))
}
