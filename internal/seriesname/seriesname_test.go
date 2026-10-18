package seriesname

import (
	"reflect"
	"testing"
)

func TestStripCommonPrefixes(t *testing.T) {
	tests := []struct {
		name  string
		input []string
		want  []string
	}{
		{
			name: "shared prefix wins plurality (>50%, >=5 matches), non-matching and no-token names untouched",
			input: []string{
				"Spider-Man 001 (digital)",
				"Spider-Man 002 (digital)",
				"Spider-Man 003 (digital)",
				"Spider-Man 004 (digital)",
				"Spider-Man 005 (digital)",
				"Spiderman One More Day 001",
				"Batman (1942) 001",
				"Free Comic Book Day Special",
			},
			want: []string{
				"001 (digital)",
				"002 (digital)",
				"003 (digital)",
				"004 (digital)",
				"005 (digital)",
				"Spiderman One More Day 001",
				"Batman (1942) 001",
				"Free Comic Book Day Special",
			},
		},
		{
			name:  "parenthetical year stays part of the stripped prefix (all-share exception)",
			input: []string{"Batman (1942) 001", "Batman (1942) 002"},
			want:  []string{"001", "002"},
		},
		{
			name:  "last numeric token wins over an earlier year-like token (all-share exception)",
			input: []string{"X-Men 2019 001", "X-Men 2019 002"},
			want:  []string{"001", "002"},
		},
		{
			name:  "extension-suffixed issue number, no other tag (all-share exception)",
			input: []string{"Saga 01.cbz", "Saga 02.cbz"},
			want:  []string{"01.cbz", "02.cbz"},
		},
		{
			name:  "pdf-suffixed issue number",
			input: []string{"Saga 01.pdf", "Saga 02.pdf"},
			want:  []string{"01.pdf", "02.pdf"},
		},
		{
			name:  "extension-suffixed issue number with a release-tag suffix (all-share exception)",
			input: []string{"Saga 01 (digital).cbz", "Saga 02 (digital).cbz"},
			want:  []string{"01 (digital).cbz", "02 (digital).cbz"},
		},
		{
			name:  "extension case-insensitivity (all-share exception)",
			input: []string{"Saga 01.CBZ", "Saga 02.CBZ"},
			want:  []string{"01.CBZ", "02.CBZ"},
		},
		{
			name:  "case-insensitive prefix grouping",
			input: []string{"Spider-Man 001", "spider-man 002"},
			want:  []string{"001", "002"},
		},
		{
			name:  "tie between two equally-common prefixes strips nothing",
			input: []string{"X 001", "X 002", "Y 001", "Y 002"},
			want:  []string{"X 001", "X 002", "Y 001", "Y 002"},
		},
		{
			name:  "single-comic folder never strips (no other issues to establish a majority)",
			input: []string{"Spider-Man 001"},
			want:  []string{"Spider-Man 001"},
		},
		{
			name: "majority prefix below the 5-match minimum doesn't strip even when over 50%",
			input: []string{
				"Saga 001",
				"Saga 002",
				"Saga 003",
				"Wolverine 001",
			},
			want: []string{
				"Saga 001",
				"Saga 002",
				"Saga 003",
				"Wolverine 001",
			},
		},
		{
			name: "majority prefix at exactly 50% (not more than) doesn't strip",
			input: []string{
				"Saga 001", "Saga 002", "Saga 003", "Saga 004", "Saga 005",
				"Alpha 001", "Beta 001", "Gamma 001", "Delta 001", "Epsilon 001",
			},
			want: []string{
				"Saga 001", "Saga 002", "Saga 003", "Saga 004", "Saga 005",
				"Alpha 001", "Beta 001", "Gamma 001", "Delta 001", "Epsilon 001",
			},
		},
		{
			name: "majority prefix just over 50% with >=5 matches strips",
			input: []string{
				"Saga 001", "Saga 002", "Saga 003", "Saga 004", "Saga 005",
				"Alpha 001", "Beta 001", "Gamma 001", "Delta 001",
			},
			want: []string{
				"001", "002", "003", "004", "005",
				"Alpha 001", "Beta 001", "Gamma 001", "Delta 001",
			},
		},
		{
			name:  "hash-prefixed and decimal issue numbers",
			input: []string{"Saga #001", "Saga 001.5"},
			want:  []string{"#001", "001.5"},
		},
		{
			name:  "bare numeric-only names never blank out a name with no numeric token",
			input: []string{"001", "002", "Free Comic Book Day Special"},
			want:  []string{"001", "002", "Free Comic Book Day Special"},
		},
		{
			// Regression case for a real false positive: a folder of
			// unrelated one-shots where only one comic happens to have a
			// bare numeric token (here, a page count, not an issue
			// number) at all.
			name: "lone numeric-tagged comic among several without issue numbers doesn't strip",
			input: []string{
				"The Test - 1063 pages.cbz",
				"Wolverine - Weapon X.cbr",
				"X-Factor TPB v1 (1996).cbr",
			},
			want: []string{
				"The Test - 1063 pages.cbz",
				"Wolverine - Weapon X.cbr",
				"X-Factor TPB v1 (1996).cbr",
			},
		},
		{
			name:  "exactly two comics, only one has an issue number, doesn't strip",
			input: []string{"Saga 001", "One-Shot Special"},
			want:  []string{"Saga 001", "One-Shot Special"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := StripCommonPrefixes(tt.input)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("StripCommonPrefixes(%v) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}
