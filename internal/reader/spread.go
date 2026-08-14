package reader

import "image"

// PageDisplayMode selects how many pages the reader shows at once, and how
// they're paired -- driven by topBar's pages-per-screen dropdown and
// persisted via internal/config.Config.ReaderPageDisplayMode. Exported so
// cmd/longbox-reader/main.go can pass a value across the package boundary
// without reaching into reader-internal details -- same role
// ReaderBackgroundBlack's plain bool plays for the background-color
// setting, just three-valued instead of two.
type PageDisplayMode int

const (
	PageDisplaySingle PageDisplayMode = iota
	PageDisplayTwoPage
	PageDisplayTwoPageCover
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

// desiredCurrentPage computes which page index should be persisted as
// the Engine's "current page" once a spread is resolved, given the raw
// navigation target that produced it (the original seek/jump index for
// an arbitrary jump; always equal to the spread's own left for
// anchor-based auto-detect stepping and for the naive-parity math
// ordinary forward stepping re-derives -- see turnToSpread's callers)
// and the resolved spread's right/hasRight. Callers compare the result
// against their own left to decide whether a correction is even needed.
//
// Naively persisting left unconditionally (this function's predecessor)
// caused two problems: seeking directly to a pair's right (odd) member
// -- e.g. clicking the progress bar for page 5, 1-based, in two-page-
// cover mode: 0-based target=4, pair (3,4) -- silently snapped back to
// showing page 4 as current, making the pair's right member
// unselectable; and the spread containing the book's true last page
// showed the pair's lower member as current even once fully read (e.g.
// a 23-page book's final pair (21,22) showed "22" instead of "23").
//
// Two cases now differ from plain target: a spread containing the
// book's true last page (hasRight && right==total-1) always resolves to
// right, regardless of target, since that page is on screen and this is
// also the moment the comic gets marked read -- both progress bars must
// reflect that, not the pair's lower member. Otherwise, target itself is
// returned: harmless for ordinary stepping (target already equals left
// there), and exactly what makes an explicit seek to a pair's right
// member stick.
func desiredCurrentPage(target, right int, hasRight bool, total int) int {
	if hasRight && right == total-1 {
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
	left, right        int
	leftImg, rightImg  image.Image
	hasRight, showMore bool
}

// resolveArbitrary resolves the auto-detect-aware spread containing an
// arbitrary raw page index target: spreadFor(mode, total, target)'s
// naive candidate pair, then a local wide-check override (see
// isWidePage) -- if left is wide, it's shown alone and right is never
// fetched; if only right is wide, left is shown alone with the "more"
// indicator (right is deferred, though it's already been fetched by the
// wide-check itself); otherwise, the normal pair.
//
// Callers must only invoke this once mode is known to be
// PageDisplayTwoPage or PageDisplayTwoPageCover and auto-detect is on --
// see view.go's turnToSpread, which is what guarantees that.
func resolveArbitrary(mode PageDisplayMode, total, target int, fetchLeft, peekRight func(int) (image.Image, error)) (spreadResolution, error) {
	left, right, hasRight := spreadFor(mode, total, target)

	leftImg, err := fetchLeft(left)
	if err != nil {
		return spreadResolution{}, err
	}
	if isWidePage(leftImg) || !hasRight {
		return spreadResolution{left: left, leftImg: leftImg}, nil
	}

	rightImg, err := peekRight(right)
	if err != nil {
		return spreadResolution{}, err
	}
	if isWidePage(rightImg) {
		return spreadResolution{left: left, right: right, leftImg: leftImg, rightImg: rightImg, showMore: true}, nil
	}
	return spreadResolution{left: left, right: right, leftImg: leftImg, rightImg: rightImg, hasRight: true}, nil
}

// resolveFrom resolves the auto-detect-aware spread starting exactly at
// anchor, with no index-parity math: left is always anchor itself. This
// is what makes forward stepping past an override (see
// view_autodetect.go's nextPageAuto) advance to the deferred/next page
// correctly, rather than resolveArbitrary's naive-parity re-derivation
// recomputing the same spread it just left.
func resolveFrom(mode PageDisplayMode, total, anchor int, fetchLeft, peekRight func(int) (image.Image, error)) (spreadResolution, error) {
	leftImg, err := fetchLeft(anchor)
	if err != nil {
		return spreadResolution{}, err
	}
	// if first page is cover, never pair it with another page
	if mode == PageDisplayTwoPageCover && anchor == 0 {
		return spreadResolution{left: 0, leftImg: leftImg}, nil
	}
	if isWidePage(leftImg) {
		return spreadResolution{left: anchor, leftImg: leftImg}, nil
	}

	right := anchor + 1
	if right >= total {
		return spreadResolution{left: anchor, leftImg: leftImg}, nil
	}

	rightImg, err := peekRight(right)
	if err != nil {
		return spreadResolution{}, err
	}
	if isWidePage(rightImg) {
		return spreadResolution{left: anchor, right: right, leftImg: leftImg, rightImg: rightImg, showMore: true}, nil
	}
	return spreadResolution{left: anchor, right: right, leftImg: leftImg, rightImg: rightImg, hasRight: true}, nil
}
