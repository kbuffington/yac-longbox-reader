package comic

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"strings"
)

// isAnimatedPageName reports whether name (an archive entry's path) is a
// GIF page -- every .gif page is treated as animated, regardless of
// whether it actually has more than one frame. See
// docs/superpowers/specs/2026-09-15-animated-gif-support-design.md.
func isAnimatedPageName(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".gif")
}

// animatedPageBounds is a placeholder image.Image for a GIF page: its
// Bounds() reflect a cheap header-only read (gif.DecodeConfig, no pixel
// decode), used only by wide-page auto-detect and spread-layout math,
// which read nothing but Bounds(). At/ColorModel must never be called
// for real pixel data -- there is none behind this value.
type animatedPageBounds struct {
	w, h int
}

func (a animatedPageBounds) ColorModel() color.Model { return color.RGBAModel }
func (a animatedPageBounds) Bounds() image.Rectangle { return image.Rect(0, 0, a.w, a.h) }
func (a animatedPageBounds) At(x, y int) color.Color {
	panic("comic: animatedPageBounds.At called -- this placeholder carries no pixel data, see its doc comment")
}

// animatedPagePlaceholder returns page i's bounds-only placeholder,
// reading just the GIF header via image/gif's own gif.DecodeConfig --
// called directly against that package, not the generic
// image.Decode/image.DecodeConfig registry dispatch, which has no GIF
// decoder registered (this codebase blank-imports only image/jpeg and
// image/png -- see session.go's imports).
func (s *Session) animatedPagePlaceholder(i int) (image.Image, error) {
	data, err := s.arc.PageBytes(i)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	cfg, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	return animatedPageBounds{w: cfg.Width, h: cfg.Height}, nil
}

// IsAnimatedPage reports whether page i is a GIF page. Out-of-range i
// returns false rather than panicking, matching this method's role as a
// cheap check callers make before deciding how to fetch a page.
func (s *Session) IsAnimatedPage(i int) bool {
	if i < 0 || i >= s.PageCount() {
		return false
	}
	return isAnimatedPageName(s.arc.Pages()[i].Name)
}

// AnimatedPageBytes returns page i's raw archive bytes, fetched fresh on
// every call -- no caching, no prefetch, by design (see the design doc's
// "no decode/buffer dance" decision: an animated page's frames are never
// retained by the Engine layer). Only ever intended to be called for an
// index where IsAnimatedPage(i) is true; behavior otherwise is not part
// of this method's contract.
func (s *Session) AnimatedPageBytes(i int) ([]byte, error) {
	if i < 0 || i >= s.PageCount() {
		return nil, fmt.Errorf("page index %d out of range (0-%d)", i, s.PageCount()-1)
	}
	data, err := s.arc.PageBytes(i)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	return data, nil
}
