package reader

import "image"

// PageDisplayMode selects how many pages the reader shows at once, and how
// they're paired -- driven by topBar's pages-per-screen dropdown and
// persisted via internal/config.Config.ReaderPageDisplayMode. Exported so
// cmd/longbox-reader/main.go can pass a value across the package boundary
// without reaching into reader-internal details -- same role
// ReaderBackgroundWhite's plain bool plays for the background-color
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
