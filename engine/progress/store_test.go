package progress

import (
	"fmt"
	"path/filepath"
	"sync"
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

// TestConcurrentWrites_NoErrors reproduces the reviewer's stress test that
// found ~98.6% SQLITE_BUSY failures under concurrent writers before the
// connection pool was pinned to a single connection (SetMaxOpenConns(1)).
// With that fix in place, database/sql serializes access and no writer
// should ever see an error.
func TestConcurrentWrites_NoErrors(t *testing.T) {
	s := newTestStore(t)

	const goroutines = 20
	const iterations = 20
	hashes := []string{"hashA", "hashB", "hashC", "hashD", "hashE"}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				hash := hashes[(g+i)%len(hashes)]
				var err error
				if i%2 == 0 {
					err = s.SetCurrentPage(hash, i)
				} else {
					err = s.SetRead(hash, i%4 == 1)
				}
				if err != nil {
					mu.Lock()
					errs = append(errs, fmt.Errorf("goroutine %d iter %d: %w", g, i, err))
					mu.Unlock()
				}
			}
		}(g)
	}
	wg.Wait()

	if len(errs) != 0 {
		t.Fatalf("%d/%d concurrent ops failed; first error: %v", len(errs), goroutines*iterations, errs[0])
	}
}

// TestGet_NonexistentHash asserts Get on a hash that was never written
// returns ok=false and no error, rather than a zero-value record or an
// error.
func TestGet_NonexistentHash(t *testing.T) {
	s := newTestStore(t)

	rec, ok, err := s.Get("never-written")
	if err != nil {
		t.Fatalf("Get() error = %v, want nil", err)
	}
	if ok {
		t.Fatalf("Get() ok = true, want false for a hash that was never written")
	}
	if rec != (Record{}) {
		t.Errorf("Get() rec = %+v, want zero value", rec)
	}
}

// TestReopen_PersistsAcrossRestart proves that a record written via
// SetCurrentPage survives a Close() followed by re-opening the same file,
// which is the primary reason WAL/durability matters here (simulates an
// app restart).
func TestReopen_PersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress.db")

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if err := s.SetCurrentPage("hash-restart", 42); err != nil {
		s.Close()
		t.Fatalf("SetCurrentPage() error = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen Open() error = %v", err)
	}
	defer s2.Close()

	rec, ok, err := s2.Get("hash-restart")
	if err != nil {
		t.Fatalf("Get() after reopen error = %v", err)
	}
	if !ok {
		t.Fatalf("Get() after reopen ok = false, want true (record should persist)")
	}
	if rec.CurrentPage != 42 {
		t.Errorf("CurrentPage after reopen = %d, want 42", rec.CurrentPage)
	}
}
