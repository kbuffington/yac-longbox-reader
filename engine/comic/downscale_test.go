package comic

import (
	"image"
	"testing"
)

func TestDownscaleToFit(t *testing.T) {
	tests := []struct {
		name       string
		w, h       int
		maxW, maxH int
		wantW      int
		wantH      int
		wantSame   bool // true: must return the original image unchanged (same underlying object, never upscaled)
	}{
		{name: "already fits both dimensions, returned unchanged", w: 100, h: 80, maxW: 200, maxH: 200, wantSame: true},
		{name: "width-bound", w: 1000, h: 100, maxW: 200, maxH: 200, wantW: 200, wantH: 20},
		{name: "height-bound", w: 100, h: 1000, maxW: 200, maxH: 200, wantW: 20, wantH: 200},
		{name: "both dimensions exceeded together, scaled by the same factor", w: 800, h: 600, maxW: 400, maxH: 300, wantW: 400, wantH: 300},
		{name: "degenerate result clamps to 1x1 instead of collapsing to 0 on one axis", w: 10000, h: 1, maxW: 1, maxH: 1, wantW: 1, wantH: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := image.NewRGBA(image.Rect(0, 0, tt.w, tt.h))
			got := downscaleToFit(src, tt.maxW, tt.maxH)
			if tt.wantSame {
				if got != image.Image(src) {
					t.Errorf("downscaleToFit() returned a different image for one already within bounds, want the original unchanged")
				}
				return
			}
			b := got.Bounds()
			if b.Dx() != tt.wantW || b.Dy() != tt.wantH {
				t.Errorf("downscaleToFit() bounds = %v, want %dx%d", b, tt.wantW, tt.wantH)
			}
		})
	}
}

// TestDownscaleToFit_ScaledResult_StaysRGBA confirms downscaleToFit does
// NOT also convert to YCbCr the way internal/library/coverloader.go's
// scaleToFit does -- deliberate, since comic pages can be lossless-PNG-
// sourced (not just JPEG-sourced), where forcing 4:2:0 chroma
// subsampling would be a real quality cost rather than free. See the
// design doc's Non-goals for the full rationale; this test just locks
// in that the omission doesn't silently regress back to matching
// coverloader.go's behavior.
func TestDownscaleToFit_ScaledResult_StaysRGBA(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 800, 600))
	got := downscaleToFit(src, 400, 300)
	if _, ok := got.(*image.RGBA); !ok {
		t.Errorf("downscaleToFit() returned %T, want *image.RGBA (no YCbCr conversion)", got)
	}
}
