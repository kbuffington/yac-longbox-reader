package comic

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"longbox-reader/engine/progress"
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

	data, err := s.PrevPage()
	if err != nil {
		t.Fatalf("PrevPage() error = %v", err)
	}
	if s.CurrentPage() != 1 {
		t.Fatalf("CurrentPage() = %d, want 1 after PrevPage()", s.CurrentPage())
	}
	if len(data) == 0 {
		t.Error("PrevPage() returned empty page data")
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

func TestOpenArchive_UnsupportedExtension(t *testing.T) {
	if _, err := openArchive("foo.txt"); err == nil {
		t.Error("openArchive(\"foo.txt\") error = nil, want non-nil for unsupported extension")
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
