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
		// macOS's Finder/Archive Utility "Compress" adds a __MACOSX/
		// directory mirroring the real content, one AppleDouble
		// resource-fork shadow file per real file. These end in a
		// recognized image extension but aren't valid image data.
		{"__MACOSX/._page1.png", false},
		{"__MACOSX/sub/._page1.png", false},
		// The same AppleDouble "._"-prefixed shadow file convention also
		// shows up outside a __MACOSX wrapper (e.g. a Mac writing
		// directly into a shared folder that later gets zipped as-is).
		{"._page1.png", false},
		{"folder/._page1.png", false},
		// Real filenames that merely start with an underscore must not
		// be caught by the __MACOSX/AppleDouble checks above.
		{"_page1.png", true},
		{"__page1.png", true},
	}
	for _, c := range cases {
		if got := isImageName(c.name); got != c.want {
			t.Errorf("isImageName(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
