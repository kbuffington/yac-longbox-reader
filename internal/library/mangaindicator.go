package library

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/dropdown"
)

// Manga indicator: a red kanji (bookmarkButtonColor; brighter in Black mode) sized to sit beside the toolbar's 36px icon
// buttons, nudged down mangaIndicatorDrop px to line up with them.
const (
	mangaIndicatorSize     = bookmarkButtonSize
	mangaIndicatorTextSize = 21
	mangaIndicatorDrop     = 2
	mangaIndicatorText     = "漫"

	mangaTooltipTextSize = 12
	mangaTooltipPadding  = 8
	mangaTooltipGap      = 4 // below the indicator
)

// mangaIndicatorDarkColor: bookmarkButtonColor brightened for Black mode.
var mangaIndicatorDarkColor = color.NRGBA{R: 0xdc, G: 0x1e, B: 0x24, A: 0xff}

var mangaTooltipLines = []string{
	"Items in this folder will display Right-to-Left.",
	"This can be toggled off while reading a comic.",
}

// mangaIndicator is the toolbar's read-only "this folder is manga
// (right-to-left)" marker, shown only while the current folder's manga
// default is on (see View.applyFolderResult), with an explanatory
// tooltip on hover. Explicit colors, no theme override (see CLAUDE.md's
// ThemeOverride leak notes); the tooltip takes the Library dropdowns'
// palette. The tooltip lives in Layer(), a non-interactive layer on top
// of the Library -- not a widget.PopUp, which covers the window and
// steals the hover (MouseOut -> hide -> MouseIn -> show, flickering).
type mangaIndicator struct {
	widget.BaseWidget
	dark    bool
	palette dropdown.Palette

	text *canvas.Text
	box  *fyne.Container

	tooltip      *fyne.Container
	tooltipBG    *canvas.Rectangle
	tooltipLines []*canvas.Text
	layer        *fyne.Container
}

func newMangaIndicator(dark bool) *mangaIndicator {
	m := &mangaIndicator{text: canvas.NewText(mangaIndicatorText, mangaIndicatorColor(dark)), dark: dark}
	m.text.TextSize = mangaIndicatorTextSize
	m.text.Alignment = fyne.TextAlignCenter
	// Top-only padding of 2*drop shifts the centered glyph down by drop.
	m.box = container.New(layout.NewCustomPaddedLayout(2*mangaIndicatorDrop, 0, 0, 0), container.NewCenter(m.text))

	m.tooltipBG = canvas.NewRectangle(color.Transparent)
	m.tooltipBG.StrokeWidth = 1
	lines := container.NewVBox()
	for _, s := range mangaTooltipLines {
		t := canvas.NewText(s, color.Transparent)
		t.TextSize = mangaTooltipTextSize
		m.tooltipLines = append(m.tooltipLines, t)
		lines.Add(t)
	}
	m.tooltip = container.NewStack(m.tooltipBG, container.New(layout.NewCustomPaddedLayout(mangaTooltipPadding, mangaTooltipPadding, mangaTooltipPadding, mangaTooltipPadding), lines))
	m.tooltip.Hide()
	m.layer = container.NewWithoutLayout(m.tooltip)

	m.Hide()
	m.ExtendBaseWidget(m)
	return m
}

// Layer holds the tooltip; the View stacks it full-window on top.
func (m *mangaIndicator) Layer() fyne.CanvasObject { return m.layer }

func mangaIndicatorColor(dark bool) color.Color {
	if dark {
		return mangaIndicatorDarkColor
	}
	return bookmarkButtonColor
}

// SetDark follows the Library's Black/White mode.
func (m *mangaIndicator) SetDark(dark bool) {
	if dark == m.dark {
		return
	}
	m.dark = dark
	m.text.Color = mangaIndicatorColor(dark)
	m.text.Refresh()
}

// SetPalette sets the tooltip's colors (see View.filterPalette).
func (m *mangaIndicator) SetPalette(p dropdown.Palette) {
	m.palette = p
	m.tooltipBG.FillColor = p.PopupBG
	m.tooltipBG.StrokeColor = p.FG
	for _, t := range m.tooltipLines {
		t.Color = p.FG
	}
	if m.tooltip.Visible() {
		m.tooltip.Refresh()
	}
}

// SetVisible shows the indicator when the current folder is manga.
func (m *mangaIndicator) SetVisible(visible bool) {
	if visible == m.Visible() {
		return
	}
	if visible {
		m.Show()
	} else {
		m.hideTooltip()
		m.Hide()
	}
}

func (m *mangaIndicator) MinSize() fyne.Size {
	return fyne.NewSize(mangaIndicatorSize, mangaIndicatorSize)
}

func (m *mangaIndicator) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(m.box)
}

// MouseIn shows the tooltip below the indicator, right-aligned to it
// (it sits near the window's right edge).
func (m *mangaIndicator) MouseIn(*desktop.MouseEvent) {
	d := fyne.CurrentApp().Driver()
	pos := d.AbsolutePositionForObject(m).Subtract(d.AbsolutePositionForObject(m.layer))
	size := m.tooltip.MinSize()
	m.tooltip.Resize(size)
	m.tooltip.Move(fyne.NewPos(pos.X+m.Size().Width-size.Width, pos.Y+m.Size().Height+mangaTooltipGap))
	m.tooltip.Show()
}

func (m *mangaIndicator) MouseMoved(*desktop.MouseEvent) {}

func (m *mangaIndicator) MouseOut() { m.hideTooltip() }

func (m *mangaIndicator) hideTooltip() { m.tooltip.Hide() }
