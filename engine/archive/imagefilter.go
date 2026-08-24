package archive

import (
	"path"
	"strings"
)

// isImageName reports whether name (an archive entry's path, forward-slash
// separated regardless of host OS) is a real comic page: a recognized
// image extension, and not one of macOS's AppleDouble metadata shadow
// files (see isMacOSMetadata) -- those also end in a recognized
// extension but aren't valid image data, so without this exclusion they
// got listed as real pages, doubling the page count and landing
// unreadable pages wherever they happened to sort into the sequence.
func isImageName(name string) bool {
	if isMacOSMetadata(name) {
		return false
	}
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"),
		strings.HasSuffix(lower, ".png"), strings.HasSuffix(lower, ".webp"),
		strings.HasSuffix(lower, ".gif"), strings.HasSuffix(lower, ".bmp"):
		return true
	default:
		return false
	}
}

// isMacOSMetadata reports whether name is one of macOS's AppleDouble
// resource-fork shadow files -- e.g. "__MACOSX/._page1.png" beside a real
// "page1.png", one such shadow file per real file, added whenever macOS's
// Finder/Archive Utility "Compress" creates the archive. The same
// "._"-prefixed convention also shows up outside a __MACOSX wrapper (e.g.
// a Mac writing directly into a shared folder that later gets zipped
// as-is), so both are checked.
func isMacOSMetadata(name string) bool {
	if strings.Contains(name, "__MACOSX/") {
		return true
	}
	return strings.HasPrefix(path.Base(name), "._")
}
