package enginestate

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"longbox-reader/engine/yacreader"
)

// newTestLibrary creates a temp .yacreaderlibrary-shaped directory with a
// small real dataset: a root folder, a "Saga" subfolder, and one comic in
// it -- seeded via raw SQL against the same trimmed schema
// engine/yacreader's own tests use, since schemaSQL there is unexported.
func newTestLibrary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "library.ydb")
	setupDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer setupDB.Close()
	if _, err := setupDB.Exec(`
		CREATE TABLE comic_info (
			id INTEGER PRIMARY KEY,
			title TEXT,
			numPages INTEGER,
			hash TEXT UNIQUE NOT NULL,
			currentPage INTEGER DEFAULT 1,
			read BOOLEAN DEFAULT 0,
			hasBeenOpened BOOLEAN DEFAULT 0,
			lastTimeOpened INTEGER DEFAULT 0
		);
		CREATE TABLE folder (
			id INTEGER PRIMARY KEY,
			parentId INTEGER NOT NULL,
			name TEXT NOT NULL,
			path TEXT NOT NULL
		);
		CREATE TABLE comic (
			id INTEGER PRIMARY KEY,
			parentId INTEGER NOT NULL,
			comicInfoId INTEGER NOT NULL,
			fileName TEXT NOT NULL,
			path TEXT
		);
		INSERT INTO folder (id, parentId, name, path) VALUES (1, 1, 'root', '/');
		INSERT INTO folder (id, parentId, name, path) VALUES (2, 1, 'Saga', '/Saga');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (1, 'Saga 01', 44, 'saga-01-hash', 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (1, 2, 1, 'Saga 01.cbz', '/Saga/Saga 01.cbz');
	`); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	return dir
}

func TestOpen_ThenClose(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}

func TestFolderTree_AndComicsInFolder(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	folders, err := s.FolderTree()
	if err != nil {
		t.Fatalf("FolderTree() error = %v", err)
	}
	if len(folders) != 2 {
		t.Fatalf("FolderTree() returned %d folders, want 2", len(folders))
	}

	comics, err := s.ComicsInFolder(2)
	if err != nil {
		t.Fatalf("ComicsInFolder() error = %v", err)
	}
	if len(comics) != 1 || comics[0].Hash != "saga-01-hash" {
		t.Fatalf("ComicsInFolder(2) = %+v, want one comic with hash saga-01-hash", comics)
	}
}

func TestCoverPath(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	got := s.CoverPath("saga-01-hash")
	want := filepath.Join(dir, "covers", "saga-01-hash.jpg")
	if got != want {
		t.Errorf("CoverPath() = %q, want %q", got, want)
	}
}

func TestSetRead_MarksReadAndChecksPointsToLibrary(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	comics, err := s.ComicsInFolder(2)
	if err != nil || len(comics) != 1 {
		t.Fatalf("ComicsInFolder() = %+v, %v", comics, err)
	}

	if err := s.SetRead(comics[0], true); err != nil {
		t.Fatalf("SetRead() error = %v", err)
	}

	// Verify it landed in library.ydb, not just the local progress store.
	verifyDB, err := yacreader.Open(filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("yacreader.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	updated, err := verifyDB.ComicsInFolder(2)
	if err != nil || len(updated) != 1 {
		t.Fatalf("verify ComicsInFolder() = %+v, %v", updated, err)
	}
	if !updated[0].Read {
		t.Error("comic not marked read in library.ydb after SetRead()")
	}
}
