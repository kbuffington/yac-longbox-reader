package reader

import (
	"sort"
	"time"
)

// Continuous-scrolling tunables (see continuous.go). Retune by eye.
const (
	continuousPageGap float32 = 0
	// continuousDefaultAspect (width/height) sizes pages until the first
	// one decodes.
	continuousDefaultAspect float32 = 2.0 / 3.0
	// continuousLineStep/continuousPageStep are scroll steps as fractions
	// of window height: wheel notch/Up/Down, and Space/PageUp/PageDown.
	continuousLineStep float32 = 0.15
	continuousPageStep float32 = 0.9
	// continuousWheelNotchDY is one wheel notch's ScrollEvent.DY -- Fyne
	// glfw's non-darwin scrollSpeed.
	continuousWheelNotchDY float32 = 25
	// continuousCapHeightFactor makes the display cap effectively
	// width-only: height = page width times this.
	continuousCapHeightFactor = 4
	continuousScrollDuration  = 120 * time.Millisecond
)

// ContinuousWidth is continuous mode's page width as a share of window
// width. Persisted via internal/config.Config.ReaderContinuousWidth;
// order matches the top bar's width dropdown.
type ContinuousWidth int

const (
	ContinuousWidthHalf ContinuousWidth = iota
	ContinuousWidthTwoThirds
	ContinuousWidthFull
)

// continuousPageWidth is the page width for a w-wide viewport.
func continuousPageWidth(w float32, cw ContinuousWidth) float32 {
	switch cw {
	case ContinuousWidthTwoThirds:
		return w * 0.66
	case ContinuousWidthFull:
		return w
	}
	return w * 0.5
}

// pageStack is continuous mode's vertical page geometry: page i spans
// [tops[i], tops[i]+height(i)), separated by continuousPageGap. A page
// whose aspect is unknown (0) uses fallback, the most recently learned
// aspect.
type pageStack struct {
	aspects  []float32
	fallback float32
	width    float32
	tops     []float32
	total    float32
}

func newPageStack(n int) *pageStack {
	s := &pageStack{aspects: make([]float32, n), fallback: continuousDefaultAspect, tops: make([]float32, n)}
	s.rebuild()
	return s
}

func (s *pageStack) aspect(i int) float32 {
	if a := s.aspects[i]; a > 0 {
		return a
	}
	return s.fallback
}

func (s *pageStack) height(i int) float32 { return s.width / s.aspect(i) }

func (s *pageStack) rebuild() {
	y := float32(0)
	for i := range s.aspects {
		s.tops[i] = y
		y += s.height(i)
		if i < len(s.aspects)-1 {
			y += continuousPageGap
		}
	}
	s.total = y
}

func (s *pageStack) setWidth(w float32) {
	s.width = w
	s.rebuild()
}

// setAspect records page i's real width/height; it also becomes the
// fallback for still-unknown pages.
func (s *pageStack) setAspect(i int, a float32) {
	if a <= 0 {
		return
	}
	s.aspects[i] = a
	s.fallback = a
	s.rebuild()
}

// pageAt returns the page at y; a gap counts as the page below it.
func (s *pageStack) pageAt(y float32) int {
	n := len(s.tops)
	i := sort.Search(n, func(i int) bool { return s.tops[i] > y }) - 1
	if i < 0 {
		return 0
	}
	if y >= s.tops[i]+s.height(i) && i+1 < n {
		return i + 1
	}
	return i
}

func (s *pageStack) maxOffset(viewH float32) float32 {
	return max(0, s.total-viewH)
}

func (s *pageStack) clamp(y, viewH float32) float32 {
	return min(max(y, 0), s.maxOffset(viewH))
}

// currentPage is the page at the viewport top until less than half of
// the viewport, or half of the page, remains of it -- so jumping to a
// page's top always makes it current. Always the last page when scrolled
// to the bottom (so a short last page still marks read), page 0 at the
// top.
func (s *pageStack) currentPage(offset, viewH float32) int {
	if offset >= s.maxOffset(viewH) {
		return len(s.tops) - 1
	}
	if offset <= 0 {
		return 0
	}
	p := s.pageAt(offset)
	h := s.height(p)
	if s.tops[p]+h-offset < min(viewH, h)/2 && p+1 < len(s.tops) {
		return p + 1
	}
	return p
}

// visibleRange returns the first/last pages intersecting
// [offset-margin, offset+viewH+margin].
func (s *pageStack) visibleRange(offset, viewH, margin float32) (first, last int) {
	return s.pageAt(offset - margin), s.pageAt(offset + viewH + margin)
}

// nextTop returns the first page top below offset (or the bottom, past
// the last page), clamped. ok is false if that doesn't move.
func (s *pageStack) nextTop(offset, viewH float32) (target float32, ok bool) {
	i := sort.Search(len(s.tops), func(i int) bool { return s.tops[i] > offset+0.5 })
	target = s.maxOffset(viewH)
	if i < len(s.tops) {
		target = s.clamp(s.tops[i], viewH)
	}
	return target, target > offset+0.5
}

// prevTop returns the last page top above offset (or 0), clamped. ok is
// false if that doesn't move.
func (s *pageStack) prevTop(offset, viewH float32) (target float32, ok bool) {
	i := sort.Search(len(s.tops), func(i int) bool { return s.tops[i] >= offset-0.5 }) - 1
	target = 0
	if i >= 0 {
		target = s.clamp(s.tops[i], viewH)
	}
	return target, target < offset-0.5
}

// stackAnchor pins a scroll position to a page and fraction through it,
// so it survives geometry changes (see continuousArea.reanchor).
type stackAnchor struct {
	page int
	frac float32
}

func (s *pageStack) anchorAt(offset float32) stackAnchor {
	p := s.pageAt(offset)
	var f float32
	if h := s.height(p); h > 0 {
		f = (offset - s.tops[p]) / h
	}
	return stackAnchor{page: p, frac: f}
}

func (s *pageStack) offsetFor(a stackAnchor) float32 {
	return s.tops[a.page] + a.frac*s.height(a.page)
}
