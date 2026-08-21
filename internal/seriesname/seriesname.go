// Package seriesname implements a display-only heuristic for trimming a
// folder's repeated series-name prefix from comic issue titles -- see
// docs/superpowers/specs/2026-08-04-hide-duplicate-series-names-design.md
// for the full algorithm writeup and worked examples.
package seriesname

import (
	"regexp"
	"strings"
)

var (
	tokenRe = regexp.MustCompile(`\S+`)
	// numericRe matches a whitespace-delimited token that looks like an
	// issue number: digits, optionally prefixed with '#', optionally with
	// a decimal component (half/annual issues like "001.5"), optionally
	// followed by a recognized comic-archive extension. The extension
	// case matters because the Library view falls back to a comic's raw
	// FileName (extension included) whenever it has no scraped Title --
	// without it, "01.cbz" (no other release-tag suffix) would never be
	// recognized as containing an issue number at all.
	numericRe = regexp.MustCompile(`(?i)^#?\d+(\.\d+)?(\.(cbz|cbr))?$`)
)

// StripCommonPrefixes returns, for each name in names, the name with its
// folder's most common series-name prefix removed -- or the name
// unchanged if it doesn't share that prefix, has no identifiable issue
// number at all, if no prefix in the set is strictly more common than
// every other, or if the winning prefix is shared by only one comic in a
// folder that contains more than one comic. That last rule matters
// because comics with no identifiable issue number are otherwise
// silently excluded from consideration entirely -- without it, one
// comic whose title happens to end in a bare number  "wins" its folder by
// default whenever nothing else in the folder happens to have any numeric
// token to compete with it. A folder containing only one comic is exempt
// from this stricter rule -- there's nothing else in it to compare
// against, so a single match is as conclusive as it'll ever get. names is
// expected to be one folder's worth of comic display names (title, or
// file name when title is empty); order is irrelevant to the result, and
// the returned slice is the same length and order as names.
func StripCommonPrefixes(names []string) []string {
	prefixes := make([]string, len(names))
	suffixes := make([]string, len(names))
	hasPrefix := make([]bool, len(names)) // false: no numeric token found; result[i] must stay untouched
	counts := make(map[string]int)

	for i, name := range names {
		splitAt := -1
		for _, tok := range tokenRe.FindAllStringIndex(name, -1) {
			if numericRe.MatchString(name[tok[0]:tok[1]]) {
				splitAt = tok[0] // keep overwriting -- ends up as the LAST matching token
			}
		}
		if splitAt < 0 {
			continue
		}
		prefixes[i] = strings.TrimSpace(name[:splitAt])
		suffixes[i] = name[splitAt:]
		hasPrefix[i] = true
		counts[strings.ToLower(prefixes[i])]++
	}

	winner, winnerCount, tie := "", 0, false
	for key, count := range counts {
		switch {
		case count > winnerCount:
			winner, winnerCount, tie = key, count, false
		case count == winnerCount:
			tie = true
		}
	}

	result := make([]string, len(names))
	copy(result, names)
	if winnerCount == 0 || tie {
		return result
	}
	if winnerCount < 2 && len(names) > 1 {
		return result
	}
	for i := range names {
		if hasPrefix[i] && strings.ToLower(prefixes[i]) == winner {
			result[i] = suffixes[i]
		}
	}
	return result
}
