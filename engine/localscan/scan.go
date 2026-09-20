// Package localscan detects comic archives and folders that exist on
// disk but aren't accounted for by the caller's already-known set --
// used to surface comics YACReaderLibrary hasn't indexed into library.ydb
// yet. See docs/superpowers/specs/2026-09-20-unindexed-comics-design.md.
package localscan

import (
	"os"
	"strings"

	"longbox-reader/engine/archive"
)

// Result is what Scan found at a folder that the caller's knownDirs/
// knownFiles didn't already account for.
type Result struct {
	Dirs  []string // subdirectory names
	Files []string // comic archive file names (archive.IsComicArchive)
}

// Scan reads dirPath's immediate contents (no recursion) and reports every
// subdirectory and comic archive file not present in knownDirs/knownFiles
// (exact, case-sensitive name match), skipping dot-prefixed directory
// names entirely -- most importantly library.ydb's own ".yacreaderlibrary"
// metadata folder, which sits as a direct sibling of the library root's
// real comic folders and would otherwise show up as a spurious "unindexed
// folder" every time the root is scanned. A general dot-prefix rule, not a
// name specifically pinned to ".yacreaderlibrary", so it also incidentally
// guards against other hidden-directory noise. A dirPath that can't be
// read (removed since the caller last knew about it, permissions, a
// network share hiccup) reports a zero Result and no error: a stale/
// inaccessible local read is treated as "nothing extra found," not a fatal
// error for the whole folder view -- same "reads degrade gracefully"
// spirit as engine/yacreader.DB ignoring maintenance/repair locks.
func Scan(dirPath string, knownDirs, knownFiles map[string]bool) (Result, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return Result{}, nil
	}
	var res Result
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			if strings.HasPrefix(name, ".") {
				continue
			}
			if !knownDirs[name] {
				res.Dirs = append(res.Dirs, name)
			}
			continue
		}
		if archive.IsComicArchive(name) && !knownFiles[name] {
			res.Files = append(res.Files, name)
		}
	}
	return res, nil
}
