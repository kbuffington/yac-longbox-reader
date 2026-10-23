package yacreader

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func newTestDB(t *testing.T) *DB {
	t.Helper()
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	if _, err := sqlDB.Exec(schemaSQL); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	// currentPage=5 here is a raw, 1-based YACReaderLibrary value (as it
	// would actually be stored on disk) — the queries below must convert
	// it to the 0-based index 4 before returning it as Comic.CurrentPage.
	seed := `
		INSERT INTO folder (id, parentId, name, path) VALUES (1, 1, 'root', '/');
		INSERT INTO folder (id, parentId, name, path, firstChildHash) VALUES (2, 1, 'Saga', '/Saga', 'hash-saga-1');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read, hasBeenOpened)
			VALUES (1, 'Saga 1', 22, 'hash-saga-1', 5, 0, 1);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path)
			VALUES (1, 2, 1, 'Saga 01.cbz', '/Saga/Saga 01.cbz');
		INSERT INTO folder (id, parentId, name, path) VALUES (3, 1, 'NullFolder', '/NullFolder');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read, hasBeenOpened)
			VALUES (2, NULL, NULL, 'hash-null-1', NULL, NULL, NULL);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path)
			VALUES (2, 3, 2, 'Null 01.cbz', NULL);
	`
	if _, err := sqlDB.Exec(seed); err != nil {
		t.Fatalf("seed fixture: %v", err)
	}
	return &DB{sql: sqlDB}
}

func TestFolderTree(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	folders, err := db.FolderTree()
	if err != nil {
		t.Fatalf("FolderTree() error = %v", err)
	}
	// 3, not 2: the fixture also seeds folder id 3 (used by
	// TestComicsInFolderWithNulls below).
	if len(folders) != 3 {
		t.Fatalf("got %d folders, want 3", len(folders))
	}

	byID := make(map[int64]Folder, len(folders))
	for _, f := range folders {
		byID[f.ID] = f
	}
	if got := byID[2].FirstChildHash; got != "hash-saga-1" {
		t.Errorf("folder 2 (Saga) FirstChildHash = %q, want %q", got, "hash-saga-1")
	}
	// Folder 1 (root) never gets a firstChildHash written by
	// YACReaderLibrary -- confirmed against three real libraries the
	// column is genuinely SQL NULL there, not an empty string. Scanning
	// must tolerate that without erroring, defaulting to "".
	if got := byID[1].FirstChildHash; got != "" {
		t.Errorf("folder 1 (root) FirstChildHash = %q, want \"\" (column is SQL NULL)", got)
	}
}

func TestComicsInFolder(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	comics, err := db.ComicsInFolder(2)
	if err != nil {
		t.Fatalf("ComicsInFolder() error = %v", err)
	}
	if len(comics) != 1 {
		t.Fatalf("got %d comics, want 1", len(comics))
	}
	c := comics[0]
	if c.Hash != "hash-saga-1" || c.Title != "Saga 1" || c.NumPages != 22 || c.CurrentPage != 4 {
		t.Errorf("comic = %+v, want CurrentPage=4 (converted from raw 1-based value 5)", c)
	}
}

// TestComicsInFolderSubtree_IncludesNestedDescendants nests a folder two
// levels under root (root/Saga/Deluxe) to prove ComicsInFolderSubtree
// descends further than one level, and that a sibling folder's comic
// (NullFolder's) isn't swept in too.
func TestComicsInFolderSubtree_IncludesNestedDescendants(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	if _, err := db.sql.Exec(`
		INSERT INTO folder (id, parentId, name, path) VALUES (4, 2, 'Deluxe', '/Saga/Deluxe');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read, hasBeenOpened)
			VALUES (3, 'Saga Deluxe 1', 50, 'hash-saga-deluxe-1', 1, 0, 1);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path)
			VALUES (3, 4, 3, 'Saga Deluxe 01.cbz', '/Saga/Deluxe/Saga Deluxe 01.cbz');
	`); err != nil {
		t.Fatalf("seed nested folder: %v", err)
	}

	comics, err := db.ComicsInFolderSubtree(2) // Saga
	if err != nil {
		t.Fatalf("ComicsInFolderSubtree(2) error = %v", err)
	}

	hashes := make(map[string]bool, len(comics))
	for _, c := range comics {
		hashes[c.Hash] = true
	}
	if len(comics) != 2 || !hashes["hash-saga-1"] || !hashes["hash-saga-deluxe-1"] {
		t.Errorf("ComicsInFolderSubtree(2) hashes = %v, want exactly [hash-saga-1 hash-saga-deluxe-1]", hashes)
	}
	if hashes["hash-null-1"] {
		t.Error("ComicsInFolderSubtree(2) included hash-null-1, from sibling folder NullFolder")
	}
}

func TestFolderAncestors_LeafReturnsWholeChainToRoot(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	if _, err := db.sql.Exec(`INSERT INTO folder (id, parentId, name, path) VALUES (4, 2, 'Deluxe', '/Saga/Deluxe')`); err != nil {
		t.Fatalf("seed nested folder: %v", err)
	}

	ancestors, err := db.FolderAncestors(4)
	if err != nil {
		t.Fatalf("FolderAncestors() error = %v", err)
	}
	if len(ancestors) != 3 {
		t.Fatalf("len(ancestors) = %d, want 3 (Deluxe, Saga, root)", len(ancestors))
	}
	if ancestors[0].ID != 4 || ancestors[0].Path != "/Saga/Deluxe" {
		t.Errorf("ancestors[0] = %+v, want Deluxe itself first", ancestors[0])
	}
	if ancestors[1].ID != 2 || ancestors[1].Path != "/Saga" {
		t.Errorf("ancestors[1] = %+v, want Saga", ancestors[1])
	}
	if ancestors[2].ID != 1 || ancestors[2].Path != "/" {
		t.Errorf("ancestors[2] = %+v, want root", ancestors[2])
	}
}

func TestFolderAncestors_OneLevel(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	ancestors, err := db.FolderAncestors(2) // Saga, direct child of root
	if err != nil {
		t.Fatalf("FolderAncestors() error = %v", err)
	}
	if len(ancestors) != 2 {
		t.Fatalf("len(ancestors) = %d, want 2 (Saga, root)", len(ancestors))
	}
	if ancestors[0].ID != 2 || ancestors[1].ID != 1 {
		t.Errorf("ancestors = %+v, want [Saga, root]", ancestors)
	}
}

// TestFolderAncestors_RootReturnsJustItself confirms the CTE terminates
// on the self-referential root row instead of looping forever.
func TestFolderAncestors_RootReturnsJustItself(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	ancestors, err := db.FolderAncestors(1)
	if err != nil {
		t.Fatalf("FolderAncestors() error = %v", err)
	}
	if len(ancestors) != 1 || ancestors[0].ID != 1 {
		t.Errorf("FolderAncestors(root) = %+v, want just [root]", ancestors)
	}
}

func TestComicsInFolderSubtree_Root_ReturnsEveryComic(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	comics, err := db.ComicsInFolderSubtree(1) // root
	if err != nil {
		t.Fatalf("ComicsInFolderSubtree(1) error = %v", err)
	}
	if len(comics) != 2 {
		t.Fatalf("got %d comics, want 2 (hash-saga-1 and hash-null-1)", len(comics))
	}
}

func TestComicsInFolderSubtree_Leaf_ReturnsOnlyItsOwn(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	comics, err := db.ComicsInFolderSubtree(3) // NullFolder, no children
	if err != nil {
		t.Fatalf("ComicsInFolderSubtree(3) error = %v", err)
	}
	if len(comics) != 1 || comics[0].Hash != "hash-null-1" {
		t.Errorf("ComicsInFolderSubtree(3) = %+v, want just [hash-null-1]", comics)
	}
}

func TestFindComicByPath(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	c, ok, err := db.FindComicByPath("/Saga/Saga 01.cbz")
	if err != nil {
		t.Fatalf("FindComicByPath() error = %v", err)
	}
	if !ok {
		t.Fatal("FindComicByPath() ok = false, want true")
	}
	if c.Hash != "hash-saga-1" || c.CurrentPage != 4 {
		t.Errorf("comic = %+v, want CurrentPage=4 (converted from raw 1-based value 5)", c)
	}

	_, ok, err = db.FindComicByPath("/nonexistent.cbz")
	if err != nil {
		t.Fatalf("FindComicByPath() error = %v", err)
	}
	if ok {
		t.Error("FindComicByPath() ok = true for a path that doesn't exist, want false")
	}
}

// TestComicsInFolderWithNulls covers a comic row whose read, hasBeenOpened,
// path, and currentPage columns are all NULL — legal per the schema (none
// of the four is NOT NULL) even though a well-behaved YACReaderLibrary write
// normally populates them. ComicsInFolder must tolerate this and fall back
// to zero values instead of erroring out of the whole folder listing.
func TestComicsInFolderWithNulls(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	comics, err := db.ComicsInFolder(3)
	if err != nil {
		t.Fatalf("ComicsInFolder() error = %v", err)
	}
	if len(comics) != 1 {
		t.Fatalf("got %d comics, want 1", len(comics))
	}
	c := comics[0]
	if c.Path != "" {
		t.Errorf("c.Path = %q, want \"\" (zero value) for NULL path", c.Path)
	}
	if c.Read != false {
		t.Errorf("c.Read = %v, want false (zero value) for NULL read", c.Read)
	}
	if c.HasBeenOpened != false {
		t.Errorf("c.HasBeenOpened = %v, want false (zero value) for NULL hasBeenOpened", c.HasBeenOpened)
	}
	if c.CurrentPage != 0 {
		t.Errorf("c.CurrentPage = %v, want 0 (zero value) for NULL currentPage", c.CurrentPage)
	}
}

func TestFolderPath(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	path, err := db.FolderPath(2)
	if err != nil {
		t.Fatalf("FolderPath(2) error = %v", err)
	}
	if path != "/Saga" {
		t.Errorf("FolderPath(2) = %q, want \"/Saga\"", path)
	}

	if _, err := db.FolderPath(999); err == nil {
		t.Error("FolderPath(999) error = nil, want non-nil for a nonexistent folder")
	}
}

func TestYacToZeroBasedPage(t *testing.T) {
	cases := []struct {
		raw  int
		want int
	}{
		{1, 0}, // first page viewed -> index 0
		{5, 4},
		{22, 21},
		{0, 0},  // defensive clamp: shouldn't happen given the column's DEFAULT 1, but must not go negative
		{-3, 0}, // defensive clamp
	}
	for _, c := range cases {
		got := yacToZeroBasedPage(c.raw)
		if got != c.want {
			t.Errorf("yacToZeroBasedPage(%d) = %d, want %d", c.raw, got, c.want)
		}
	}
}

func TestFolderComicCounts(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	// Add a second, read comic to folder 2 (Saga) so Total and Read can
	// be distinguished (the base fixture's one Saga comic is unread).
	if _, err := db.sql.Exec(`
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read, hasBeenOpened)
			VALUES (3, 'Saga 2', 22, 'hash-saga-2', 22, 1, 1);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path)
			VALUES (3, 2, 3, 'Saga 02.cbz', '/Saga/Saga 02.cbz');
	`); err != nil {
		t.Fatalf("seed extra comic: %v", err)
	}

	counts, err := db.FolderComicCounts()
	if err != nil {
		t.Fatalf("FolderComicCounts() error = %v", err)
	}

	if got := counts[2]; got.Total != 2 || got.Read != 1 {
		t.Errorf("counts[2] = %+v, want {Total:2 Read:1}", got)
	}
	if got := counts[3]; got.Total != 1 || got.Read != 0 {
		t.Errorf("counts[3] = %+v, want {Total:1 Read:0} (NULL read treated as unread)", got)
	}
	if _, ok := counts[1]; ok {
		t.Errorf("counts[1] present, want absent (root folder has no direct comics)")
	}
}

func TestCoverPath(t *testing.T) {
	got := CoverPath(`F:\Comics\Image\.yacreaderlibrary`, "abc123")
	want := filepath.Join(`F:\Comics\Image\.yacreaderlibrary`, "covers", "abc123.jpg")
	if got != want {
		t.Errorf("CoverPath() = %q, want %q", got, want)
	}
}

func TestComicArchivePath(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	folderPath, fileName, ok, err := db.ComicArchivePath("hash-saga-1")
	if err != nil {
		t.Fatalf("ComicArchivePath() error = %v", err)
	}
	if !ok || folderPath != "/Saga" || fileName != "Saga 01.cbz" {
		t.Errorf("ComicArchivePath() = (%q, %q, %v), want (\"/Saga\", \"Saga 01.cbz\", true)", folderPath, fileName, ok)
	}
}

// comic.path can diverge from the real on-disk location (see Comic.Path's
// doc comment) -- the result must come from folder.path + fileName.
func TestComicArchivePath_IgnoresDivergentComicPath(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()
	if _, err := db.sql.Exec(`
		INSERT INTO folder (id, parentId, name, path) VALUES (4, 1, '!Misc', '/!Misc');
		INSERT INTO comic_info (id, title, numPages, hash) VALUES (3, 'Marvel Tales 30', 20, 'hash-misc-1');
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path)
			VALUES (3, 4, 3, 'Marvel Tales 030.cbz', '/!Misc Tales 030.cbz');
	`); err != nil {
		t.Fatalf("seed divergent comic: %v", err)
	}

	folderPath, fileName, ok, err := db.ComicArchivePath("hash-misc-1")
	if err != nil {
		t.Fatalf("ComicArchivePath() error = %v", err)
	}
	if !ok || folderPath != "/!Misc" || fileName != "Marvel Tales 030.cbz" {
		t.Errorf("ComicArchivePath() = (%q, %q, %v), want (\"/!Misc\", \"Marvel Tales 030.cbz\", true)", folderPath, fileName, ok)
	}
}

func TestComicArchivePath_UnknownHash(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	folderPath, fileName, ok, err := db.ComicArchivePath("no-such-hash")
	if err != nil {
		t.Fatalf("ComicArchivePath() error = %v, want nil for an unknown hash", err)
	}
	if ok || folderPath != "" || fileName != "" {
		t.Errorf("ComicArchivePath() = (%q, %q, %v), want (\"\", \"\", false)", folderPath, fileName, ok)
	}
}

func TestComicAndFolderDates(t *testing.T) {
	db := newTestDB(t)
	if _, err := db.sql.Exec(`
		UPDATE comic_info SET added = 1700000000, lastTimeOpened = 1700000500 WHERE id = 1;
		UPDATE folder SET added = 1690000000 WHERE id = 2;`); err != nil {
		t.Fatalf("seed dates: %v", err)
	}

	comics, err := db.ComicsInFolder(2)
	if err != nil || len(comics) != 1 {
		t.Fatalf("ComicsInFolder(2) = %v, %v", comics, err)
	}
	if comics[0].Added != 1700000000 || comics[0].LastTimeOpened != 1700000500 {
		t.Errorf("Added/LastTimeOpened = %d/%d, want 1700000000/1700000500", comics[0].Added, comics[0].LastTimeOpened)
	}

	folders, err := db.FolderTree()
	if err != nil {
		t.Fatalf("FolderTree() error = %v", err)
	}
	for _, f := range folders {
		if f.ID == 2 && f.Added != 1690000000 {
			t.Errorf("folder 2 Added = %d, want 1690000000", f.Added)
		}
	}
}

// Older YACReaderLibrary schemas have no added columns; queries must still
// work, reporting 0.
func TestDates_ColumnsMissing_ReadAsZero(t *testing.T) {
	sqlDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	if _, err := sqlDB.Exec(`
		CREATE TABLE comic_info (id INTEGER PRIMARY KEY, title TEXT, numPages INTEGER, hash TEXT,
			currentPage INTEGER, read BOOLEAN, hasBeenOpened BOOLEAN);
		CREATE TABLE folder (id INTEGER PRIMARY KEY, parentId INTEGER, name TEXT, path TEXT, firstChildHash TEXT);
		CREATE TABLE comic (id INTEGER PRIMARY KEY, parentId INTEGER, comicInfoId INTEGER, fileName TEXT, path TEXT);
		INSERT INTO folder VALUES (1, 1, 'root', '/', NULL);
		INSERT INTO comic_info VALUES (1, 'A', 10, 'h', 1, 0, 0);
		INSERT INTO comic VALUES (1, 1, 1, 'A.cbz', '/A.cbz');`); err != nil {
		t.Fatalf("create old schema: %v", err)
	}
	db := &DB{sql: sqlDB}

	comics, err := db.ComicsInFolder(1)
	if err != nil || len(comics) != 1 {
		t.Fatalf("ComicsInFolder(1) = %v, %v", comics, err)
	}
	if comics[0].Added != 0 || comics[0].LastTimeOpened != 0 {
		t.Errorf("Added/LastTimeOpened = %d/%d, want 0/0", comics[0].Added, comics[0].LastTimeOpened)
	}
	if _, err := db.FolderTree(); err != nil {
		t.Errorf("FolderTree() error = %v", err)
	}
}

func TestFindComicInFolder(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	c, ok, err := db.FindComicInFolder("/saga", "SAGA 01.cbz")
	if err != nil || !ok {
		t.Fatalf("FindComicInFolder() ok = %v, err = %v; want found", ok, err)
	}
	if c.Hash != "hash-saga-1" || c.CurrentPage != 4 {
		t.Errorf("got hash %q page %d, want hash-saga-1 page 4", c.Hash, c.CurrentPage)
	}
	if _, ok, err := db.FindComicInFolder("/Saga", "missing.cbz"); err != nil || ok {
		t.Errorf("missing file: ok = %v, err = %v; want not found", ok, err)
	}
	if _, ok, err := db.FindComicInFolder("/NullFolder", "Saga 01.cbz"); err != nil || ok {
		t.Errorf("wrong folder: ok = %v, err = %v; want not found", ok, err)
	}
}
