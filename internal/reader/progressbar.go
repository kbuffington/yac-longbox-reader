package reader

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// progressBarRed is a fixed, deliberately non-theme-derived red -- unlike
// noShadowTheme/mutedTheme elsewhere in this codebase, which redirect to
// a color the active theme already defines, this bar is a specific
// "white on red" look the same regardless of light/dark theme. Shared
// between the bar's own background and seekSlider's inner thumb dot, so
// the dot reads as an intentional echo of the bar's color, not a
// coincidence.
var progressBarRed = color.NRGBA{R: 0xc6, G: 0x28, B: 0x28, A: 0xff}

// progressBarPadding is the space between an overlay bar's fixed-color
// background and the content inside it -- shared with topBar, whose
// fixed black background gets the same padding.
const progressBarPadding = 8

// overlayBarColors redirects ColorNameForeground to white, which is
// widget.Label's default text color -- so a bar's text/icon content
// reads clearly against its own fixed-color background (progressBarRed
// for progressBar, black for topBar) instead of whatever the active
// theme's ordinary (dark-on-light or light-on-dark) foreground color is.
// seekSlider itself doesn't consult theme colors at all (it paints fixed
// white/red shapes directly), so this override only ever affects label/
// icon-tinting lookups in practice. Delegates every other lookup
// unchanged, same pattern as noShadowTheme/mutedTheme.
type overlayBarColors struct {
	fyne.Theme
}

func (p overlayBarColors) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == theme.ColorNameForeground {
		return color.White
	}
	return p.Theme.Color(name, variant)
}

// progressBar is the Reader's bottom-of-screen page scrubber: a white
// slider on a red background, current page number on the left, total
// page count on the right. total is fixed for the lifetime of one
// progressBar (a comic's page count doesn't change while it's open), so
// it's set once at construction rather than through SetCurrentPage.
type progressBar struct {
	widget.BaseWidget
	slider       *seekSlider
	currentLabel *widget.Label
	totalLabel   *widget.Label
	onSeek       func(page int)
	content      fyne.CanvasObject
}

// newProgressBar builds a progressBar for a comic with total pages.
// onSeek is called with the target 0-based page index once a drag or tap
// on the slider completes (seekSlider.OnSeek) -- not on every
// intermediate position during a drag, which would spam a page-decode
// request per pixel of mouse movement.
func newProgressBar(total int, onSeek func(page int)) *progressBar {
	p := &progressBar{onSeek: onSeek}

	p.slider = newSeekSlider(0, total-1, func(v int) {
		p.onSeek(v)
	})

	p.currentLabel = widget.NewLabel("")
	p.totalLabel = widget.NewLabel(fmt.Sprintf("%d", total))

	bar := container.NewBorder(nil, nil, p.currentLabel, p.totalLabel, p.slider)
	mutedBar := container.NewThemeOverride(bar, overlayBarColors{theme.DefaultTheme()})
	padded := container.New(layout.NewCustomPaddedLayout(progressBarPadding, progressBarPadding, progressBarPadding, progressBarPadding), mutedBar)

	bg := canvas.NewRectangle(progressBarRed)
	p.content = container.NewStack(bg, padded)

	p.ExtendBaseWidget(p)
	return p
}

func (p *progressBar) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(p.content)
}

// SetCurrentPage updates the displayed current-page number and the
// slider's thumb position for page (0-based) -- without firing onSeek.
// Setting slider.Value directly and calling Refresh (rather than some
// hypothetical "SetValue" that also commits) is what avoids that:
// seekSlider only ever fires OnSeek from Tapped/DragEnd, never from a
// plain field assignment, so this can never loop back into a page seek.
func (p *progressBar) SetCurrentPage(page int) {
	p.slider.Value = page
	p.slider.Refresh()
	p.currentLabel.SetText(fmt.Sprintf("%d", page+1))
}
