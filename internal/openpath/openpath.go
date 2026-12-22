// Package openpath maps a comic file's path to the configured library
// containing it, in YACReaderLibrary's folder-path format.
package openpath

import (
	"path/filepath"
	"strings"

	"longbox-reader/internal/config"
)

// Location is a file's place inside a configured library.
type Location struct {
	Library    int    // index into the libraries passed to Classify
	FolderPath string // library-relative, "/"-separated, root = "/"
	FileName   string
}

// Classify returns the library whose root (the parent of its
// .yacreaderlibrary dir) contains path. Longest root wins when libraries
// nest. Symlinks/junctions are resolved on both sides; UNC vs. mapped
// drive aliases are not.
func Classify(libraries []config.LibraryConfig, path string) (Location, bool) {
	file := resolveFile(path)
	dir := filepath.Dir(file)
	best, bestLen := Location{}, -1
	for i, lib := range libraries {
		root := resolve(filepath.Dir(lib.Dir))
		folder, ok := within(root, dir)
		if ok && len(root) > bestLen {
			best, bestLen = Location{Library: i, FolderPath: folder, FileName: filepath.Base(file)}, len(root)
		}
	}
	return best, bestLen >= 0
}

// resolveFile resolves p, or just its directory if p doesn't exist:
// EvalSymlinks (which also expands 8.3 short names) needs an existing path.
func resolveFile(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Join(resolve(filepath.Dir(p)), filepath.Base(p))
}

func resolve(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// within returns dir's YACReader-style path under root. filepath.Rel is
// case-insensitive on Windows and fails across volumes.
func within(root, dir string) (string, bool) {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	if rel == "." {
		return "/", true
	}
	return "/" + filepath.ToSlash(rel), true
}
