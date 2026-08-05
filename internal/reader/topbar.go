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

// topBar is the Reader's top-of-screen overlay: a fixed black bar with
// the comic title and a settings cog on the right (opens the Reading
// Settings dialog -- see readingsettings.go). Like progressBar, it fades
// in when Up is pressed and auto-hides after progressBarHideDelay (see
// View.showBars), and floats over the page image rather than sharing
// layout space with it, so its own show/hide never resizes the image.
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
	titleLabel  *widget.Label
	settingsBtn *settingsButton
	content     fyne.CanvasObject
}

// newTopBar builds a topBar showing title, with onSettings wired to the
// cog.
func newTopBar(title string, onSettings func()) *topBar {
	t := &topBar{}

	t.settingsBtn = newSettingsButton(onSettings)
	t.titleLabel = widget.NewLabel(title)

	leftSpacer := canvas.NewRectangle(color.Transparent)
	leftSpacer.SetMinSize(fyne.NewSize(backButtonSize, backButtonSize))

	bar := container.NewBorder(nil, nil, leftSpacer, t.settingsBtn, t.titleLabel)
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
