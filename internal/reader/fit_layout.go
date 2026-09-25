package reader

import (
	"image"
	"time"

	"fyne.io/fyne/v2"
)

// FitMode selects how paged (non-continuous) reading scales a spread.
// Persisted via internal/config.Config.ReaderFitMode; order matches the
// top bar's fit dropdown. See
// docs/superpowers/specs/2026-09-24-reader-fit-mode-design.md.
type FitMode int

const (
	FitHeight FitMode = iota
	FitWidth
	FitBoth
)

// fitKeyStep is a key-driven pan's step, as a fraction of the viewport
// along the overflow axis; fitScrollDuration is its ease-in-out time.
// Wheel pans use continuousLineStep, unanimated.
const (
	fitKeyStep        float32 = 0.66
	fitScrollDuration         = 333 * time.Millisecond
)

type fitRect struct {
	pos  fyne.Position
	size fyne.Size
}

// fitResult is a spread's slot rects in content coordinates.
type fitResult struct {
	left, right fitRect
	seamX       float32
	content     fyne.Size
}

// fitSpread lays out one or two slots at viewport height (FitHeight) or
// width (FitWidth, each slot half the width when two). Content never
// shrinks below the viewport; smaller content is centered. Nil dims fall
// back to the slot box. Not used for FitBoth.
func fitSpread(fit FitMode, view fyne.Size, left, right image.Image, two bool) fitResult {
	if fit == FitWidth {
		w := view.Width
		if two {
			w /= 2
		}
		lh := naturalHeightAtWidth(left, w, view.Height)
		var rh float32
		if two {
			rh = naturalHeightAtWidth(right, w, view.Height)
		}
		ch := max(lh, rh, view.Height)
		return fitResult{
			left:    fitRect{fyne.NewPos(0, (ch-lh)/2), fyne.NewSize(w, lh)},
			right:   fitRect{fyne.NewPos(w, (ch-rh)/2), fyne.NewSize(w, rh)},
			seamX:   w,
			content: fyne.NewSize(view.Width, ch),
		}
	}

	h := view.Height
	box := view.Width
	if two {
		box /= 2
	}
	lw := naturalWidthAtHeight(left, h, box)
	var rw float32
	if two {
		rw = naturalWidthAtHeight(right, h, box)
	}
	cw := max(lw+rw, view.Width)
	pad := (cw - lw - rw) / 2
	return fitResult{
		left:    fitRect{fyne.NewPos(pad, 0), fyne.NewSize(lw, h)},
		right:   fitRect{fyne.NewPos(pad+lw, 0), fyne.NewSize(rw, h)},
		seamX:   pad + lw,
		content: fyne.NewSize(cw, h),
	}
}

// naturalHeightAtWidth mirrors naturalWidthAtHeight for the other axis.
func naturalHeightAtWidth(img image.Image, boxWidth, fallback float32) float32 {
	if img == nil {
		return fallback
	}
	b := img.Bounds()
	imgW, imgH := float32(b.Dx()), float32(b.Dy())
	if imgW <= 0 || imgH <= 0 {
		return fallback
	}
	return imgH * (boxWidth / imgW)
}

// fitAxis reports which axis a fit mode can overflow on.
func fitAxis(fit FitMode) (horizontal, vertical bool) {
	switch fit {
	case FitHeight:
		return true, false
	case FitWidth:
		return false, true
	}
	return false, false
}
