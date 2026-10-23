package enginestate

import (
	"archive/zip"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"

	"longbox-reader/engine/comic"
	"longbox-reader/engine/progress"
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

func TestComicArchivePath(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	got, ok, err := s.ComicArchivePath("saga-01-hash")
	if err != nil || !ok {
		t.Fatalf("ComicArchivePath() = (%q, %v, %v), want a path", got, ok, err)
	}
	want := filepath.Join(filepath.Dir(dir), "Saga", "Saga 01.cbz")
	if got != want {
		t.Errorf("ComicArchivePath() = %q, want %q", got, want)
	}

	if got, ok, err := s.ComicArchivePath("no-such-hash"); err != nil || ok {
		t.Errorf("ComicArchivePath(unknown) = (%q, %v, %v), want (\"\", false, nil)", got, ok, err)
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

// seedNestedComic adds a folder nested under parentFolderID, containing
// one comic, directly via SQL against dir's library.ydb -- Writer can't
// insert new folder/comic rows (see its own doc comment: it only ever
// touches four comic_info columns), so tests needing more library
// structure than newTestLibrary's single Saga folder seed it themselves,
// the same way newTestLibrary itself does.
func seedNestedComic(t *testing.T, dir string, folderID, parentFolderID int64, folderPath string, comicInfoID int64, hash string, numPages int) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer db.Close()
	// Literal values, not placeholders: modernc.org/sqlite's Exec binds
	// args to a single prepared statement, so a multi-statement batch
	// like this one (same pattern newTestLibrary/newTestDB already use
	// elsewhere in this codebase) can't take args at all.
	seed := fmt.Sprintf(`
		INSERT INTO folder (id, parentId, name, path) VALUES (%d, %d, 'Deluxe', %q);
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (%d, 'Nested', %d, %q, 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (%d, %d, %d, 'Nested 01.cbz', NULL);
	`, folderID, parentFolderID, folderPath, comicInfoID, numPages, hash, comicInfoID, folderID, comicInfoID)
	if _, err := db.Exec(seed); err != nil {
		t.Fatalf("seed nested comic: %v", err)
	}
}

// TestSetFolderRead_MarksReadRecursively confirms marking a folder read
// reaches a comic nested two levels down (Saga/Deluxe), not just Saga's
// own direct comic -- same last-page-advancing behavior as SetRead,
// applied to every comic in the subtree.
func TestSetFolderRead_MarksReadRecursively(t *testing.T) {
	dir := newTestLibrary(t)
	seedNestedComic(t, dir, 3, 2, "/Saga/Deluxe", 2, "deluxe-01-hash", 10)

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if err := s.SetFolderRead(2, true); err != nil { // Saga
		t.Fatalf("SetFolderRead() error = %v", err)
	}

	verifyDB, err := yacreader.Open(filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("yacreader.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()

	saga, err := verifyDB.ComicsInFolder(2)
	if err != nil || len(saga) != 1 {
		t.Fatalf("verify ComicsInFolder(2) = %+v, %v", saga, err)
	}
	if !saga[0].Read || saga[0].CurrentPage != saga[0].NumPages-1 {
		t.Errorf("Saga 01 = %+v, want Read=true CurrentPage=%d", saga[0], saga[0].NumPages-1)
	}

	nested, err := verifyDB.ComicsInFolder(3)
	if err != nil || len(nested) != 1 {
		t.Fatalf("verify ComicsInFolder(3) = %+v, %v", nested, err)
	}
	if !nested[0].Read || nested[0].CurrentPage != 9 {
		t.Errorf("nested comic = %+v, want Read=true CurrentPage=9 (NumPages-1)", nested[0])
	}
}

// TestSetFolderRead_Unread_ClearsProgressRecursively mirrors ClearProgress
// (not just SetRead(false)): marking a folder unread must reset every
// descendant comic's current page and HasBeenOpened too, not just its
// read flag -- same "read status and progress" wording the todo item
// used for marking read.
func TestSetFolderRead_Unread_ClearsProgressRecursively(t *testing.T) {
	dir := newTestLibrary(t)
	seedNestedComic(t, dir, 3, 2, "/Saga/Deluxe", 2, "deluxe-01-hash", 10)

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if err := s.SetFolderRead(2, true); err != nil {
		t.Fatalf("SetFolderRead(true) error = %v", err)
	}
	if err := s.SetFolderRead(2, false); err != nil {
		t.Fatalf("SetFolderRead(false) error = %v", err)
	}

	verifyDB, err := yacreader.Open(filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("yacreader.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()

	for _, folderID := range []int64{2, 3} {
		comics, err := verifyDB.ComicsInFolder(folderID)
		if err != nil || len(comics) != 1 {
			t.Fatalf("verify ComicsInFolder(%d) = %+v, %v", folderID, comics, err)
		}
		c := comics[0]
		if c.Read || c.CurrentPage != 0 || c.HasBeenOpened {
			t.Errorf("folder %d comic = %+v, want Read=false CurrentPage=0 HasBeenOpened=false", folderID, c)
		}
	}
}

// TestSetFolderRead_ClearsStaleLocalPendingRow is the regression test
// for exactly the bug class SetFolderRead's ClearPending call exists to
// prevent: SetFolderRead now writes straight to library.ydb in bulk,
// bypassing the per-comic adopt-then-checkpoint dance that would
// otherwise keep the local progress store in sync. If a comic already
// had a locally pending row (e.g. left over from an earlier interrupted
// reading session) when a folder containing it gets bulk-marked, that
// stale row must not survive -- otherwise the next AdoptIfNotPending
// call (e.g. reopening the comic) would skip re-syncing from
// library.ydb's fresh value and silently resurrect the stale one.
func TestSetFolderRead_ClearsStaleLocalPendingRow(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	// Simulate a stale, never-checkpointed local change for Saga 01
	// (hash "saga-01-hash", per newTestLibrary) from some earlier session.
	if err := s.progress.SetCurrentPage("saga-01-hash", 20); err != nil {
		t.Fatalf("SetCurrentPage() error = %v", err)
	}
	pending, err := s.progress.IsPending("saga-01-hash")
	if err != nil || !pending {
		t.Fatalf("IsPending() before SetFolderRead = %v, %v; want true, nil", pending, err)
	}

	if err := s.SetFolderRead(2, true); err != nil { // Saga
		t.Fatalf("SetFolderRead() error = %v", err)
	}

	pending, err = s.progress.IsPending("saga-01-hash")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if pending {
		t.Error("IsPending() = true after SetFolderRead(), want false -- the stale local row must be cleared")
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

// TestOpenComic_FailedPageDecode_StillCommitsSession confirms OpenComic
// commits sess even when the opening page fails to decode, so a second
// OpenComic without CloseComic correctly hits "already open."
func TestOpenComic_FailedPageDecode_StillCommitsSession(t *testing.T) {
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
		INSERT INTO folder (id, parentId, name, path) VALUES (2, 1, 'Saga', '/Saga');
		INSERT INTO folder (id, parentId, name, path) VALUES (3, 1, 'Bad', '/Bad');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (1, 'Saga 01', 44, 'saga-01-hash', 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (1, 2, 1, 'Saga 01.cbz', '/Saga/Saga 01.cbz');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (2, 'Bad 01', 1, 'bad-01-hash', 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (2, 3, 2, 'Bad 01.cbz', '/Bad/Bad 01.cbz');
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

	badDir := filepath.Join(root, "Bad")
	if err := os.MkdirAll(badDir, 0o755); err != nil {
		t.Fatalf("create Bad dir: %v", err)
	}
	// A page1.jpg entry that isn't actually JPEG data: the archive layer
	// only filters by extension (see engine/archive's isImageName), so
	// this opens fine and lists one page, but decoding that page fails.
	badFile, err := os.Create(filepath.Join(badDir, "Bad 01.cbz"))
	if err != nil {
		t.Fatalf("create Bad 01.cbz: %v", err)
	}
	zw := zip.NewWriter(badFile)
	entry, err := zw.Create("page1.jpg")
	if err != nil {
		t.Fatalf("create zip entry: %v", err)
	}
	if _, err := entry.Write([]byte("not actually a jpeg")); err != nil {
		t.Fatalf("write zip entry: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	if err := badFile.Close(); err != nil {
		t.Fatalf("close Bad 01.cbz: %v", err)
	}

	s, err := Open(libraryDir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	badComics, err := s.ComicsInFolder(3)
	if err != nil || len(badComics) != 1 {
		t.Fatalf("ComicsInFolder(bad) = %+v, %v", badComics, err)
	}
	if img, err := s.OpenComic(badComics[0]); img != nil || !errors.Is(err, comic.ErrPageLoadFailed) {
		t.Fatalf("OpenComic(bad) = %v, %v, want nil, ErrPageLoadFailed", img, err)
	}

	goodComics, err := s.ComicsInFolder(2)
	if err != nil || len(goodComics) != 1 {
		t.Fatalf("ComicsInFolder(good) = %+v, %v", goodComics, err)
	}
	if _, err := s.OpenComic(goodComics[0]); err == nil {
		t.Fatal("OpenComic(good) without closing the failed one first = nil error, want \"already open\"")
	}

	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}
	if _, err := s.OpenComic(goodComics[0]); err != nil {
		t.Fatalf("OpenComic(good) after CloseComic() error = %v, want nil", err)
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

// newTestLibraryWithNestedFolder adds a Deluxe subfolder under Saga (id
// 3, /Saga/Deluxe) with its own comic, for multi-level ancestor tests.
func newTestLibraryWithNestedFolder(t *testing.T) string {
	t.Helper()
	dir := newTestLibrary(t)
	dbPath := filepath.Join(dir, "library.ydb")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		INSERT INTO folder (id, parentId, name, path) VALUES (3, 2, 'Deluxe', '/Saga/Deluxe');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (2, 'Saga Deluxe 01', 30, 'saga-deluxe-01-hash', 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (2, 3, 2, 'Saga Deluxe 01.cbz', '/Saga/Deluxe/Saga Deluxe 01.cbz');
	`); err != nil {
		t.Fatalf("seed nested folder: %v", err)
	}

	deluxeDir := filepath.Join(filepath.Dir(dir), "Saga", "Deluxe")
	if err := os.MkdirAll(deluxeDir, 0o755); err != nil {
		t.Fatalf("create Deluxe dir: %v", err)
	}
	data, err := os.ReadFile("../../engine/archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("read sample.cbz fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(deluxeDir, "Saga Deluxe 01.cbz"), data, 0o644); err != nil {
		t.Fatalf("write sample.cbz fixture: %v", err)
	}
	return dir
}

func TestCloseComic_BumpsFolderResumeUpTheAncestorChain(t *testing.T) {
	dir := newTestLibraryWithNestedFolder(t)
	progressPath := filepath.Join(t.TempDir(), "progress.db")
	s, err := Open(dir, progressPath)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	comics, err := s.ComicsInFolder(3) // Deluxe
	if err != nil || len(comics) != 1 {
		t.Fatalf("ComicsInFolder(Deluxe) = %+v, %v", comics, err)
	}
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	kind, key, ok, err := s.progress.GetFolderResume(dir, "/Saga/Deluxe")
	if err != nil || !ok || kind != progress.ResumeKindComic || key != "saga-deluxe-01-hash" {
		t.Errorf("Deluxe's own resume pointer = (%v, %v, %v, %v), want (comic, saga-deluxe-01-hash, true, nil)", kind, key, ok, err)
	}
	kind, key, ok, err = s.progress.GetFolderResume(dir, "/Saga")
	if err != nil || !ok || kind != progress.ResumeKindFolder || key != "/Saga/Deluxe" {
		t.Errorf("Saga's resume pointer = (%v, %v, %v, %v), want (folder, /Saga/Deluxe, true, nil)", kind, key, ok, err)
	}
	kind, key, ok, err = s.progress.GetFolderResume(dir, "/")
	if err != nil || !ok || kind != progress.ResumeKindFolder || key != "/Saga" {
		t.Errorf("root's resume pointer = (%v, %v, %v, %v), want (folder, /Saga, true, nil)", kind, key, ok, err)
	}
}

func TestCloseComic_ResumePointerOverwrittenBySecondClose(t *testing.T) {
	dir := newTestLibraryWithNestedFolder(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	sagaComics, _ := s.ComicsInFolder(2)
	if _, err := s.OpenComic(sagaComics[0]); err != nil {
		t.Fatalf("OpenComic(Saga 01) error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}
	// root -> "Saga", Saga -> "Saga 01" (a comic, not Deluxe).

	deluxeComics, _ := s.ComicsInFolder(3)
	if _, err := s.OpenComic(deluxeComics[0]); err != nil {
		t.Fatalf("OpenComic(Deluxe 01) error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	// Saga's pointer must now say "Deluxe", overwriting the comic pointer.
	kind, key, ok, err := s.progress.GetFolderResume(dir, "/Saga")
	if err != nil || !ok || kind != progress.ResumeKindFolder || key != "/Saga/Deluxe" {
		t.Errorf("Saga's resume pointer after second close = (%v, %v, %v, %v), want (folder, /Saga/Deluxe, true, nil)", kind, key, ok, err)
	}
}

func TestFolderResumeChild_WrapsProgressStore(t *testing.T) {
	dir := newTestLibraryWithNestedFolder(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if _, _, ok, err := s.FolderResumeChild("/Saga"); err != nil || ok {
		t.Fatalf("FolderResumeChild() before any close = ok=%v, err=%v, want ok=false", ok, err)
	}

	deluxeComics, _ := s.ComicsInFolder(3)
	if _, err := s.OpenComic(deluxeComics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	isFolder, key, ok, err := s.FolderResumeChild("/Saga")
	if err != nil || !ok || !isFolder || key != "/Saga/Deluxe" {
		t.Errorf("FolderResumeChild(/Saga) = (%v, %v, %v, %v), want (true, /Saga/Deluxe, true, nil)", isFolder, key, ok, err)
	}
}

// writeSampleCbz copies the shared 5-page test fixture to path -- ScanFolder
// now opens every scanned file for real (comic.PageCount), so fixtures need
// a real archive, not junk bytes.
func writeSampleCbz(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile("../../engine/archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("read sample.cbz fixture: %v", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestScanFolder_ReportsUnindexedDirsAndFiles(t *testing.T) {
	dir := newTestLibrary(t)
	root := filepath.Dir(dir)
	// newTestLibrary already has a "Saga" folder (indexed) containing
	// "Saga 01.cbz" (indexed). Add an extra file there, plus a whole new
	// sibling folder with its own comic, neither known to library.ydb.
	writeSampleCbz(t, filepath.Join(root, "Saga", "Saga 02.cbz"))
	newSeriesDir := filepath.Join(root, "NewSeries")
	if err := os.MkdirAll(newSeriesDir, 0o755); err != nil {
		t.Fatalf("mkdir NewSeries: %v", err)
	}
	writeSampleCbz(t, filepath.Join(newSeriesDir, "New 01.cbz"))

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	res, err := s.ScanFolder("/Saga", map[string]bool{}, map[string]bool{"Saga 01.cbz": true})
	if err != nil {
		t.Fatalf("ScanFolder(/Saga) error = %v", err)
	}
	if len(res.Files) != 1 || res.Files[0].Name != "Saga 02.cbz" {
		t.Fatalf("ScanFolder(/Saga).Files = %+v, want [Saga 02.cbz]", res.Files)
	}
	if res.Files[0].Hash == "" {
		t.Error("ScanFolder(/Saga).Files[0].Hash is empty, want a computed hash")
	}
	if res.Files[0].NumPages != 5 {
		t.Errorf("ScanFolder(/Saga).Files[0].NumPages = %d, want 5", res.Files[0].NumPages)
	}
	if res.Files[0].HasProgress {
		t.Error("ScanFolder(/Saga).Files[0].HasProgress = true, want false (never opened)")
	}

	res, err = s.ScanFolder("/", map[string]bool{"Saga": true}, map[string]bool{})
	if err != nil {
		t.Fatalf("ScanFolder(/) error = %v", err)
	}
	if len(res.Dirs) != 1 || res.Dirs[0] != "NewSeries" {
		t.Errorf("ScanFolder(/).Dirs = %v, want [NewSeries]", res.Dirs)
	}
}

// TestScanFolder_DropsFileThatFailsToOpen confirms a listed file that
// isn't actually a valid archive (ComputeHash succeeds on any bytes, but
// PageCount fails to open it) is dropped, not returned with a zero
// Hash/NumPages.
func TestScanFolder_DropsFileThatFailsToOpen(t *testing.T) {
	dir := newTestLibrary(t)
	root := filepath.Dir(dir)
	newSeriesDir := filepath.Join(root, "NewSeries")
	if err := os.MkdirAll(newSeriesDir, 0o755); err != nil {
		t.Fatalf("mkdir NewSeries: %v", err)
	}
	if err := os.WriteFile(filepath.Join(newSeriesDir, "Junk.cbz"), []byte("not a real archive"), 0o644); err != nil {
		t.Fatalf("write Junk.cbz: %v", err)
	}

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	res, err := s.ScanFolder("/NewSeries", map[string]bool{}, map[string]bool{})
	if err != nil {
		t.Fatalf("ScanFolder(/NewSeries) error = %v", err)
	}
	if len(res.Files) != 0 {
		t.Errorf("ScanFolder(/NewSeries).Files = %+v, want empty (Junk.cbz fails comic.PageCount)", res.Files)
	}
}

// TestScanFolder_MergesExistingLocalProgress confirms a scanned file with
// an existing local progress.Store row reports it via
// HasProgress/CurrentPage/Read.
func TestScanFolder_MergesExistingLocalProgress(t *testing.T) {
	dir := newTestLibrary(t)
	root := filepath.Dir(dir)
	newSeriesDir := filepath.Join(root, "NewSeries")
	if err := os.MkdirAll(newSeriesDir, 0o755); err != nil {
		t.Fatalf("mkdir NewSeries: %v", err)
	}
	writeSampleCbz(t, filepath.Join(newSeriesDir, "New 01.cbz"))

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	res, err := s.ScanFolder("/NewSeries", map[string]bool{}, map[string]bool{})
	if err != nil || len(res.Files) != 1 {
		t.Fatalf("ScanFolder(/NewSeries) = %+v, %v", res, err)
	}
	hash := res.Files[0].Hash

	if err := s.progress.SetCurrentPage(hash, 3); err != nil {
		t.Fatalf("progress.SetCurrentPage() error = %v", err)
	}

	res, err = s.ScanFolder("/NewSeries", map[string]bool{}, map[string]bool{})
	if err != nil || len(res.Files) != 1 {
		t.Fatalf("ScanFolder(/NewSeries) (2nd) = %+v, %v", res, err)
	}
	if !res.Files[0].HasProgress || res.Files[0].CurrentPage != 3 || res.Files[0].Read {
		t.Errorf("ScanFolder(/NewSeries).Files[0] = %+v, want HasProgress=true CurrentPage=3 Read=false", res.Files[0])
	}
}

func TestOpenUnindexedComic_OpensAndNavigates(t *testing.T) {
	dir := newTestLibrary(t)
	root := filepath.Dir(dir)
	newSeriesDir := filepath.Join(root, "NewSeries")
	if err := os.MkdirAll(newSeriesDir, 0o755); err != nil {
		t.Fatalf("mkdir NewSeries: %v", err)
	}
	writeSampleCbz(t, filepath.Join(newSeriesDir, "New 01.cbz"))

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.OpenUnindexedComic("/NewSeries", "New 01.cbz", "new-01-hash")
	if err != nil {
		t.Fatalf("OpenUnindexedComic() error = %v", err)
	}
	if img == nil {
		t.Fatal("OpenUnindexedComic() returned a nil image")
	}
	if s.PageCount() != 5 {
		t.Fatalf("PageCount() = %d, want 5", s.PageCount())
	}
	if _, err := s.OpenUnindexedComic("/NewSeries", "New 01.cbz", "new-01-hash"); err == nil {
		t.Error("second OpenUnindexedComic() while one is open error = nil, want non-nil")
	}
}

func TestOpenUnindexedComic_CloseComic_DoesNotBumpFolderResume(t *testing.T) {
	dir := newTestLibrary(t)
	root := filepath.Dir(dir)
	newSeriesDir := filepath.Join(root, "NewSeries")
	if err := os.MkdirAll(newSeriesDir, 0o755); err != nil {
		t.Fatalf("mkdir NewSeries: %v", err)
	}
	writeSampleCbz(t, filepath.Join(newSeriesDir, "New 01.cbz"))

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if _, err := s.OpenUnindexedComic("/NewSeries", "New 01.cbz", "new-01-hash"); err != nil {
		t.Fatalf("OpenUnindexedComic() error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	_, _, ok, err := s.progress.GetFolderResume(dir, "/NewSeries")
	if err != nil {
		t.Fatalf("GetFolderResume() error = %v", err)
	}
	if ok {
		t.Error("GetFolderResume(/NewSeries) ok = true, want false (an unindexed-comic session must not write a resume pointer)")
	}
}

// TestOpenUnindexedComic_ProgressPersistsAcrossReopen confirms closing an
// unindexed comic leaves a local progress row behind, and reopening it
// resumes from that saved position.
func TestOpenUnindexedComic_ProgressPersistsAcrossReopen(t *testing.T) {
	dir := newTestLibrary(t)
	root := filepath.Dir(dir)
	newSeriesDir := filepath.Join(root, "NewSeries")
	if err := os.MkdirAll(newSeriesDir, 0o755); err != nil {
		t.Fatalf("mkdir NewSeries: %v", err)
	}
	writeSampleCbz(t, filepath.Join(newSeriesDir, "New 01.cbz"))

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if _, err := s.OpenUnindexedComic("/NewSeries", "New 01.cbz", "new-01-hash"); err != nil {
		t.Fatalf("OpenUnindexedComic() error = %v", err)
	}
	if _, err := s.NextPage(); err != nil {
		t.Fatalf("NextPage() error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	rec, ok, err := s.progress.Get("new-01-hash")
	if err != nil || !ok {
		t.Fatalf("progress.Get() = %+v, %v, %v; want a saved record", rec, ok, err)
	}
	if rec.CurrentPage != 1 {
		t.Errorf("saved CurrentPage = %d, want 1", rec.CurrentPage)
	}

	if _, err := s.OpenUnindexedComic("/NewSeries", "New 01.cbz", "new-01-hash"); err != nil {
		t.Fatalf("second OpenUnindexedComic() error = %v", err)
	}
	if s.CurrentPage() != 1 {
		t.Errorf("CurrentPage() after reopen = %d, want 1 (resumed from saved progress)", s.CurrentPage())
	}
}

// TestOpenUnindexedComic_ThenIndexed_AdoptsLocalProgress confirms the
// end-to-end transition: a comic read while unindexed, then indexed and
// reopened via OpenComic, keeps its local progress and successfully
// checkpoints it to library.ydb now that a comic_info row exists.
func TestOpenUnindexedComic_ThenIndexed_AdoptsLocalProgress(t *testing.T) {
	dir := newTestLibrary(t)
	root := filepath.Dir(dir)
	newSeriesDir := filepath.Join(root, "NewSeries")
	if err := os.MkdirAll(newSeriesDir, 0o755); err != nil {
		t.Fatalf("mkdir NewSeries: %v", err)
	}
	writeSampleCbz(t, filepath.Join(newSeriesDir, "New 01.cbz"))

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if _, err := s.OpenUnindexedComic("/NewSeries", "New 01.cbz", "new-01-hash"); err != nil {
		t.Fatalf("OpenUnindexedComic() error = %v", err)
	}
	if _, err := s.NextPage(); err != nil {
		t.Fatalf("NextPage() error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	// Simulate YACReaderLibrary indexing "New 01.cbz" for real.
	db, err := sql.Open("sqlite", filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO folder (id, parentId, name, path) VALUES (3, 1, 'NewSeries', '/NewSeries');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (2, 'New 01', 5, 'new-01-hash', 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (2, 3, 2, 'New 01.cbz', '/NewSeries/New 01.cbz');
	`); err != nil {
		db.Close()
		t.Fatalf("seed indexed comic: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close seed db: %v", err)
	}

	comics, err := s.ComicsInFolder(3)
	if err != nil || len(comics) != 1 {
		t.Fatalf("ComicsInFolder(3) = %+v, %v", comics, err)
	}
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}
	if s.CurrentPage() != 1 {
		t.Errorf("CurrentPage() after indexing = %d, want 1 (local progress from before indexing must survive)", s.CurrentPage())
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	verifyDB, err := yacreader.Open(filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("yacreader.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	updated, err := verifyDB.ComicsInFolder(3)
	if err != nil || len(updated) != 1 {
		t.Fatalf("verify ComicsInFolder(3) = %+v, %v", updated, err)
	}
	if updated[0].CurrentPage != 1 {
		t.Errorf("library.ydb CurrentPage = %d, want 1 (checkpoint should now succeed, the comic_info row exists)", updated[0].CurrentPage)
	}
}

func TestMangaMode_WrapsProgressStore(t *testing.T) {
	dir := newTestLibraryWithNestedFolder(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if err := s.SetFolderMangaMode("/Saga", true, []string{"hX"}); err != nil {
		t.Fatal(err)
	}
	if on, err := s.MangaMode("hY", "/Saga"); err != nil || !on {
		t.Fatalf("MangaMode(folder default) = %v, %v, want true", on, err)
	}
	if err := s.SetComicMangaMode("hY", false); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.MangaMode("hY", "/Saga"); on {
		t.Error("comic override not applied")
	}
	// Keyed by this State's libraryDir, not a global folder path.
	if on, _ := s.progress.MangaMode("hZ", "some-other-lib", "/Saga"); on {
		t.Error("folder row leaked across libraryDir")
	}
}

func TestOpenComic_CarriesDisplayCapIntoNewSession(t *testing.T) {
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

	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}
	s.SetDisplayCap(500, 600)
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("second OpenComic() error = %v", err)
	}
	if w, h := s.session.DisplayCap(); w != 500 || h != 600 {
		t.Errorf("new session DisplayCap() = %dx%d, want 500x600", w, h)
	}
}

func TestSetDisplayCap_BeforeAnyOpen_AppliesToFirstSession(t *testing.T) {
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

	s.SetDisplayCap(320, 240) // no session yet: must not panic
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}
	if w, h := s.session.DisplayCap(); w != 320 || h != 240 {
		t.Errorf("DisplayCap() = %dx%d, want 320x240", w, h)
	}
}

func TestFindComicInFolder_ReturnsComicAndRealFolderPath(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	c, folder, ok, err := s.FindComicInFolder("/SAGA", "saga 01.cbz")
	if err != nil || !ok {
		t.Fatalf("FindComicInFolder() ok = %v, err = %v; want found", ok, err)
	}
	if c.Hash != "saga-01-hash" || folder != "/Saga" {
		t.Errorf("got hash %q folder %q, want saga-01-hash /Saga", c.Hash, folder)
	}
	if _, _, ok, err := s.FindComicInFolder("/Saga", "nope.cbz"); err != nil || ok {
		t.Errorf("missing: ok = %v, err = %v; want not found", ok, err)
	}
}

func TestOpenExternalComic_OpensAbsolutePath(t *testing.T) {
	dir := newTestLibrary(t)
	extDir := t.TempDir()
	extPath := filepath.Join(extDir, "Ext 01.cbz")
	writeSampleCbz(t, extPath)

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if _, err := s.OpenExternalComic(extPath, "ext-hash"); err != nil {
		t.Fatalf("OpenExternalComic() error = %v", err)
	}
	if s.PageCount() != 5 {
		t.Fatalf("PageCount() = %d, want 5", s.PageCount())
	}
	if _, err := s.OpenExternalComic(extPath, "ext-hash"); err == nil {
		t.Error("second OpenExternalComic() while one is open error = nil, want non-nil")
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}
	if _, _, ok, err := s.progress.GetFolderResume(dir, "/"); err != nil || ok {
		t.Errorf("GetFolderResume(/) ok = %v, err = %v; want no resume pointer", ok, err)
	}
}
