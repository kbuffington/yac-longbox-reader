package progress

import (
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "progress.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestImportIfMissing_SeedsOnlyOnce(t *testing.T) {
	s := newTestStore(t)

	if err := s.ImportIfMissing("hash1", 5, false); err != nil {
		t.Fatalf("ImportIfMissing() error = %v", err)
	}
	rec, ok, err := s.Get("hash1")
	if err != nil || !ok {
		t.Fatalf("Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 5 {
		t.Errorf("CurrentPage = %d, want 5", rec.CurrentPage)
	}

	// Simulate the app taking over: user moves to page 10.
	if err := s.SetCurrentPage("hash1", 10); err != nil {
		t.Fatalf("SetCurrentPage() error = %v", err)
	}

	// A later import (e.g. app restart) must not clobber page 10.
	if err := s.ImportIfMissing("hash1", 5, false); err != nil {
		t.Fatalf("second ImportIfMissing() error = %v", err)
	}
	rec, _, _ = s.Get("hash1")
	if rec.CurrentPage != 10 {
		t.Errorf("CurrentPage after re-import = %d, want 10 (import must not overwrite)", rec.CurrentPage)
	}
}

func TestSetRead_ManualOverride(t *testing.T) {
	s := newTestStore(t)

	if err := s.SetCurrentPage("hash2", 3); err != nil {
		t.Fatalf("SetCurrentPage() error = %v", err)
	}
	if err := s.SetRead("hash2", true); err != nil {
		t.Fatalf("SetRead() error = %v", err)
	}
	rec, ok, _ := s.Get("hash2")
	if !ok || !rec.Read {
		t.Fatalf("Read = %v, want true", rec.Read)
	}
	if rec.CurrentPage != 3 {
		t.Errorf("CurrentPage = %d, want 3 (SetRead must not disturb it)", rec.CurrentPage)
	}
}
