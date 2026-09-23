package reader

import "testing"

func TestPageModeFor(t *testing.T) {
	cases := []struct {
		name  string
		names []string
		want  PageDisplayMode
	}{
		{"plain comic keeps configured", []string{"X-Men 001", "X-Men 001.cbz"}, PageDisplayTwoPageCover},
		{"title match", []string{"X-Men Unlimited Infinity Comic 12", ""}, PageDisplayContinuous},
		{"file name match only", []string{"Heroes Reborn", "Marvel's Voices Infinity Comic 003.cbz"}, PageDisplayContinuous},
		{"case-insensitive", []string{"SPIDER-MAN INFINITY COMIC"}, PageDisplayContinuous},
		{"no names", nil, PageDisplayTwoPageCover},
	}
	for _, c := range cases {
		if got := PageModeFor(PageDisplayTwoPageCover, c.names...); got != c.want {
			t.Errorf("%s: PageModeFor = %v, want %v", c.name, got, c.want)
		}
	}
}
