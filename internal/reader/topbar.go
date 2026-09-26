package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/dropdown"
)

// dropdownPagesPerScreenOptions is the pages-per-screen selector's fixed
// option list -- order matches PageDisplayMode's constants (see spread.go),
// so a selected index converts directly to a mode with no separate lookup.
var dropdownPagesPerScreenOptions = []string{"1 page", "2 pages", "2 pages, first is cover", "Continuous scrolling"}

// dropdownFitOptions is the fit selector's option list, in FitMode order.
var dropdownFitOptions = []string{"Fit height", "Fit width", "Fit both"}

// dropdownWidthOptions is continuous mode's width selector, in
// ContinuousWidth order.
var dropdownWidthOptions = []string{"50% width", "66% width", "Full width"}

// topBarDividerHeight/topBarDividerColor are a thin line along topBar's
// bottom edge that separates it from the page content below.
const topBarDividerHeight float32 = 1

var topBarDividerColor = color.NRGBA{R: 0x50, G: 0x50, B: 0x50, A: 0xff}

type topBarLayout struct{}

func (topBarLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.NewSize(0, 0)
	}
	m := objects[0].MinSize()
	return fyne.NewSize(m.Width, m.Height+topBarDividerHeight)
}

func (topBarLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) < 2 {
		return
	}
	content, divider := objects[0], objects[1]
	contentHeight := size.Height - topBarDividerHeight

	content.Move(fyne.NewPos(0, 0))
	content.Resize(fyne.NewSize(size.Width, contentHeight))

	divider.Move(fyne.NewPos(0, contentHeight))
	divider.Resize(fyne.NewSize(size.Width, topBarDividerHeight))
}

// topBar is the Reader's top-of-screen overlay: a fixed black bar with a
// pages-per-screen dropdown, a manga-mode toggle (see mangabutton.go),
// and a settings cog on the right (opens the
// Reading Settings dialog -- see readingsettings.go). Like progressBar,
// topBar shows together with a semi-transparent page overlay on
// Enter/Return or a center-zone tap, and hides on Escape or any tap
// while shown (see View.showBars/hideBars) -- auto-hide after a delay
// exists but is currently paused (see view.go's autoHideBarsEnabled) --
// and floats over the page image rather than sharing layout space with
// it, so its own show/hide never resizes the image.
//
// The back button is deliberately not part of this bar: it needs to
// stay visible even while topBar is faded out (see backbutton.go), which
// requires it to live in its own overlay layer outside topBar's
// show/hide lifecycle (View wires that layer separately).
type topBar struct {
	widget.BaseWidget
	mangaBtn      *mangaButton
	fitDropdown   *dropdown.Dropdown
	widthDropdown *dropdown.Dropdown
	pagesDropdown *dropdown.Dropdown
	settingsBtn   *settingsButton
	divider       *canvas.Rectangle
	content       fyne.CanvasObject
}

// topBarOptions seeds newTopBar's dropdowns; nil callbacks are no-ops.
type topBarOptions struct {
	Mode           PageDisplayMode
	Fit            FitMode
	Width          ContinuousWidth
	OnSettings     func()
	OnPagesChanged func(mode PageDisplayMode)
	OnFitChanged   func(fit FitMode)
	OnWidthChanged func(width ContinuousWidth)
}

// newTopBar builds a topBar seeded with opts' dropdown selections. The
// fit and continuous-width dropdowns share a slot (see SetContinuous).
func newTopBar(opts topBarOptions) *topBar {
	t := &topBar{}

	t.fitDropdown = dropdown.New(dropdownFitOptions, int(opts.Fit), dropdown.Dark, true, func(i int) {
		if opts.OnFitChanged != nil {
			opts.OnFitChanged(FitMode(i))
		}
	})
	t.fitDropdown.SetOptionIcons(fitIcons)

	t.widthDropdown = dropdown.New(dropdownWidthOptions, int(opts.Width), dropdown.Dark, true, func(i int) {
		if opts.OnWidthChanged != nil {
			opts.OnWidthChanged(ContinuousWidth(i))
		}
	})
	t.widthDropdown.SetOptionIcons(continuousWidthIcons)

	t.pagesDropdown = dropdown.New(dropdownPagesPerScreenOptions, int(opts.Mode), dropdown.Dark, true, func(i int) {
		if opts.OnPagesChanged != nil {
			opts.OnPagesChanged(PageDisplayMode(i))
		}
	})
	t.pagesDropdown.SetOptionIcons(pageDisplayIcons)
	t.settingsBtn = newSettingsButton(opts.OnSettings)

	t.mangaBtn = newMangaButton(false, nil) // View wires onTapped/active (see newView)
	t.SetContinuous(opts.Mode == PageDisplayContinuous)
	right := container.NewHBox(t.fitDropdown, t.widthDropdown, t.pagesDropdown, t.mangaBtn, t.settingsBtn)
	bar := container.NewBorder(nil, nil, nil, right)
	mutedBar := container.NewThemeOverride(bar, overlayBarColors{theme.DefaultTheme()})
	padded := container.New(layout.NewCustomPaddedLayout(progressBarPadding, progressBarPadding, progressBarPadding, progressBarPadding), mutedBar)

	bg := canvas.NewRectangle(color.Black)
	barContent := container.NewStack(bg, padded)

	t.divider = canvas.NewRectangle(topBarDividerColor)
	t.content = container.New(topBarLayout{}, barContent, t.divider)

	t.ExtendBaseWidget(t)
	return t
}

// SetContinuous shows the width dropdown in continuous mode and the fit
// dropdown otherwise.
func (t *topBar) SetContinuous(continuous bool) {
	setVisible(t.fitDropdown, !continuous)
	setVisible(t.widthDropdown, continuous)
}

func (t *topBar) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(t.content)
}
