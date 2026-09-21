package comic

import (
	"archive/zip"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"longbox-reader/engine/progress"
	"longbox-reader/engine/yacreader"
)

func newTestStore(t *testing.T) *progress.Store {
	t.Helper()
	s, err := progress.Open(filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("progress.Open() error = %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// newTestWriter creates a temp library.ydb-shaped file with a single
// comic_info row for hash, and returns a *yacreader.Writer opened against
// it, plus the file's path (for tests that need to verify the written
// values directly).
func newTestWriter(t *testing.T, hash string, currentPage int, read bool) (*yacreader.Writer, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() (setup) error = %v", err)
	}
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
	`); err != nil {
		setupDB.Close()
		t.Fatalf("create schema: %v", err)
	}
	if _, err := setupDB.Exec(`INSERT INTO comic_info (hash, currentPage, read) VALUES (?, ?, ?)`, hash, currentPage, read); err != nil {
		setupDB.Close()
		t.Fatalf("seed comic_info: %v", err)
	}
	if err := setupDB.Close(); err != nil {
		t.Fatalf("close setup db: %v", err)
	}

	w, err := yacreader.OpenWriter(path)
	if err != nil {
		t.Fatalf("yacreader.OpenWriter() error = %v", err)
	}
	t.Cleanup(func() { w.Close() })
	return w, path
}

func TestSession_NavigationAndAutoRead(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "testhash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if got := s.PageCount(); got != 5 {
		t.Fatalf("PageCount() = %d, want 5", got)
	}

	for i := 0; i < 4; i++ {
		if _, err := s.NextPage(); err != nil {
			t.Fatalf("NextPage() at step %d error = %v", i, err)
		}
	}
	if s.CurrentPage() != 4 {
		t.Fatalf("CurrentPage() = %d, want 4 (last page)", s.CurrentPage())
	}

	rec, ok, err := store.Get("testhash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if !rec.Read {
		t.Error("comic should be auto-marked read after reaching the last page")
	}

	if err := s.MarkUnread(); err != nil {
		t.Fatalf("MarkUnread() error = %v", err)
	}
	rec, _, _ = store.Get("testhash")
	if rec.Read {
		t.Error("MarkUnread() should override the automatic read state")
	}
}

// TestSession_NavigateAwayFromLastPage_AutoUnmarksRead covers the
// symmetric counterpart to auto-mark-read: reaching the last page marks
// the comic read automatically, so navigating away from it (without any
// explicit MarkUnread() call) must automatically clear that flag again
// -- otherwise the library would show a comic as "read" while the
// reader is actually sitting on some earlier page.
func TestSession_NavigateAwayFromLastPage_AutoUnmarksRead(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "unmark-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	for i := 0; i < 4; i++ {
		if _, err := s.NextPage(); err != nil {
			t.Fatalf("NextPage() at step %d error = %v", i, err)
		}
	}
	rec, ok, err := store.Get("unmark-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if !rec.Read {
		t.Fatal("setup: comic should be auto-marked read after reaching the last page")
	}

	if _, err := s.PrevPage(); err != nil {
		t.Fatalf("PrevPage() error = %v", err)
	}

	rec, ok, err = store.Get("unmark-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() after PrevPage() = %+v, %v, %v", rec, ok, err)
	}
	if rec.Read {
		t.Error("comic should be auto-unmarked read after navigating away from the last page")
	}
	if rec.CurrentPage != 3 {
		t.Errorf("rec.CurrentPage = %d, want 3", rec.CurrentPage)
	}
}

// TestSession_NavigateAwayFromLastPage_ChecksPointsUnreadToWriter
// confirms the auto-unmark also pushes to library.ydb immediately (not
// just leaving the local row pending until Close), mirroring how
// auto-mark-read already checkpoints immediately rather than waiting.
func TestSession_NavigateAwayFromLastPage_ChecksPointsUnreadToWriter(t *testing.T) {
	store := newTestStore(t)
	writer, libPath := newTestWriter(t, "unmark-checkpoint-hash", 1, false)

	s, err := Open("../archive/testdata/sample.cbz", "unmark-checkpoint-hash", 0, false, store, writer)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	for i := 0; i < 4; i++ {
		if _, err := s.NextPage(); err != nil {
			t.Fatalf("NextPage() at step %d error = %v", i, err)
		}
	}
	// Now on the last page (index 4), auto-marked read and checkpointed.

	if _, err := s.PrevPage(); err != nil {
		t.Fatalf("PrevPage() error = %v", err)
	}

	verifyDB, err := sql.Open("sqlite", libPath)
	if err != nil {
		t.Fatalf("sql.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	var currentPage int
	var read bool
	if err := verifyDB.QueryRow(`SELECT currentPage, read FROM comic_info WHERE hash = ?`, "unmark-checkpoint-hash").
		Scan(&currentPage, &read); err != nil {
		t.Fatalf("query comic_info: %v", err)
	}
	if read {
		t.Error("comic_info.read = true after navigating away from the last page, want false (checkpoint should push the auto-unmark immediately)")
	}
	if currentPage != 4 { // 0-based page 3 -> 1-based 4
		t.Errorf("comic_info.currentPage = %d, want 4 (1-based page 3)", currentPage)
	}
}

// This test exists specifically to lock in the YACReader import wiring
// with an automated check, rather than relying only on the manual CLI
// smoke test (Task 11, Step 5) to catch a regression. It checks
// store.Get BEFORE any navigation — if Open() stopped adopting
// library.ydb's fresh value when nothing is pending, this would fail
// (whereas TestSession_NavigationAndAutoRead would not, since
// SetCurrentPage creates its own row regardless).
func TestSession_ImportsYACReaderProgressOnFirstOpen(t *testing.T) {
	store := newTestStore(t)

	if _, ok, _ := store.Get("imported-hash"); ok {
		t.Fatal("store already has a record before Open() — test setup is wrong")
	}

	s, err := Open("../archive/testdata/sample.cbz", "imported-hash", 2, true, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	rec, ok, err := store.Get("imported-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() after Open() = %+v, %v, %v; want a seeded record", rec, ok, err)
	}
	if rec.CurrentPage != 2 || !rec.Read {
		t.Errorf("seeded record = %+v, want CurrentPage=2, Read=true", rec)
	}
	if s.CurrentPage() != 2 {
		t.Errorf("Session.CurrentPage() = %d, want 2 (restored from imported progress)", s.CurrentPage())
	}
}

func TestSession_PrevPage(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "prevpage-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	for i := 0; i < 2; i++ {
		if _, err := s.NextPage(); err != nil {
			t.Fatalf("NextPage() at step %d error = %v", i, err)
		}
	}
	if s.CurrentPage() != 2 {
		t.Fatalf("CurrentPage() = %d, want 2 after two NextPage() calls", s.CurrentPage())
	}

	img, err := s.PrevPage()
	if err != nil {
		t.Fatalf("PrevPage() error = %v", err)
	}
	if s.CurrentPage() != 1 {
		t.Fatalf("CurrentPage() = %d, want 1 after PrevPage()", s.CurrentPage())
	}
	if img == nil || img.Bounds().Empty() {
		t.Error("PrevPage() returned no decoded page data")
	}
}

func TestSession_SetCurrentPage_OutOfRange(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "outofrange-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if _, err := s.SetCurrentPage(-1); err == nil {
		t.Error("SetCurrentPage(-1) error = nil, want non-nil")
	} else if !strings.Contains(err.Error(), "range") {
		t.Errorf("SetCurrentPage(-1) error = %q, want it to mention the valid range", err.Error())
	}

	if _, err := s.SetCurrentPage(s.PageCount()); err == nil {
		t.Error("SetCurrentPage(PageCount()) error = nil, want non-nil")
	} else if !strings.Contains(err.Error(), "range") {
		t.Errorf("SetCurrentPage(PageCount()) error = %q, want it to mention the valid range", err.Error())
	}
}

// TestSession_PeekPage_DoesNotChangeCurrentOrProgress covers the whole
// point of PeekPage over SetCurrentPage: fetching a page's pixels for
// display (e.g. a two-page spread's companion page) must not move the
// session's current page or touch persisted progress.
func TestSession_PeekPage_DoesNotChangeCurrentOrProgress(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "peekpage-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.PeekPage(3)
	if err != nil {
		t.Fatalf("PeekPage(3) error = %v", err)
	}
	if img == nil || img.Bounds().Empty() {
		t.Error("PeekPage(3) returned no decoded page data")
	}
	if s.CurrentPage() != 0 {
		t.Errorf("CurrentPage() = %d after PeekPage(3), want 0 (unchanged)", s.CurrentPage())
	}

	// Open() already seeds a progress record via AdoptIfNotPending before
	// any navigation (see TestSession_ImportsYACReaderProgressOnFirstOpen)
	// -- PeekPage must leave its CurrentPage value untouched, not move it
	// to the peeked page.
	rec, ok, err := store.Get("peekpage-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 0 {
		t.Errorf("progress CurrentPage = %d after PeekPage(3), want 0 (unchanged)", rec.CurrentPage)
	}
}

func TestSession_PeekPage_OutOfRange(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "peekpage-range-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if _, err := s.PeekPage(-1); err == nil {
		t.Error("PeekPage(-1) error = nil, want non-nil")
	} else if !strings.Contains(err.Error(), "range") {
		t.Errorf("PeekPage(-1) error = %q, want it to mention the valid range", err.Error())
	}

	if _, err := s.PeekPage(s.PageCount()); err == nil {
		t.Error("PeekPage(PageCount()) error = nil, want non-nil")
	} else if !strings.Contains(err.Error(), "range") {
		t.Errorf("PeekPage(PageCount()) error = %q, want it to mention the valid range", err.Error())
	}
}

// TestOpen_ZeroRecognizedPages builds a tiny .cbz containing only a
// non-image entry (so isImageName filters out every page) and confirms
// Open rejects it with a clear error rather than returning a Session
// whose PageCount() is 0 (which would then fail confusingly and, before
// the Fix 4/5 reordering, would malform the out-of-range error message
// via "(0-%d)" with PageCount()-1 == -1).
func TestOpen_ZeroRecognizedPages(t *testing.T) {
	store := newTestStore(t)

	zipPath := filepath.Join(t.TempDir(), "empty.cbz")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("os.Create() error = %v", err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("notes.txt")
	if err != nil {
		t.Fatalf("zip.Create() error = %v", err)
	}
	if _, err := w.Write([]byte("not a page")); err != nil {
		t.Fatalf("write zip entry: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip.Close() error = %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close zip file: %v", err)
	}

	_, err = Open(zipPath, "no-pages-hash", 0, false, store, nil)
	if err == nil {
		t.Fatal("Open() error = nil for an archive with zero recognized pages, want a clear error")
	}
	if !strings.Contains(err.Error(), "no readable pages") {
		t.Errorf("Open() error = %q, want it to mention no readable pages", err.Error())
	}

	// Fix 5: a failed Open must not leave an orphaned/seeded progress row
	// behind -- the pending check/adopt logic must not run before the
	// zero-pages check.
	if _, ok, _ := store.Get("no-pages-hash"); ok {
		t.Error("Open() failure left a seeded progress row behind, want none")
	}
}

// TestOpen_FailedArchiveOpen_NoOrphanedProgressRow is Fix 5's regression
// test: previously ImportIfMissing ran before openArchive, so a failed
// archive open (bad/corrupt file) still left a seeded progress row
// behind. Open now opens the archive first, so a corrupt archive must
// fail without touching the Progress Store at all.
func TestOpen_FailedArchiveOpen_NoOrphanedProgressRow(t *testing.T) {
	store := newTestStore(t)

	_, err := Open("../archive/testdata/corrupt.cbz", "corrupt-hash", 0, false, store, nil)
	if err == nil {
		t.Fatal("Open() error = nil for a corrupt archive, want non-nil")
	}
	if _, ok, _ := store.Get("corrupt-hash"); ok {
		t.Error("Open() failure on a corrupt archive left a seeded progress row behind, want none")
	}
}

func TestSession_Open_NotPending_AdoptsFreshYACReaderValue(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "adopt-hash", 3, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if s.CurrentPage() != 3 {
		t.Fatalf("CurrentPage() = %d, want 3 (adopted from fresh yac value)", s.CurrentPage())
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	// Local row is now synced (pending=false, set by SetSynced during the
	// first Open). A second Open with a *different* fresh yac value should
	// adopt it, simulating YACReaderLibrary having advanced the page since.
	s2, err := Open("../archive/testdata/sample.cbz", "adopt-hash", 4, false, store, nil)
	if err != nil {
		t.Fatalf("second Open() error = %v", err)
	}
	defer s2.Close()
	if s2.CurrentPage() != 4 {
		t.Errorf("CurrentPage() = %d, want 4 (should adopt the newer library.ydb value, not the stale local one)", s2.CurrentPage())
	}
}

func TestSession_Open_Pending_KeepsLocalValue(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "pending-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()
	if _, err := s.NextPage(); err != nil {
		t.Fatalf("NextPage() error = %v", err)
	}
	if s.CurrentPage() != 1 {
		t.Fatalf("CurrentPage() = %d, want 1", s.CurrentPage())
	}
	// Local row is now pending=true (page 1, unsynced -- nil writer means
	// nothing will ever push it). A second Open with an older-looking fresh
	// yac value must NOT override it.
	s2, err := Open("../archive/testdata/sample.cbz", "pending-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("second Open() error = %v", err)
	}
	defer s2.Close()
	if s2.CurrentPage() != 1 {
		t.Errorf("CurrentPage() = %d, want 1 (pending local value must win over a fresh-but-older yac value)", s2.CurrentPage())
	}
}

func TestAdoptIfNotPending_NotPending_AdoptsFreshValue(t *testing.T) {
	store := newTestStore(t)
	if err := AdoptIfNotPending(store, "adopt-direct-hash", 7, true); err != nil {
		t.Fatalf("AdoptIfNotPending() error = %v", err)
	}
	rec, ok, err := store.Get("adopt-direct-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 7 || !rec.Read {
		t.Errorf("Get() = %+v, want CurrentPage=7 Read=true", rec)
	}
	pending, err := store.IsPending("adopt-direct-hash")
	if err != nil || pending {
		t.Errorf("IsPending() = %v, %v; want false, nil", pending, err)
	}
}

func TestAdoptIfNotPending_Pending_KeepsLocalValue(t *testing.T) {
	store := newTestStore(t)
	if err := store.SetCurrentPage("pending-direct-hash", 3); err != nil {
		t.Fatalf("SetCurrentPage() error = %v", err)
	}
	if err := AdoptIfNotPending(store, "pending-direct-hash", 99, true); err != nil {
		t.Fatalf("AdoptIfNotPending() error = %v", err)
	}
	rec, ok, err := store.Get("pending-direct-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 3 || rec.Read {
		t.Errorf("Get() = %+v, want CurrentPage=3 Read=false (pending local value preserved, not overwritten)", rec)
	}
}

func TestOpenArchive_UnsupportedExtension(t *testing.T) {
	if _, err := openArchive("foo.txt"); err == nil {
		t.Error("openArchive(\"foo.txt\") error = nil, want non-nil for unsupported extension")
	}
}

func TestPageCount(t *testing.T) {
	if got, err := PageCount("../archive/testdata/sample.cbz"); err != nil || got != 5 {
		t.Errorf("PageCount(sample.cbz) = %d, %v, want 5, nil", got, err)
	}
	if got, err := PageCount("../archive/testdata/sample.cbr"); err != nil || got != 5 {
		t.Errorf("PageCount(sample.cbr) = %d, %v, want 5, nil", got, err)
	}
	if _, err := PageCount("../archive/testdata/corrupt.cbz"); err == nil {
		t.Error("PageCount(corrupt.cbz) error = nil, want non-nil")
	}

	zipPath := filepath.Join(t.TempDir(), "empty.cbz")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatalf("os.Create() error = %v", err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("notes.txt")
	if err != nil {
		t.Fatalf("zip.Create() error = %v", err)
	}
	if _, err := w.Write([]byte("not a page")); err != nil {
		t.Fatalf("write zip entry: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip.Close() error = %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close zip file: %v", err)
	}
	if _, err := PageCount(zipPath); err == nil {
		t.Error("PageCount(empty.cbz) error = nil, want non-nil for zero recognized pages")
	} else if !strings.Contains(err.Error(), "no readable pages") {
		t.Errorf("PageCount(empty.cbz) error = %q, want it to mention no readable pages", err.Error())
	}
}

func TestDecodeCoverPage(t *testing.T) {
	img, err := DecodeCoverPage("../archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("DecodeCoverPage(sample.cbz) error = %v", err)
	}
	if img == nil || img.Bounds().Empty() {
		t.Error("DecodeCoverPage(sample.cbz) returned no decoded page data")
	}

	if _, err := DecodeCoverPage("../archive/testdata/corrupt.cbz"); err == nil {
		t.Error("DecodeCoverPage(corrupt.cbz) error = nil, want non-nil")
	}

	path := newBadPageZip(t, 1, 0) // 1 page total, and it's bad
	if _, err := DecodeCoverPage(path); !errors.Is(err, ErrPageLoadFailed) {
		t.Errorf("DecodeCoverPage(bad first page) error = %v, want ErrPageLoadFailed", err)
	}
}

func TestSession_MarkRead_Direct(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "markread-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if s.CurrentPage() != 0 {
		t.Fatalf("CurrentPage() = %d, want 0 (no navigation yet)", s.CurrentPage())
	}

	if err := s.MarkRead(); err != nil {
		t.Fatalf("MarkRead() error = %v", err)
	}

	rec, ok, err := store.Get("markread-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if !rec.Read {
		t.Error("MarkRead() should mark the comic read even without navigating to the last page")
	}
}

func TestSession_Close_ChecksPointsToWriter(t *testing.T) {
	store := newTestStore(t)
	writer, libPath := newTestWriter(t, "checkpoint-hash", 1, false)

	s, err := Open("../archive/testdata/sample.cbz", "checkpoint-hash", 0, false, store, writer)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if _, err := s.NextPage(); err != nil { // now at page 1 locally
		t.Fatalf("NextPage() error = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	pending, err := store.IsPending("checkpoint-hash")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if pending {
		t.Error("IsPending() = true after Close(), want false (checkpoint should have synced it)")
	}

	verifyDB, err := sql.Open("sqlite", libPath)
	if err != nil {
		t.Fatalf("sql.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	var currentPage int
	var hasBeenOpened bool
	if err := verifyDB.QueryRow(`SELECT currentPage, hasBeenOpened FROM comic_info WHERE hash = ?`, "checkpoint-hash").
		Scan(&currentPage, &hasBeenOpened); err != nil {
		t.Fatalf("query comic_info: %v", err)
	}
	if currentPage != 2 { // 0-based page 1 -> 1-based 2
		t.Errorf("comic_info.currentPage = %d, want 2 (1-based page 1)", currentPage)
	}
	if !hasBeenOpened {
		t.Error("comic_info.hasBeenOpened = false, want true after checkpoint")
	}
}

func TestSession_Close_NilWriter_NoCheckpoint(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "nilwriter-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if _, err := s.NextPage(); err != nil {
		t.Fatalf("NextPage() error = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	pending, err := store.IsPending("nilwriter-hash")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if !pending {
		t.Error("IsPending() = false after Close() with nil writer, want true (nothing to push, still locally pending)")
	}
}

func TestSession_MarkRead_ChecksPointsToWriter_PropagatesFailure(t *testing.T) {
	store := newTestStore(t)
	// A writer backed by a library.ydb with NO row for the hash this
	// session will use, so the checkpoint push fails with ErrComicNotFound.
	writer, _ := newTestWriter(t, "other-hash", 0, false)

	s, err := Open("../archive/testdata/sample.cbz", "markread-checkpoint-hash", 0, false, store, writer)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	err = s.MarkRead()
	if err == nil {
		t.Fatal("MarkRead() error = nil, want non-nil (checkpoint push should fail: no matching comic_info row)")
	}

	rec, ok, getErr := store.Get("markread-checkpoint-hash")
	if getErr != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, getErr)
	}
	if !rec.Read {
		t.Error("local Read state should still be true even though the checkpoint push failed")
	}
}

func TestCheckpoint_DirectCall_NoOpenSession(t *testing.T) {
	store := newTestStore(t)
	writer, libPath := newTestWriter(t, "direct-hash", 0, false)

	if err := store.SetRead("direct-hash", true); err != nil {
		t.Fatalf("store.SetRead() error = %v", err)
	}

	if err := Checkpoint(store, writer, "direct-hash"); err != nil {
		t.Fatalf("Checkpoint() error = %v", err)
	}

	pending, err := store.IsPending("direct-hash")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if pending {
		t.Error("IsPending() = true after Checkpoint(), want false")
	}

	verifyDB, err := sql.Open("sqlite", libPath)
	if err != nil {
		t.Fatalf("sql.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	var read bool
	if err := verifyDB.QueryRow(`SELECT read FROM comic_info WHERE hash = ?`, "direct-hash").Scan(&read); err != nil {
		t.Fatalf("query comic_info: %v", err)
	}
	if !read {
		t.Error("comic_info.read = false, want true")
	}
}

func TestCheckpoint_NilWriter_ReturnsNil(t *testing.T) {
	store := newTestStore(t)
	if err := store.SetRead("nilcheckpoint-hash", true); err != nil {
		t.Fatalf("store.SetRead() error = %v", err)
	}
	if err := Checkpoint(store, nil, "nilcheckpoint-hash"); err != nil {
		t.Fatalf("Checkpoint() with nil writer error = %v, want nil", err)
	}
	pending, err := store.IsPending("nilcheckpoint-hash")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if !pending {
		t.Error("IsPending() = false after Checkpoint() with nil writer, want true (no push happened)")
	}
}

// TestCheckpointReset_PushesResetStateRegardlessOfLocalRecord confirms
// CheckpointReset writes library.ydb back to fully reset (including
// hasBeenOpened=false) even though the local Progress Store's own
// record for this hash still holds unrelated, non-reset values --
// unlike Checkpoint, it never reads or pushes the Store's own record,
// only the fixed reset state.
func TestCheckpointReset_PushesResetStateRegardlessOfLocalRecord(t *testing.T) {
	store := newTestStore(t)
	writer, libPath := newTestWriter(t, "reset-hash", 9, true)

	if err := store.SetCurrentPage("reset-hash", 9); err != nil {
		t.Fatalf("store.SetCurrentPage() error = %v", err)
	}
	if err := store.SetRead("reset-hash", true); err != nil {
		t.Fatalf("store.SetRead() error = %v", err)
	}

	if err := CheckpointReset(store, writer, "reset-hash"); err != nil {
		t.Fatalf("CheckpointReset() error = %v", err)
	}

	pending, err := store.IsPending("reset-hash")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if pending {
		t.Error("IsPending() = true after CheckpointReset(), want false")
	}
	rec, ok, err := store.Get("reset-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 0 || rec.Read {
		t.Errorf("local record = %+v, want CurrentPage=0, Read=false", rec)
	}

	verifyDB, err := sql.Open("sqlite", libPath)
	if err != nil {
		t.Fatalf("sql.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	var currentPage int
	var read, hasBeenOpened bool
	if err := verifyDB.QueryRow(`SELECT currentPage, read, hasBeenOpened FROM comic_info WHERE hash = ?`, "reset-hash").
		Scan(&currentPage, &read, &hasBeenOpened); err != nil {
		t.Fatalf("query comic_info: %v", err)
	}
	if currentPage != 1 {
		t.Errorf("comic_info.currentPage = %d, want 1 (the first page, 1-based)", currentPage)
	}
	if read {
		t.Error("comic_info.read = true, want false")
	}
	if hasBeenOpened {
		t.Error("comic_info.hasBeenOpened = true, want false")
	}
}

func TestCheckpointReset_NilWriter_ReturnsNil(t *testing.T) {
	store := newTestStore(t)
	if err := CheckpointReset(store, nil, "nilreset-hash"); err != nil {
		t.Fatalf("CheckpointReset() with nil writer error = %v, want nil", err)
	}
}

// newBadPageZip creates a temp .cbz with pageCount pages; badIndex's
// entry opens fine but fails to decode as an image.
func newBadPageZip(t *testing.T, pageCount, badIndex int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "bad.cbz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create bad.cbz: %v", err)
	}
	zw := zip.NewWriter(f)
	for i := 0; i < pageCount; i++ {
		entry, err := zw.Create(fmt.Sprintf("page%d.jpg", i+1))
		if err != nil {
			t.Fatalf("create zip entry %d: %v", i, err)
		}
		content := []byte("placeholder, never decoded by these tests")
		if i == badIndex {
			content = []byte("not actually a jpeg")
		}
		if _, err := entry.Write(content); err != nil {
			t.Fatalf("write zip entry %d: %v", i, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close bad.cbz: %v", err)
	}
	return path
}

func TestSession_SetCurrentPage_DecodeFailure_NotLastPage_AdvancesButDoesNotMarkRead(t *testing.T) {
	store := newTestStore(t)
	path := newBadPageZip(t, 2, 0) // 2 pages total, page 0 (index 0) is bad
	s, err := Open(path, "bad-mid-hash", 1, true, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.SetCurrentPage(0)
	if img != nil {
		t.Errorf("SetCurrentPage() image = %v, want nil", img)
	}
	if !errors.Is(err, ErrPageLoadFailed) {
		t.Fatalf("SetCurrentPage() error = %v, want ErrPageLoadFailed", err)
	}
	if s.CurrentPage() != 0 {
		t.Errorf("CurrentPage() = %d, want 0 (position still advances despite the decode failure)", s.CurrentPage())
	}

	rec, ok, err := store.Get("bad-mid-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 0 {
		t.Errorf("stored CurrentPage = %d, want 0 (position persisted despite the decode failure)", rec.CurrentPage)
	}
	if rec.Read {
		t.Error("comic should be auto-unmarked read after navigating away from the last page to a page that fails to decode")
	}
}

func TestSession_SetCurrentPage_DecodeFailure_LastPage_StillAutoMarksRead(t *testing.T) {
	store := newTestStore(t)
	path := newBadPageZip(t, 1, 0) // 1 page total, and it's bad
	s, err := Open(path, "bad-last-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.SetCurrentPage(0)
	if img != nil {
		t.Errorf("SetCurrentPage() image = %v, want nil", img)
	}
	if !errors.Is(err, ErrPageLoadFailed) {
		t.Fatalf("SetCurrentPage() error = %v, want ErrPageLoadFailed", err)
	}

	rec, ok, err := store.Get("bad-last-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if !rec.Read {
		t.Error("comic should be auto-marked read on reaching the last page, even though its image failed to decode")
	}
}

func TestSession_PeekPage_DecodeFailure_ReturnsErrPageLoadFailed(t *testing.T) {
	store := newTestStore(t)
	path := newBadPageZip(t, 2, 1) // page index 1 is bad
	s, err := Open(path, "peek-bad-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.PeekPage(1)
	if img != nil {
		t.Errorf("PeekPage() image = %v, want nil", img)
	}
	if !errors.Is(err, ErrPageLoadFailed) {
		t.Fatalf("PeekPage() error = %v, want ErrPageLoadFailed", err)
	}
	if s.CurrentPage() != 0 {
		t.Errorf("CurrentPage() = %d, want 0 (PeekPage must not move current)", s.CurrentPage())
	}
}
