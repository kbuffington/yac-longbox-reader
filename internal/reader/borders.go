// Package reader's border-detection feature (the "Detect page borders"
// Reading Settings option -- see readingsettings.go/view.go) crops a
// decoded page image down to its actual artwork, trimming a uniform-
// colored margin plus a small fixed padding. See
// docs/superpowers/specs/2026-08-11-reader-detect-page-borders-design.md
// for the full design.
package reader

import "image"

// borderPadding is the fixed number of pixels of margin left around a
// page's detected content box after cropping -- not user-configurable
// (kept simple per design), tunable by changing this constant if real
// scans ever show it needs adjusting.
const borderPadding = 5

// borderColorTolerance is the maximum per-channel (R, G, B) difference,
// out of 255, for a pixel to still count as matching the page's
// detected background color -- tuned for typical JPEG scan noise
// around a solid margin.
const borderColorTolerance = 24

// borderRowFractionThreshold is the fraction of a row's (or column's)
// pixels that must match the background color for that row/column to
// still count as border -- less than 1.0 so a handful of scan-noise/
// dust pixels don't prevent a crop.
const borderRowFractionThreshold = 0.97

// cornerSampleSize is the side length, in pixels, of the square patch
// sampled at each of a page's 4 corners to estimate its background
// color -- clamped down for images smaller than this.
const cornerSampleSize = 8

// cropToContent returns img cropped to its detected content box (the
// smallest rectangle enclosing everything that isn't the page's own
// background margin), padded by borderPadding pixels on all sides and
// clamped to img's own bounds. nil-safe. Returns img unchanged (not a
// copy) if no border is detected on any edge, if the detected box is
// degenerate (e.g. a blank/solid page), or if img's concrete type
// doesn't support SubImage.
func cropToContent(img image.Image) image.Image {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	if b.Empty() {
		return img
	}

	bg := sampleBackgroundColor(img, b)

	top := scanTop(img, b, bg)
	bottom := scanBottom(img, b, bg)
	left := scanLeft(img, b, bg)
	right := scanRight(img, b, bg)
	if top >= bottom || left >= right {
		return img // whole page reads as background
	}

	content := image.Rect(left, top, right, bottom)
	padded := image.Rect(
		content.Min.X-borderPadding, content.Min.Y-borderPadding,
		content.Max.X+borderPadding, content.Max.Y+borderPadding,
	).Intersect(b)
	if padded == b {
		return img
	}

	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return img
	}
	return sub.SubImage(padded)
}

// rgb is a plain 8-bit-per-channel color used for background-matching
// math -- deliberately not color.Color, since every comparison here
// wants integer arithmetic on already-8-bit values, not color.Color's
// 16-bit premultiplied-alpha model.
type rgb struct{ r, g, b int }

// sampleBackgroundColor estimates a page's background color by
// averaging a small square patch at each of its 4 corners, then
// averaging those 4 corner averages into one reference color. A single
// blended reference (rather than a separate one per edge) is
// deliberate: if the corners disagree, the blended color is less
// likely to closely match any single real edge, so that edge ends up
// under-cropped rather than risking a cut into actual art -- see the
// design doc's fail-safe note.
func sampleBackgroundColor(img image.Image, b image.Rectangle) rgb {
	n := cornerSampleSize
	if w := b.Dx(); w < n {
		n = w
	}
	if h := b.Dy(); h < n {
		n = h
	}

	corners := [4]image.Rectangle{
		image.Rect(b.Min.X, b.Min.Y, b.Min.X+n, b.Min.Y+n),
		image.Rect(b.Max.X-n, b.Min.Y, b.Max.X, b.Min.Y+n),
		image.Rect(b.Min.X, b.Max.Y-n, b.Min.X+n, b.Max.Y),
		image.Rect(b.Max.X-n, b.Max.Y-n, b.Max.X, b.Max.Y),
	}

	var sumR, sumG, sumB, count int
	for _, c := range corners {
		for y := c.Min.Y; y < c.Max.Y; y++ {
			for x := c.Min.X; x < c.Max.X; x++ {
				r, g, bl, _ := img.At(x, y).RGBA()
				sumR += int(r >> 8)
				sumG += int(g >> 8)
				sumB += int(bl >> 8)
				count++
			}
		}
	}
	if count == 0 {
		return rgb{}
	}
	return rgb{sumR / count, sumG / count, sumB / count}
}

// matches reports whether the pixel at (x, y) in img is within
// borderColorTolerance of bg on every channel.
func (bg rgb) matches(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return absDiff(int(r>>8), bg.r) <= borderColorTolerance &&
		absDiff(int(g>>8), bg.g) <= borderColorTolerance &&
		absDiff(int(b>>8), bg.b) <= borderColorTolerance
}

func absDiff(a, b int) int {
	if a > b {
		return a - b
	}
	return b - a
}

// rowIsBorder reports whether row y (within b) still counts as border:
// at least borderRowFractionThreshold of its pixels match bg.
func rowIsBorder(img image.Image, b image.Rectangle, bg rgb, y int) bool {
	matchCount := 0
	for x := b.Min.X; x < b.Max.X; x++ {
		if bg.matches(img, x, y) {
			matchCount++
		}
	}
	return float64(matchCount)/float64(b.Dx()) >= borderRowFractionThreshold
}

// colIsBorder is rowIsBorder's column counterpart.
func colIsBorder(img image.Image, b image.Rectangle, bg rgb, x int) bool {
	matchCount := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		if bg.matches(img, x, y) {
			matchCount++
		}
	}
	return float64(matchCount)/float64(b.Dy()) >= borderRowFractionThreshold
}

// scanTop returns the content rectangle's Min.Y: the first row,
// scanning downward from b.Min.Y, that is not border (image.Rectangle's
// Min is inclusive, so no adjustment is needed). Returns b.Max.Y if
// every row is border.
func scanTop(img image.Image, b image.Rectangle, bg rgb) int {
	for y := b.Min.Y; y < b.Max.Y; y++ {
		if !rowIsBorder(img, b, bg, y) {
			return y
		}
	}
	return b.Max.Y
}

// scanBottom returns the content rectangle's Max.Y: the first non-
// border row's index, scanning upward from b.Max.Y-1, plus one, since
// image.Rectangle's Max is exclusive. Returns b.Min.Y if every row is
// border.
func scanBottom(img image.Image, b image.Rectangle, bg rgb) int {
	for y := b.Max.Y - 1; y >= b.Min.Y; y-- {
		if !rowIsBorder(img, b, bg, y) {
			return y + 1
		}
	}
	return b.Min.Y
}

// scanLeft is scanTop's column counterpart (Min.X).
func scanLeft(img image.Image, b image.Rectangle, bg rgb) int {
	for x := b.Min.X; x < b.Max.X; x++ {
		if !colIsBorder(img, b, bg, x) {
			return x
		}
	}
	return b.Max.X
}

// scanRight is scanBottom's column counterpart (Max.X).
func scanRight(img image.Image, b image.Rectangle, bg rgb) int {
	for x := b.Max.X - 1; x >= b.Min.X; x-- {
		if !colIsBorder(img, b, bg, x) {
			return x + 1
		}
	}
	return b.Min.X
}
