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

// progressBarDividerWidth/progressBarDividerHeight/progressBarDividerColor
// are the thin vertical lines separating prevBtn/nextBtn from the
// current/slider/total group
const (
	progressBarDividerWidth  float32 = 1
	progressBarDividerHeight float32 = 32
)

var progressBarDividerColor = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x4d} // white, 30% alpha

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
// page count on the right, flanked at the outer edges by skip-to-
// previous/skip-to-next-comic buttons separated from the scrubber by a
// thin divider line. total is fixed for the lifetime of one progressBar (a
// comic's page count doesn't change while it's open), so it's set once
// at construction rather than through SetCurrentPage.
type progressBar struct {
	widget.BaseWidget
	slider       *seekSlider
	currentLabel *widget.Label
	totalLabel   *widget.Label
	prevBtn      *skipButton
	nextBtn      *skipButton
	onSeek       func(page int)
	content      fyne.CanvasObject
}

// newProgressBar builds a progressBar for a comic with total pages.
// onSeek is called with the target 0-based page index once a drag or tap
// on the slider completes (seekSlider.OnSeek) -- not on every
// intermediate position during a drag, which would spam a page-decode
// request per pixel of mouse movement. hasPrevious/hasNext seed
// prevBtn/nextBtn's initial enabled state -- whether another comic
// exists before/after this one in the folder it was opened from --
// onSkipPrevious/onSkipNext are their tap handlers.
func newProgressBar(total int, hasPrevious, hasNext bool, onSkipPrevious, onSkipNext func(), onSeek func(page int)) *progressBar {
	p := &progressBar{onSeek: onSeek}

	p.slider = newSeekSlider(0, total-1, func(v int) {
		p.onSeek(v)
	})

	p.currentLabel = widget.NewLabel("")
	p.totalLabel = widget.NewLabel(fmt.Sprintf("%d", total))

	p.prevBtn = newSkipButton(theme.MediaSkipPreviousIcon(), hasPrevious, onSkipPrevious)
	p.nextBtn = newSkipButton(theme.MediaSkipNextIcon(), hasNext, onSkipNext)

	// scrubber gets its own padding (independent of prevBtn/nextBtn) so
	// that only *it* is inset from the bar's top/bottom edges -- the
	// buttons instead stretch to the bar's full height, edge to edge,
	// via Border/HBox's normal full-height child stretching, so their
	// hover fill covers the whole red bar's height, not just a padded
	// middle strip.
	scrubber := container.NewBorder(nil, nil, p.currentLabel, p.totalLabel, p.slider)
	mutedScrubber := container.NewThemeOverride(scrubber, overlayBarColors{theme.DefaultTheme()})
	scrubberPadded := container.New(layout.NewCustomPaddedLayout(progressBarPadding, progressBarPadding, progressBarPadding, progressBarPadding), mutedScrubber)

	// CustomPaddedHBoxLayout(0), not NewHBox: HBox's default inter-child
	// theme.Padding() gap would otherwise leave a visible space between
	// the button and its divider and we want it to sit flush.
	left := container.New(layout.NewCustomPaddedHBoxLayout(0), p.prevBtn, newProgressBarDivider())
	right := container.New(layout.NewCustomPaddedHBoxLayout(0), newProgressBarDivider(), p.nextBtn)
	bar := container.NewBorder(nil, nil, left, right, scrubberPadded)

	bg := canvas.NewRectangle(progressBarRed)
	p.content = container.NewStack(bg, bar)

	p.ExtendBaseWidget(p)
	return p
}

// newProgressBarDivider builds one of the thin vertical lines separating
// prevBtn/nextBtn from the scrubber. container.NewCenter, not the bare
// rectangle: the surrounding HBox stretches whatever object it's given
// to the row's full height (same behavior that's wanted for prevBtn/
// nextBtn themselves), so centering a fixed-height rectangle inside a
// container is what keeps the *line* short while the space it occupies
// still stretches.
func newProgressBarDivider() fyne.CanvasObject {
	d := canvas.NewRectangle(progressBarDividerColor)
	d.SetMinSize(fyne.NewSize(progressBarDividerWidth, progressBarDividerHeight))
	return container.NewCenter(d)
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
