package archive

import "testing"

func TestNaturalLess(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"page1.png", "page2.png", true},
		{"page2.png", "page10.png", true},
		{"page10.png", "page2.png", false},
		{"page02.png", "page10.png", true},
		{"a.png", "b.png", true},
		{"page1.png", "page1.png", false},
		{"apple", "Banana", true},
		{"Zebra", "apple", false},
		{"v1 (1993-2003)", "X-Men Unlimited - X-Men Green (2022)", true},
	}
	for _, c := range cases {
		got := NaturalLess(c.a, c.b)
		if got != c.want {
			t.Errorf("naturalLess(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
