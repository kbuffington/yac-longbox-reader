package reader

import "strings"

// infinityComicMarker identifies Marvel's vertical-format digital comics,
// which read best in continuous scrolling.
const infinityComicMarker = "infinity comic"

// PageModeFor returns the page display mode to open a comic in:
// configured, except PageDisplayContinuous when any of names (title, file
// name) contains "Infinity Comic", case-insensitive. A per-comic default
// only -- callers must not persist it; only an explicit dropdown choice
// (Options.OnPageDisplayModeChanged) is saved.
func PageModeFor(configured PageDisplayMode, names ...string) PageDisplayMode {
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), infinityComicMarker) {
			return PageDisplayContinuous
		}
	}
	return configured
}
