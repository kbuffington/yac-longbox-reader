// Package enginestate holds the Engine handles a running app needs for its
// whole lifetime -- the read-only yacreader.DB, the write-only
// yacreader.Writer, and the app's own progress.Store -- and exposes the
// small set of calls the UI layer needs, with no GUI dependency.
package enginestate

import (
	"fmt"
	"path/filepath"

	"longbox-reader/engine/comic"
	"longbox-reader/engine/progress"
	"longbox-reader/engine/yacreader"
)

// State owns the three long-lived Engine handles for one open library.
type State struct {
	libraryDir string
	db         *yacreader.DB
	writer     *yacreader.Writer
	progress   *progress.Store
}

// Open opens library.ydb (both a read connection and a write connection)
// inside libraryDir (a .yacreaderlibrary directory) and the app's own
// progress store at progressPath.
func Open(libraryDir, progressPath string) (*State, error) {
	dbPath := filepath.Join(libraryDir, "library.ydb")

	db, err := yacreader.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("open library: %w", err)
	}
	writer, err := yacreader.OpenWriter(dbPath)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("open library for writing: %w", err)
	}
	store, err := progress.Open(progressPath)
	if err != nil {
		db.Close()
		writer.Close()
		return nil, fmt.Errorf("open progress store: %w", err)
	}

	return &State{libraryDir: libraryDir, db: db, writer: writer, progress: store}, nil
}

// Close closes all three handles, returning the first error encountered
// (but still attempting to close the rest).
func (s *State) Close() error {
	var firstErr error
	if err := s.db.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := s.writer.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := s.progress.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

// FolderTree returns every folder in the library, as a flat list (see
// yacreader.DB.FolderTree).
func (s *State) FolderTree() ([]yacreader.Folder, error) {
	return s.db.FolderTree()
}

// ComicsInFolder returns every comic directly inside folderID.
func (s *State) ComicsInFolder(folderID int64) ([]yacreader.Comic, error) {
	return s.db.ComicsInFolder(folderID)
}

// CoverPath returns hash's expected cover thumbnail path. Callers must
// still check the file exists (a rescan may not have generated one yet).
func (s *State) CoverPath(hash string) string {
	return yacreader.CoverPath(s.libraryDir, hash)
}

// SetRead marks c read or unread from the grid, without opening a
// Session: adopts library.ydb's fresh current-page value if nothing local
// is pending, applies the toggle, then pushes the result back to
// library.ydb.
func (s *State) SetRead(c yacreader.Comic, read bool) error {
	if err := comic.AdoptIfNotPending(s.progress, c.Hash, c.CurrentPage, c.Read); err != nil {
		return err
	}
	if err := s.progress.SetRead(c.Hash, read); err != nil {
		return err
	}
	return comic.Checkpoint(s.progress, s.writer, c.Hash)
}
