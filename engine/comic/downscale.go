package comic

import (
	"image"
	"math"

	"golang.org/x/image/draw"
)

// downscaleToFit returns img unchanged if it already fits within
// maxW x maxH in both dimensions, or a copy scaled down -- aspect ratio
// preserved, never upscaled -- to fit within that box otherwise. Mirrors
// internal/library/coverloader.go's scaleToFit (same contain-fit math,
// same ApproxBiLinear choice -- that package's own doc comment notes it
// switched from the higher-quality CatmullRom specifically for decode
// speed, and this path has the same background-worker-decoding-many-
// images shape Prefetcher already has). Deliberately does not also
// convert to YCbCr the way coverloader.go's scaleToFit does afterward
// -- that trick assumes JPEG-sourced (already-4:2:0-native) input, but
// comic pages can be lossless-PNG-sourced too, where forcing 4:2:0
// chroma subsampling would be a real (if small) new quality cost rather
// than "free" -- left as a possible follow-up, not applied here.
func downscaleToFit(img image.Image, maxW, maxH int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW && h <= maxH {
		return img
	}

	scale := math.Min(float64(maxW)/float64(w), float64(maxH)/float64(h))
	newW := int(math.Round(float64(w) * scale))
	newH := int(math.Round(float64(h) * scale))
	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}
