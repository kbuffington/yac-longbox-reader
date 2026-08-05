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
