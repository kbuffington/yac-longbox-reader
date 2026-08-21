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
			name: "shared prefix wins plurality, non-matching and no-token names untouched",
			input: []string{
				"Spider-Man 001 (digital)",
				"Spider-Man 002 (digital)",
				"Spiderman One More Day 001",
				"Batman (1942) 001",
				"Free Comic Book Day Special",
			},
			want: []string{
				"001 (digital)",
				"002 (digital)",
				"Spiderman One More Day 001",
				"Batman (1942) 001",
				"Free Comic Book Day Special",
			},
		},
		{
			name:  "parenthetical year stays part of the stripped prefix",
			input: []string{"Batman (1942) 001"},
			want:  []string{"001"},
		},
		{
			name:  "last numeric token wins over an earlier year-like token",
			input: []string{"X-Men 2019 001"},
			want:  []string{"001"},
		},
		{
			name:  "extension-suffixed issue number, no other tag",
			input: []string{"Saga 01.cbz"},
			want:  []string{"01.cbz"},
		},
		{
			name:  "extension-suffixed issue number with a release-tag suffix",
			input: []string{"Saga 01 (digital).cbz"},
			want:  []string{"01 (digital).cbz"},
		},
		{
			name:  "extension case-insensitivity",
			input: []string{"Saga 01.CBZ"},
			want:  []string{"01.CBZ"},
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
			name:  "winning prefix occurring only once still strips",
			input: []string{"Spider-Man 001"},
			want:  []string{"001"},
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
			// number) at all. The old rule ("strip whenever one prefix
			// is a strict plurality, even of 1") let that lone comic
			// "win" a folder it doesn't actually share a prefix with
			// anything in, since every comic with no numeric token was
			// silently excluded from consideration rather than counting
			// against it.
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
