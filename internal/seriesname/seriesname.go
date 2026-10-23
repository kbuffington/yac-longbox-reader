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
	// issue number: digits, optionally prefixed with '#' and/or '-' (issue
	// "#-1"), optionally with a decimal component (half/annual issues
	// like "001.5"), optionally followed by a recognized comic-archive extension. The extension
	// case matters because the Library view labels a comic by its raw
	// FileName (extension included) when it lacks series/number metadata --
	// without it, "01.cbz" (no other release-tag suffix) would never be
	// recognized as containing an issue number at all.
	numericRe = regexp.MustCompile(`(?i)^#?-?\d+(\.\d+)?(\.(cbz|cbr|cb7|cbt|pdf))?$`)
)

// minPrefixMatchesForMajority is StripCommonPrefixes's minimum match
// count for its >50% majority rule -- without a floor, a tiny folder
// (e.g. 2 of 3) could hit 50%+ on too little evidence.
const minPrefixMatchesForMajority = 5

// StripCommonPrefixes returns, for each name in names, the name with its
// folder's most common series-name prefix removed -- or the name
// unchanged if it doesn't share that prefix, has no identifiable issue
// number at all, if no prefix in the set is strictly more common than
// every other, or if the winning prefix doesn't meet either qualifying
// bar: more than half of names share it and at least
// minPrefixMatchesForMajority do, or every name in a folder of more than
// one shares it (no minimum count -- unanimous agreement across the
// whole folder is conclusive regardless of size). names is expected to
// be one folder's worth of comic display names (title, or file name when
// title is empty); order is irrelevant to the result, and the returned
// slice is the same length and order as names.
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
	allShare := winnerCount == len(names) && len(names) > 1
	majority := winnerCount >= minPrefixMatchesForMajority && winnerCount*2 > len(names)
	if !allShare && !majority {
		return result
	}
	for i := range names {
		if hasPrefix[i] && strings.ToLower(prefixes[i]) == winner {
			result[i] = suffixes[i]
		}
	}
	return result
}
