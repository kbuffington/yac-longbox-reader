package reader

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"
)

// progressRingDiameter is the ring's fixed outer size in both dimensions.
const progressRingDiameter float32 = 40

// progressRingThickness is the stroke width requested by design -- the
// circle's drawn radius (progressRingRadius) is set so this stroke's
// outer edge lands exactly on progressRingDiameter's boundary.
const progressRingThickness float32 = 6

// progressRingOpacity is the ring stroke's alpha, applied via SVG's
// stroke-opacity attribute (see ringSVG).
const progressRingOpacity float64 = 0.8

// progressRingRadius is the circle's own radius: half the diameter,
// pulled in by half the stroke width so the stroke's outer edge (not its
// centerline) lands on progressRingDiameter's boundary.
const progressRingRadius float32 = progressRingDiameter/2 - progressRingThickness/2

// progressRingBottomInset/progressRingSideInset position the ring
// relative to the window's bottom-right corner (bottom-left in manga
// mode) -- see bottomCornerLayout.
const progressRingBottomInset float32 = 46
const progressRingSideInset float32 = 46

// progressRingPageTextSize is the current-page number's font size while
// the ring circle is also shown alongside it (see progressRing.pageText).
// progressRingPageTextSizeStandalone is used instead whenever the ring
// circle is off (SetShowRing(false)).
const progressRingPageTextSize float32 = 10
const progressRingPageTextSizeStandalone float32 = 13

// ringSegmentsPerFullCircle is the number of straight-line chords used
// to approximate a full 360-degree ring; a partial ring uses
// proportionally fewer, keeping chord length (and so visual smoothness)
// roughly constant regardless of fraction. At this widget's 40px size,
// 128 segments around the full circle is far finer than the eye can
// resolve.
const ringSegmentsPerFullCircle = 128

// progressRingCompressionStart is the real fraction at which
// progressRingDisplayFraction begins compressing the ring's visual
// fill; progressRingCompressionCap is the display fraction it
// approaches but never reaches short of actual completion.
const progressRingCompressionStart = 0.93
const progressRingCompressionCap = 0.96

// ringSVG builds the SVG document (as bytes, ready for
// fyne.NewStaticResource) for a ring that is fraction full (0 <
// fraction <= 1), stroked in ringColor ("white" or "black" -- embedded
// literally, never a theme color) at the given opacity.
//
// Alpha is passed as its own stroke-opacity attribute rather than folded
// into ringColor as rgba(...): the SVG rasterizer Fyne uses
// (fyne-io/oksvg) only parses rgb(), hsl(), #hex, and named colors --
// rgba(...) fails to parse and aborts rendering the whole ring.
//
// The arc is an explicit polyline of points this function computes
// itself (clockwise from 12 o'clock, or counter-clockwise when
// counterClockwise -- manga mode). Fyne renders circles counter-clockwise
// so we took this approach instead.
//
// fraction is run through progressRingDisplayFraction first, not drawn
// as-is: a fully round cap at both ends means a long comic's last handful
// of pages would read as "done" before it actually is, once the
// mathematical endpoint gets close enough to the start for the caps' own
// radius to visually bridge the remaining gap.
func ringSVG(fraction float64, ringColor string, opacity float64, counterClockwise bool) []byte {
	fraction = progressRingDisplayFraction(fraction)
	center := float64(progressRingDiameter) / 2
	radius := float64(progressRingRadius)

	n := int(math.Ceil(fraction * ringSegmentsPerFullCircle))
	if n < 1 {
		n = 1
	}

	dir := 1.0
	if counterClockwise {
		dir = -1
	}

	var d strings.Builder
	for i := 0; i <= n; i++ {
		theta := fraction * 2 * math.Pi * float64(i) / float64(n)
		x := center + dir*radius*math.Sin(theta)
		y := center - radius*math.Cos(theta)
		if i == 0 {
			fmt.Fprintf(&d, "M%g %g", x, y)
		} else {
			fmt.Fprintf(&d, " L%g %g", x, y)
		}
	}

	return []byte(fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" width="%g" height="%g" viewBox="0 0 %g %g">`+
			`<path d="%s" fill="none" stroke="%s" stroke-opacity="%g" stroke-width="%g" `+
			`stroke-linecap="round" stroke-linejoin="round"/></svg>`,
		progressRingDiameter, progressRingDiameter, progressRingDiameter, progressRingDiameter,
		d.String(), ringColor, opacity, progressRingThickness,
	))
}

// progressRingDisplayFraction maps a real progress fraction to what the
// ring actually draws. Below progressRingCompressionStart it's the
// identity. From there up to (but not including) 1.0, the remaining
// real progress is compressed into the much narrower
// [progressRingCompressionStart, progressRingCompressionCap) visual
// range, so the ring always keeps a visible gap at its round end cap
// until the comic is genuinely finished. Exactly at fraction == 1, the
// ring jumps straight to a full closed circle.
func progressRingDisplayFraction(fraction float64) float64 {
	if fraction >= 1 {
		return 1
	}
	if fraction <= progressRingCompressionStart {
		return fraction
	}
	t := (fraction - progressRingCompressionStart) / (1 - progressRingCompressionStart)
	return progressRingCompressionStart + t*(progressRingCompressionCap-progressRingCompressionStart)
}

// progressRing is the Reader's always-visible page-progress indicator: a
// partial ring that fills clockwise (counter-clockwise in manga mode)
// from 12 o'clock as the reader advances through the comic (see
// View.showSpread's SetProgress call).
// Rendered as an SVG-backed canvas.Image -- the same SVG rasterization
// path theme.NavigateBackIcon() already goes through elsewhere in this
// package (see backbutton.go's backArrowIcons).
type progressRing struct {
	widget.BaseWidget
	image    *canvas.Image
	pageText *canvas.Text

	fraction float64 // 0 < fraction <= 1; see SetProgress

	// counterClockwise fills from 12 o'clock leftward -- manga mode.
	counterClockwise bool

	// pageWhite mirrors View.backgroundBlack negated (!backgroundBlack);
	// the ring's actual drawn color is derived as its opposite
	// (backgroundColor(!pageWhite) in spirit -- here, "white"/"black"
	// passed to ringSVG), same as backButton.colors() does for its own
	// icon color. pageText uses the same color.White/color.Black pairing,
	// via layoutPageText/SetPageBackgroundWhite.
	pageWhite bool
}

// newProgressRing builds a progressRing starting with no progress shown
// which is harmless, since View.newView always calls SetProgress before
// the ring is ever actually displayed (see showSpread).
// pageWhite seeds the initial contrast color.
func newProgressRing(pageWhite bool) *progressRing {
	r := &progressRing{
		image:     canvas.NewImageFromResource(nil),
		pageText:  canvas.NewText("", pageTextColor(pageWhite)),
		pageWhite: pageWhite,
	}
	r.image.FillMode = canvas.ImageFillContain
	r.pageText.TextSize = progressRingPageTextSize
	r.refreshImage()
	r.layoutPageText()
	r.ExtendBaseWidget(r)
	return r
}

// refreshImage regenerates the ring's SVG from the widget's current
// fraction/pageWhite and pushes it to the backing canvas.Image.
//
// The resource name is derived from (fraction, ringColor) rather than a
// fixed constant: Fyne's SVG raster cache
// (fyne.io/fyne/v2/internal/cache.GetSvg/SetSvg) keys purely by resource
// Name() + pixel size, not content, so reusing one fixed name across
// every call would make Fyne keep serving back whichever frame it
// rasterized first -- the ring would visually never update on ordinary
// page turns (confirmed against real behavior: it only appeared to
// "update once" after something else, like opening/closing a dialog,
// happened to force a resize-driven cache miss). A name that changes
// whenever the content does forces a real re-rasterization every time.
func (r *progressRing) refreshImage() {
	ringColor := "white"
	if r.pageWhite {
		ringColor = "black"
	}
	name := fmt.Sprintf("progressRing-%s-%.4f-ccw%t", ringColor, r.fraction, r.counterClockwise)
	r.image.Resource = fyne.NewStaticResource(name, ringSVG(r.fraction, ringColor, progressRingOpacity, r.counterClockwise))
	r.image.Refresh()
}

// SetProgress updates the ring's fill fraction (0 < fraction <= 1) --
// called from View.showSpread alongside progressBar.SetCurrentPage, so
// both stay in lockstep.
func (r *progressRing) SetProgress(fraction float64) {
	if fraction == r.fraction {
		return
	}
	r.fraction = fraction
	r.refreshImage()
}

// SetCounterClockwise sets the ring's fill direction (manga mode).
func (r *progressRing) SetCounterClockwise(ccw bool) {
	if ccw == r.counterClockwise {
		return
	}
	r.counterClockwise = ccw
	r.refreshImage()
}

// SetPage updates the page number shown centered inside the ring,
// 1-based (matching progressBar.SetCurrentPage's own page+1 display
// convention) -- called from View.showSpread alongside SetProgress, so
// both stay in lockstep on every page turn.
func (r *progressRing) SetPage(page int) {
	text := fmt.Sprintf("%d", page+1)
	if text == r.pageText.Text {
		return
	}
	r.pageText.Text = text
	r.layoutPageText()
}

// pageTextColor mirrors refreshImage's own ringColor logic: the ring
// (and its centered page number) are drawn in whichever of black/white
// contrasts with the page background, not whichever pageWhite literally
// names.
func pageTextColor(pageWhite bool) color.Color {
	if pageWhite {
		return color.Black
	}
	return color.White
}

// layoutPageText re-centers pageText inside the ring's fixed
// progressRingDiameter x progressRingDiameter box, sized to its own
// current text's natural MinSize -- called whenever that text (or its
// size/style) changes, since resizing to fit new content is not
// something a bare canvas.Refresh() does on its own.
func (r *progressRing) layoutPageText() {
	textSize := r.pageText.MinSize()
	r.pageText.Resize(textSize)
	r.pageText.Move(fyne.NewPos(
		(progressRingDiameter-textSize.Width)/2,
		(progressRingDiameter-textSize.Height)/2,
	))
	r.pageText.Refresh()
}

// SetShowPageNumber shows or hides the page-number text centered inside
// the ring -- the "Always show page number" Reading Setting. Independent
// of SetShowRing: either can be on while the other is off (e.g. the ring
// circle hidden but its page number still shown), since image and
// pageText are each individually Hidden/Shown, and Fyne's canvas painter
// skips drawing a hidden object regardless of whether its (visible)
// parent widget still returns it from Objects(). What both share is the
// progressRing widget's own overall Show()/Hide() -- see
// View.refreshProgressRingVisibility, which shows the widget whenever
// either setting is on (and hides it unconditionally while the reader's
// bars are up, regardless of either setting).
func (r *progressRing) SetShowPageNumber(show bool) {
	if show {
		r.pageText.Show()
	} else {
		r.pageText.Hide()
	}
}

// SetShowRing shows or hides the progress circle itself -- the "Show
// circular progress bar" Reading Setting. See SetShowPageNumber's doc
// comment for how this composes with that independent setting.
//
// Also resizes pageText between progressRingPageTextSize/
// progressRingPageTextSizeStandalone to match: whether the ring is
// currently shown determines the page number's font size regardless of
// pageText's own visibility, so it's already correctly sized if
// SetShowPageNumber(true) is called later, or if the ring is toggled
// back on/off while the page number is already showing.
func (r *progressRing) SetShowRing(show bool) {
	if show {
		r.image.Show()
		r.pageText.TextSize = progressRingPageTextSize
	} else {
		r.image.Hide()
		r.pageText.TextSize = progressRingPageTextSizeStandalone
	}
	r.layoutPageText()
}

// SetPageBackgroundWhite updates the ring's contrast color -- called
// from View.setBackgroundBlack alongside backButton.SetPageBackgroundWhite.
func (r *progressRing) SetPageBackgroundWhite(pageWhite bool) {
	if pageWhite == r.pageWhite {
		return
	}
	r.pageWhite = pageWhite
	r.pageText.Color = pageTextColor(pageWhite)
	r.refreshImage()
	r.layoutPageText()
}

func (r *progressRing) CreateRenderer() fyne.WidgetRenderer {
	return &progressRingRenderer{ring: r}
}

// progressRingRenderer is a custom WidgetRenderer (not
// widget.NewSimpleRenderer) so MinSize can report a fixed
// progressRingDiameter x progressRingDiameter footprint regardless of
// the backing canvas.Image's own sizing -- mirrors backButtonRenderer's
// identical reasoning (backbutton.go).
type progressRingRenderer struct {
	ring *progressRing
}

func (rr *progressRingRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{rr.ring.image, rr.ring.pageText}
}

func (rr *progressRingRenderer) MinSize() fyne.Size {
	return fyne.NewSize(progressRingDiameter, progressRingDiameter)
}

func (rr *progressRingRenderer) Layout(size fyne.Size) {
	rr.ring.image.Resize(size)
	rr.ring.image.Move(fyne.NewPos(0, 0))
	rr.ring.layoutPageText()
}

func (rr *progressRingRenderer) Refresh() {
	rr.Layout(rr.ring.Size())
	canvas.Refresh(rr.ring)
}

func (rr *progressRingRenderer) Destroy() {}

// bottomCornerLayout positions its single child at a fixed inset from the
// bottom-right (or, with left, bottom-left) corner of the available
// space, sized to the child's own MinSize -- used to pin progressRing
// near the reader window's bottom corner regardless of window
// size/resize (see View.newView's ringLayer).
type bottomCornerLayout struct {
	bottom, side float32
	left         bool
}

func (l bottomCornerLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) == 0 {
		return fyne.NewSize(0, 0)
	}
	return objects[0].MinSize()
}

func (l bottomCornerLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) == 0 {
		return
	}
	obj := objects[0]
	objSize := obj.MinSize()
	obj.Resize(objSize)
	x := size.Width - l.side - objSize.Width
	if l.left {
		x = l.side
	}
	obj.Move(fyne.NewPos(x, size.Height-l.bottom-objSize.Height))
}
