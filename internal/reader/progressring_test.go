package reader

import (
	"image/color"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
)

var pathDAttrRe = regexp.MustCompile(`d="([^"]+)"`)

// extractPathEndpoint parses ringSVG's generated <path d="M.. L.. L..">
// and returns its final (x, y) point -- the arc's current "leading
// edge" -- so tests can assert on the actual on-screen direction the
// ring fills in, not just numbers that happen to scale with fraction.
// This is deliberately stricter than checking stroke-dasharray/
// stroke-dashoffset math in isolation: a previous version of this
// widget used a <circle> with dasharray/dashoffset, which looked
// correct in a browser preview but filled backwards once actually
// rasterized by Fyne's SVG renderer (github.com/fyne-io/oksvg traces
// <circle>'s implicit path counterclockwise from 3 o'clock -- the
// opposite winding direction browsers use for that same CSS trick).
// Asserting on real endpoint coordinates catches that class of bug;
// asserting on dashoffset's arithmetic alone did not.
func extractPathEndpoint(t *testing.T, svg string) (x, y float64) {
	t.Helper()
	m := pathDAttrRe.FindStringSubmatch(svg)
	if m == nil {
		t.Fatalf("no path d attribute found in %q", svg)
	}
	stripped := strings.NewReplacer("M", " ", "L", " ").Replace(m[1])
	fields := strings.Fields(stripped)
	if len(fields) < 2 {
		t.Fatalf("path d attribute has too few coordinates: %q", m[1])
	}
	x, err := strconv.ParseFloat(fields[len(fields)-2], 64)
	if err != nil {
		t.Fatalf("parse x %q: %v", fields[len(fields)-2], err)
	}
	y, err = strconv.ParseFloat(fields[len(fields)-1], 64)
	if err != nil {
		t.Fatalf("parse y %q: %v", fields[len(fields)-1], err)
	}
	return x, y
}

const ringCenter = float64(progressRingDiameter) / 2

func TestRingSVG_QuarterFraction_EndpointNear3OClock(t *testing.T) {
	svg := string(ringSVG(0.25, "white", progressRingOpacity, false))

	x, y := extractPathEndpoint(t, svg)
	wantX, wantY := ringCenter+float64(progressRingRadius), ringCenter
	if math.Abs(x-wantX) > 0.5 || math.Abs(y-wantY) > 0.5 {
		t.Errorf("endpoint = (%v, %v), want ~(%v, %v) (3 o'clock -- a quarter clockwise from 12)", x, y, wantX, wantY)
	}
}

func TestRingSVG_HalfFraction_EndpointNear6OClock(t *testing.T) {
	svg := string(ringSVG(0.5, "white", progressRingOpacity, false))

	x, y := extractPathEndpoint(t, svg)
	wantX, wantY := ringCenter, ringCenter+float64(progressRingRadius)
	if math.Abs(x-wantX) > 0.5 || math.Abs(y-wantY) > 0.5 {
		t.Errorf("endpoint = (%v, %v), want ~(%v, %v) (6 o'clock -- half clockwise from 12)", x, y, wantX, wantY)
	}
}

func TestRingSVG_FullFraction_EndpointClosesNearStart(t *testing.T) {
	svg := string(ringSVG(1.0, "white", progressRingOpacity, false))

	x, y := extractPathEndpoint(t, svg)
	wantX, wantY := ringCenter, ringCenter-float64(progressRingRadius) // 12 o'clock, same as the start point
	if math.Abs(x-wantX) > 0.5 || math.Abs(y-wantY) > 0.5 {
		t.Errorf("endpoint = (%v, %v), want ~(%v, %v) (closes back at 12 o'clock for a full ring)", x, y, wantX, wantY)
	}
}

// TestProgressRingDisplayFraction_BelowCompressionStart_IsIdentity
// confirms ordinary progress (including the boundary itself) draws at
// its real fraction, unmodified.
func TestProgressRingDisplayFraction_BelowCompressionStart_IsIdentity(t *testing.T) {
	for _, f := range []float64{0, 0.5, progressRingCompressionStart} {
		if got := progressRingDisplayFraction(f); got != f {
			t.Errorf("progressRingDisplayFraction(%v) = %v, want %v (identity)", f, got, f)
		}
	}
}

// TestProgressRingDisplayFraction_NearFull_StaysBelowCap confirms real
// progress arbitrarily close to (but short of) 1.0 still draws below
// progressRingCompressionCap -- the ring always keeps a visible gap
// until the comic is actually finished, however close "actually finished"
// gets.
func TestProgressRingDisplayFraction_NearFull_StaysBelowCap(t *testing.T) {
	for _, f := range []float64{0.96, 0.99, 0.9999, 0.999999} {
		got := progressRingDisplayFraction(f)
		if got < progressRingCompressionStart || got >= progressRingCompressionCap {
			t.Errorf("progressRingDisplayFraction(%v) = %v, want in [%v, %v)", f, got, progressRingCompressionStart, progressRingCompressionCap)
		}
	}
}

// TestProgressRingDisplayFraction_Full_ReturnsFull confirms actual
// completion (unlike anything short of it) draws as a fully closed
// ring, not just close to one.
func TestProgressRingDisplayFraction_Full_ReturnsFull(t *testing.T) {
	if got := progressRingDisplayFraction(1); got != 1 {
		t.Errorf("progressRingDisplayFraction(1) = %v, want 1", got)
	}
}

// TestProgressRingDisplayFraction_CompressionZone_IsMonotonicallyIncreasing
// confirms the ring keeps visibly advancing (never stalls or reverses)
// as real progress climbs through the compressed zone.
func TestProgressRingDisplayFraction_CompressionZone_IsMonotonicallyIncreasing(t *testing.T) {
	fractions := []float64{0.95, 0.96, 0.97, 0.98, 0.99, 0.999}
	prev := progressRingDisplayFraction(fractions[0])
	for _, f := range fractions[1:] {
		got := progressRingDisplayFraction(f)
		if got <= prev {
			t.Errorf("progressRingDisplayFraction(%v) = %v, want > previous value %v", f, got, prev)
		}
		prev = got
	}
}

// TestRingSVG_NearFullFraction_EndpointStaysShortOf12OClock is ringSVG's
// integration-level check for the same gap-preserving behavior: unlike
// TestRingSVG_FullFraction_EndpointClosesNearStart's true fraction=1.0,
// a fraction merely close to 1.0 must not draw all the way back to the
// 12 o'clock start.
func TestRingSVG_NearFullFraction_EndpointStaysShortOf12OClock(t *testing.T) {
	svg := string(ringSVG(0.999, "white", progressRingOpacity, false))

	x, y := extractPathEndpoint(t, svg)
	startX, startY := ringCenter, ringCenter-float64(progressRingRadius)
	if math.Abs(x-startX) < 0.5 && math.Abs(y-startY) < 0.5 {
		t.Errorf("endpoint = (%v, %v), want it visibly short of the 12 o'clock start (%v, %v)", x, y, startX, startY)
	}
}

func TestRingSVG_ColorEmbeddedLiterally(t *testing.T) {
	white := string(ringSVG(0.5, "white", progressRingOpacity, false))
	black := string(ringSVG(0.5, "black", progressRingOpacity, false))

	if !strings.Contains(white, `stroke="white"`) {
		t.Errorf("ringSVG(_, \"white\") = %q, want it to contain stroke=\"white\"", white)
	}
	if !strings.Contains(black, `stroke="black"`) {
		t.Errorf("ringSVG(_, \"black\") = %q, want it to contain stroke=\"black\"", black)
	}
}

func TestRingSVG_OpacityAsSeparateAttribute(t *testing.T) {
	svg := string(ringSVG(0.5, "white", 0.7, false))

	if !strings.Contains(svg, `stroke-opacity="0.7"`) {
		t.Errorf("ringSVG(_, _, 0.7) = %q, want it to contain stroke-opacity=\"0.7\"", svg)
	}
	if strings.Contains(svg, "rgba(") {
		t.Errorf("ringSVG(_, _, 0.7) = %q, must not use rgba() -- oksvg's ParseSVGColor doesn't support it and fails to parse the ring entirely", svg)
	}
}

// imageSVG returns the SVG content currently backing r.image.Resource, as
// a string, for tests to assert against.
func imageSVG(t *testing.T, r *progressRing) string {
	t.Helper()
	if r.image.Resource == nil {
		t.Fatal("progressRing.image.Resource is nil")
	}
	return string(r.image.Resource.Content())
}

func TestNewProgressRing_BlackBackground_UsesWhiteRing(t *testing.T) {
	r := newProgressRing(false)

	if !strings.Contains(imageSVG(t, r), `stroke="white"`) {
		t.Errorf("newProgressRing(false) SVG = %q, want stroke=\"white\" (contrast against a black background)", imageSVG(t, r))
	}
}

func TestNewProgressRing_WhiteBackground_UsesBlackRing(t *testing.T) {
	r := newProgressRing(true)

	if !strings.Contains(imageSVG(t, r), `stroke="black"`) {
		t.Errorf("newProgressRing(true) SVG = %q, want stroke=\"black\" (contrast against a white background)", imageSVG(t, r))
	}
}

func TestProgressRing_SetProgress_UpdatesImageResource(t *testing.T) {
	r := newProgressRing(false)

	r.SetProgress(0.5)

	x, y := extractPathEndpoint(t, imageSVG(t, r))
	wantX, wantY := ringCenter, ringCenter+float64(progressRingRadius) // 6 o'clock
	if math.Abs(x-wantX) > 0.5 || math.Abs(y-wantY) > 0.5 {
		t.Errorf("endpoint after SetProgress(0.5) = (%v, %v), want ~(%v, %v)", x, y, wantX, wantY)
	}
}

// TestProgressRing_SetProgress_UsesUniqueResourceNamePerFraction guards
// against a real bug: Fyne's SVG raster cache
// (fyne.io/fyne/v2/internal/cache.GetSvg/SetSvg) keys purely by resource
// Name() + pixel size, not content. Reusing the same static resource
// name across every SetProgress call meant the *first* rendered frame
// stayed cached and kept being served back verbatim -- the ring visually
// never updated on ordinary page turns, only appearing to refresh after
// something else (e.g. opening/closing a dialog) happened to force a
// resize-driven cache miss. Each distinct (fraction, color) must get its
// own resource name so a real Fyne canvas actually re-rasterizes it.
func TestProgressRing_SetProgress_UsesUniqueResourceNamePerFraction(t *testing.T) {
	r := newProgressRing(false)

	r.SetProgress(0.25)
	name1 := r.image.Resource.Name()

	r.SetProgress(0.75)
	name2 := r.image.Resource.Name()

	if name1 == name2 {
		t.Errorf("resource Name() unchanged (%q) across two different SetProgress values, want distinct names so Fyne's svg cache re-rasterizes", name1)
	}
}

func TestProgressRing_SetPageBackgroundWhite_TogglesRingColor(t *testing.T) {
	r := newProgressRing(false)

	r.SetPageBackgroundWhite(true)

	if !strings.Contains(imageSVG(t, r), `stroke="black"`) {
		t.Errorf("SVG after SetPageBackgroundWhite(true) = %q, want stroke=\"black\"", imageSVG(t, r))
	}
}

func TestNewProgressRing_PageText_StartsAt10pt(t *testing.T) {
	r := newProgressRing(false)

	if r.pageText.TextSize != progressRingPageTextSize {
		t.Errorf("pageText.TextSize = %v, want %v", r.pageText.TextSize, progressRingPageTextSize)
	}
}

func TestProgressRing_SetShowPageNumber_TogglesPageTextVisibility(t *testing.T) {
	r := newProgressRing(false)

	r.SetShowPageNumber(false)
	if r.pageText.Visible() {
		t.Error("pageText.Visible() = true after SetShowPageNumber(false), want false")
	}

	r.SetShowPageNumber(true)
	if !r.pageText.Visible() {
		t.Error("pageText.Visible() = false after SetShowPageNumber(true), want true")
	}
}

func TestProgressRing_SetShowRing_TogglesImageVisibility(t *testing.T) {
	r := newProgressRing(false)

	r.SetShowRing(false)
	if r.image.Visible() {
		t.Error("image.Visible() = true after SetShowRing(false), want false")
	}

	r.SetShowRing(true)
	if !r.image.Visible() {
		t.Error("image.Visible() = false after SetShowRing(true), want true")
	}
}

func TestProgressRing_SetShowRing_ResizesPageTextToMatch(t *testing.T) {
	r := newProgressRing(false)

	r.SetShowRing(false)
	if r.pageText.TextSize != progressRingPageTextSizeStandalone {
		t.Errorf("pageText.TextSize after SetShowRing(false) = %v, want %v (standalone size)", r.pageText.TextSize, progressRingPageTextSizeStandalone)
	}

	r.SetShowRing(true)
	if r.pageText.TextSize != progressRingPageTextSize {
		t.Errorf("pageText.TextSize after SetShowRing(true) = %v, want %v", r.pageText.TextSize, progressRingPageTextSize)
	}
}

// TestProgressRing_SetShowRing_LeavesPageTextVisibilityAlone and
// TestProgressRing_SetShowPageNumber_LeavesImageVisibilityAlone are the
// actual "decoupled" guarantee: each setter only ever touches its own
// object, regardless of the other's current state -- so a caller (see
// View.setShowProgressRing/setShowPageNumber) can turn the ring circle
// off while keeping the page number on, or vice versa.
func TestProgressRing_SetShowRing_LeavesPageTextVisibilityAlone(t *testing.T) {
	r := newProgressRing(false)
	r.SetShowPageNumber(true)

	r.SetShowRing(false)

	if !r.pageText.Visible() {
		t.Error("pageText.Visible() = false after SetShowRing(false), want true (unaffected)")
	}
}

func TestProgressRing_SetShowPageNumber_LeavesImageVisibilityAlone(t *testing.T) {
	r := newProgressRing(false)
	r.SetShowRing(true)

	r.SetShowPageNumber(false)

	if !r.image.Visible() {
		t.Error("image.Visible() = false after SetShowPageNumber(false), want true (unaffected)")
	}
}

func TestProgressRing_SetPage_ShowsOneBasedPageNumber(t *testing.T) {
	r := newProgressRing(false)

	r.SetPage(0) // 0-based page index, same convention as progressBar.SetCurrentPage

	if r.pageText.Text != "1" {
		t.Errorf("pageText.Text after SetPage(0) = %q, want %q (1-based)", r.pageText.Text, "1")
	}
}

func TestProgressRing_SetPage_CentersTextInRing(t *testing.T) {
	r := newProgressRing(false)

	r.SetPage(99) // "100" -- a wider string than "1", to exercise re-centering on width change

	textSize := r.pageText.MinSize()
	wantX := (progressRingDiameter - textSize.Width) / 2
	wantY := (progressRingDiameter - textSize.Height) / 2
	got := r.pageText.Position()
	if got.X != wantX || got.Y != wantY {
		t.Errorf("pageText.Position() after SetPage(99) = %v, want (%v, %v) (centered in the %vx%v ring)", got, wantX, wantY, progressRingDiameter, progressRingDiameter)
	}
}

func TestProgressRing_SetPageBackgroundWhite_TogglesPageTextColor(t *testing.T) {
	r := newProgressRing(false)

	r.SetPageBackgroundWhite(true)

	if r.pageText.Color != color.Black {
		t.Errorf("pageText.Color after SetPageBackgroundWhite(true) = %v, want color.Black (contrast against a white background)", r.pageText.Color)
	}
}

func TestProgressRing_MinSize_Is60x60(t *testing.T) {
	r := newProgressRing(false)

	got := r.MinSize()
	want := fyne.NewSize(progressRingDiameter, progressRingDiameter)
	if got != want {
		t.Errorf("MinSize() = %v, want %v", got, want)
	}
}

// TestBottomCornerLayout_PositionsObjectAtInsetFromCorner covers the
// custom layout that pins progressRing 50px from the bottom and right
// edges of the reader window regardless of its size, per design.
func TestBottomCornerLayout_PositionsObjectAtInsetFromCorner(t *testing.T) {
	r := newProgressRing(false)
	c := container.New(bottomCornerLayout{bottom: 50, side: 50}, r)

	c.Resize(fyne.NewSize(800, 600))

	wantX := float32(800) - 50 - progressRingDiameter
	wantY := float32(600) - 50 - progressRingDiameter
	got := r.Position()
	if got.X != wantX || got.Y != wantY {
		t.Errorf("Position() = %v, want (%v, %v)", got, wantX, wantY)
	}
}

func TestRingSVG_CounterClockwise_QuarterEndpointNear9OClock(t *testing.T) {
	svg := string(ringSVG(0.25, "white", progressRingOpacity, true))

	x, y := extractPathEndpoint(t, svg)
	wantX, wantY := ringCenter-float64(progressRingRadius), ringCenter
	if math.Abs(x-wantX) > 0.5 || math.Abs(y-wantY) > 0.5 {
		t.Errorf("endpoint = (%v, %v), want ~(%v, %v) (9 o'clock -- a quarter counter-clockwise from 12)", x, y, wantX, wantY)
	}
}

func TestProgressRing_SetCounterClockwise_ChangesResource(t *testing.T) {
	r := newProgressRing(false)
	r.SetProgress(0.25)
	cw := r.image.Resource

	r.SetCounterClockwise(true)
	if r.image.Resource.Name() == cw.Name() {
		t.Error("resource name unchanged after SetCounterClockwise(true) -- Fyne's SVG cache would keep serving the clockwise frame")
	}
	if string(r.image.Resource.Content()) == string(cw.Content()) {
		t.Error("SVG content unchanged after SetCounterClockwise(true)")
	}
}

func TestBottomCornerLayout_Left_PositionsObjectAtInsetFromBottomLeft(t *testing.T) {
	r := newProgressRing(false)
	c := container.New(bottomCornerLayout{bottom: 50, side: 50, left: true}, r)

	c.Resize(fyne.NewSize(800, 600))

	wantY := float32(600) - 50 - progressRingDiameter
	if got := r.Position(); got.X != 50 || got.Y != wantY {
		t.Errorf("Position() = %v, want (50, %v)", got, wantY)
	}
}

func TestProgressRing_Track_FollowsShowRing(t *testing.T) {
	r := newProgressRing(false)
	r.SetShowRing(true)
	if !r.track.Visible() {
		t.Error("track hidden with ring shown")
	}
	r.SetShowRing(false)
	if r.track.Visible() {
		t.Error("track visible with ring hidden")
	}
}

func TestProgressRing_PageShadow_OffsetDownLeftUnderWhiteText(t *testing.T) {
	r := newProgressRing(false) // black page -> white text
	r.SetPage(41)
	if !r.pageShadow.Visible() || r.pageShadow.Text != "42" || r.pageShadow.TextSize != r.pageText.TextSize {
		t.Fatalf("shadow = visible %v text %q size %v, want visible \"42\" %v", r.pageShadow.Visible(), r.pageShadow.Text, r.pageShadow.TextSize, r.pageText.TextSize)
	}
	want := r.pageText.Position().Add(fyne.NewPos(-progressRingShadowOffset, progressRingShadowOffset))
	if got := r.pageShadow.Position(); got != want {
		t.Errorf("shadow position = %v, want %v", got, want)
	}
}

func TestProgressRing_PageShadow_HiddenUnderBlackTextOrHiddenNumber(t *testing.T) {
	r := newProgressRing(true) // white page -> black text
	r.SetPage(0)
	if r.pageShadow.Visible() {
		t.Error("shadow visible under black text")
	}
	r.SetPageBackgroundWhite(false)
	if !r.pageShadow.Visible() {
		t.Error("shadow hidden after switching to white text")
	}
	r.SetShowPageNumber(false)
	if r.pageShadow.Visible() {
		t.Error("shadow visible with page number hidden")
	}
}
