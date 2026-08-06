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
// option list. Selecting either option only updates this control's own
// label and the persisted preference (see View.setTwoPageMode) --
// actually laying out two pages side by side is tracked separately (see
// the Fyne UI design doc's "Two-page spread reading mode"
// future-extensibility item).
var dropdownPagesPerScreenOptions = []string{"1 page", "2 pages"}

// topBar is the Reader's top-of-screen overlay: a fixed black bar with
// the comic title, a pages-per-screen dropdown, and a settings cog on
// the right (opens the Reading Settings dialog -- see readingsettings.go).
// Like progressBar, it shows together with a semi-transparent page
// overlay on Enter/Return or a center-zone tap, and hides on Escape or
// any tap while shown (see View.showBars/hideBars) -- auto-hide after a
// delay exists but is currently paused (see view.go's
// autoHideBarsEnabled) -- and floats over the page image rather than
// sharing layout space with it, so its own show/hide never resizes the
// image.
//
// The back button is deliberately not part of this bar: it needs to
// stay visible even while topBar is faded out (see backbutton.go), which
// requires it to live in its own overlay layer outside topBar's
// show/hide lifecycle (View wires that layer separately). leftSpacer
// below just reserves the same footprint in topBar's own layout so the
// title label doesn't render underneath where the back button visually
// sits.
type topBar struct {
	widget.BaseWidget
	titleLabel    *widget.Label
	pagesDropdown *dropdown
	settingsBtn   *settingsButton
	content       fyne.CanvasObject
}

// newTopBar builds a topBar showing title, seeded with the
// pages-per-screen dropdown's initial selection (twoPageMode: false =
// "1 page", true = "2 pages") and wired to onPagesChanged/onSettings.
func newTopBar(title string, twoPageMode bool, onSettings func(), onPagesChanged func(twoPage bool)) *topBar {
	t := &topBar{}

	initial := 0
	if twoPageMode {
		initial = 1
	}
	t.pagesDropdown = newDropdown(dropdownPagesPerScreenOptions, initial, color.Black, true, func(i int) {
		onPagesChanged(i == 1)
	})
	t.settingsBtn = newSettingsButton(onSettings)
	t.titleLabel = widget.NewLabel(title)

	leftSpacer := canvas.NewRectangle(color.Transparent)
	leftSpacer.SetMinSize(fyne.NewSize(backButtonSize, backButtonSize))

	right := container.NewHBox(t.pagesDropdown, t.settingsBtn)
	bar := container.NewBorder(nil, nil, leftSpacer, right, t.titleLabel)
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
