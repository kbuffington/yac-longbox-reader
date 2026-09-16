package comic

import "testing"

func TestIsAnimatedPageName(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"page1.gif", true},
		{"page1.GIF", true},
		{"folder/page1.gif", true},
		{"page1.png", false},
		{"page1.jpg", false},
		{"page1.gif.png", false},
	}
	for _, c := range cases {
		if got := isAnimatedPageName(c.name); got != c.want {
			t.Errorf("isAnimatedPageName(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
