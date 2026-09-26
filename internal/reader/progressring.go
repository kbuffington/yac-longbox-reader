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

// progressRingThickness is the ring's stroke width.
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

// progressRingTrackColor/progressRingTrackOpacity draw a full ring behind
// the progress ring (same geometry) so it reads on light page art.
// progressRingShadowColor is the page number's drop shadow, offset by
// progressRingShadowOffset (left, down); shown only under white text.
const (
	progressRingTrackColor   = "#000000"
	progressRingTrackOpacity = 0.4
)

var progressRingShadowColor = color.NRGBA{R: 0x40, G: 0x40, B: 0x40, A: 0x99}

const progressRingShadowOffset float32 = 1

// ringSegmentsPerFullCircle is chords per full circle; partial rings use
// proportionally fewer, keeping smoothness constant. Far finer than
// visible at 40px.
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
// The arc is a computed polyline (clockwise from 12 o'clock;
// counter-clockwise for manga), since Fyne's circles can't be partially
// stroked in a chosen direction.
//
// fraction goes through progressRingDisplayFraction so the round end caps
// don't visually close the ring before the last page.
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

// progressRingDisplayFraction is the identity up to
// progressRingCompressionStart; the rest of real progress (short of 1) is
// squeezed into [Start, Cap), so the ring keeps a visible gap until the
// comic is actually finished. Exactly 1 draws a full circle.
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
	track      *canvas.Image
	image      *canvas.Image
	pageShadow *canvas.Text
	pageText   *canvas.Text

	fraction float64 // 0 < fraction <= 1; see SetProgress

	// counterClockwise fills from 12 o'clock leftward -- manga mode.
	counterClockwise bool

	// pageWhite is !View.backgroundBlack; the ring and page number draw
	// in the opposite color (black on white), like backButton.
	pageWhite bool
}

// newProgressRing starts at zero progress; newView sets it before first
// display. pageWhite seeds the contrast color.
func newProgressRing(pageWhite bool) *progressRing {
	r := &progressRing{
		track: canvas.NewImageFromResource(fyne.NewStaticResource("progressRingTrack.svg",
			ringSVG(1, progressRingTrackColor, progressRingTrackOpacity, false))),
		image:      canvas.NewImageFromResource(nil),
		pageShadow: canvas.NewText("", progressRingShadowColor),
		pageText:   canvas.NewText("", pageTextColor(pageWhite)),
		pageWhite:  pageWhite,
	}
	r.track.FillMode = canvas.ImageFillContain
	r.image.FillMode = canvas.ImageFillContain
	r.pageText.TextSize = progressRingPageTextSize
	r.refreshImage()
	r.layoutPageText()
	r.ExtendBaseWidget(r)
	return r
}

// refreshImage regenerates the ring SVG. The resource name encodes the
// content because Fyne's SVG raster cache keys by Name() + size, not
// content -- a fixed name keeps serving the first frame, so the ring
// never updates on page turns.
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
// called from View.showSpread alongside progressBar.SetCurrentPage.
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

// SetPage updates the centered page number, 1-based like progressBar --
// called from View.showSpread alongside SetProgress.
func (r *progressRing) SetPage(page int) {
	text := fmt.Sprintf("%d", page+1)
	if text == r.pageText.Text {
		return
	}
	r.pageText.Text = text
	r.layoutPageText()
}

// pageTextColor is black/white, contrasting with the page -- same rule as
// refreshImage's ringColor.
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
// something a bare canvas.Refresh() does on its own. Also syncs
// pageShadow to pageText, offset down-left, shown only under white text.
func (r *progressRing) layoutPageText() {
	textSize := r.pageText.MinSize()
	pos := fyne.NewPos(
		(progressRingDiameter-textSize.Width)/2,
		(progressRingDiameter-textSize.Height)/2,
	)
	r.pageText.Resize(textSize)
	r.pageText.Move(pos)
	r.pageText.Refresh()

	r.pageShadow.Text = r.pageText.Text
	r.pageShadow.TextSize = r.pageText.TextSize
	r.pageShadow.Resize(textSize)
	r.pageShadow.Move(pos.Add(fyne.NewPos(-progressRingShadowOffset, progressRingShadowOffset)))
	setVisible(r.pageShadow, r.pageText.Visible() && !r.pageWhite)
	r.pageShadow.Refresh()
}

// SetShowPageNumber shows/hides the page number -- the "Always show page
// number" setting. Independent of SetShowRing (each child hides on its
// own); the widget itself is shown whenever either is on, and hidden while
// the bars are up (see View.showProgressRingWanted).
func (r *progressRing) SetShowPageNumber(show bool) {
	if show {
		r.pageText.Show()
	} else {
		r.pageText.Hide()
	}
	r.layoutPageText()
}

// SetShowRing shows/hides the ring and its track -- the "Show circular
// progress bar" setting. Also switches pageText between the ringed and
// standalone font sizes regardless of pageText's visibility, so it's
// correctly sized whenever it's shown.
func (r *progressRing) SetShowRing(show bool) {
	setVisible(r.track, show)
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
	return []fyne.CanvasObject{rr.ring.track, rr.ring.image, rr.ring.pageShadow, rr.ring.pageText}
}

func (rr *progressRingRenderer) MinSize() fyne.Size {
	return fyne.NewSize(progressRingDiameter, progressRingDiameter)
}

func (rr *progressRingRenderer) Layout(size fyne.Size) {
	rr.ring.track.Resize(size)
	rr.ring.track.Move(fyne.NewPos(0, 0))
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
