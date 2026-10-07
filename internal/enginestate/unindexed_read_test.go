package enginestate

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"longbox-reader/engine/yacreader"
)

// indexNewComic simulates YACReaderLibrary indexing "/NewSeries/New 01.cbz"
// (5 pages) under hash, as folder 3.
func indexNewComic(t *testing.T, dir, hash string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "library.ydb"))
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		INSERT INTO folder (id, parentId, name, path) VALUES (3, 1, 'NewSeries', '/NewSeries');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (2, 'New 01', 5, ?, 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (2, 3, 2, 'New 01.cbz', '/NewSeries/New 01.cbz');
	`, hash); err != nil {
		t.Fatalf("seed indexed comic: %v", err)
	}
}

func TestSetUnindexedRead_ThenIndexed_ComicsInFolderPushesIt(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if err := s.SetUnindexedRead("new-01-hash", 5); err != nil {
		t.Fatalf("SetUnindexedRead() error = %v", err)
	}
	indexNewComic(t, dir, "new-01-hash")

	comics, err := s.ComicsInFolder(3)
	if err != nil || len(comics) != 1 {
		t.Fatalf("ComicsInFolder(3) = %+v, %v", comics, err)
	}
	if c := comics[0]; !c.Read || c.CurrentPage != 4 || !c.HasBeenOpened {
		t.Errorf("ComicsInFolder(3)[0] = Read %v CurrentPage %d HasBeenOpened %v, want true/4/true", c.Read, c.CurrentPage, c.HasBeenOpened)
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
	if !updated[0].Read || updated[0].CurrentPage != 4 {
		t.Errorf("library.ydb = Read %v CurrentPage %d, want true/4", updated[0].Read, updated[0].CurrentPage)
	}
	if pending, _ := s.progress.IsPending("new-01-hash"); pending {
		t.Error("still pending after a successful push")
	}
}

func TestComicsInFolder_PushFails_StillOverlaysLocalProgress(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if err := s.SetUnindexedRead("new-01-hash", 5); err != nil {
		t.Fatalf("SetUnindexedRead() error = %v", err)
	}
	indexNewComic(t, dir, "new-01-hash")
	// An active YACReaderLibrary rescan makes every write refuse.
	if err := os.WriteFile(filepath.Join(dir, "maintenance.lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	comics, err := s.ComicsInFolder(3)
	if err != nil || len(comics) != 1 {
		t.Fatalf("ComicsInFolder(3) = %+v, %v", comics, err)
	}
	if !comics[0].Read || comics[0].CurrentPage != 4 {
		t.Errorf("ComicsInFolder(3)[0] = Read %v CurrentPage %d, want true/4 (local overlay)", comics[0].Read, comics[0].CurrentPage)
	}
	if pending, _ := s.progress.IsPending("new-01-hash"); !pending {
		t.Error("not pending after a failed push -- would never be retried")
	}
}

func TestClearUnindexedProgress_RemovesLocalProgress(t *testing.T) {
	dir := newTestLibrary(t)
	newSeriesDir := filepath.Join(filepath.Dir(dir), "NewSeries")
	if err := os.MkdirAll(newSeriesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeSampleCbz(t, filepath.Join(newSeriesDir, "New 01.cbz"))
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	res, err := s.ScanFolder("/NewSeries", map[string]bool{}, map[string]bool{})
	if err != nil || len(res.Files) != 1 {
		t.Fatalf("ScanFolder() = %+v, %v", res, err)
	}
	f := res.Files[0]
	if err := s.SetUnindexedRead(f.Hash, f.NumPages); err != nil {
		t.Fatalf("SetUnindexedRead() error = %v", err)
	}
	if err := s.ClearUnindexedProgress(f.Hash); err != nil {
		t.Fatalf("ClearUnindexedProgress() error = %v", err)
	}

	res, err = s.ScanFolder("/NewSeries", map[string]bool{}, map[string]bool{})
	if err != nil || len(res.Files) != 1 {
		t.Fatalf("ScanFolder() (2nd) = %+v, %v", res, err)
	}
	if res.Files[0].HasProgress {
		t.Errorf("Files[0] = %+v, want no progress after clear", res.Files[0])
	}
}
