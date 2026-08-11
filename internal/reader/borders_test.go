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

	got := cropToContent(img)

	want := image.Rect(5, 7, 35, 33) // content (10,12)-(30,28) padded by 5, within bounds
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v", got.Bounds(), want)
	}
}

func TestCropToContent_BlackBorder_DetectsNonWhiteBackground(t *testing.T) {
	img := solidImage(40, 40, testBlack, map[image.Rectangle]color.NRGBA{
		image.Rect(15, 15, 25, 25): testWhite,
	})

	got := cropToContent(img)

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

	got := cropToContent(img)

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

	got := cropToContent(img)

	if got != image.Image(img) {
		t.Error("cropToContent() cropped a page with content touching every edge, want it left unchanged")
	}
}

func TestCropToContent_BlankPage_ReturnsUnchanged(t *testing.T) {
	img := solidImage(20, 20, testWhite, nil)

	got := cropToContent(img)

	if got != image.Image(img) {
		t.Error("cropToContent() returned a different image for a blank page, want the original unchanged")
	}
}

func TestCropToContent_ScanNoiseInBorder_StillCrops(t *testing.T) {
	img := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(10, 12, 30, 28): testBlack,
		image.Rect(2, 2, 3, 3):     testBlack, // a single stray dark pixel in the margin
	})

	got := cropToContent(img)

	want := image.Rect(5, 7, 35, 33) // same box as the clean uniform-border case
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v (a single stray pixel should not prevent the crop)", got.Bounds(), want)
	}
}

func TestCropToContent_TinyImage_PaddingClampsToBounds(t *testing.T) {
	img := solidImage(10, 10, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(4, 4, 6, 6): testBlack,
	})

	got := cropToContent(img)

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

	got := cropToContent(img)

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

	got := cropToContent(img)

	if got != image.Image(img) {
		t.Error("cropToContent() should return the original image unchanged when its type doesn't implement SubImage")
	}
}

func TestCropToContent_Nil_ReturnsNil(t *testing.T) {
	if got := cropToContent(nil); got != nil {
		t.Errorf("cropToContent(nil) = %v, want nil", got)
	}
}
