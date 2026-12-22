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

// TestGetMany_EmptyInput asserts GetMany(nil) and GetMany([]string{}) both
// return an empty, non-nil map and no error -- the trivial case a
// virtualized grid would hit on an empty library.
func TestGetMany_EmptyInput(t *testing.T) {
	s := newTestStore(t)

	got, err := s.GetMany(nil)
	if err != nil {
		t.Fatalf("GetMany(nil) error = %v, want nil", err)
	}
	if len(got) != 0 {
		t.Errorf("GetMany(nil) = %+v, want empty map", got)
	}

	got, err = s.GetMany([]string{})
	if err != nil {
		t.Fatalf("GetMany([]string{}) error = %v, want nil", err)
	}
	if len(got) != 0 {
		t.Errorf("GetMany([]string{}) = %+v, want empty map", got)
	}
}

// TestGetMany_MixOfPresentAndAbsent is GetMany's core contract test: given
// a mix of hashes that do and don't have saved records, it must return
// exactly the ones that exist (keyed correctly) and simply omit the rest,
// rather than erroring or returning zero-value placeholders for them.
func TestGetMany_MixOfPresentAndAbsent(t *testing.T) {
	s := newTestStore(t)

	if err := s.SetCurrentPage("present-1", 7); err != nil {
		t.Fatalf("SetCurrentPage() error = %v", err)
	}
	if err := s.SetRead("present-2", true); err != nil {
		t.Fatalf("SetRead() error = %v", err)
	}

	got, err := s.GetMany([]string{"present-1", "absent-1", "present-2", "absent-2"})
	if err != nil {
		t.Fatalf("GetMany() error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("GetMany() returned %d records, want 2: %+v", len(got), got)
	}
	rec1, ok := got["present-1"]
	if !ok {
		t.Fatal(`GetMany() result missing "present-1"`)
	}
	if rec1.CurrentPage != 7 {
		t.Errorf(`got["present-1"].CurrentPage = %d, want 7`, rec1.CurrentPage)
	}
	rec2, ok := got["present-2"]
	if !ok {
		t.Fatal(`GetMany() result missing "present-2"`)
	}
	if !rec2.Read {
		t.Errorf(`got["present-2"].Read = false, want true`)
	}
	if _, ok := got["absent-1"]; ok {
		t.Error(`GetMany() result contains "absent-1", want it omitted (no saved record)`)
	}
	if _, ok := got["absent-2"]; ok {
		t.Error(`GetMany() result contains "absent-2", want it omitted (no saved record)`)
	}
}

// TestGetMany_InputOrderDoesNotMatter confirms the same set of hashes,
// queried in a different order, yields an identical result -- GetMany's
// result is keyed by hash, not positional, so order must be irrelevant.
func TestGetMany_InputOrderDoesNotMatter(t *testing.T) {
	s := newTestStore(t)

	for i, h := range []string{"h1", "h2", "h3"} {
		if err := s.SetCurrentPage(h, i+1); err != nil {
			t.Fatalf("SetCurrentPage(%q) error = %v", h, err)
		}
	}

	forward, err := s.GetMany([]string{"h1", "h2", "h3", "missing"})
	if err != nil {
		t.Fatalf("GetMany() (forward order) error = %v", err)
	}
	reversed, err := s.GetMany([]string{"missing", "h3", "h2", "h1"})
	if err != nil {
		t.Fatalf("GetMany() (reversed order) error = %v", err)
	}

	if len(forward) != len(reversed) {
		t.Fatalf("result sizes differ: forward=%d reversed=%d", len(forward), len(reversed))
	}
	for hash, rec := range forward {
		other, ok := reversed[hash]
		if !ok || other != rec {
			t.Errorf("hash %q: forward-order result = %+v, reversed-order result = %+v (ok=%v)", hash, rec, other, ok)
		}
	}
}

// TestGetMany_ChunksLargeInput exercises the maxHashesPerQuery batching
// path with an input larger than one batch, confirming GetMany doesn't
// silently truncate results for realistic-but-large inputs (it just costs
// more round-trips internally).
func TestGetMany_ChunksLargeInput(t *testing.T) {
	s := newTestStore(t)

	const n = maxHashesPerQuery + 50 // spans two batches
	hashes := make([]string, n)
	for i := 0; i < n; i++ {
		hashes[i] = fmt.Sprintf("hash-%d", i)
		if i%2 == 0 { // only seed every other hash, to also exercise the absent case at scale
			if err := s.SetCurrentPage(hashes[i], i); err != nil {
				t.Fatalf("SetCurrentPage(%q) error = %v", hashes[i], err)
			}
		}
	}

	got, err := s.GetMany(hashes)
	if err != nil {
		t.Fatalf("GetMany() error = %v", err)
	}
	wantCount := n/2 + n%2
	if len(got) != wantCount {
		t.Fatalf("GetMany() returned %d records, want %d", len(got), wantCount)
	}
	for i := 0; i < n; i++ {
		rec, ok := got[hashes[i]]
		if i%2 == 0 {
			if !ok || rec.CurrentPage != i {
				t.Errorf("hash %q: got %+v, ok=%v; want CurrentPage=%d, ok=true", hashes[i], rec, ok, i)
			}
		} else if ok {
			t.Errorf("hash %q: unexpectedly present in result: %+v", hashes[i], rec)
		}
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

func TestSetCurrentPage_MarksPending(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetSynced("hash-pending", 0, false); err != nil {
		t.Fatalf("SetSynced() error = %v", err)
	}
	pending, err := s.IsPending("hash-pending")
	if err != nil || pending {
		t.Fatalf("IsPending() after SetSynced = %v, %v; want false, nil", pending, err)
	}

	if err := s.SetCurrentPage("hash-pending", 5); err != nil {
		t.Fatalf("SetCurrentPage() error = %v", err)
	}
	pending, err = s.IsPending("hash-pending")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if !pending {
		t.Error("IsPending() = false after SetCurrentPage(), want true")
	}
}

func TestSetRead_MarksPending(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetSynced("hash-pending-2", 0, false); err != nil {
		t.Fatalf("SetSynced() error = %v", err)
	}
	if err := s.SetRead("hash-pending-2", true); err != nil {
		t.Fatalf("SetRead() error = %v", err)
	}
	pending, err := s.IsPending("hash-pending-2")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if !pending {
		t.Error("IsPending() = false after SetRead(), want true")
	}
}

func TestSetSynced_ClearsPending(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetCurrentPage("hash-sync", 3); err != nil {
		t.Fatalf("SetCurrentPage() error = %v", err)
	}
	pending, err := s.IsPending("hash-sync")
	if err != nil || !pending {
		t.Fatalf("IsPending() after SetCurrentPage = %v, %v; want true, nil", pending, err)
	}

	if err := s.SetSynced("hash-sync", 3, false); err != nil {
		t.Fatalf("SetSynced() error = %v", err)
	}
	pending, err = s.IsPending("hash-sync")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if pending {
		t.Error("IsPending() = true after SetSynced(), want false")
	}
	rec, ok, err := s.Get("hash-sync")
	if err != nil || !ok {
		t.Fatalf("Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 3 || rec.Read {
		t.Errorf("Get() = %+v, want CurrentPage=3, Read=false", rec)
	}
}

// TestClearPending_ClearsExistingPendingRow is ClearPending's core
// contract: a hash with a locally pending change stops being pending, so
// a later AdoptIfNotPending-style caller re-syncs from a fresh value
// instead of preserving the (now stale, since some bulk write elsewhere
// already superseded it) local one.
func TestClearPending_ClearsExistingPendingRow(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetRead("hash1", true); err != nil {
		t.Fatalf("SetRead() error = %v", err)
	}
	pending, err := s.IsPending("hash1")
	if err != nil || !pending {
		t.Fatalf("IsPending() before ClearPending = %v, %v; want true, nil", pending, err)
	}

	if err := s.ClearPending([]string{"hash1"}); err != nil {
		t.Fatalf("ClearPending() error = %v", err)
	}

	pending, err = s.IsPending("hash1")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if pending {
		t.Error("IsPending() = true after ClearPending(), want false")
	}
}

// TestClearPending_HashWithNoLocalRow_NoError confirms clearing a hash
// with no local row at all is a harmless no-op, not an error -- the
// common case, since most comics a folder-level bulk action touches
// will have no local progress row to begin with.
func TestClearPending_HashWithNoLocalRow_NoError(t *testing.T) {
	s := newTestStore(t)
	if err := s.ClearPending([]string{"never-written"}); err != nil {
		t.Errorf("ClearPending() error = %v, want nil", err)
	}
}

func TestClearPending_EmptyInput_NoError(t *testing.T) {
	s := newTestStore(t)
	if err := s.ClearPending(nil); err != nil {
		t.Errorf("ClearPending(nil) error = %v, want nil", err)
	}
}

// TestClearPending_ChunksLargeInput mirrors TestGetMany_ChunksLargeInput:
// an input spanning more than one maxHashesPerQuery-sized batch must
// still clear every hash, not just the first batch.
func TestClearPending_ChunksLargeInput(t *testing.T) {
	s := newTestStore(t)

	const n = maxHashesPerQuery + 50
	hashes := make([]string, n)
	for i := 0; i < n; i++ {
		hashes[i] = fmt.Sprintf("hash-%d", i)
		if err := s.SetRead(hashes[i], true); err != nil {
			t.Fatalf("SetRead(%q) error = %v", hashes[i], err)
		}
	}

	if err := s.ClearPending(hashes); err != nil {
		t.Fatalf("ClearPending() error = %v", err)
	}

	for _, h := range hashes {
		pending, err := s.IsPending(h)
		if err != nil {
			t.Fatalf("IsPending(%q) error = %v", h, err)
		}
		if pending {
			t.Fatalf("IsPending(%q) = true after ClearPending(), want false", h)
		}
	}
}

func TestIsPending_NoRecord(t *testing.T) {
	s := newTestStore(t)
	pending, err := s.IsPending("never-written-pending")
	if err != nil {
		t.Fatalf("IsPending() error = %v, want nil", err)
	}
	if pending {
		t.Error("IsPending() = true for a hash with no record, want false")
	}
}

func TestMigrateAddPendingColumn_Idempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress.db")
	s1, err := Open(path)
	if err != nil {
		t.Fatalf("first Open() error = %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("second Open() error = %v, want nil (migration must be idempotent)", err)
	}
	defer s2.Close()
}

func TestFolderResume_RoundTrip(t *testing.T) {
	s := newTestStore(t)

	if _, _, ok, err := s.GetFolderResume("lib1", "/A"); err != nil || ok {
		t.Fatalf("GetFolderResume() on unset row = ok=%v, err=%v, want ok=false, err=nil", ok, err)
	}

	if err := s.SetFolderResume("lib1", "/A", ResumeKindComic, "hash-a2"); err != nil {
		t.Fatalf("SetFolderResume() error = %v", err)
	}
	kind, key, ok, err := s.GetFolderResume("lib1", "/A")
	if err != nil || !ok {
		t.Fatalf("GetFolderResume() = %v, %v, %v, %v", kind, key, ok, err)
	}
	if kind != ResumeKindComic || key != "hash-a2" {
		t.Errorf("GetFolderResume() = (%q, %q), want (comic, hash-a2)", kind, key)
	}
}

func TestFolderResume_OverwritesOnSecondCall(t *testing.T) {
	s := newTestStore(t)

	if err := s.SetFolderResume("lib1", "/A", ResumeKindComic, "hash-a2"); err != nil {
		t.Fatalf("first SetFolderResume() error = %v", err)
	}
	if err := s.SetFolderResume("lib1", "/A", ResumeKindFolder, "/A/B"); err != nil {
		t.Fatalf("second SetFolderResume() error = %v", err)
	}

	kind, key, ok, err := s.GetFolderResume("lib1", "/A")
	if err != nil || !ok {
		t.Fatalf("GetFolderResume() = %v, %v, %v, %v", kind, key, ok, err)
	}
	if kind != ResumeKindFolder || key != "/A/B" {
		t.Errorf("GetFolderResume() after overwrite = (%q, %q), want (folder, /A/B) -- only the latest touch should be remembered", kind, key)
	}
}

func TestFolderResume_NoCrossLibraryCollision(t *testing.T) {
	s := newTestStore(t)

	if err := s.SetFolderResume("lib1", "/A", ResumeKindComic, "hash-lib1-a2"); err != nil {
		t.Fatalf("SetFolderResume(lib1) error = %v", err)
	}
	if err := s.SetFolderResume("lib2", "/A", ResumeKindComic, "hash-lib2-a2"); err != nil {
		t.Fatalf("SetFolderResume(lib2) error = %v", err)
	}

	_, key1, _, _ := s.GetFolderResume("lib1", "/A")
	_, key2, _, _ := s.GetFolderResume("lib2", "/A")
	if key1 != "hash-lib1-a2" || key2 != "hash-lib2-a2" {
		t.Errorf("cross-library collision: lib1 key=%q, lib2 key=%q -- two different libraries with the same folder path must not share a row", key1, key2)
	}
}

func TestMangaMode_DefaultsOff(t *testing.T) {
	s := newTestStore(t)
	on, err := s.MangaMode("h1", "lib", "/A")
	if err != nil || on {
		t.Fatalf("MangaMode() = %v, %v, want false, nil", on, err)
	}
}

func TestMangaMode_FolderAppliesToComicWithoutOverride(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetFolderMangaMode("lib", "/A", true, nil); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.MangaMode("h1", "lib", "/A"); !on {
		t.Error("comic in manga folder: MangaMode = false, want true")
	}
	if on, _ := s.MangaMode("h1", "lib", "/B"); on {
		t.Error("comic in other folder: MangaMode = true, want false")
	}
	if on, _ := s.MangaMode("h1", "otherlib", "/A"); on {
		t.Error("same folder path, other library: MangaMode = true, want false")
	}
}

func TestMangaMode_ComicOverrideBeatsFolder(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetFolderMangaMode("lib", "/A", true, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetComicMangaMode("h1", false); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.MangaMode("h1", "lib", "/A"); on {
		t.Error("explicit comic disable inside manga folder: MangaMode = true, want false")
	}
	if on, _ := s.MangaMode("h2", "lib", "/A"); !on {
		t.Error("sibling without override: MangaMode = false, want true")
	}
}

func TestSetFolderMangaMode_ClearsListedComicOverrides(t *testing.T) {
	s := newTestStore(t)
	for _, h := range []string{"h1", "h2", "h3"} {
		if err := s.SetComicMangaMode(h, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetFolderMangaMode("lib", "/A", false, []string{"h1", "h2"}); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.MangaMode("h1", "lib", "/A"); on {
		t.Error("h1 override should be cleared, folder says off")
	}
	if on, _ := s.MangaMode("h3", "lib", "/A"); !on {
		t.Error("h3 not listed: its override should survive")
	}
}

func TestSetComicMangaMode_Overwrites(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetComicMangaMode("h1", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetComicMangaMode("h1", false); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.MangaMode("h1", "lib", "/A"); on {
		t.Error("second SetComicMangaMode(false) didn't overwrite")
	}
}

func TestMangaMode_SurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetComicMangaMode("h1", true); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path) // schema creation must be idempotent
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s.Close()
	if on, _ := s.MangaMode("h1", "lib", "/A"); !on {
		t.Error("MangaMode lost across reopen")
	}
}

func TestGetMany_ReportsPending(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetRead("local", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSynced("synced", 3, false); err != nil {
		t.Fatal(err)
	}

	recs, err := s.GetMany([]string{"local", "synced"})
	if err != nil {
		t.Fatalf("GetMany() error = %v", err)
	}
	if !recs["local"].Pending {
		t.Error(`recs["local"].Pending = false, want true`)
	}
	if recs["synced"].Pending {
		t.Error(`recs["synced"].Pending = true, want false`)
	}
	if rec, _, _ := s.Get("local"); !rec.Pending {
		t.Error("Get().Pending = false, want true")
	}
}

func TestDelete_RemovesRow(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetRead("h", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("h"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, ok, err := s.Get("h"); ok || err != nil {
		t.Errorf("Get() after Delete = ok %v, err %v; want no row", ok, err)
	}
	if err := s.Delete("missing"); err != nil {
		t.Errorf("Delete(missing) error = %v, want nil", err)
	}
}

func TestMangaFolders_ListsEnabledForLibraryOnly(t *testing.T) {
	s := newTestStore(t)
	for _, f := range []struct {
		lib, path string
		on        bool
	}{{"lib", "/A", true}, {"lib", "/B", false}, {"otherlib", "/C", true}} {
		if err := s.SetFolderMangaMode(f.lib, f.path, f.on, nil); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.MangaFolders("lib")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !got["/A"] {
		t.Errorf("MangaFolders(lib) = %v, want only /A", got)
	}
}
