package enginestate

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"longbox-reader/engine/yacreader"
)

// newTestLibrary creates a temp library root containing a
// .yacreaderlibrary-shaped directory (returned) with a small real
// dataset -- a root folder, a "Saga" subfolder, and one comic in it,
// seeded via raw SQL against the same trimmed schema engine/yacreader's
// own tests use, since schemaSQL there is unexported -- plus a real
// comic archive (engine/archive/testdata/sample.cbz, 5 pages) copied to
// where OpenComic's path resolution (libraryRoot := filepath.Dir(dir),
// then filepath.Join(libraryRoot, comic.Path)) expects to find it, as a
// sibling of .yacreaderlibrary rather than inside it -- so tests can
// open it for real instead of mocking the archive layer.
func newTestLibrary(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	libraryDir := filepath.Join(root, ".yacreaderlibrary")
	if err := os.MkdirAll(libraryDir, 0o755); err != nil {
		t.Fatalf("create library dir: %v", err)
	}
	dbPath := filepath.Join(libraryDir, "library.ydb")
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
			path TEXT NOT NULL,
			firstChildHash TEXT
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

	sagaDir := filepath.Join(root, "Saga")
	if err := os.MkdirAll(sagaDir, 0o755); err != nil {
		t.Fatalf("create Saga dir: %v", err)
	}
	data, err := os.ReadFile("../../engine/archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("read sample.cbz fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sagaDir, "Saga 01.cbz"), data, 0o644); err != nil {
		t.Fatalf("write sample.cbz fixture: %v", err)
	}

	return libraryDir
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
	if updated[0].NumPages != comics[0].NumPages {
		t.Fatalf("updated[0].NumPages = %d, want %d (fixture invariant, not under test)", updated[0].NumPages, comics[0].NumPages)
	}
	wantPage := comics[0].NumPages - 1
	if updated[0].CurrentPage != wantPage {
		t.Errorf("CurrentPage = %d after SetRead(true), want %d (the last page -- read and progress should be tied)", updated[0].CurrentPage, wantPage)
	}
}

// TestSetRead_Unread_DoesNotChangeCurrentPage confirms marking a comic
// unread leaves its current page untouched -- only marking read ties
// itself to the last page (see TestSetRead_MarksReadAndChecksPointsToLibrary);
// resetting the current page too is ClearProgress's own, separate job
// (see TestClearProgress_ResetsReadAndCurrentPage).
func TestSetRead_Unread_DoesNotChangeCurrentPage(t *testing.T) {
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
	comics[0].CurrentPage = 7
	comics[0].Read = true

	if err := s.SetRead(comics[0], false); err != nil {
		t.Fatalf("SetRead() error = %v", err)
	}

	verifyDB, err := yacreader.Open(filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("yacreader.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	updated, err := verifyDB.ComicsInFolder(2)
	if err != nil || len(updated) != 1 {
		t.Fatalf("verify ComicsInFolder() = %+v, %v", updated, err)
	}
	if updated[0].Read {
		t.Error("comic still marked read in library.ydb after SetRead(false)")
	}
	if updated[0].CurrentPage != 7 {
		t.Errorf("CurrentPage = %d after SetRead(false), want unchanged 7", updated[0].CurrentPage)
	}
}

// TestClearProgress_ResetsReadAndCurrentPage confirms the grid's "Mark
// as unread" action (distinct from plain SetRead(c, false), which
// leaves the current page alone) resets both read and current page back
// to their defaults.
func TestClearProgress_ResetsReadAndCurrentPage(t *testing.T) {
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

	if err := s.ClearProgress(comics[0]); err != nil {
		t.Fatalf("ClearProgress() error = %v", err)
	}

	verifyDB, err := yacreader.Open(filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("yacreader.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	updated, err := verifyDB.ComicsInFolder(2)
	if err != nil || len(updated) != 1 {
		t.Fatalf("verify ComicsInFolder() = %+v, %v", updated, err)
	}
	if updated[0].Read {
		t.Error("comic still marked read in library.ydb after ClearProgress()")
	}
	if updated[0].CurrentPage != 0 {
		t.Errorf("CurrentPage = %d after ClearProgress(), want 0", updated[0].CurrentPage)
	}
	if updated[0].HasBeenOpened {
		t.Error("comic still shows HasBeenOpened in library.ydb after ClearProgress(), want false")
	}
}

// TestOpenComic_UsesFolderPathAndFileName_NotComicPathColumn reproduces a
// real YACReaderLibrary quirk found against a live library.ydb:
// comic_info's own path column can diverge from the comic's actual
// on-disk location -- e.g. a comic "Marvel Tales 030.cbz" inside folder
// "/!Misc" had its path column stored as "/!Misc Tales 030.cbz" (the
// "Marvel" word and the "/" separator both dropped), while the real file
// sits at "/!Misc/Marvel Tales 030.cbz" (folder.Path + "/" + fileName).
// OpenComic must resolve the real file from the folder's own path and the
// comic's fileName, not trust the comic table's own path column.
func TestOpenComic_UsesFolderPathAndFileName_NotComicPathColumn(t *testing.T) {
	root := t.TempDir()
	libraryDir := filepath.Join(root, ".yacreaderlibrary")
	if err := os.MkdirAll(libraryDir, 0o755); err != nil {
		t.Fatalf("create library dir: %v", err)
	}
	dbPath := filepath.Join(libraryDir, "library.ydb")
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
		INSERT INTO folder (id, parentId, name, path) VALUES (2, 1, '!Misc', '/!Misc');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (1, 'Marvel Tales 030', 5, 'marvel-tales-030-hash', 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (1, 2, 1, 'Marvel Tales 030.cbz', '/!Misc Tales 030.cbz');
	`); err != nil {
		t.Fatalf("create schema: %v", err)
	}

	miscDir := filepath.Join(root, "!Misc")
	if err := os.MkdirAll(miscDir, 0o755); err != nil {
		t.Fatalf("create !Misc dir: %v", err)
	}
	data, err := os.ReadFile("../../engine/archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("read sample.cbz fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(miscDir, "Marvel Tales 030.cbz"), data, 0o644); err != nil {
		t.Fatalf("write sample.cbz fixture: %v", err)
	}

	s, err := Open(libraryDir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	comics, err := s.ComicsInFolder(2)
	if err != nil || len(comics) != 1 {
		t.Fatalf("ComicsInFolder() = %+v, %v", comics, err)
	}

	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v, want nil -- the file exists on disk at folder.Path+fileName even though comic_info's own path column is stale/mismatched", err)
	}
}

func TestOpenComic_ReturnsFirstPage(t *testing.T) {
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

	img, err := s.OpenComic(comics[0])
	if err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}
	if img == nil || img.Bounds().Empty() {
		t.Error("OpenComic() returned no decoded page data")
	}
	if s.PageCount() != 5 {
		t.Errorf("PageCount() = %d, want 5", s.PageCount())
	}
	if s.CurrentPage() != 0 {
		t.Errorf("CurrentPage() = %d, want 0", s.CurrentPage())
	}
}

func TestOpenComic_ThenNextPrev(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	comics, _ := s.ComicsInFolder(2)
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}

	if _, err := s.NextPage(); err != nil {
		t.Fatalf("NextPage() error = %v", err)
	}
	if s.CurrentPage() != 1 {
		t.Fatalf("CurrentPage() = %d, want 1", s.CurrentPage())
	}
	if _, err := s.PrevPage(); err != nil {
		t.Fatalf("PrevPage() error = %v", err)
	}
	if s.CurrentPage() != 0 {
		t.Fatalf("CurrentPage() = %d, want 0", s.CurrentPage())
	}
}

func TestOpenComic_ThenPeekPage_DoesNotMoveCurrentPage(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	comics, _ := s.ComicsInFolder(2)
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}

	img, err := s.PeekPage(1)
	if err != nil {
		t.Fatalf("PeekPage(1) error = %v", err)
	}
	if img == nil {
		t.Error("PeekPage(1) returned no decoded page data")
	}
	if s.CurrentPage() != 0 {
		t.Errorf("CurrentPage() = %d after PeekPage(1), want 0 (unchanged)", s.CurrentPage())
	}
}

func TestOpenComic_ThenMarkRead(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	comics, _ := s.ComicsInFolder(2)
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}

	if err := s.MarkRead(); err != nil {
		t.Fatalf("MarkRead() error = %v", err)
	}
}

func TestOpenComic_AlreadyOpen_ReturnsError(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	comics, _ := s.ComicsInFolder(2)
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("first OpenComic() error = %v", err)
	}
	if _, err := s.OpenComic(comics[0]); err == nil {
		t.Error("second OpenComic() error = nil, want non-nil (a comic is already open)")
	}
}

func TestCloseComic_ChecksPointsToLibraryAndClearsSession(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	comics, _ := s.ComicsInFolder(2)
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}
	if _, err := s.NextPage(); err != nil {
		t.Fatalf("NextPage() error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	verifyDB, err := yacreader.Open(filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("yacreader.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	updated, err := verifyDB.ComicsInFolder(2)
	if err != nil || len(updated) != 1 {
		t.Fatalf("verify ComicsInFolder() = %+v, %v", updated, err)
	}
	if updated[0].CurrentPage != 1 {
		t.Errorf("comic currentPage in library.ydb = %d, want 1 (checkpoint after CloseComic)", updated[0].CurrentPage)
	}

	// The session should be cleared, so opening a comic again works.
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Errorf("OpenComic() after CloseComic() error = %v, want nil (session should be clear)", err)
	}
}

func TestClose_ClosesOpenSessionToo(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	comics, _ := s.ComicsInFolder(2)
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}
	if _, err := s.NextPage(); err != nil {
		t.Fatalf("NextPage() error = %v", err)
	}

	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	verifyDB, err := yacreader.Open(filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("yacreader.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	updated, err := verifyDB.ComicsInFolder(2)
	if err != nil || len(updated) != 1 {
		t.Fatalf("verify ComicsInFolder() = %+v, %v", updated, err)
	}
	if updated[0].CurrentPage != 1 {
		t.Errorf("comic currentPage in library.ydb = %d, want 1 (Close() should checkpoint an open comic too)", updated[0].CurrentPage)
	}
}
