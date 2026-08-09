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

// dropdownPagesPerScreenOptions is the pages-per-screen selector's fixed
// option list -- order matches PageDisplayMode's constants (see spread.go),
// so a selected index converts directly to a mode with no separate lookup.
var dropdownPagesPerScreenOptions = []string{"1 page", "2 pages", "2 pages, first is cover"}

// topBar is the Reader's top-of-screen overlay: a fixed black bar with a
// pages-per-screen dropdown and a settings cog on the right (opens the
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
	pagesDropdown *dropdown
	settingsBtn   *settingsButton
	content       fyne.CanvasObject
}

// newTopBar builds a topBar seeded with the pages-per-screen dropdown's
// initial selection (mode) and wired to onPagesChanged/onSettings.
func newTopBar(mode PageDisplayMode, onSettings func(), onPagesChanged func(mode PageDisplayMode)) *topBar {
	t := &topBar{}

	t.pagesDropdown = newDropdown(dropdownPagesPerScreenOptions, int(mode), color.Black, true, func(i int) {
		onPagesChanged(PageDisplayMode(i))
	})
	t.settingsBtn = newSettingsButton(onSettings)

	right := container.NewHBox(t.pagesDropdown, t.settingsBtn)
	bar := container.NewBorder(nil, nil, nil, right)
	mutedBar := container.NewThemeOverride(bar, overlayBarColors{theme.DefaultTheme()})
	padded := container.New(layout.NewCustomPaddedLayout(progressBarPadding, progressBarPadding, progressBarPadding, progressBarPadding), mutedBar)

	bg := canvas.NewRectangle(color.Black)
	t.content = container.NewStack(bg, padded)

	t.ExtendBaseWidget(t)
	return t
}

func (t *topBar) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(t.content)
}
