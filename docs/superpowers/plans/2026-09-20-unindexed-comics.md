# Unindexed Comics Detection Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Surface comics/folders that exist on disk but aren't yet indexed in `library.ydb`, inline in the Library grid, and let an unindexed comic be opened and read (with no progress tracking) without leaving longbox-reader.

**Architecture:** A new `engine/localscan` package does one non-recursive `os.ReadDir` diff per folder visit; `engine/comic` gains a hash-less `OpenUntracked` session constructor; `enginestate.State` wires both into the existing per-folder-navigation and per-comic-open call paths; `internal/library` extends its `Node`/`gridItem` model with synthetic, `Path`-identified entries so real and unindexed items sort and select together in one grid.

**Tech Stack:** Go, Fyne v2.8.0, SQLite (`modernc.org/sqlite`), existing `engine/archive`/`engine/yacreader`/`engine/progress` packages.

**Spec:** `docs/superpowers/specs/2026-09-20-unindexed-comics-design.md` — read it first; this plan implements it task-by-task and doesn't re-explain the design rationale.

---

## Task 1: `engine/archive.IsComicArchive` + refactor `openArchive`

**Files:**
- Create: `engine/archive/archivetype.go`
- Modify: `engine/comic/session.go:197-206` (`openArchive`)
- Test: `engine/archive/archivetype_test.go`
- Test: `engine/comic/session_test.go` (existing `TestOpenArchive_UnsupportedExtension`, unchanged, must still pass)

- [x] **Step 1: Write the failing test**

```go
// engine/archive/archivetype_test.go
package archive

import "testing"

func TestIsComicArchive(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"Saga 01.cbz", true},
		{"Saga 01.cbr", true},
		{"Saga 01.CBZ", true},
		{"Saga 01.CBR", true},
		{"Saga 01.zip", false},
		{"Saga 01.txt", false},
		{"Saga 01", false},
		{"", false},
	}
	for _, c := range cases {
		if got := IsComicArchive(c.name); got != c.want {
			t.Errorf("IsComicArchive(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run: `.\test.ps1 ./engine/archive/... -run TestIsComicArchive -v`
Expected: FAIL (`undefined: IsComicArchive`)

- [x] **Step 3: Implement `IsComicArchive`**

```go
// engine/archive/archivetype.go
package archive

import (
	"path/filepath"
	"strings"
)

// IsComicArchive reports whether name's extension is a recognized comic
// archive type (.cbz/.cbr) -- the same set Open (via OpenZip/OpenRar)
// supports. Exported so callers outside this package (engine/localscan's
// disk scan) can filter to the same set without duplicating it.
func IsComicArchive(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".cbz", ".cbr":
		return true
	default:
		return false
	}
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `.\test.ps1 ./engine/archive/... -run TestIsComicArchive -v`
Expected: PASS

- [x] **Step 5: Refactor `engine/comic/session.go`'s `openArchive` to use it**

Replace `engine/comic/session.go:197-206`:

```go
func openArchive(path string) (archive.Archive, error) {
	if !archive.IsComicArchive(path) {
		return nil, fmt.Errorf("unsupported comic archive type: %s", path)
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cbz":
		return archive.OpenZip(path)
	default: // ".cbr", guaranteed by IsComicArchive above
		return archive.OpenRar(path)
	}
}
```

- [x] **Step 6: Run the full existing `engine/comic` test suite to confirm no regression**

Run: `.\test.ps1 ./engine/comic/... -v`
Expected: PASS, including `TestOpenArchive_UnsupportedExtension`

- [x] **Step 7: Commit**

```bash
git add engine/archive/archivetype.go engine/archive/archivetype_test.go engine/comic/session.go
git commit -m "$(cat <<'EOF'
engine/archive: extract IsComicArchive, reuse in engine/comic

Single source of truth for the .cbz/.cbr extension list, needed by
engine/localscan's upcoming disk scan.
EOF
)"
```

---

## Task 2: `engine/localscan` package

**Files:**
- Create: `engine/localscan/scan.go`
- Test: `engine/localscan/scan_test.go`

- [x] **Step 1: Write the failing tests**

```go
// engine/localscan/scan_test.go
package localscan

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScan_ReportsOnlyUnknownDirsAndComicFiles(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "KnownSeries"))
	mustMkdir(t, filepath.Join(dir, "NewSeries"))
	mustWriteFile(t, filepath.Join(dir, "Known 01.cbz"), "known")
	mustWriteFile(t, filepath.Join(dir, "New 01.cbz"), "new")
	mustWriteFile(t, filepath.Join(dir, "New 02.cbr"), "new")
	mustWriteFile(t, filepath.Join(dir, "readme.txt"), "not a comic")

	res, err := Scan(dir, map[string]bool{"KnownSeries": true}, map[string]bool{"Known 01.cbz": true})
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(res.Dirs) != 1 || res.Dirs[0] != "NewSeries" {
		t.Errorf("Dirs = %v, want [NewSeries]", res.Dirs)
	}
	if len(res.Files) != 2 || !contains(res.Files, "New 01.cbz") || !contains(res.Files, "New 02.cbr") {
		t.Errorf("Files = %v, want [New 01.cbz New 02.cbr]", res.Files)
	}
}

func TestScan_EverythingKnown_ReportsNothing(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "KnownSeries"))
	mustWriteFile(t, filepath.Join(dir, "Known 01.cbz"), "known")

	res, err := Scan(dir, map[string]bool{"KnownSeries": true}, map[string]bool{"Known 01.cbz": true})
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(res.Dirs) != 0 || len(res.Files) != 0 {
		t.Errorf("Result = %+v, want empty", res)
	}
}

func TestScan_EmptyKnownSets_ReportsEverything(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, "Sub"))
	mustWriteFile(t, filepath.Join(dir, "Issue 01.cbz"), "x")

	res, err := Scan(dir, nil, nil)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(res.Dirs) != 1 || res.Dirs[0] != "Sub" {
		t.Errorf("Dirs = %v, want [Sub]", res.Dirs)
	}
	if len(res.Files) != 1 || res.Files[0] != "Issue 01.cbz" {
		t.Errorf("Files = %v, want [Issue 01.cbz]", res.Files)
	}
}

func TestScan_UnreadableDir_ReturnsZeroResultNoError(t *testing.T) {
	res, err := Scan(filepath.Join(t.TempDir(), "does-not-exist"), nil, nil)
	if err != nil {
		t.Fatalf("Scan() error = %v, want nil (a missing/unreadable dir reports nothing, not an error)", err)
	}
	if len(res.Dirs) != 0 || len(res.Files) != 0 {
		t.Errorf("Result = %+v, want empty", res)
	}
}

// TestScan_SkipsDotPrefixedDirectories guards against the real bug a plan
// review caught: a library root's ".yacreaderlibrary" metadata folder is a
// direct sibling of the real comic folders on disk, so without this
// exclusion every root-level Scan would report it as a spurious unindexed
// folder.
func TestScan_SkipsDotPrefixedDirectories(t *testing.T) {
	dir := t.TempDir()
	mustMkdir(t, filepath.Join(dir, ".yacreaderlibrary"))
	mustMkdir(t, filepath.Join(dir, "Saga"))

	res, err := Scan(dir, map[string]bool{"Saga": true}, nil)
	if err != nil {
		t.Fatalf("Scan() error = %v", err)
	}
	if len(res.Dirs) != 0 {
		t.Errorf("Dirs = %v, want empty (.yacreaderlibrary must be skipped, Saga is already known)", res.Dirs)
	}
}

func mustMkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
}

func mustWriteFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}
```

- [x] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./engine/localscan/... -v`
Expected: FAIL (package/`Scan`/`Result` don't exist yet)

- [x] **Step 3: Implement `Scan`**

```go
// engine/localscan/scan.go

// Package localscan detects comic archives and folders that exist on
// disk but aren't accounted for by the caller's already-known set --
// used to surface comics YACReaderLibrary hasn't indexed into library.ydb
// yet. See docs/superpowers/specs/2026-09-20-unindexed-comics-design.md.
package localscan

import (
	"os"
	"strings"

	"longbox-reader/engine/archive"
)

// Result is what Scan found at a folder that the caller's knownDirs/
// knownFiles didn't already account for.
type Result struct {
	Dirs  []string // subdirectory names
	Files []string // comic archive file names (archive.IsComicArchive)
}

// Scan reads dirPath's immediate contents (no recursion) and reports every
// subdirectory and comic archive file not present in knownDirs/knownFiles
// (exact, case-sensitive name match), skipping dot-prefixed directory
// names entirely -- most importantly library.ydb's own ".yacreaderlibrary"
// metadata folder, which sits as a direct sibling of the library root's
// real comic folders and would otherwise show up as a spurious "unindexed
// folder" every time the root is scanned. A general dot-prefix rule, not a
// name specifically pinned to ".yacreaderlibrary", so it also incidentally
// guards against other hidden-directory noise. A dirPath that can't be
// read (removed since the caller last knew about it, permissions, a
// network share hiccup) reports a zero Result and no error: a stale/
// inaccessible local read is treated as "nothing extra found," not a fatal
// error for the whole folder view -- same "reads degrade gracefully"
// spirit as engine/yacreader.DB ignoring maintenance/repair locks.
func Scan(dirPath string, knownDirs, knownFiles map[string]bool) (Result, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return Result{}, nil
	}
	var res Result
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			if strings.HasPrefix(name, ".") {
				continue
			}
			if !knownDirs[name] {
				res.Dirs = append(res.Dirs, name)
			}
			continue
		}
		if archive.IsComicArchive(name) && !knownFiles[name] {
			res.Files = append(res.Files, name)
		}
	}
	return res, nil
}
```

- [x] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./engine/localscan/... -v`
Expected: PASS

- [x] **Step 5: Commit**

```bash
git add engine/localscan/scan.go engine/localscan/scan_test.go
git commit -m "$(cat <<'EOF'
engine/localscan: add Scan for detecting unindexed disk contents

One non-recursive os.ReadDir diff against a caller-supplied known-set,
per docs/superpowers/specs/2026-09-20-unindexed-comics-design.md.
EOF
)"
```

---

## Task 3: `engine/comic.OpenUntracked`

**Files:**
- Modify: `engine/comic/session.go` (add `OpenUntracked` after `Open`, ~line 104; guard `SetCurrentPage` ~line 303; guard `MarkRead`/`MarkUnread` ~lines 359/367)
- Test: `engine/comic/session_test.go`

- [x] **Step 1: Write the failing tests**

Append to `engine/comic/session_test.go`:

```go
func TestOpenUntracked_NavigatesWithoutProgressStore(t *testing.T) {
	s, err := OpenUntracked("../archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("OpenUntracked() error = %v", err)
	}
	defer s.Close()

	if got := s.PageCount(); got != 5 {
		t.Fatalf("PageCount() = %d, want 5", got)
	}
	if s.CurrentPage() != 0 {
		t.Fatalf("CurrentPage() = %d, want 0", s.CurrentPage())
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
	// Navigate all the way to the last page -- an untracked session must
	// tolerate the auto-mark-read branch without a progress store to
	// write to (no panic).
	if _, err := s.SetCurrentPage(4); err != nil {
		t.Fatalf("SetCurrentPage(4) error = %v", err)
	}
	if s.CurrentPage() != 4 {
		t.Fatalf("CurrentPage() = %d, want 4", s.CurrentPage())
	}
}

func TestOpenUntracked_MarkReadAndUnread_AreNoOps(t *testing.T) {
	s, err := OpenUntracked("../archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("OpenUntracked() error = %v", err)
	}
	defer s.Close()

	if err := s.MarkRead(); err != nil {
		t.Errorf("MarkRead() error = %v, want nil", err)
	}
	if err := s.MarkUnread(); err != nil {
		t.Errorf("MarkUnread() error = %v, want nil", err)
	}
}

func TestOpenUntracked_Close_NoPanicWithNilWriter(t *testing.T) {
	s, err := OpenUntracked("../archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("OpenUntracked() error = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Errorf("Close() error = %v, want nil", err)
	}
}
```

- [x] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./engine/comic/... -run TestOpenUntracked -v`
Expected: FAIL (`undefined: OpenUntracked`)

- [x] **Step 3: Implement `OpenUntracked` and the `SetCurrentPage`/`MarkRead`/`MarkUnread` guards**

Add after `Open` (`engine/comic/session.go`, right after its closing brace ~line 104):

```go
// OpenUntracked opens path for reading with no progress tracking -- no
// local Progress Store row, no library.ydb write-back, since neither
// exists for a comic library.ydb hasn't indexed yet (there's no content
// hash to key either one on). Navigation, the decoded-page cache, and
// prefetch all work exactly as with Open; SetCurrentPage/MarkRead/
// MarkUnread silently skip their progress/checkpoint side effects instead
// of persisting anything (see their own s.progress == nil checks).
func OpenUntracked(path string) (*Session, error) {
	arc, err := openArchive(path)
	if err != nil {
		return nil, err
	}
	if len(arc.Pages()) == 0 {
		arc.Close()
		return nil, fmt.Errorf("no readable pages in archive: %s", path)
	}

	c := cache.NewLRU(lookahead + lookbehind + 1)
	dc := &displayCap{}
	pf := cache.NewPrefetcher(pageDecoder{arc: arc, cap: dc}, c, 2)
	s := &Session{arc: arc, cache: c, prefetch: pf, displayCap: dc}
	s.prefetchForward(0)
	return s, nil
}
```

Modify `SetCurrentPage` (`engine/comic/session.go:303`) to add the early return right after the decode:

```go
func (s *Session) SetCurrentPage(i int) (image.Image, error) {
	if i < 0 || i >= s.PageCount() {
		return nil, fmt.Errorf("page index %d out of range (0-%d)", i, s.PageCount()-1)
	}
	data, loadErr := s.pageImage(i)
	if s.progress == nil {
		s.current = i
		s.prefetchForward(i)
		return data, loadErr
	}
	if err := s.progress.SetCurrentPage(s.hash, i); err != nil {
		return nil, fmt.Errorf("persist current page %d: %w", i, err)
	}
	// ... rest of the existing body (the switch/case block and trailing
	// s.prefetchForward(i); return data, loadErr) is unchanged.
```

Modify `MarkRead`/`MarkUnread` (`engine/comic/session.go:359,367`) to add one guard line each at the top:

```go
func (s *Session) MarkRead() error {
	if s.progress == nil {
		return nil
	}
	if err := s.progress.SetRead(s.hash, true); err != nil {
		return err
	}
	s.read = true
	return Checkpoint(s.progress, s.writer, s.hash)
}

func (s *Session) MarkUnread() error {
	if s.progress == nil {
		return nil
	}
	if err := s.progress.SetRead(s.hash, false); err != nil {
		return err
	}
	s.read = false
	return Checkpoint(s.progress, s.writer, s.hash)
}
```

- [x] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./engine/comic/... -v`
Expected: PASS (full package, confirming no regression in the existing `SetCurrentPage`/`MarkRead`/`MarkUnread` tests)

- [x] **Step 5: Commit**

```bash
git add engine/comic/session.go engine/comic/session_test.go
git commit -m "$(cat <<'EOF'
engine/comic: add OpenUntracked for hash-less, no-progress reading

Lets a comic engine/localscan found (no library.ydb row, no content
hash) be opened and navigated normally with no persistence attempted.
EOF
)"
```

---

## Task 4: `enginestate.State` — `ScanFolder`, `OpenUnindexedComic`

**Files:**
- Modify: `internal/enginestate/state.go` (struct field ~line 30, new methods, `CloseComic` ~line 235)
- Test: `internal/enginestate/state_test.go`

- [x] **Step 1: Write the failing tests**

Append to `internal/enginestate/state_test.go`:

```go
func TestScanFolder_ReportsUnindexedDirsAndFiles(t *testing.T) {
	dir := newTestLibrary(t)
	root := filepath.Dir(dir)
	// newTestLibrary already has a "Saga" folder (indexed) containing
	// "Saga 01.cbz" (indexed). Add an extra file there, plus a whole new
	// sibling folder with its own comic, neither known to library.ydb.
	if err := os.WriteFile(filepath.Join(root, "Saga", "Saga 02.cbz"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write Saga 02.cbz: %v", err)
	}
	newSeriesDir := filepath.Join(root, "NewSeries")
	if err := os.MkdirAll(newSeriesDir, 0o755); err != nil {
		t.Fatalf("mkdir NewSeries: %v", err)
	}
	if err := os.WriteFile(filepath.Join(newSeriesDir, "New 01.cbz"), []byte("x"), 0o644); err != nil {
		t.Fatalf("write New 01.cbz: %v", err)
	}

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	res, err := s.ScanFolder("/Saga", map[string]bool{}, map[string]bool{"Saga 01.cbz": true})
	if err != nil {
		t.Fatalf("ScanFolder(/Saga) error = %v", err)
	}
	if len(res.Files) != 1 || res.Files[0] != "Saga 02.cbz" {
		t.Errorf("ScanFolder(/Saga).Files = %v, want [Saga 02.cbz]", res.Files)
	}

	res, err = s.ScanFolder("/", map[string]bool{"Saga": true}, map[string]bool{})
	if err != nil {
		t.Fatalf("ScanFolder(/) error = %v", err)
	}
	if len(res.Dirs) != 1 || res.Dirs[0] != "NewSeries" {
		t.Errorf("ScanFolder(/).Dirs = %v, want [NewSeries]", res.Dirs)
	}
}

func TestOpenUnindexedComic_OpensAndNavigates(t *testing.T) {
	dir := newTestLibrary(t)
	root := filepath.Dir(dir)
	newSeriesDir := filepath.Join(root, "NewSeries")
	if err := os.MkdirAll(newSeriesDir, 0o755); err != nil {
		t.Fatalf("mkdir NewSeries: %v", err)
	}
	data, err := os.ReadFile("../../engine/archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("read sample.cbz fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(newSeriesDir, "New 01.cbz"), data, 0o644); err != nil {
		t.Fatalf("write New 01.cbz: %v", err)
	}

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.OpenUnindexedComic("/NewSeries", "New 01.cbz")
	if err != nil {
		t.Fatalf("OpenUnindexedComic() error = %v", err)
	}
	if img == nil {
		t.Fatal("OpenUnindexedComic() returned a nil image")
	}
	if s.PageCount() != 5 {
		t.Fatalf("PageCount() = %d, want 5", s.PageCount())
	}
	if _, err := s.OpenUnindexedComic("/NewSeries", "New 01.cbz"); err == nil {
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
	data, err := os.ReadFile("../../engine/archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("read sample.cbz fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(newSeriesDir, "New 01.cbz"), data, 0o644); err != nil {
		t.Fatalf("write New 01.cbz: %v", err)
	}

	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if _, err := s.OpenUnindexedComic("/NewSeries", "New 01.cbz"); err != nil {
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
		t.Error("GetFolderResume(/NewSeries) ok = true, want false (untracked session must not write a resume pointer)")
	}
}
```

- [x] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/enginestate/... -run "TestScanFolder|TestOpenUnindexedComic" -v`
Expected: FAIL (`ScanFolder`/`OpenUnindexedComic` undefined)

- [x] **Step 3: Implement**

Add to `internal/enginestate/state.go`'s `State` struct (near `sessionHash string`, ~line 30):

```go
	// sessionUntracked is true when the currently open session came from
	// OpenUnindexedComic (see comic.OpenUntracked) -- CloseComic checks
	// this to skip bumpFolderResume, since an untracked session has no
	// hash to key a resume pointer on.
	sessionUntracked bool
```

Add new methods (e.g. after `FolderComicCounts`, ~line 94):

```go
// ScanFolder reports subdirectories/comic files on disk directly inside
// folderPath that aren't in knownDirs/knownFiles -- see
// engine/localscan.Scan. folderPath is library-relative (e.g. "/Saga"),
// resolved the same way OpenComic resolves a comic's path.
func (s *State) ScanFolder(folderPath string, knownDirs, knownFiles map[string]bool) (localscan.Result, error) {
	libraryRoot := filepath.Dir(s.libraryDir)
	return localscan.Scan(filepath.Join(libraryRoot, folderPath), knownDirs, knownFiles)
}

// OpenUnindexedComic opens the comic file fileName directly inside
// folderPath for reading, with no progress tracking (see
// comic.OpenUntracked) -- for a comic engine/localscan found that
// library.ydb hasn't indexed yet.
func (s *State) OpenUnindexedComic(folderPath, fileName string) (image.Image, error) {
	if s.session != nil {
		return nil, fmt.Errorf("a comic is already open (close it first)")
	}
	libraryRoot := filepath.Dir(s.libraryDir)
	path := filepath.Join(libraryRoot, folderPath, fileName)
	sess, err := comic.OpenUntracked(path)
	if err != nil {
		return nil, err
	}
	img, err := sess.CurrentPageImage()
	if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
		sess.Close()
		return nil, err
	}
	s.session = sess
	s.sessionUntracked = true
	s.sessionFolderID, s.sessionHash = 0, "" // stale values from a prior OpenComic must never be read (see CloseComic's untracked guard)
	return img, err
}
```

Add the `"longbox-reader/engine/localscan"` import to `internal/enginestate/state.go`'s import block.

Modify `CloseComic` (`internal/enginestate/state.go:235-244`):

```go
func (s *State) CloseComic() error {
	if s.session == nil {
		return nil
	}
	err := s.session.Close()
	untracked := s.sessionUntracked
	folderID, hash := s.sessionFolderID, s.sessionHash
	s.session, s.sessionUntracked = nil, false
	if !untracked {
		_ = s.bumpFolderResume(folderID, hash)
	}
	return err
}
```

- [x] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/enginestate/... -v`
Expected: PASS (full package, confirming `TestCloseComic_BumpsFolderResumeUpTheAncestorChain` and friends still pass unchanged)

- [x] **Step 5: Commit**

```bash
git add internal/enginestate/state.go internal/enginestate/state_test.go
git commit -m "$(cat <<'EOF'
enginestate: add ScanFolder and OpenUnindexedComic

Wires engine/localscan and comic.OpenUntracked into State, and skips
CloseComic's folder-resume bump for an untracked session (no hash to
key it on).
EOF
)"
```

---

## Task 5: `internal/library/tree.go` — `Node.Unindexed`, `childFolderPath`

**Files:**
- Modify: `internal/library/tree.go`
- Test: `internal/library/tree_test.go`

- [x] **Step 1: Write the failing test**

Append to `internal/library/tree_test.go`:

```go
func TestChildFolderPath(t *testing.T) {
	cases := []struct {
		parentPath, name, want string
	}{
		{"/", "Saga", "/Saga"},
		{"/Saga", "Deluxe", "/Saga/Deluxe"},
		{"/Saga/Deluxe", "Annuals", "/Saga/Deluxe/Annuals"},
	}
	for _, c := range cases {
		if got := childFolderPath(c.parentPath, c.name); got != c.want {
			t.Errorf("childFolderPath(%q, %q) = %q, want %q", c.parentPath, c.name, got, c.want)
		}
	}
}
```

- [x] **Step 2: Run test to verify it fails**

Run: `.\test.ps1 ./internal/library/... -run TestChildFolderPath -v`
Expected: FAIL (`undefined: childFolderPath`)

- [x] **Step 3: Implement**

Modify `Node` (`internal/library/tree.go:15-18`):

```go
type Node struct {
	yacreader.Folder
	Children []*Node
	// Unindexed marks a folder engine/localscan found on disk with no
	// matching row in library.ydb's folder table -- Folder.ID/ParentID
	// are always zero here and must never be used for a DB lookup
	// (FolderComicCounts, ComicsInFolder, FolderResumeChild, etc.). Node
	// identity for selection/child-memory purposes uses Path instead of
	// ID for exactly this reason -- see view.go's keyOf/folderChildMemory.
	Unindexed bool
}
```

Add below `BuildTree` (or anywhere in `tree.go`):

```go
// childFolderPath builds a synthetic (Unindexed) child folder's Path from
// its parent's Path and its own name -- mirrors the "/" root-normalization
// query.go's subtreePathPrefix already does for the same reason (root's
// own Path is "/", not ""), so a synthetic child of the root doesn't end
// up double-slashed.
func childFolderPath(parentPath, name string) string {
	if parentPath == "/" {
		return "/" + name
	}
	return parentPath + "/" + name
}
```

- [x] **Step 4: Run test to verify it passes**

Run: `.\test.ps1 ./internal/library/... -run TestChildFolderPath -v`
Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/library/tree.go internal/library/tree_test.go
git commit -m "$(cat <<'EOF'
internal/library: add Node.Unindexed and childFolderPath

Groundwork for synthetic, disk-only tree nodes -- Path-based identity
throughout, since a synthetic node has no real folder ID.
EOF
)"
```

---

## Task 6: `internal/library/view.go` — folder identity switches from ID to Path

This is a pure refactor (no new behavior yet) that removes the ID-collision hazard before any synthetic (`ID == 0`) folders can exist. Existing tests must keep passing unchanged; one new test proves the specific collision this fixes.

**Files:**
- Modify: `internal/library/view.go` (`selectedItemKey` ~line 103, `keyOf` ~line 109, `folderChildMemory` field ~line 414, `New`'s literal ~line 577, `openFolder` ~line 1086, `restoreRememberedChild` ~line 1249, its call site in `refreshComicsAndGrid` ~line 1156)
- Test: `internal/library/view_test.go`

- [x] **Step 1: Write the failing test**

Add to `internal/library/view_test.go` (near the other `restoreRememberedChild`-adjacent tests, e.g. around line 2864-2920):

```go
// TestRestoreRememberedChild_DistinguishesSiblingsWithSameFolderID would
// have collided under the old ID-based selectedItemKey/folderChildMemory
// (both unindexed folders below share Folder.ID == 0) -- Path-based
// identity must tell them apart.
func TestRestoreRememberedChild_DistinguishesSiblingsWithSameFolderID(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
	}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // 1/2: folder tree load, which kicks off the root folder's comics load
	drainOne(t, pending) // 2/2: root folder's comics load

	// Two synthetic folders, same zero ID, distinct paths.
	a := &Node{Unindexed: true, Folder: yacreader.Folder{Name: "A", Path: "/A"}}
	b := &Node{Unindexed: true, Folder: yacreader.Folder{Name: "B", Path: "/B"}}
	v.cachedItems = []gridItem{{folder: a}, {folder: b}}

	v.folderChildMemory["/"] = "/B"
	v.selected = -1
	v.restoreRememberedChild("/")

	if v.selected != 1 {
		t.Fatalf("selected = %d, want 1 (folder B, not A -- both have ID 0)", v.selected)
	}
}
```

This follows the file's established `newTestView` setup convention exactly (see e.g. `TestNewView_BlackBackgroundTrue_PaintsBlackBgRect`, `view_test.go:270-282`): `test.NewApp()`, an `engineworker.New()` with `defer worker.Close()`, and `test.NewTempWindow(t, ...)` (which registers its own `t.Cleanup`, unlike `test.NewWindow`) -- not ad hoc `test.NewWindow(nil)`/a leaked worker. The two `drainOne` calls match this file's own "1/2 tree load, 2/2 root folder's comics load" pattern (see `view_test.go:881-882`) -- `newTestView`'s `newView` call always kicks off `refreshTree()`, which itself submits the root folder's `refreshComicsAndGrid` as a second job.

- [x] **Step 2: Run test to verify it fails**

Run: `.\test.ps1 ./internal/library/... -run TestRestoreRememberedChild_DistinguishesSiblingsWithSameFolderID -v`
Expected: FAIL (selects index 0, not 1 -- both folders collide on `folderID: 0`)

- [x] **Step 3: Implement the Path-based identity switch**

`selectedItemKey` (`internal/library/view.go:103-107`):

```go
type selectedItemKey struct {
	isFolder   bool
	folderPath string
	hash       string
}
```

`keyOf` (`internal/library/view.go:109-114`):

```go
func keyOf(item gridItem) selectedItemKey {
	if item.folder != nil {
		return selectedItemKey{isFolder: true, folderPath: item.folder.Path}
	}
	return selectedItemKey{hash: item.comic.Hash}
}
```

`folderChildMemory` field (`internal/library/view.go:414`): change type from `map[int64]int64` to `map[string]string`.

`New`'s struct literal (`internal/library/view.go:577`): change `folderChildMemory: make(map[int64]int64)` to `folderChildMemory: make(map[string]string)`.

`openFolder` (`internal/library/view.go:1084-1090`):

```go
func (v *View) openFolder(n *Node) {
	current := v.path[len(v.path)-1]
	v.folderChildMemory[current.Path] = n.Path
	v.path = append(v.path, n)
	v.notifyFolderChanged()
	v.refreshComicsAndGrid(true, func() {})
}
```

`restoreRememberedChild` (`internal/library/view.go:1249-1257`):

```go
func (v *View) restoreRememberedChild(parentPath string) {
	childPath, ok := v.folderChildMemory[parentPath]
	if !ok {
		return
	}
	if idx, ok := v.findItemIndex(selectedItemKey{isFolder: true, folderPath: childPath}); ok {
		v.selectIndex(idx)
	}
}
```

Its call site in `refreshComicsAndGrid` (`internal/library/view.go:1156`): change `v.restoreRememberedChild(current.ID)` to `v.restoreRememberedChild(current.Path)`.

- [x] **Step 4: Run the full package test suite**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS, including the new collision test and every pre-existing test unchanged (folder Path is already unique per real folder, so nothing about real-folder behavior changes)

- [x] **Step 5: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "$(cat <<'EOF'
internal/library: switch folder selection identity from ID to Path

A synthetic (Unindexed) folder always has Folder.ID == 0, so two or
more of them in one listing would collide under the old ID-based
selectedItemKey/folderChildMemory. Path is already this codebase's
durable folder identity elsewhere (see folder_resume) and is unique
for both real and synthetic folders.
EOF
)"
```

---

## Task 7: `internal/library/view.go` — `UnindexedComic`, `gridItem`, scan-aware `buildItems`

**Files:**
- Modify: `internal/library/view.go` (`gridItem` ~line 92, `buildItems` ~line 134, `selectNextUnreadComic` ~line 1168, `refreshGrid` ~line 1261)
- Test: `internal/library/view_test.go`

- [x] **Step 1: Write the failing tests**

Add to `internal/library/view_test.go` near the other `TestBuildItems_*` tests (~line 348+):

```go
func TestBuildItems_MixesRealAndUnindexedNaturally(t *testing.T) {
	root := &Node{Folder: yacreader.Folder{ID: 1, Path: "/"}}
	path := []*Node{root}
	comics := []yacreader.Comic{
		{Hash: "h2", FileName: "Issue 2.cbz"},
		{Hash: "h10", FileName: "Issue 10.cbz"},
	}
	scan := localscan.Result{
		Dirs:  []string{"NewFolder"},
		Files: []string{"Issue 5.cbz"},
	}

	items := buildItems(path, comics, scan, false, false, false)

	var labels []string
	for _, it := range items {
		switch {
		case it.folder != nil:
			labels = append(labels, it.folder.Name)
		case it.unindexedComic != nil:
			labels = append(labels, it.unindexedComic.Name)
		default:
			labels = append(labels, it.comic.FileName)
		}
	}
	want := []string{"NewFolder", "Issue 2.cbz", "Issue 5.cbz", "Issue 10.cbz"}
	if len(labels) != len(want) {
		t.Fatalf("labels = %v, want %v", labels, want)
	}
	for i := range want {
		if labels[i] != want[i] {
			t.Errorf("labels[%d] = %q, want %q (full: %v)", i, labels[i], want[i], labels)
		}
	}

	// The synthetic folder must be marked Unindexed with a Path derived
	// from the current folder's own Path.
	if !items[0].folder.Unindexed || items[0].folder.Path != "/NewFolder" {
		t.Errorf("items[0].folder = %+v, want Unindexed with Path /NewFolder", items[0].folder)
	}
	if items[2].unindexedComic == nil || items[2].unindexedComic.FolderPath != "/" {
		t.Errorf("items[2].unindexedComic = %+v, want FolderPath /", items[2].unindexedComic)
	}
}

func TestBuildItems_EmptyScanResult_MatchesOldBehavior(t *testing.T) {
	root := &Node{Folder: yacreader.Folder{ID: 1, Path: "/"}}
	path := []*Node{root}
	comics := []yacreader.Comic{{Hash: "h1", FileName: "Issue 1.cbz"}}

	items := buildItems(path, comics, localscan.Result{}, false, false, false)
	if len(items) != 1 || items[0].comic == nil || items[0].comic.Hash != "h1" {
		t.Fatalf("items = %+v, want one real comic item", items)
	}
}
```

- [x] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/library/... -run TestBuildItems_MixesRealAndUnindexedNaturally -v`
Expected: FAIL (`buildItems` doesn't take a `localscan.Result` param yet, `gridItem` has no `unindexedComic` field)

- [x] **Step 3: Implement**

Add `"longbox-reader/engine/localscan"` to `internal/library/view.go`'s import block.

Add near `gridItem` (`internal/library/view.go:92-96`):

```go
// UnindexedComic identifies a comic archive found on disk that library.ydb
// hasn't indexed yet -- no hash, no cover, no read/progress state.
type UnindexedComic struct {
	Name       string // file name, e.g. "Saga 05.cbz"
	FolderPath string // library-relative path of the folder it's directly inside
}

type gridItem struct {
	folder         *Node
	comic          *yacreader.Comic
	unindexedComic *UnindexedComic
	displayLabel   string // comics only (both kinds); folders use folder.Name directly
}
```

Replace `buildItems` (`internal/library/view.go:122-175`, including its doc comment) with:

```go
// comicEntry unifies a real yacreader.Comic and a synthetic
// UnindexedComic for buildItems' single sort pass -- exactly one of
// real/unindexed is set.
type comicEntry struct {
	real      *yacreader.Comic
	unindexed *UnindexedComic
}

func (e comicEntry) sortKey() string {
	if e.real != nil {
		return comicSortKey(*e.real)
	}
	return e.unindexed.Name
}

// read reports the entry's read status for unreadFirst ordering -- an
// unindexed comic has no comic_info row, so it's always treated as unread.
func (e comicEntry) read() bool {
	return e.real != nil && e.real.Read
}

// buildItems returns the current folder's (path's last entry) child
// folders followed by its comics, both natural-sorted (archive.NaturalLess,
// same comparator archive uses for in-book page order) by name/title
// (falling back to file name if title is empty), or, if unreadFirst is
// set, unread comics first and natural-sorted within each group.
// hideDuplicateSeriesNames and hideFileExtensions only affect each
// comic item's displayLabel -- they never change sort order.
// hideFileExtensions is applied after hideDuplicateSeriesNames.
//
// scan's synthetic dirs/files (see engine/localscan.Scan) are merged in
// natural-sorted alongside the real ones, not segregated into a separate
// section -- see docs/superpowers/specs/2026-09-20-unindexed-comics-design.md.
func buildItems(path []*Node, comics []yacreader.Comic, scan localscan.Result, unreadFirst bool, hideDuplicateSeriesNames bool, hideFileExtensions bool) []gridItem {
	if len(path) == 0 {
		return nil
	}
	current := path[len(path)-1]

	children := append([]*Node(nil), current.Children...)
	for _, name := range scan.Dirs {
		children = append(children, &Node{Unindexed: true, Folder: yacreader.Folder{Name: name, Path: childFolderPath(current.Path, name)}})
	}
	sort.Slice(children, func(i, j int) bool { return archive.NaturalLess(children[i].Name, children[j].Name) })

	sortedComics := append([]yacreader.Comic(nil), comics...)
	entries := make([]comicEntry, 0, len(sortedComics)+len(scan.Files))
	for i := range sortedComics {
		entries = append(entries, comicEntry{real: &sortedComics[i]})
	}
	for _, name := range scan.Files {
		entries = append(entries, comicEntry{unindexed: &UnindexedComic{Name: name, FolderPath: current.Path}})
	}
	sort.Slice(entries, func(i, j int) bool {
		if unreadFirst && entries[i].read() != entries[j].read() {
			return !entries[i].read()
		}
		return archive.NaturalLess(entries[i].sortKey(), entries[j].sortKey())
	})

	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.sortKey()
	}
	labels := names
	if hideDuplicateSeriesNames {
		labels = seriesname.StripCommonPrefixes(names)
	}
	if hideFileExtensions {
		stripped := make([]string, len(labels))
		for i, l := range labels {
			stripped[i] = stripKnownExtension(l)
		}
		labels = stripped
	}

	items := make([]gridItem, 0, len(children)+len(entries))
	for _, c := range children {
		items = append(items, gridItem{folder: c})
	}
	for i, e := range entries {
		item := gridItem{displayLabel: labels[i]}
		if e.real != nil {
			item.comic = e.real
		} else {
			item.unindexedComic = e.unindexed
		}
		items = append(items, item)
	}
	return items
}
```

Update `buildItems`'s two other call sites to pass a scan result -- `refreshGrid` (`internal/library/view.go:1259-1269`, updated later in this same step once the `v.scan` field below exists) and `selectNextUnreadComic` (`internal/library/view.go:1167-1176`):

```go
func (v *View) selectNextUnreadComic(resumeOK, resumeIsFolder bool, resumeKey string) {
	natural := buildItems(v.path, v.comics, v.scan, false, v.hideDuplicateSeriesNames, v.hideFileExtensions)
	idx := resumeSelectionIndex(natural, v.folderProgress, resumeOK, resumeIsFolder, resumeKey)
	if idx < 0 {
		return
	}
	if i, ok := v.findItemIndex(keyOf(natural[idx])); ok {
		v.selectIndex(i)
	}
}
```

Add to the `View` struct (`internal/library/view.go`, next to `comics []yacreader.Comic` ~line 391):

```go
	scan localscan.Result // current folder's engine/localscan.Scan result -- see refreshComicsAndGrid
```

Update `refreshGrid` (`internal/library/view.go:1259-1269`):

```go
func (v *View) refreshGrid() {
	priorKey, hadSelection := v.selectedKey()
	v.cachedItems = buildItems(v.path, v.comics, v.scan, v.unreadFirst, v.hideDuplicateSeriesNames, v.hideFileExtensions)
	v.clearSelection()
	if hadSelection {
		if idx, ok := v.findItemIndex(priorKey); ok {
			v.selectIndex(idx)
		}
	}
	v.grid.Refresh()
}
```

Update `keyOf` to give an unindexed comic a stable identity too (`internal/library/view.go`, the version from Task 6):

```go
func keyOf(item gridItem) selectedItemKey {
	switch {
	case item.folder != nil:
		return selectedItemKey{isFolder: true, folderPath: item.folder.Path}
	case item.unindexedComic != nil:
		// Reuses the hash field for a synthetic identity string -- a real
		// comic hash and "<folder path>/<file name>" can never collide in
		// practice (hex digest vs. a string starting with "/").
		return selectedItemKey{hash: item.unindexedComic.FolderPath + "/" + item.unindexedComic.Name}
	default:
		return selectedItemKey{hash: item.comic.Hash}
	}
}
```

- [x] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "$(cat <<'EOF'
internal/library: thread engine/localscan results through buildItems

UnindexedComic + gridItem's third variant, natural-sorted inline with
real folders/comics via the new comicEntry helper.
EOF
)"
```

---

## Task 8: `Engine` interface, `fakeEngine`, `refreshComicsAndGrid` branching

**Files:**
- Modify: `internal/library/view.go` (`Engine` interface ~line 80, `comicsAndCounts` ~line 1104, `refreshComicsAndGrid` ~line 1117)
- Modify: `internal/library/view_test.go` (`fakeEngine` ~line 20)

- [x] **Step 1: Write the failing test**

Add to `internal/library/view_test.go`:

```go
func TestRefreshComicsAndGrid_UnindexedFolder_SkipsDBCallsAndUsesScan(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders:     []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}},
		comicCounts: map[int64]yacreader.ComicCounts{},
		scanResults: map[string]localscan.Result{
			"/NewSeries": {Files: []string{"New 01.cbz"}},
		},
	}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())

	drainOne(t, pending) // 1/2: folder tree load, which kicks off the root folder's comics load
	drainOne(t, pending) // 2/2: root folder's comics load -- ComicsInFolder(1)/FolderComicCounts()/FolderResumeChild("/") all happen here, not because of anything this test is checking

	comicsCallsBefore := len(engine.comicsInFolderCalls)
	countsCallsBefore := engine.folderComicCountsCalls
	resumeCallsBefore := len(engine.folderResumeChildCalls)

	unindexed := &Node{Unindexed: true, Folder: yacreader.Folder{Name: "NewSeries", Path: "/NewSeries"}}
	v.path = append(v.path, unindexed)
	v.refreshComicsAndGrid(true, func() {})
	drainUntil(t, pending, func() bool { return len(v.cachedItems) == 1 })

	if len(engine.comicsInFolderCalls) != comicsCallsBefore {
		t.Errorf("ComicsInFolder called again (calls = %v) while browsing an Unindexed folder, want no new calls", engine.comicsInFolderCalls)
	}
	if engine.folderComicCountsCalls != countsCallsBefore {
		t.Errorf("FolderComicCounts called again (%d calls) while browsing an Unindexed folder, want no new calls", engine.folderComicCountsCalls)
	}
	if len(engine.folderResumeChildCalls) != resumeCallsBefore {
		t.Errorf("FolderResumeChild called again (calls = %v) while browsing an Unindexed folder, want no new calls", engine.folderResumeChildCalls)
	}
	if v.cachedItems[0].unindexedComic == nil || v.cachedItems[0].unindexedComic.Name != "New 01.cbz" {
		t.Errorf("cachedItems = %+v, want one unindexedComic New 01.cbz", v.cachedItems)
	}
}
```

This asserts a *delta* (no new `ComicsInFolder` calls after switching folders), not a raw zero count: the root folder's own automatic initial load (driven by `refreshTree`, before this test ever touches the synthetic folder) already calls `ComicsInFolder(1)` once, since root is a real folder. `drainUntil` (`view_test.go:206`, already used elsewhere in this file) replaces a fixed-count `drainOne` after the folder switch because the exact number of dispatches isn't being asserted here, just the eventual outcome.

Add a `comicsInFolderCalls []int64` field to `fakeEngine` and have `ComicsInFolder` record into it (see Step 3 below) -- it doesn't track calls today.

- [x] **Step 2: Run test to verify it fails**

Run: `.\test.ps1 ./internal/library/... -run TestRefreshComicsAndGrid_UnindexedFolder -v`
Expected: FAIL (`fakeEngine` has no `ScanFolder`/`OpenUnindexedComic`, doesn't satisfy `Engine`; `scanResults` field doesn't exist)

- [x] **Step 3: Implement**

Add `"longbox-reader/engine/localscan"` and `"image"` (if not already imported) to `internal/library/view_test.go`'s import block.

Extend the `Engine` interface (`internal/library/view.go:80-90`):

```go
type Engine interface {
	FolderTree() ([]yacreader.Folder, error)
	ComicsInFolder(folderID int64) ([]yacreader.Comic, error)
	FolderComicCounts() (map[int64]yacreader.ComicCounts, error)
	CoverPath(hash string) string
	SetRead(c yacreader.Comic, read bool) error
	ClearProgress(c yacreader.Comic) error
	SetFolderRead(folderID int64, read bool) error
	// FolderResumeChild: see resumeSelectionIndex.
	FolderResumeChild(folderPath string) (isFolder bool, key string, ok bool, err error)
	// ScanFolder/OpenUnindexedComic: see docs/superpowers/specs/2026-09-20-unindexed-comics-design.md.
	ScanFolder(folderPath string, knownDirs, knownFiles map[string]bool) (localscan.Result, error)
	OpenUnindexedComic(folderPath, fileName string) (image.Image, error)
}
```

Extend `fakeEngine` (`internal/library/view_test.go:20-29`) and add its two new methods:

```go
type fakeEngine struct {
	folders               []yacreader.Folder
	comics                map[int64][]yacreader.Comic
	comicCounts           map[int64]yacreader.ComicCounts
	setReadCalls          []setReadCall
	clearProgressCalls    []string
	setFolderReadCalls    []setFolderReadCall
	coverPaths            map[string]string
	folderResume          map[string]fakeResume
	scanResults           map[string]localscan.Result // folder path -> ScanFolder result
	comicsInFolderCalls   []int64                      // folder IDs ComicsInFolder was called with
	folderComicCountsCalls int                         // how many times FolderComicCounts was called
	folderResumeChildCalls []string                    // folder paths FolderResumeChild was called with
	openUnindexedCalls    []openUnindexedCall
}

type openUnindexedCall struct {
	folderPath, fileName string
}

func (f *fakeEngine) ScanFolder(folderPath string, knownDirs, knownFiles map[string]bool) (localscan.Result, error) {
	return f.scanResults[folderPath], nil
}

func (f *fakeEngine) OpenUnindexedComic(folderPath, fileName string) (image.Image, error) {
	f.openUnindexedCalls = append(f.openUnindexedCalls, openUnindexedCall{folderPath, fileName})
	return nil, nil
}
```

Update `fakeEngine.ComicsInFolder`/`FolderComicCounts`/`FolderResumeChild` (`internal/library/view_test.go:50-64`) to record calls -- the design's Testing section for this task asks for all three, not just `ComicsInFolder`:

```go
func (f *fakeEngine) ComicsInFolder(id int64) ([]yacreader.Comic, error) {
	f.comicsInFolderCalls = append(f.comicsInFolderCalls, id)
	return append([]yacreader.Comic(nil), f.comics[id]...), nil
}
func (f *fakeEngine) FolderComicCounts() (map[int64]yacreader.ComicCounts, error) {
	f.folderComicCountsCalls++
	return f.comicCounts, nil
}
func (f *fakeEngine) FolderResumeChild(folderPath string) (isFolder bool, key string, ok bool, err error) {
	f.folderResumeChildCalls = append(f.folderResumeChildCalls, folderPath)
	r, ok := f.folderResume[folderPath]
	if !ok {
		return false, "", false, nil
	}
	return r.isFolder, r.key, true, nil
}
```

Extend `comicsAndCounts` and rewrite `refreshComicsAndGrid` (`internal/library/view.go:1104-1163`):

```go
type comicsAndCounts struct {
	comics         []yacreader.Comic
	counts         map[int64]yacreader.ComicCounts
	resumeOK       bool
	resumeIsFolder bool
	resumeKey      string
	scan           localscan.Result
}

func (v *View) refreshComicsAndGrid(enteringFolder bool, then func()) {
	current := v.path[len(v.path)-1]
	v.worker.Submit(func() (any, error) {
		if current.Unindexed {
			scan, err := v.state.ScanFolder(current.Path, nil, nil)
			if err != nil {
				return nil, err
			}
			return comicsAndCounts{scan: scan}, nil
		}

		comics, err := v.state.ComicsInFolder(current.ID)
		if err != nil {
			return nil, err
		}
		counts, err := v.state.FolderComicCounts()
		if err != nil {
			return nil, err
		}
		// order is (isFolder, key, ok, err) -- isFolder/ok are both bool,
		// so a swapped order compiles but binds the wrong value.
		resumeIsFolder, resumeKey, resumeOK, err := v.state.FolderResumeChild(current.Path)
		if err != nil {
			return nil, err
		}

		knownDirs := make(map[string]bool, len(current.Children))
		for _, c := range current.Children {
			knownDirs[c.Name] = true
		}
		knownFiles := make(map[string]bool, len(comics))
		for _, c := range comics {
			knownFiles[c.FileName] = true
		}
		scan, err := v.state.ScanFolder(current.Path, knownDirs, knownFiles)
		if err != nil {
			return nil, err
		}

		return comicsAndCounts{comics, counts, resumeOK, resumeIsFolder, resumeKey, scan}, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			r := result.(comicsAndCounts)
			v.comics = r.comics
			v.scan = r.scan
			if !current.Unindexed && v.root != nil {
				v.folderProgress = computeFolderProgress(v.root, r.counts)
			}
			v.refreshGrid()
			if enteringFolder && v.selectNextUnread {
				v.selectNextUnreadComic(r.resumeOK, r.resumeIsFolder, r.resumeKey)
			}
			if v.selected < 0 {
				v.restoreRememberedChild(current.Path)
			}
			v.refreshBreadcrumb()
			v.refreshBookmarkButton()
			then()
		})
	})
}
```

- [x] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS

- [x] **Step 5: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "$(cat <<'EOF'
internal/library: wire ScanFolder into refreshComicsAndGrid

A synthetic (Unindexed) current folder skips ComicsInFolder/
FolderComicCounts/FolderResumeChild entirely (folder ID 0 is
meaningless to the DB); a real folder's known children/comics become
ScanFolder's known-set so only genuinely extra disk contents surface.
EOF
)"
```

---

## Task 9: Tile visual treatment, `updateItem`, `activateItem`, `Options.OnOpenUnindexedComic`

**Files:**
- Modify: `internal/library/tile.go` (struct ~line 259, `newTile` ~line 301, new `setUnindexed` method)
- Modify: `internal/library/view.go` (`View` struct ~line 383, `Options` ~line 505, `newView` ~line 577, `updateItem` ~line 834, `activateItem` ~line 970)
- Test: `internal/library/tile_test.go`
- Test: `internal/library/view_test.go`

- [x] **Step 1: Write the failing tests**

Add to `internal/library/tile_test.go`:

```go
func TestTile_SetUnindexed_TogglesBorderStrokeStyle(t *testing.T) {
	tl := newTile()
	if tl.coverBorder.StrokeColor != folderCoverBorderColor {
		t.Fatalf("initial StrokeColor = %v, want folderCoverBorderColor", tl.coverBorder.StrokeColor)
	}
	tl.setUnindexed(true)
	if tl.coverBorder.StrokeColor != unindexedBorderColor || tl.coverBorder.StrokeWidth != unindexedBorderStrokeWidth {
		t.Errorf("after setUnindexed(true): StrokeColor=%v StrokeWidth=%v, want unindexed values", tl.coverBorder.StrokeColor, tl.coverBorder.StrokeWidth)
	}
	tl.setUnindexed(false)
	if tl.coverBorder.StrokeColor != folderCoverBorderColor {
		t.Errorf("after setUnindexed(false): StrokeColor = %v, want folderCoverBorderColor", tl.coverBorder.StrokeColor)
	}
}
```

Add to `internal/library/view_test.go`:

```go
func TestActivateItem_UnindexedComic_CallsOnOpenUnindexedComic(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // 1/2: folder tree load, which kicks off the root folder's comics load
	drainOne(t, pending) // 2/2: root folder's comics load

	var got openUnindexedCall
	v.onOpenUnindexedComic = func(folderPath, fileName string) { got = openUnindexedCall{folderPath, fileName} }
	v.cachedItems = []gridItem{{unindexedComic: &UnindexedComic{Name: "New 01.cbz", FolderPath: "/"}}}

	v.activateItem(0)

	if got != (openUnindexedCall{"/", "New 01.cbz"}) {
		t.Errorf("onOpenUnindexedComic called with %+v, want {/ New 01.cbz}", got)
	}
}

// TestActivateItem_UnindexedFolder_StillCallsOpenFolder confirms tapping a
// synthetic folder tile goes through the same openFolder path as a real
// one -- the design's Testing section calls this out explicitly, since
// it's the one activateItem branch that must NOT change for an Unindexed
// folder.
func TestActivateItem_UnindexedFolder_StillCallsOpenFolder(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{folders: []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // 1/2
	drainOne(t, pending) // 2/2

	unindexed := &Node{Unindexed: true, Folder: yacreader.Folder{Name: "NewSeries", Path: "/NewSeries"}}
	v.cachedItems = []gridItem{{folder: unindexed}}

	v.activateItem(0)
	drainOne(t, pending) // refreshComicsAndGrid's own dispatch, triggered by openFolder

	if len(v.path) != 2 || v.path[1] != unindexed {
		t.Errorf("v.path = %+v, want root followed by the tapped Unindexed node", v.path)
	}
}
```

- [x] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/library/... -run "TestTile_SetUnindexed|TestActivateItem_Unindexed" -v`
Expected: FAIL (`tl.coverBorder` field, `setUnindexed`, `unindexedBorderColor`, `v.onOpenUnindexedComic` all undefined)

- [x] **Step 3: Implement**

`tile.go` struct (`internal/library/tile.go:259-299`): add two fields alongside `stackLayerBack`/`stackLayerMid`:

```go
	coverBorder *canvas.Rectangle
	unindexed   bool
```

`newTile` (`internal/library/tile.go:301-399`): store the existing local `coverBorder` var into the new field --

```go
	t := &tile{
		image: img, label: label, statusLabel: statusLabel,
		content:          container.NewStack(padded, selectionOutline),
		selectionOutline: selectionOutline,
		stackLayerBack:   stackLayerBack,
		stackLayerMid:    stackLayerMid,
		coverArea:        coverArea,
		coverBorder:      coverBorder,
		progressTrack:    progressTrack,
		progressFill:     progressFill,
		imageShade:       imageShade,
	}
```

Add near `folderCoverBorderColor`'s declaration (`internal/library/tile.go:69`):

```go
// unindexedBorderColor is the accent color for a tile representing
// something found on disk that library.ydb hasn't indexed yet --
// distinctly different from folderCoverBorderColor's neutral grey so it
// reads as "provisional" at a glance. A dashed outline was considered and
// rejected: canvas.Rectangle (Fyne v2.8.0) has no stroke-style/dash-
// pattern property, only StrokeColor/StrokeWidth -- see the design doc.
var unindexedBorderColor = color.NRGBA{R: 0xd9, G: 0x8a, B: 0x1f, A: 0xff}

const unindexedBorderStrokeWidth = 2
```

Add a new method near `setFolderStack` (`internal/library/tile.go`):

```go
// setUnindexed shows or hides the tile's distinguishing "not indexed yet"
// border treatment -- a wider, distinctly-colored coverBorder stroke
// instead of the default thin neutral one. No-op if the tile's current
// state already matches, same guard shape as setSelected/setFolderStack.
func (t *tile) setUnindexed(unindexed bool) {
	if t.unindexed == unindexed {
		return
	}
	t.unindexed = unindexed
	if unindexed {
		t.coverBorder.StrokeColor = unindexedBorderColor
		t.coverBorder.StrokeWidth = unindexedBorderStrokeWidth
	} else {
		t.coverBorder.StrokeColor = folderCoverBorderColor
		t.coverBorder.StrokeWidth = 1
	}
	t.coverBorder.Refresh()
}
```

`View` struct (`internal/library/view.go:383`): add alongside `onOpenComic`:

```go
	onOpenComic           func(yacreader.Comic)
	onOpenUnindexedComic  func(folderPath, fileName string)
```

`Options` struct (`internal/library/view.go:505-558`): add near `OnOpenComic`:

```go
	// OnOpenUnindexedComic is called when an unindexed comic tile is
	// tapped -- see docs/superpowers/specs/2026-09-20-unindexed-comics-design.md.
	OnOpenUnindexedComic func(folderPath, fileName string)
```

`newView`'s struct literal (`internal/library/view.go:577`): add `onOpenUnindexedComic: opts.OnOpenUnindexedComic` alongside `onOpenComic: opts.OnOpenComic`.

`updateItem` (`internal/library/view.go:834-884`), add the third branch and the `setUnindexed`/menu-suppression calls:

```go
func (v *View) updateItem(id widget.GridWrapItemID, obj fyne.CanvasObject) {
	t := obj.(*tile)
	item := v.cachedItems[id]

	switch {
	case item.folder != nil:
		folder := item.folder
		if folder.FirstChildHash != "" {
			if t.coverHash != folder.FirstChildHash {
				v.setTileCover(t, folder.FirstChildHash)
			}
			t.setFolderStack(true)
		} else {
			if t.coverHash != "" {
				t.coverHash = ""
				t.image.Resource = theme.FolderIcon()
				t.image.Image = nil
				t.image.File = ""
				t.image.Refresh()
			}
			t.setFolderStack(false)
		}
		if t.label.Text != folder.Name {
			t.label.SetText(folder.Name)
		}
		p := v.folderProgress[folder.ID]
		if count := folderCountText(p.total, p.complete); t.statusLabel.Text != count {
			t.statusLabel.SetText(count)
		}
		t.setProgress(p.fraction(), p.visible())
		t.setUnindexed(folder.Unindexed)
		t.onTapped = func() { v.activateItem(id) }
		if folder.Unindexed {
			t.onTappedSecondary = nil
		} else {
			t.onTappedSecondary = func(e *fyne.PointEvent) { v.selectIndex(id); v.showFolderMenu(folder, e) }
		}

	case item.unindexedComic != nil:
		if t.coverHash != "" {
			t.coverHash = ""
			t.image.Resource = theme.FileIcon()
			t.image.Image = nil
			t.image.File = ""
			t.image.Refresh()
		}
		t.setFolderStack(false)
		if t.label.Text != item.displayLabel {
			t.label.SetText(item.displayLabel)
		}
		if t.statusLabel.Text != unindexedStatusText {
			t.statusLabel.SetText(unindexedStatusText)
		}
		t.setProgress(0, false)
		t.setUnindexed(true)
		t.onTapped = func() { v.activateItem(id) }
		t.onTappedSecondary = nil

	default:
		c := *item.comic
		if t.coverHash != c.Hash {
			v.setTileCover(t, c.Hash)
		}
		t.setFolderStack(false)
		if t.label.Text != item.displayLabel {
			t.label.SetText(item.displayLabel)
		}
		if status := statusText(c); t.statusLabel.Text != status {
			t.statusLabel.SetText(status)
		}
		fraction, visible := progressFraction(c)
		t.setProgress(fraction, visible)
		t.setUnindexed(false)
		t.onTapped = func() { v.activateItem(id) }
		t.onTappedSecondary = func(e *fyne.PointEvent) { v.selectIndex(id); v.showComicMenu(c, e) }
	}
	t.setSelected(id == v.selected)
	t.Refresh()
}
```

Add the status-text constant near `statusText`/`folderCountText` (wherever those helpers live in `view.go`):

```go
// unindexedStatusText is the fixed status label for a comic/folder found
// on disk that library.ydb hasn't indexed yet -- there's no comic_info
// row to report a real Read/Page-N-of-M status from.
const unindexedStatusText = "Not indexed"
```

`activateItem` (`internal/library/view.go:970-981`):

```go
func (v *View) activateItem(idx int) {
	if idx < 0 || idx >= len(v.cachedItems) {
		return
	}
	v.selectIndex(idx)
	item := v.cachedItems[idx]
	switch {
	case item.folder != nil:
		v.openFolder(item.folder)
	case item.unindexedComic != nil:
		v.onOpenUnindexedComic(item.unindexedComic.FolderPath, item.unindexedComic.Name)
	default:
		v.onOpenComic(*item.comic)
	}
}
```

- [x] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS

- [x] **Step 5: Manual GUI verification**

This is the first visual change in this feature -- worth actually looking at it (see CLAUDE.md's Manual GUI verification scripts). If a real `.yacreaderlibrary` test library is available, temporarily drop an extra `.cbz` file into one of its folders on disk, then:

```powershell
.\build-gui.ps1
.\run-gui.ps1
.\screenshot.ps1 -Path scratch\unindexed-tile.png
```

Confirm the extra file's tile shows the amber/orange border and "Not indexed" status. Remove the test file afterward if it was added to a real library the user cares about.

- [x] **Step 6: Commit**

```bash
git add internal/library/tile.go internal/library/view.go internal/library/tile_test.go internal/library/view_test.go
git commit -m "$(cat <<'EOF'
internal/library: render unindexed tiles and route taps to opening them

Distinct border color + "Not indexed" status, no context menu (no
comic_info row to act on); tapping an unindexed comic tile calls the
new OnOpenUnindexedComic callback instead of OnOpenComic.
EOF
)"
```

---

## Task 10: `cmd/longbox-reader/main.go` — wire `OnOpenUnindexedComic`

**Files:**
- Modify: `cmd/longbox-reader/main.go` (`library.Options{...}` ~line 81, new function near `openComicInReader` ~line 447)

- [x] **Step 1: Implement**

(No new automated test here -- `cmd/longbox-reader` has no existing test suite to extend for this kind of end-to-end wiring, matching how `openComicInReader` itself isn't unit-tested either. Verified instead via Step 2's manual GUI check.)

Add `OnOpenUnindexedComic: a.onOpenUnindexedComic` to the `library.Options{...}` literal (`cmd/longbox-reader/main.go:81+`, alongside `OnOpenComic: a.onOpenComic`).

Add new methods near `openComicInReader` (`cmd/longbox-reader/main.go:447`):

```go
// onOpenUnindexedComic is library.Options.OnOpenUnindexedComic's handler --
// tapping a tile for a comic engine/localscan found that library.ydb
// hasn't indexed yet. Deliberately simpler than openComicInReader: no
// c.Read/landOnLastPageIfRead handling (nothing to read from), no
// NeighboringComic-based skip-to-next/previous-comic wiring (there's no
// yacreader.Comic list an unindexed file belongs to), reading preferences
// (background color, page mode, spread/border detection, etc.) still come
// from a.cfg like any other comic.
func (a *application) onOpenUnindexedComic(folderPath, fileName string) {
	a.onOpenUnindexedComicInReader(folderPath, fileName)
}

func (a *application) onOpenUnindexedComicInReader(folderPath, fileName string) {
	title := stripKnownExtension(fileName)

	loading := reader.NewLoading(title, "", a.win, a.cfg.ReaderBackgroundBlack, fyne.Do)
	a.win.SetContent(loading.CanvasObject())
	applyTitleBarDarkMode(a.cfg.ReaderBackgroundBlack)

	a.worker.Submit(func() (any, error) {
		img, err := a.state.OpenUnindexedComic(folderPath, fileName)
		if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
			return nil, err
		}
		return img, err
	}, func(result any, err error) {
		fyne.Do(func() {
			loading.Stop()
			if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
				a.backToLibrary()
				dialog.ShowError(err, a.win)
				return
			}
			firstPage, _ := result.(image.Image)
			view := reader.New(a.win, a.worker, a.state, reader.Options{
				Title:                        title,
				CoverPath:                    "",
				FirstPage:                    firstPage,
				FirstPageFailed:              errors.Is(err, comic.ErrPageLoadFailed),
				Read:                         false,
				OnBack:                       a.backToLibrary,
				BackgroundBlack:              a.cfg.ReaderBackgroundBlack,
				OnBackgroundColorChanged:     a.onReaderBackgroundColorChanged,
				PageMode:                     reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode),
				OnPageDisplayModeChanged:     a.onReaderPageDisplayModeChanged,
				AutoDetectSpreads:            a.cfg.ReaderSpreadAutoDetect,
				OnSpreadAutoDetectChanged:    a.onReaderSpreadAutoDetectChanged,
				DetectBorders:                a.cfg.ReaderDetectBorders,
				OnDetectBordersChanged:       a.onReaderDetectBordersChanged,
				BorderSensitive:              a.cfg.ReaderBorderDetectionSensitive,
				OnBorderSensitivityChanged:   a.onReaderBorderSensitivityChanged,
				ShowProgressRing:             a.cfg.ReaderShowProgressRing,
				OnShowProgressRingChanged:    a.onReaderShowProgressRingChanged,
				ShowPageNumber:               a.cfg.ReaderShowPageNumber,
				OnShowPageNumberChanged:      a.onReaderShowPageNumberChanged,
				ContinueToNextIssue:          a.cfg.ReaderContinueToNextIssue,
				OnContinueToNextIssueChanged: a.onReaderContinueToNextIssueChanged,
				HasPreviousComic:             false,
				HasNextComic:                 false,
				OnToggleFullScreen:           a.toggleFullScreen,
				OnSetCursorVisible:           setSystemCursorVisible,
			})
			a.win.SetContent(view.CanvasObject())
			a.win.SetTitle(title + " - " + appTitle)
			applyTitleBarDarkMode(a.cfg.ReaderBackgroundBlack)
		})
	})
}
```

(Collapse `onOpenUnindexedComic`/`onOpenUnindexedComicInReader` into one method if, once written, the split doesn't earn its keep -- it exists here only to mirror `onOpenComic`/`openComicInReader`'s existing two-name split if that split carries some reason beyond naming that becomes clear while editing the real file; check `onOpenComic`'s own definition before assuming the split needs to be replicated.)

- [x] **Step 2: Build and manually verify end-to-end**

```powershell
.\build-gui.ps1
```

Expected: builds clean (`go vet`/`gofmt` via `verify.ps1` in the final task below will catch anything missed).

Against a real library with an extra `.cbz` dropped into a folder on disk (not rescanned in YACReaderLibrary): launch (`.\run-gui.ps1`), navigate to that folder, confirm the extra file's tile shows the unindexed border/status, tap it, confirm the Reader opens and pages navigate normally, back out, confirm the tile is unaffected (no read/progress state appeared).

- [x] **Step 3: Commit**

```bash
git add cmd/longbox-reader/main.go
git commit -m "$(cat <<'EOF'
cmd/longbox-reader: wire OnOpenUnindexedComic to a simplified reader open

No read/checkpoint/skip-to-neighbor handling -- an unindexed comic has
no yacreader.Comic to derive any of that from.
EOF
)"
```

---

## Task 11: Full verification pass

**Files:** none (verification only)

- [x] **Step 1: Run the full CI-equivalent check**

Run: `.\verify.ps1`
Expected: clean `go build ./...`, `go vet ./...`, no `gofmt -l .` output, all tests pass

- [x] **Step 2: Run the race-detector pass**

Run: `.\verify.ps1 -Race`
Expected: PASS -- this feature touches `internal/enginestate` (opens a session) and reads `engine/comic`'s `Session`, both called out in CLAUDE.md's "Concurrency gotchas" as needing `-race` after any touch; `engine/localscan.Scan` itself does no concurrent work but is exercised from the same background-worker path everything else in `enginestate` already runs under.

- [x] **Step 3: Fix anything either run surfaces, then re-run both until clean**

- [x] **Step 4: Final commit if Step 3 required any changes**

```bash
git add -A
git commit -m "$(cat <<'EOF'
fixup: address verify.ps1/-Race findings from unindexed-comics work
EOF
)"
```

(Skip this step entirely if Steps 1-2 were already clean.)

---

## Post-implementation: final holistic review findings (commit `c909172`)

After all 11 tasks above landed and Step 1/2 verification was clean, a final holistic review of
the whole branch (per `superpowers:subagent-driven-development`'s closing step) found three real,
silent regressions to already-shipped behavior for *already-indexed* comics — not gaps in the new
feature itself, but places where `buildItems` now interleaving `unindexedComic`-only items into the
same run broke an older function's assumption that every comic-type `gridItem` has a non-nil
`.comic`:

- `NeighboringComic` treated an unindexed comic as a hard stop, disabling the Reader's
  skip-to-next/previous buttons and "auto-continue to next issue" for real comics next to it.
- `updateItem`'s folder branch never reset a stale file icon back to a folder icon on a recycled
  tile, since the unindexed-comic branch clears `coverHash` the same way a pristine tile already
  starts.
- `nextUnreadComicIndexAfter` stopped at an unindexed entry and could jump "Select next unread in
  folder" backward to an earlier issue.

All three were fixed in `c909172`, each with a regression test that hand-traces to a different,
wrong answer under the pre-fix code (not just "doesn't crash"). Three cheap minor issues from the
same review (a `keyOf` double-slash at the root, a duplicated stroke-width literal, a stale
`currentComic` doc-comment/latent trap) were fixed in the same commit. Both spec-compliance-style
and code-quality review passed on the fix commit itself, with a full sweep confirming no fourth
spot with the same root cause was missed. See the commit message for full detail.
