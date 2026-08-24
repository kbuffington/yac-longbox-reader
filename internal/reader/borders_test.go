package reader

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

// solidImage returns an NRGBA image of size w×h filled with bg, with
// each rectangle in rects painted its given color -- used to build
// synthetic pages with a known, hand-computed content box for
// cropToContent's tests.
func solidImage(w, h int, bg color.NRGBA, rects map[image.Rectangle]color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	for r, c := range rects {
		draw.Draw(img, r, &image.Uniform{c}, image.Point{}, draw.Src)
	}
	return img
}

var (
	testWhite = color.NRGBA{255, 255, 255, 255}
	testBlack = color.NRGBA{0, 0, 0, 255}
	testRed   = color.NRGBA{255, 0, 0, 255}
)

func TestCropToContent_UniformBorder_CropsToContentPlusPadding(t *testing.T) {
	img := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(10, 12, 30, 28): testBlack,
	})

	got := cropToContent(img, false)

	want := image.Rect(5, 7, 35, 33) // content (10,12)-(30,28) padded by 5, within bounds
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v", got.Bounds(), want)
	}
}

func TestCropToContent_BlackBorder_DetectsNonWhiteBackground(t *testing.T) {
	img := solidImage(40, 40, testBlack, map[image.Rectangle]color.NRGBA{
		image.Rect(15, 15, 25, 25): testWhite,
	})

	got := cropToContent(img, false)

	want := image.Rect(10, 10, 30, 30) // content (15,15)-(25,25) padded by 5
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v (color-agnostic detection, not white-only)", got.Bounds(), want)
	}
}

// TestCropToContent_AsymmetricBorder_TopEdgeToEdge covers two cases at
// once: content touching one edge directly (no crop on that side) and a
// border present on the other three -- content is a black rect flush
// against the top edge (y starts at 0) but inset from every other edge.
func TestCropToContent_AsymmetricBorder_TopEdgeToEdge(t *testing.T) {
	img := solidImage(30, 30, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(8, 0, 22, 20): testBlack,
	})

	got := cropToContent(img, false)

	// content = (8,0)-(22,20) itself (matches the black rect exactly);
	// padding by 5 on top would go to y=-5, clamped back to 0 -- top
	// stays uncropped, the other three sides get the full 5px pad.
	want := image.Rect(3, 0, 27, 25)
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v", got.Bounds(), want)
	}
}

// TestCropToContent_EdgeToEdgeOnAllSides_ReturnsUnchanged covers a page
// with no border at all: content (black) fills everything except four
// 8x8 corner squares (left white so sampleBackgroundColor still reads a
// clean "white" reference), so every edge's very first row/column
// already fails the border test -- distinct from the blank-page case
// below (that one hits the "top >= bottom" safety net because the
// *background* sample itself IS the content; this one hits the
// "nothing to trim" safety net because content is genuinely detected on
// every side simultaneously).
func TestCropToContent_EdgeToEdgeOnAllSides_ReturnsUnchanged(t *testing.T) {
	img := solidImage(30, 30, testBlack, map[image.Rectangle]color.NRGBA{
		image.Rect(0, 0, 8, 8):     testWhite,
		image.Rect(22, 0, 30, 8):   testWhite,
		image.Rect(0, 22, 8, 30):   testWhite,
		image.Rect(22, 22, 30, 30): testWhite,
	})

	got := cropToContent(img, false)

	if got != image.Image(img) {
		t.Error("cropToContent() cropped a page with content touching every edge, want it left unchanged")
	}
}

func TestCropToContent_BlankPage_ReturnsUnchanged(t *testing.T) {
	img := solidImage(20, 20, testWhite, nil)

	got := cropToContent(img, false)

	if got != image.Image(img) {
		t.Error("cropToContent() returned a different image for a blank page, want the original unchanged")
	}
}

func TestCropToContent_ScanNoiseInBorder_StillCrops(t *testing.T) {
	img := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(10, 12, 30, 28): testBlack,
		image.Rect(2, 2, 3, 3):     testBlack, // a single stray dark pixel in the margin
	})

	got := cropToContent(img, false)

	want := image.Rect(5, 7, 35, 33) // same box as the clean uniform-border case
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v (a single stray pixel should not prevent the crop)", got.Bounds(), want)
	}
}

func TestCropToContent_TinyImage_PaddingClampsToBounds(t *testing.T) {
	img := solidImage(10, 10, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(4, 4, 6, 6): testBlack,
	})

	got := cropToContent(img, false)

	want := image.Rect(0, 0, 10, 10) // content (4,4)-(6,6) padded by 5 would overshoot on every side
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v", got.Bounds(), want)
	}
}

// TestCropToContent_DisagreeingCorners_FailsSafeToNoCrop exercises the
// fail-safe: one corner sample disagreeing with the other three skews
// the single blended background reference enough that it no longer
// closely matches the real (white) margin anywhere, so every edge scan
// reads as "content already at the edge" and no crop happens at all --
// the deliberate "crop less, never risk cutting into art" direction
// described in the design doc, taken to its extreme here.
func TestCropToContent_DisagreeingCorners_FailsSafeToNoCrop(t *testing.T) {
	img := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(0, 0, 8, 8):     testRed,   // one corner sample disagrees with the other three
		image.Rect(15, 15, 25, 25): testBlack, // real content, well clear of every edge
	})

	got := cropToContent(img, false)

	if got != image.Image(img) {
		t.Error("cropToContent() cropped an image with disagreeing corners, want it left unchanged")
	}
}

// nonSubImageImage wraps an image.Image without exposing SubImage, even
// though the underlying type would otherwise support it -- exercises
// cropToContent's fallback for a hypothetical decoder output type that
// doesn't implement SubImage. Embedding the image.Image interface
// (rather than the concrete *image.NRGBA) means only image.Image's own
// three methods (ColorModel/Bounds/At) are promoted -- SubImage is not
// part of that interface, so it's deliberately NOT promoted here.
type nonSubImageImage struct {
	image.Image
}

func TestCropToContent_TypeWithoutSubImage_ReturnsUnchanged(t *testing.T) {
	inner := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(10, 12, 30, 28): testBlack,
	})
	img := nonSubImageImage{inner}

	got := cropToContent(img, false)

	if got != image.Image(img) {
		t.Error("cropToContent() should return the original image unchanged when its type doesn't implement SubImage")
	}
}

func TestCropToContent_Nil_ReturnsNil(t *testing.T) {
	if got := cropToContent(nil, false); got != nil {
		t.Errorf("cropToContent(nil, false) = %v, want nil", got)
	}
}

// TestCropToContent_Crop_ProducesTightlyPackedStride reproduces a real
// rendering bug found against an actual comic page: cropToContent used
// to return a bare SubImage view, which shares the original (wider)
// image's Stride while only narrowing Rect -- correct per the
// image.Image contract, but Fyne's GL texture upload path for
// *image.RGBA (the concrete type PNG/JPEG decoding into RGB produces,
// and the path this app hits because it sets ImageScaleFastest -- see
// newReaderPageImage) passes Pix straight to TexImage2D using Rect's
// width as the row length and ignores Stride entirely. Once Stride no
// longer matches Rect.Dx()*4 -- any crop that narrows width, i.e. most
// of them, since real scans rarely have a symmetric left/right-only
// margin -- every texture row after the first gets read starting at the
// wrong offset, producing a diagonal tearing artifact on screen.
func TestCropToContent_Crop_ProducesTightlyPackedStride(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	draw.Draw(img, img.Bounds(), &image.Uniform{testWhite}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(10, 12, 30, 28), &image.Uniform{testBlack}, image.Point{}, draw.Src)

	got := cropToContent(img, false)

	rgba, ok := got.(*image.RGBA)
	if !ok {
		t.Fatalf("cropToContent() concrete type = %T, want *image.RGBA", got)
	}
	if rgba.Bounds().Dx() == img.Bounds().Dx() {
		t.Fatal("test setup error: crop did not narrow the width, so this test wouldn't catch the bug")
	}
	if wantStride := rgba.Bounds().Dx() * 4; rgba.Stride != wantStride {
		t.Errorf("cropToContent() Stride = %d, want %d (tightly packed) -- a mismatched Stride reads as diagonal tearing when Fyne uploads it as a GL texture with ImageScaleFastest", rgba.Stride, wantStride)
	}
}

// testBorderlineGrayPixel is a color distance of 18 from white on every
// channel -- inside Standard's tolerance (24) so Standard still treats
// it as background, but outside Sensitive's tolerance (12) so Sensitive
// does not. Used by the two tests below to demonstrate the concrete
// difference between the two presets.
var testBorderlineGrayPixel = color.NRGBA{237, 237, 237, 255}

// TestCropToContent_Sensitive_RequiresStricterMatch_CropsLess is the
// core sensitivity-difference test: the same image, cropped under both
// presets. A single borderline-gray pixel sits in row 5 of an otherwise
// clean white margin (well above the real content, which starts at row
// 12) -- Standard's looser tolerance still counts that pixel as
// background, so row 5 stays classified as border and scanning
// continues down to the real content (top=12, matching the plain
// uniform-border case exactly). Sensitive's tighter tolerance rejects
// that one pixel, dropping row 5's match fraction to 39/40 = 97.5%,
// below Sensitive's 99.5% threshold -- so Sensitive stops right there
// (top=5), leaving that whole edge uncropped instead of risking a false
// crop into what might be content-adjacent noise.
func TestCropToContent_Sensitive_RequiresStricterMatch_CropsLess(t *testing.T) {
	img := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(10, 12, 30, 28): testBlack,
		image.Rect(15, 5, 16, 6):   testBorderlineGrayPixel,
	})

	standard := cropToContent(img, false)
	sensitive := cropToContent(img, true)

	wantStandard := image.Rect(5, 7, 35, 33) // unaffected -- same as the clean uniform-border case
	if standard.Bounds() != wantStandard {
		t.Errorf("cropToContent(img, false).Bounds() = %v, want %v", standard.Bounds(), wantStandard)
	}

	wantSensitive := image.Rect(5, 0, 35, 33) // top stops at row 5, not row 12
	if sensitive.Bounds() != wantSensitive {
		t.Errorf("cropToContent(img, true).Bounds() = %v, want %v (sensitive should crop less)", sensitive.Bounds(), wantSensitive)
	}
}

// TestCropToContent_Sensitive_CleanBorder_CropsSameAsStandard confirms
// Sensitive isn't "never crop" -- on a genuinely clean, uniform border
// (no borderline noise anywhere), it produces the identical result as
// Standard.
func TestCropToContent_Sensitive_CleanBorder_CropsSameAsStandard(t *testing.T) {
	img := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(10, 12, 30, 28): testBlack,
	})

	got := cropToContent(img, true)

	want := image.Rect(5, 7, 35, 33)
	if got.Bounds() != want {
		t.Errorf("cropToContent(img, true).Bounds() = %v, want %v (clean border should crop identically to standard)", got.Bounds(), want)
	}
}
