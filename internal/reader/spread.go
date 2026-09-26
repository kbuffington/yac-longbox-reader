package reader

import (
	"errors"
	"image"

	"longbox-reader/engine/comic"
)

// PageDisplayMode selects how many pages the reader shows at once, and how
// they're paired -- driven by topBar's pages-per-screen dropdown and
// persisted via internal/config.Config.ReaderPageDisplayMode. Exported so
// cmd/longbox-reader/main.go can pass a value across the package boundary
// without reaching into reader-internal details -- same role
// ReaderBackgroundBlack's plain bool plays for the background-color
// setting, just multi-valued instead of two.
type PageDisplayMode int

const (
	PageDisplaySingle PageDisplayMode = iota
	PageDisplayTwoPage
	PageDisplayTwoPageCover
	// PageDisplayContinuous stacks pages vertically and scrolls them (see
	// continuous.go) -- spreadFor treats it like single-page.
	PageDisplayContinuous
)

// spreadFor returns the spread containing page index (0-based) out of
// total pages under mode. left is always the spread's lower page index --
// the value persisted as progress (see view.go's turnToSpread). right and
// hasRight describe its higher-indexed companion, if any.
//
// PageDisplaySingle: every page is its own one-page spread.
// PageDisplayTwoPage: fixed pairs from page 0 -- (0,1), (2,3), (4,5)... --
// an odd total leaves the final page dangling alone.
// PageDisplayTwoPageCover: page 0 is always alone (the cover); pairs
// resume from page 1 -- (1,2), (3,4), (5,6)... -- leaving the final page
// dangling alone whenever total is even.
func spreadFor(mode PageDisplayMode, total, index int) (left, right int, hasRight bool) {
	switch mode {
	case PageDisplayTwoPage:
		left = (index / 2) * 2
	case PageDisplayTwoPageCover:
		if index == 0 {
			return 0, 0, false
		}
		left = ((index-1)/2)*2 + 1
	default:
		return index, 0, false
	}
	right = left + 1
	if right >= total {
		return left, 0, false
	}
	return left, right, true
}

// desiredCurrentPage computes which page index to persist as the
// Engine's "current page" for a resolved spread (left/right/hasRight).
//
// If hasRight is false, only left is actually on screen (right may be a
// deferred wide page never shown) -- always return left, regardless of
// target: target can diverge from what's displayed when a jump lands on
// a pair whose right turns out wide (e.g. End on a book whose last page
// is a wide scan). If hasRight, right==total-1 (the true last page is on
// screen) always wins, since that's also when the comic gets marked
// read; otherwise target is returned as-is, which is always either left
// (ordinary stepping) or right (an explicit seek to the right member,
// which must stick).
func desiredCurrentPage(target, left, right int, hasRight bool, total int) int {
	if !hasRight {
		return left
	}
	if right == total-1 {
		return right
	}
	return target
}

// isWidePage reports whether img should be treated as a double-page
// spread under auto-detect: strictly wider than it is tall. nil-safe (a
// page that hasn't decoded yet is never treated as wide).
func isWidePage(img image.Image) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	return b.Dx() > b.Dy()
}

// spreadResolution bundles a resolved spread's page indices, fetched
// images, and layout flags -- resolveArbitrary/resolveFrom fetch inline
// (an Engine round trip), so their caller gets both the indices/flags
// (to update View's curSpread/spreadAnchors and to drive the MarkRead
// fallback) and the already-fetched images (to render) back together, no
// re-fetching needed. rightImg is populated whenever peekRight was
// called (including the showMore case, a side effect of the wide-check
// peek) but is only ever rendered when hasRight is true.
type spreadResolution struct {
	left, right             int
	leftImg, rightImg       image.Image
	hasRight, showMore      bool
	leftFailed, rightFailed bool
	// leftAnimBytes/rightAnimBytes hold a slot's raw GIF bytes when it's
	// an animated page, populated by the View-level caller after
	// resolution (see view_autodetect.go) -- nil for a static page or
	// for a slot that's not actually displayed (hasRight false, or the
	// showMore deferred-page case).
	leftAnimBytes, rightAnimBytes []byte
}

// resolveArbitrary resolves the spread containing an arbitrary jump
// target, with a wide-page override (isWidePage). If target lands as a
// pair's right member, target is fetched and checked first -- a jump
// must land on the actual requested page, not its pairing partner. A
// wide target shows alone; a wide partner means target can't pair
// backward, so it starts its own spread (pairFrom, same as stepping past
// the wide page). Otherwise (target is left, or no right candidate):
// standard left-first resolution -- a wide left shows alone, a wide
// right shows the indicator. Callers: only once mode is two-page and
// auto-detect is on (see view.go's turnToSpread).
func resolveArbitrary(mode PageDisplayMode, total, target int, fetchLeft, peekRight func(int) (image.Image, error)) (spreadResolution, error) {
	left, right, hasRight := spreadFor(mode, total, target)

	if target != left {
		targetImg, err := fetchLeft(target)
		targetFailed := false
		if err != nil {
			if !errors.Is(err, comic.ErrPageLoadFailed) {
				return spreadResolution{}, err
			}
			targetFailed = true
		}
		if isWidePage(targetImg) {
			return spreadResolution{left: target, leftImg: targetImg, leftFailed: targetFailed}, nil
		}
		leftImg, err := peekRight(left)
		leftFailed := false
		if err != nil {
			if !errors.Is(err, comic.ErrPageLoadFailed) {
				return spreadResolution{}, err
			}
			leftFailed = true
		}
		if isWidePage(leftImg) {
			return pairFrom(total, target, targetImg, targetFailed, peekRight)
		}
		return spreadResolution{left: left, right: target, leftImg: leftImg, rightImg: targetImg,
			hasRight: true, leftFailed: leftFailed, rightFailed: targetFailed}, nil
	}

	leftImg, err := fetchLeft(left)
	leftFailed := false
	if err != nil {
		if !errors.Is(err, comic.ErrPageLoadFailed) {
			return spreadResolution{}, err
		}
		leftFailed = true
	}
	if !hasRight {
		return spreadResolution{left: left, leftImg: leftImg, leftFailed: leftFailed}, nil
	}
	if isWidePage(leftImg) {
		return spreadResolution{left: left, leftImg: leftImg, leftFailed: leftFailed}, nil
	}

	rightImg, err := peekRight(right)
	rightFailed := false
	if err != nil {
		if !errors.Is(err, comic.ErrPageLoadFailed) {
			return spreadResolution{}, err
		}
		rightFailed = true
	}
	if isWidePage(rightImg) {
		return spreadResolution{left: left, right: right, leftImg: leftImg, rightImg: rightImg, showMore: true,
			leftFailed: leftFailed, rightFailed: rightFailed}, nil
	}
	return spreadResolution{left: left, right: right, leftImg: leftImg, rightImg: rightImg, hasRight: true,
		leftFailed: leftFailed, rightFailed: rightFailed}, nil
}

// resolveFrom resolves the auto-detect-aware spread starting exactly at
// anchor, with no index-parity math: left is always anchor itself. This
// is what makes forward stepping past an override (see
// view_autodetect.go's nextPageAuto) advance to the deferred/next page
// correctly, rather than resolveArbitrary's naive-parity re-derivation
// recomputing the same spread it just left.
func resolveFrom(mode PageDisplayMode, total, anchor int, fetchLeft, peekRight func(int) (image.Image, error)) (spreadResolution, error) {
	leftImg, err := fetchLeft(anchor)
	leftFailed := false
	if err != nil {
		if !errors.Is(err, comic.ErrPageLoadFailed) {
			return spreadResolution{}, err
		}
		leftFailed = true
	}
	// if first page is cover, never pair it with another page
	if mode == PageDisplayTwoPageCover && anchor == 0 {
		return spreadResolution{left: 0, leftImg: leftImg, leftFailed: leftFailed}, nil
	}
	return pairFrom(total, anchor, leftImg, leftFailed, peekRight)
}

// pairFrom resolves the spread starting at anchor, whose image is already
// fetched: a wide anchor shows alone; otherwise it pairs with anchor+1,
// or shows the indicator if anchor+1 is wide.
func pairFrom(total, anchor int, leftImg image.Image, leftFailed bool, peekRight func(int) (image.Image, error)) (spreadResolution, error) {
	if isWidePage(leftImg) {
		return spreadResolution{left: anchor, leftImg: leftImg, leftFailed: leftFailed}, nil
	}

	right := anchor + 1
	if right >= total {
		return spreadResolution{left: anchor, leftImg: leftImg, leftFailed: leftFailed}, nil
	}

	rightImg, err := peekRight(right)
	rightFailed := false
	if err != nil {
		if !errors.Is(err, comic.ErrPageLoadFailed) {
			return spreadResolution{}, err
		}
		rightFailed = true
	}
	if isWidePage(rightImg) {
		return spreadResolution{left: anchor, right: right, leftImg: leftImg, rightImg: rightImg, showMore: true,
			leftFailed: leftFailed, rightFailed: rightFailed}, nil
	}
	return spreadResolution{left: anchor, right: right, leftImg: leftImg, rightImg: rightImg, hasRight: true,
		leftFailed: leftFailed, rightFailed: rightFailed}, nil
}
