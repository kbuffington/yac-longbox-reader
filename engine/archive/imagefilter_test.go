package archive

import "testing"

func TestIsImageName(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"page1.jpg", true},
		{"page1.JPEG", true},
		{"page1.png", true},
		{"page1.WEBP", true},
		{"page1.gif", true},
		{"page1.bmp", true},
		{"page1.BMP", true},
		{"ComicInfo.xml", false},
		{"readme.txt", false},
		{"thumbs.db", false},
		{"page1", false},
	}
	for _, c := range cases {
		if got := isImageName(c.name); got != c.want {
			t.Errorf("isImageName(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
