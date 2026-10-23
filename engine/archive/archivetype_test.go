package archive

import "testing"

func TestIsComicArchive(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"Saga 01.cbz", true},
		{"Saga 01.cbr", true},
		{"Saga 01.CBZ", true},
		{"Saga 01.CBR", true},
		{"Saga 01.pdf", true},
		{"Saga 01.PDF", true},
		{"Saga 01.cb7", true},
		{"Saga 01.CBT", true},
		{"Saga 01.7z", false},
		{"Saga 01.tar", false},
		{"Saga 01.zip", false},
		{"Saga 01.txt", false},
		{"Saga 01", false},
		{"", false},
	}
	for _, c := range cases {
		if got := IsComicArchive(c.name); got != c.want {
			t.Errorf("IsComicArchive(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
