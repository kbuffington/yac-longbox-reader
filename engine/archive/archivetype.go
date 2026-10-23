package archive

import (
	"path/filepath"
	"strings"
)

// IsComicArchive reports whether name's extension is a recognized comic
// archive type (.cbz/.cbr/.cb7/.cbt/.pdf) -- the set Open is used for (it detects the
// real format by content). Exported so callers outside this package
// (engine/localscan's disk scan) can filter to the same set without
// duplicating it.
func IsComicArchive(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".cbz", ".cbr", ".cb7", ".cbt", ".pdf":
		return true
	default:
		return false
	}
}
