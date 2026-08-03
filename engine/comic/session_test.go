package comic

import (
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
	s, err := Open("../archive/testdata/sample.cbz", "testhash", 0, false, store)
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
// store.Get BEFORE any navigation — if Open() stopped calling
// ImportIfMissing, this would fail (whereas
// TestSession_NavigationAndAutoRead would not, since SetCurrentPage
// creates its own row regardless).
func TestSession_ImportsYACReaderProgressOnFirstOpen(t *testing.T) {
	store := newTestStore(t)

	if _, ok, _ := store.Get("imported-hash"); ok {
		t.Fatal("store already has a record before Open() — test setup is wrong")
	}

	s, err := Open("../archive/testdata/sample.cbz", "imported-hash", 2, true, store)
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
	s, err := Open("../archive/testdata/sample.cbz", "prevpage-hash", 0, false, store)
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
	s, err := Open("../archive/testdata/sample.cbz", "outofrange-hash", 0, false, store)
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

func TestOpenArchive_UnsupportedExtension(t *testing.T) {
	if _, err := openArchive("foo.txt"); err == nil {
		t.Error("openArchive(\"foo.txt\") error = nil, want non-nil for unsupported extension")
	}
}

func TestSession_MarkRead_Direct(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "markread-hash", 0, false, store)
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
