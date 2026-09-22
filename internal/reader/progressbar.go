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

// neighborCoverSidePadding/neighborCoverBottomPadding space a
// prevCover/nextCover out from progressBar's own left/right/bottom
// edges. No top padding: they're deliberately meant to
// overflow past the bar's own top edge (see progressBarLayout).
const (
	neighborCoverSidePadding   float32 = 12
	neighborCoverBottomPadding float32 = 12
)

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
// thin divider line, with prevCover/nextCover -- small cover thumbnails
// of the comics those buttons would skip to -- further out still,
// overflowing past the bar's own top edge (see progressBarLayout). total
// is fixed for the lifetime of one progressBar (a comic's page count
// doesn't change while it's open), so it's set once at construction
// rather than through SetCurrentPage.
type progressBar struct {
	widget.BaseWidget
	slider       *seekSlider
	currentLabel *widget.Label
	totalLabel   *widget.Label
	prevBtn      *skipButton
	nextBtn      *skipButton
	prevCover    *neighborCover
	nextCover    *neighborCover
	bar          fyne.CanvasObject
	bg           *canvas.Rectangle
	onSeek       func(page int)
	content      fyne.CanvasObject
	// rightToLeft is manga mode: see SetRightToLeft.
	rightToLeft bool
}

// progressBarOptions groups newProgressBar's construction-time
// configuration.
type progressBarOptions struct {
	// Total is the comic's page count.
	Total int
	// HasPrevious/HasNext seed prevBtn/nextBtn's initial enabled state
	// -- whether another comic exists before/after this one in the
	// folder it was opened from. OnSkipPrevious/OnSkipNext are their tap
	// handlers.
	HasPrevious    bool
	HasNext        bool
	OnSkipPrevious func()
	OnSkipNext     func()
	// PrevCoverPath/NextCoverPath are the neighboring comics' cover
	// image file paths, if any (empty hides that cover entirely -- see
	// neighborCover).
	PrevCoverPath string
	NextCoverPath string
	// OnSeek is called with the target 0-based page index once a drag
	// or tap on the slider completes (seekSlider.OnSeek) -- not on
	// every intermediate position during a drag, which would spam a
	// page-decode request per pixel of mouse movement.
	OnSeek func(page int)
	// Dispatch marshals prevCover/nextCover's background cover decode
	// back onto the UI goroutine -- fyne.Do in production, a channel-
	// based hand-off in tests, same shape as coverPanel's own dispatch
	// parameter.
	Dispatch func(func())
}

// newProgressBar builds a progressBar. See progressBarOptions' own
// field comments for what each configures.
func newProgressBar(opts progressBarOptions) *progressBar {
	p := &progressBar{onSeek: opts.OnSeek}

	p.slider = newSeekSlider(0, opts.Total-1, func(v int) {
		p.onSeek(v)
	})

	p.currentLabel = widget.NewLabel("")
	p.totalLabel = widget.NewLabel(fmt.Sprintf("%d", opts.Total))

	p.prevBtn = newSkipButton(theme.MediaSkipPreviousIcon(), opts.HasPrevious, opts.OnSkipPrevious)
	p.nextBtn = newSkipButton(theme.MediaSkipNextIcon(), opts.HasNext, opts.OnSkipNext)
	p.prevCover = newNeighborCover(opts.PrevCoverPath, opts.Dispatch)
	p.prevCover.onTap = opts.OnSkipPrevious
	p.nextCover = newNeighborCover(opts.NextCoverPath, opts.Dispatch)
	p.nextCover.onTap = opts.OnSkipNext

	p.bg = canvas.NewRectangle(progressBarRed)
	p.content = container.New(progressBarLayout{})
	p.arrange()

	p.ExtendBaseWidget(p)
	return p
}

// arrange (re)builds the bar's containers for the current direction.
// Right-to-left puts next/total/nextCover on the left and
// prev/current/prevCover on the right.
func (p *progressBar) arrange() {
	startLabel, endLabel := fyne.CanvasObject(p.currentLabel), fyne.CanvasObject(p.totalLabel)
	startBtn, endBtn := fyne.CanvasObject(p.prevBtn), fyne.CanvasObject(p.nextBtn)
	startCover, endCover := fyne.CanvasObject(p.prevCover), fyne.CanvasObject(p.nextCover)
	if p.rightToLeft {
		startLabel, endLabel = endLabel, startLabel
		startBtn, endBtn = endBtn, startBtn
		startCover, endCover = endCover, startCover
	}

	// scrubber gets its own padding (independent of the skip buttons) so
	// that only *it* is inset from the bar's top/bottom edges -- the
	// buttons instead stretch to the bar's full height, so their hover
	// fill covers the whole red bar, not just a padded middle strip.
	scrubber := container.NewBorder(nil, nil, startLabel, endLabel, p.slider)
	mutedScrubber := container.NewThemeOverride(scrubber, overlayBarColors{theme.DefaultTheme()})
	scrubberPadded := container.New(layout.NewCustomPaddedLayout(progressBarPadding, progressBarPadding, progressBarPadding, progressBarPadding), mutedScrubber)

	// CustomPaddedHBoxLayout(0), not NewHBox: HBox's default gap would
	// leave a visible space between a button and its divider.
	left := container.New(layout.NewCustomPaddedHBoxLayout(0), startBtn, newProgressBarDivider())
	right := container.New(layout.NewCustomPaddedHBoxLayout(0), newProgressBarDivider(), endBtn)
	p.bar = container.NewBorder(nil, nil, left, right, scrubberPadded)

	// No Refresh here: laying out during construction would read
	// neighborCover.hasNeighbor while its background decode may be
	// writing it. SetRightToLeft refreshes.
	p.content.(*fyne.Container).Objects = []fyne.CanvasObject{p.bg, p.bar, startCover, endCover}
}

// SetRightToLeft mirrors the bar for manga mode.
func (p *progressBar) SetRightToLeft(rtl bool) {
	if rtl == p.rightToLeft {
		return
	}
	p.rightToLeft = rtl
	p.slider.RightToLeft = rtl
	p.slider.Refresh()
	p.arrange()
	p.content.Refresh()
}

// progressBarCoverReserve is how much horizontal space, at each end of
// the bar, prevCover/nextCover claim for themselves -- bar is inset by
// exactly this much on both sides (see progressBarLayout.Layout) so its
// own content (prevBtn et al) never renders underneath them.
const progressBarCoverReserve = neighborCoverSidePadding + neighborCoverWidth

// progressBarLayout positions progressBar's four pieces manually: bg
// fills the widget's own offered bounds exactly (same as the plain
// container.NewStack(bg, bar) this replaced), but bar is inset by
// progressBarCoverReserve on each side -- unlike bg, which stays full
// width -- to leave room for the covers without either overlapping
// bar's own content. objects[2]/[3] are the left/right covers (prev/next,
// or swapped in right-to-left mode -- see arrange), each fixed at
// neighborCoverWidth x neighborCoverHeight and bottom-anchored
// neighborCoverBottomPadding above bar's own bottom edge, inset
// neighborCoverSidePadding from the left/right edges -- deliberately
// NOT stretched or clipped to the offered height, so they overflow
// upward past the widget's own top edge into the page area behind it.
// Fyne doesn't clip child rendering to a parent's bounds, so this
// overflow renders correctly with no special handling; MinSize
// reports only bar's own size so this doesn't ripple into
// barsSlideLayout's slide-track sizing elsewhere in this package.
type progressBarLayout struct{}

func (progressBarLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) < 2 {
		return fyne.NewSize(0, 0)
	}
	return objects[1].MinSize()
}

func (progressBarLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) < 4 {
		return
	}
	bg, bar, leftCover, rightCover := objects[0], objects[1], objects[2].(*neighborCover), objects[3].(*neighborCover)

	bg.Resize(size)
	bg.Move(fyne.NewPos(0, 0))

	// Reserved independently per side, based on whether that cover
	// actually has a neighbor to show -- not just on whether a cover
	// object exists (there always is one, hasNeighbor or not). A
	// disabled skip button (no neighbor) shouldn't leave dead space
	// behind for a cover that will never appear.
	var leftReserve, rightReserve float32
	if leftCover.hasNeighbor {
		leftReserve = progressBarCoverReserve
	}
	if rightCover.hasNeighbor {
		rightReserve = progressBarCoverReserve
	}

	barWidth := size.Width - leftReserve - rightReserve
	if barWidth < 0 {
		barWidth = 0
	}
	bar.Resize(fyne.NewSize(barWidth, size.Height))
	bar.Move(fyne.NewPos(leftReserve, 0))

	coverSize := fyne.NewSize(neighborCoverWidth, neighborCoverHeight)
	coverY := size.Height - neighborCoverBottomPadding - neighborCoverHeight

	leftCover.Resize(coverSize)
	leftCover.Move(fyne.NewPos(neighborCoverSidePadding, coverY))

	rightCover.Resize(coverSize)
	rightCover.Move(fyne.NewPos(size.Width-neighborCoverSidePadding-neighborCoverWidth, coverY))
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

// SetCoversVisible shows or hides prevCover/nextCover together, called
// from View.showBars/hideBars. Must be applied immediately rather than
// deferred to an animation's completion.
func (p *progressBar) SetCoversVisible(visible bool) {
	p.prevCover.SetBarsVisible(visible)
	p.nextCover.SetBarsVisible(visible)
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
