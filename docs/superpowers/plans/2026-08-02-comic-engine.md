# Comic Engine Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the headless Comic Engine — reading YACReaderLibrary's `library.ydb` (read-only), an app-owned progress store, and CBZ/CBR page decoding with prefetch — as a fully unit-tested Go module with no UI, verified end-to-end via a small CLI harness.

**Architecture:** Five independent Go packages under `engine/`, each with a single responsibility and no dependency on a GUI: `archive` (CBZ/CBR page extraction), `yacreader` (read-only `library.ydb` access), `progress` (app-owned reading-progress store), `cache` (LRU + background prefetch), and `comic` (the façade that ties them together into the public Engine API a future UI will call). A `cmd/enginecli` binary exercises the whole engine against real files without any GUI, satisfying the spec's requirement that this subsystem "produce working, testable software on its own."

**Tech Stack:** Go 1.23+ (toolchain auto-upgrades further if a dependency requires it — confirmed working during planning), `archive/zip` (stdlib), `github.com/nwaples/rardecode/v2` (pure-Go RAR reader), `modernc.org/sqlite` (pure-Go SQLite driver, no cgo).

This plan corresponds to the design in `docs/superpowers/specs/2026-08-02-longbox-reader-design.md`. It covers the Engine only. A second plan for the Fyne UI will be written once this one is implemented and validated, so the UI plan can be written against the Engine's actual, working API rather than a speculative one.

**Verified during planning (so the steps below are known-good, not guesses):**
- WinRAR 5.61 (`Rar.exe`) is installed on this machine and can create RAR archives for test fixtures.
- `github.com/nwaples/rardecode/v2` (v2.3.0 as of this planning session) successfully decodes a WinRAR 5.61-generated archive, including RAR5 format.
- `modernc.org/sqlite` (v1.55.0 as of this planning session) successfully opens the user's real `library.ydb` file (`F:\Comics\Image\.yacreaderlibrary\library.ydb`) read-only and queries it.
- `modernc.org/sqlite` supports multi-statement strings passed to a single `Exec` call (used below for schema + seed setup in tests).
- The exact encoded byte sizes of the 8×8 synthetic PNG fixture pages were measured directly (`page1.png`=80, `page2.png`=81, `page3.png`=81, `page10.png`=82, `page20.png`=82 bytes) — the size assertions in the zip/rar tests below are real measured values, not guesses. If a re-run ever produces slightly different sizes (e.g. from a different Go/PNG-encoder version), the test failure will show the actual value clearly; update the assertion rather than treating it as a bug.
- The installed Go toolchain (1.21.3) auto-downloads a newer toolchain (1.25.0) on first build if a dependency's `go.mod` requires it — expect this on first `go get`/`go build`, it's normal.
- YACReaderLibrary's `comic_info.currentPage` column is **1-based**, not a 0-based array index — confirmed directly against YACReader's own upstream source (`YACReader/viewer.cpp`: `comic.info.currentPage = render->getIndex() + 1`; `common/comic.cpp`: `_firstPage = comic.info.currentPage - 1`). The `yacreader` package converts this to a 0-based index before it's ever used as a page array index elsewhere in the Engine — see `yacToZeroBasedPage` in Task 6. Getting this wrong would silently reset every fully-read comic's progress back to page 0 on first import (a fully-read comic has `currentPage == numPages`, which is out of bounds as a raw 0-based index).

---

## File Structure

```
longbox-reader/
  go.mod
  go.sum
  .gitignore
  engine/
    archive/
      archive.go          # Page, Archive interface
      imagefilter.go       # isImageName
      natsort.go           # naturalLess
      natsort_test.go
      zip.go               # OpenZip (.cbz)
      zip_test.go
      rar.go               # OpenRar (.cbr)
      rar_test.go
      testdata/
        sample.cbz
        sample.cbr
        corrupt.cbz
        corrupt.cbr
    yacreader/
      db.go                # Open (read-only), busy_timeout
      schema.go            # schemaSQL (trimmed fixture schema for tests)
      query.go             # Folder, Comic, FolderTree, ComicsInFolder, CoverPath
      query_test.go
    progress/
      store.go             # Open, Get, ImportIfMissing, SetCurrentPage, SetRead
      store_test.go
    cache/
      lru.go                # LRU
      lru_test.go
      prefetch.go           # Prefetcher, PageDecoder
      prefetch_test.go
    comic/
      session.go            # Session: the public Engine API
      session_test.go
  cmd/
    enginecli/
      main.go                # list / page smoke-test subcommands
```

Each `engine/*` package is independently unit-testable with no GUI dependency, per the spec's testing-strategy priority on the Engine.

---

### Task 1: Project scaffolding

**Files:**
- Create: `go.mod`
- Create: `.gitignore`

- [ ] **Step 1: Initialize the Go module**

Run from the repo root (`D:\Source\longbox-reader`):

```bash
go mod init longbox-reader
```

Expected: creates `go.mod` containing `module longbox-reader` and a `go` directive matching the installed toolchain.

- [ ] **Step 2: Add a `.gitignore`**

```
/bin/
*.exe
*.test
*.png
!engine/archive/testdata/**
out.*
```

(The `*.png`/`!engine/archive/testdata/**` pair keeps ad-hoc PNGs written by manual CLI testing out of git while still allowing the committed fixture files under `testdata/`.)

- [ ] **Step 3: Create the package directories**

```bash
mkdir -p engine/archive/testdata engine/yacreader engine/progress engine/cache engine/comic cmd/enginecli
```

- [ ] **Step 4: Commit**

```bash
git add go.mod .gitignore
git commit -m "Scaffold Go module and package layout for the comic engine"
```

---

### Task 2: Generate and commit test fixtures

No real comic files are used as test fixtures (they're copyrighted); everything here is synthetic.

**Files:**
- Create: `engine/archive/testdata/sample.cbz`
- Create: `engine/archive/testdata/sample.cbr`
- Create: `engine/archive/testdata/corrupt.cbz`
- Create: `engine/archive/testdata/corrupt.cbr`

- [ ] **Step 1: Generate five tiny synthetic page images**

Create a throwaway generator (not kept in the repo) and run it:

```bash
mkdir -p fixturegen_tmp/pages
cat > fixturegen_tmp/genpages.go <<'EOF'
package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
)

func main() {
	colors := []color.RGBA{
		{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255},
		{255, 255, 0, 255}, {255, 0, 255, 255},
	}
	names := []string{"page1.png", "page2.png", "page10.png", "page3.png", "page20.png"}
	for i, name := range names {
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		c := colors[i%len(colors)]
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				img.Set(x, y, c)
			}
		}
		f, err := os.Create("fixturegen_tmp/pages/" + name)
		if err != nil {
			panic(err)
		}
		if err := png.Encode(f, img); err != nil {
			panic(err)
		}
		f.Close()
	}
}
EOF
go run fixturegen_tmp/genpages.go
ls fixturegen_tmp/pages/
```

Expected: `page1.png page10.png page2.png page20.png page3.png` (5 files).

- [ ] **Step 2: Zip the pages into `sample.cbz`**

```bash
cat > fixturegen_tmp/genzip.go <<'EOF'
package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
)

func main() {
	// Deliberately NOT in natural order when stored, so the archive
	// tests actually exercise OpenZip's sort call rather than passing
	// vacuously because the files happened to already be in order.
	names := []string{"page20.png", "page3.png", "page10.png", "page1.png", "page2.png"}
	out, err := os.Create("engine/archive/testdata/sample.cbz")
	if err != nil {
		panic(err)
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	for _, name := range names {
		src, err := os.Open(filepath.Join("fixturegen_tmp/pages", name))
		if err != nil {
			panic(err)
		}
		w, err := zw.Create(name)
		if err != nil {
			panic(err)
		}
		if _, err := io.Copy(w, src); err != nil {
			panic(err)
		}
		src.Close()
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
}
EOF
go run fixturegen_tmp/genzip.go
ls -la engine/archive/testdata/sample.cbz
```

Expected: `sample.cbz` exists, roughly 1KB.

- [ ] **Step 3: RAR the same pages into `sample.cbr`**

Requires WinRAR (confirmed installed at `C:\Program Files\WinRAR\Rar.exe` during planning). If it's not installed on the machine running this step, install WinRAR first (a free-to-evaluate download from win-rar.com) — pure-Go RAR *creation* isn't available, only decoding.

```bash
cd fixturegen_tmp/pages
"/c/Program Files/WinRAR/Rar.exe" a -ep -inul "../sample.rar" page20.png page3.png page10.png page1.png page2.png
cd ../..
mv fixturegen_tmp/sample.rar engine/archive/testdata/sample.cbr
ls -la engine/archive/testdata/sample.cbr
```

(Files are added out of natural order for the same reason as the zip above — so the RAR archive test actually exercises `OpenRar`'s sort call.)

Expected: `sample.cbr` exists, roughly 650 bytes.

- [ ] **Step 4: Create corrupt fixtures**

```bash
cat > fixturegen_tmp/gencorrupt.go <<'EOF'
package main

import (
	"crypto/rand"
	"os"
)

func main() {
	data := make([]byte, 200)
	if _, err := rand.Read(data); err != nil {
		panic(err)
	}
	for _, path := range []string{
		"engine/archive/testdata/corrupt.cbz",
		"engine/archive/testdata/corrupt.cbr",
	} {
		if err := os.WriteFile(path, data, 0644); err != nil {
			panic(err)
		}
	}
}
EOF
go run fixturegen_tmp/gencorrupt.go
ls -la engine/archive/testdata/
```

Expected: four files total in `testdata/`: `sample.cbz`, `sample.cbr`, `corrupt.cbz`, `corrupt.cbr`.

- [ ] **Step 5: Clean up the generator scratch directory**

```bash
rm -rf fixturegen_tmp
```

- [ ] **Step 6: Commit**

```bash
git add engine/archive/testdata/
git commit -m "Add synthetic test fixtures for CBZ/CBR archive tests"
```

---

### Task 3: Archive package foundations

**Files:**
- Create: `engine/archive/archive.go`
- Create: `engine/archive/imagefilter.go`
- Create: `engine/archive/natsort.go`
- Test: `engine/archive/natsort_test.go`

- [ ] **Step 1: Write the failing natural-sort test**

```go
// engine/archive/natsort_test.go
package archive

import "testing"

func TestNaturalLess(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"page1.png", "page2.png", true},
		{"page2.png", "page10.png", true},
		{"page10.png", "page2.png", false},
		{"page02.png", "page10.png", true},
		{"a.png", "b.png", true},
		{"page1.png", "page1.png", false},
	}
	for _, c := range cases {
		got := naturalLess(c.a, c.b)
		if got != c.want {
			t.Errorf("naturalLess(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
```

- [ ] **Step 2: Run it to confirm it fails to compile (naturalLess doesn't exist yet)**

```bash
go test ./engine/archive/...
```

Expected: FAIL — `undefined: naturalLess`.

- [ ] **Step 3: Implement `archive.go`, `imagefilter.go`, `natsort.go`**

```go
// engine/archive/archive.go
package archive

// Page describes one image entry within an archive, in reading order.
type Page struct {
	Name string
	Size int64
}

// Archive provides read access to a comic archive's pages in natural
// reading order.
type Archive interface {
	// Pages returns all image page entries in natural sort order.
	Pages() []Page
	// PageBytes returns the decompressed bytes of the page at index i.
	PageBytes(i int) ([]byte, error)
	Close() error
}
```

```go
// engine/archive/imagefilter.go
package archive

import "strings"

func isImageName(name string) bool {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"),
		strings.HasSuffix(lower, ".png"), strings.HasSuffix(lower, ".webp"),
		strings.HasSuffix(lower, ".gif"):
		return true
	default:
		return false
	}
}
```

```go
// engine/archive/natsort.go
package archive

// naturalLess reports whether a should sort before b using natural
// (human-friendly) ordering: embedded digit runs compare numerically
// instead of lexicographically, so "page2.png" sorts before "page10.png".
func naturalLess(a, b string) bool {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		ca, cb := a[i], b[j]
		if isDigit(ca) && isDigit(cb) {
			iStart, jStart := i, j
			for i < len(a) && isDigit(a[i]) {
				i++
			}
			for j < len(b) && isDigit(b[j]) {
				j++
			}
			aNum := stripLeadingZeros(a[iStart:i])
			bNum := stripLeadingZeros(b[jStart:j])
			if len(aNum) != len(bNum) {
				return len(aNum) < len(bNum)
			}
			if aNum != bNum {
				return aNum < bNum
			}
			continue
		}
		if ca != cb {
			return ca < cb
		}
		i++
		j++
	}
	return len(a)-i < len(b)-j
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func stripLeadingZeros(s string) string {
	i := 0
	for i < len(s)-1 && s[i] == '0' {
		i++
	}
	return s[i:]
}
```

- [ ] **Step 4: Run the test again to confirm it passes**

```bash
go test ./engine/archive/... -run TestNaturalLess -v
```

Expected: PASS (all 6 cases).

- [ ] **Step 5: Commit**

```bash
git add engine/archive/archive.go engine/archive/imagefilter.go engine/archive/natsort.go engine/archive/natsort_test.go
git commit -m "Add archive package foundations: types, image filter, natural sort"
```

---

### Task 4: Zip archive backend (.cbz)

**Files:**
- Create: `engine/archive/zip.go`
- Test: `engine/archive/zip_test.go`

- [ ] **Step 1: Write the failing test**

```go
// engine/archive/zip_test.go
package archive

import "testing"

func TestOpenZip_NaturalOrderAndPageBytes(t *testing.T) {
	a, err := OpenZip("testdata/sample.cbz")
	if err != nil {
		t.Fatalf("OpenZip() error = %v", err)
	}
	defer a.Close()

	pages := a.Pages()
	wantNames := []string{"page1.png", "page2.png", "page3.png", "page10.png", "page20.png"}
	if len(pages) != len(wantNames) {
		t.Fatalf("got %d pages, want %d", len(pages), len(wantNames))
	}
	for i, want := range wantNames {
		if pages[i].Name != want {
			t.Errorf("pages[%d].Name = %q, want %q", i, pages[i].Name, want)
		}
	}

	data, err := a.PageBytes(0)
	if err != nil {
		t.Fatalf("PageBytes(0) error = %v", err)
	}
	if len(data) != 80 {
		t.Errorf("PageBytes(0) length = %d, want 80", len(data))
	}
}

func TestOpenZip_CorruptArchive(t *testing.T) {
	if _, err := OpenZip("testdata/corrupt.cbz"); err == nil {
		t.Fatal("OpenZip() on corrupt file should return an error")
	}
}
```

- [ ] **Step 2: Run to confirm it fails (OpenZip doesn't exist)**

```bash
go test ./engine/archive/... -run TestOpenZip -v
```

Expected: FAIL — `undefined: OpenZip`.

- [ ] **Step 3: Implement `zip.go`**

```go
// engine/archive/zip.go
package archive

import (
	"archive/zip"
	"fmt"
	"io"
	"sort"
)

type zipArchive struct {
	r     *zip.ReadCloser
	pages []Page
	files []*zip.File
}

// OpenZip opens a .cbz (zip) archive at path.
func OpenZip(path string) (Archive, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open cbz: %w", err)
	}
	var files []*zip.File
	for _, f := range r.File {
		if !isImageName(f.Name) {
			continue
		}
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool {
		return naturalLess(files[i].Name, files[j].Name)
	})
	pages := make([]Page, len(files))
	for i, f := range files {
		pages[i] = Page{Name: f.Name, Size: int64(f.UncompressedSize64)}
	}
	return &zipArchive{r: r, pages: pages, files: files}, nil
}

func (z *zipArchive) Pages() []Page { return z.pages }

func (z *zipArchive) PageBytes(i int) ([]byte, error) {
	if i < 0 || i >= len(z.files) {
		return nil, fmt.Errorf("page index %d out of range", i)
	}
	rc, err := z.files[i].Open()
	if err != nil {
		return nil, fmt.Errorf("open page %d: %w", i, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("read page %d: %w", i, err)
	}
	return data, nil
}

func (z *zipArchive) Close() error { return z.r.Close() }
```

- [ ] **Step 4: Run tests to confirm they pass**

```bash
go test ./engine/archive/... -run TestOpenZip -v
```

Expected: PASS (both tests).

- [ ] **Step 5: Commit**

```bash
git add engine/archive/zip.go engine/archive/zip_test.go
git commit -m "Add CBZ (zip) archive backend"
```

---

### Task 5: Rar archive backend (.cbr)

**Files:**
- Create: `engine/archive/rar.go`
- Test: `engine/archive/rar_test.go`

- [ ] **Step 1: Add the RAR dependency**

```bash
go get github.com/nwaples/rardecode/v2@v2.3.0
```

Expected: updates `go.mod`/`go.sum`. This pins the exact version confirmed during planning to decode a WinRAR-5.61-generated archive correctly, including RAR5. (A newer patch/minor version is likely fine too — this pin is about reproducing what was actually verified, not a hard ceiling.) This may trigger an automatic Go toolchain download (confirmed to happen and succeed during planning) — that's expected, not an error.

- [ ] **Step 2: Write the failing test**

```go
// engine/archive/rar_test.go
package archive

import "testing"

func TestOpenRar_NaturalOrderAndPageBytes(t *testing.T) {
	a, err := OpenRar("testdata/sample.cbr")
	if err != nil {
		t.Fatalf("OpenRar() error = %v", err)
	}
	defer a.Close()

	pages := a.Pages()
	wantNames := []string{"page1.png", "page2.png", "page3.png", "page10.png", "page20.png"}
	if len(pages) != len(wantNames) {
		t.Fatalf("got %d pages, want %d", len(pages), len(wantNames))
	}
	for i, want := range wantNames {
		if pages[i].Name != want {
			t.Errorf("pages[%d].Name = %q, want %q", i, pages[i].Name, want)
		}
	}

	data, err := a.PageBytes(2)
	if err != nil {
		t.Fatalf("PageBytes(2) error = %v", err)
	}
	if len(data) != 81 {
		t.Errorf("PageBytes(2) length = %d, want 81", len(data))
	}
}

func TestOpenRar_CorruptArchive(t *testing.T) {
	if _, err := OpenRar("testdata/corrupt.cbr"); err == nil {
		t.Fatal("OpenRar() on corrupt file should return an error")
	}
}
```

- [ ] **Step 3: Run to confirm it fails (OpenRar doesn't exist)**

```bash
go test ./engine/archive/... -run TestOpenRar -v
```

Expected: FAIL — `undefined: OpenRar`.

- [ ] **Step 4: Implement `rar.go`**

Known limitation, noted deliberately rather than silently: RAR archives don't support true random access. `PageBytes` re-opens and re-scans the archive from the start to reach the requested entry. For solid-compressed RAR archives this could be slow on very large page counts, since solid compression requires decoding sequentially from the start to reconstruct the shared dictionary. This is accepted as a v1 simplification — most comic archive tools don't use solid compression for CBR specifically (it defeats random page access), so this is expected to be fine in practice; revisit only if profiling against real large libraries shows it's actually a bottleneck.

```go
// engine/archive/rar.go
package archive

import (
	"fmt"
	"io"
	"sort"

	"github.com/nwaples/rardecode/v2"
)

type rarPageEntry struct {
	name string
	size int64
}

type rarArchive struct {
	path    string
	entries []rarPageEntry
}

// OpenRar opens a .cbr (rar) archive at path.
func OpenRar(path string) (Archive, error) {
	r, err := rardecode.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open cbr: %w", err)
	}
	defer r.Close()

	var entries []rarPageEntry
	for {
		hdr, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read cbr index: %w", err)
		}
		if hdr.IsDir || !isImageName(hdr.Name) {
			continue
		}
		entries = append(entries, rarPageEntry{name: hdr.Name, size: hdr.UnPackedSize})
	}
	sort.Slice(entries, func(i, j int) bool {
		return naturalLess(entries[i].name, entries[j].name)
	})
	return &rarArchive{path: path, entries: entries}, nil
}

func (a *rarArchive) Pages() []Page {
	pages := make([]Page, len(a.entries))
	for i, e := range a.entries {
		pages[i] = Page{Name: e.name, Size: e.size}
	}
	return pages
}

func (a *rarArchive) PageBytes(i int) ([]byte, error) {
	if i < 0 || i >= len(a.entries) {
		return nil, fmt.Errorf("page index %d out of range", i)
	}
	target := a.entries[i].name
	r, err := rardecode.OpenReader(a.path)
	if err != nil {
		return nil, fmt.Errorf("reopen cbr: %w", err)
	}
	defer r.Close()
	for {
		hdr, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("scan cbr: %w", err)
		}
		if hdr.Name != target {
			continue
		}
		data, err := io.ReadAll(r)
		if err != nil {
			return nil, fmt.Errorf("read page %q: %w", target, err)
		}
		return data, nil
	}
	return nil, fmt.Errorf("page %q not found", target)
}

func (a *rarArchive) Close() error { return nil }
```

- [ ] **Step 5: Run tests to confirm they pass**

```bash
go test ./engine/archive/... -run TestOpenRar -v
```

Expected: PASS (both tests).

- [ ] **Step 6: Run the full archive package suite**

```bash
go test ./engine/archive/... -v
```

Expected: all tests PASS (natural sort, zip x2, rar x2).

- [ ] **Step 7: Commit**

```bash
go mod tidy
git add engine/archive/rar.go engine/archive/rar_test.go go.mod go.sum
git commit -m "Add CBR (rar) archive backend"
```

---

### Task 6: YACReader library reader

**Files:**
- Create: `engine/yacreader/db.go`
- Create: `engine/yacreader/schema.go`
- Create: `engine/yacreader/query.go`
- Test: `engine/yacreader/query_test.go`

This package reads `library.ydb` read-only. `schema.go` holds a trimmed-down fixture schema (only the columns this package actually queries) confirmed to match the real database's `CREATE TABLE` statements — verified directly against the real file during planning.

- [ ] **Step 1: Add the SQLite dependency**

```bash
go get modernc.org/sqlite@v1.55.0
```

Expected: updates `go.mod`/`go.sum`. This pins the exact version confirmed during planning to open the real `library.ydb` read-only and support the multi-statement `Exec` calls used in the tests below. (A newer patch/minor version is likely fine too — this pin is about reproducing what was actually verified, not a hard ceiling.)

- [ ] **Step 2: Write the failing test**

```go
// engine/yacreader/query_test.go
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
		INSERT INTO folder (id, parentId, name, path) VALUES (2, 1, 'Saga', '/Saga');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read, hasBeenOpened)
			VALUES (1, 'Saga 1', 22, 'hash-saga-1', 5, 0, 1);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path)
			VALUES (1, 2, 1, 'Saga 01.cbz', '/Saga/Saga 01.cbz');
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
	if len(folders) != 2 {
		t.Fatalf("got %d folders, want 2", len(folders))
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

func TestYacToZeroBasedPage(t *testing.T) {
	cases := []struct {
		raw  int
		want int
	}{
		{1, 0},  // first page viewed -> index 0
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

func TestCoverPath(t *testing.T) {
	got := CoverPath(`F:\Comics\Image\.yacreaderlibrary`, "abc123")
	want := filepath.Join(`F:\Comics\Image\.yacreaderlibrary`, "covers", "abc123.jpg")
	if got != want {
		t.Errorf("CoverPath() = %q, want %q", got, want)
	}
}
```

- [ ] **Step 3: Run to confirm it fails to compile**

```bash
go test ./engine/yacreader/... -v
```

Expected: FAIL — `DB`, `schemaSQL`, `FolderTree`, `ComicsInFolder`, `FindComicByPath` undefined.

- [ ] **Step 4: Implement `schema.go`**

```go
// engine/yacreader/schema.go
package yacreader

// schemaSQL is a trimmed-down subset of library.ydb's real schema,
// limited to the tables/columns this package queries. Verified against
// the actual CREATE TABLE statements in a real library.ydb during
// planning; the real file has many additional columns we simply never
// select.
const schemaSQL = `
CREATE TABLE comic_info (
	id INTEGER PRIMARY KEY,
	title TEXT,
	numPages INTEGER,
	hash TEXT UNIQUE NOT NULL,
	currentPage INTEGER DEFAULT 1,
	read BOOLEAN DEFAULT 0,
	hasBeenOpened BOOLEAN DEFAULT 0
);
CREATE TABLE folder (
	id INTEGER PRIMARY KEY,
	parentId INTEGER NOT NULL,
	name TEXT NOT NULL,
	path TEXT NOT NULL,
	FOREIGN KEY(parentId) REFERENCES folder(id)
);
CREATE TABLE comic (
	id INTEGER PRIMARY KEY,
	parentId INTEGER NOT NULL,
	comicInfoId INTEGER NOT NULL,
	fileName TEXT NOT NULL,
	path TEXT,
	FOREIGN KEY(parentId) REFERENCES folder(id),
	FOREIGN KEY(comicInfoId) REFERENCES comic_info(id)
);
`
```

- [ ] **Step 5: Implement `db.go`**

```go
// engine/yacreader/db.go
package yacreader

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// DB provides read-only access to a YACReaderLibrary library.ydb file.
type DB struct {
	sql *sql.DB
}

// Open opens the library.ydb file at path in read-only mode. A
// busy_timeout is set on the DSN so it's applied to every physical
// connection database/sql's pool ever opens (not just the first one it
// happens to hand back) -- brief lock contention with YACReaderLibrary
// (which may be mid-rescan) then resolves via SQLite's internal retry
// instead of failing immediately.
func Open(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)", path))
	if err != nil {
		return nil, fmt.Errorf("open library.ydb %q: %w", path, err)
	}
	// Eager connectivity/pragma check -- sql.Open is lazy, so without this
	// a missing/unopenable file wouldn't surface until the first real query.
	var busyTimeout int
	if err := sqlDB.QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("open library.ydb %q: %w", path, err)
	}
	return &DB{sql: sqlDB}, nil
}

func (db *DB) Close() error { return db.sql.Close() }
```

- [ ] **Step 6: Implement `query.go`**

```go
// engine/yacreader/query.go
package yacreader

import (
	"database/sql"
	"fmt"
	"path/filepath"
)

type Folder struct {
	ID       int64
	ParentID int64
	Name     string
	Path     string
}

type Comic struct {
	ID       int64
	FolderID int64
	FileName string
	Path     string
	Hash     string
	Title    string
	NumPages int
	// CurrentPage is 0-based (an index into a Session's pages), already
	// converted from YACReaderLibrary's on-disk column, which is
	// 1-based. Confirmed against YACReader's own source: it writes
	// `comic.info.currentPage = render->getIndex() + 1` (viewer.cpp) and
	// reads it back via `_firstPage = comic.info.currentPage - 1`
	// (common/comic.cpp) — a fully-read comic has currentPage == numPages,
	// which is only possible if it counts 1..numPages, not 0..numPages-1.
	CurrentPage   int
	Read          bool
	HasBeenOpened bool
}

// yacToZeroBasedPage converts YACReaderLibrary's 1-based currentPage
// column to a 0-based page index, clamping defensively at 0 (the
// column should never be non-positive in practice, per its DEFAULT 1).
func yacToZeroBasedPage(yacCurrentPage int) int {
	if yacCurrentPage <= 0 {
		return 0
	}
	return yacCurrentPage - 1
}

// FolderTree returns every folder in the library, including the root.
func (db *DB) FolderTree() ([]Folder, error) {
	rows, err := db.sql.Query(`SELECT id, parentId, name, path FROM folder`)
	if err != nil {
		return nil, fmt.Errorf("query folders: %w", err)
	}
	defer rows.Close()

	var folders []Folder
	for rows.Next() {
		var f Folder
		if err := rows.Scan(&f.ID, &f.ParentID, &f.Name, &f.Path); err != nil {
			return nil, fmt.Errorf("scan folder: %w", err)
		}
		folders = append(folders, f)
	}
	return folders, rows.Err()
}

// ComicsInFolder returns every comic directly inside the given folder.
func (db *DB) ComicsInFolder(folderID int64) ([]Comic, error) {
	rows, err := db.sql.Query(`
		SELECT c.id, c.parentId, c.fileName, c.path, ci.hash, ci.title,
		       ci.numPages, ci.currentPage, ci.read, ci.hasBeenOpened
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		WHERE c.parentId = ?`, folderID)
	if err != nil {
		return nil, fmt.Errorf("query comics: %w", err)
	}
	defer rows.Close()

	var comics []Comic
	for rows.Next() {
		var c Comic
		var title sql.NullString
		var numPages sql.NullInt64
		var rawCurrentPage int
		if err := rows.Scan(&c.ID, &c.FolderID, &c.FileName, &c.Path, &c.Hash,
			&title, &numPages, &rawCurrentPage, &c.Read, &c.HasBeenOpened); err != nil {
			return nil, fmt.Errorf("scan comic: %w", err)
		}
		if title.Valid {
			c.Title = title.String
		}
		if numPages.Valid {
			c.NumPages = int(numPages.Int64)
		}
		c.CurrentPage = yacToZeroBasedPage(rawCurrentPage)
		comics = append(comics, c)
	}
	return comics, rows.Err()
}

// CoverPath returns the expected path to a comic's pre-generated cover
// thumbnail. Callers should check the file actually exists (a rescan
// may not have generated one yet) before using it.
func CoverPath(libraryDir, hash string) string {
	return filepath.Join(libraryDir, "covers", hash+".jpg")
}

// FindComicByPath looks up a single comic by its library-relative path
// (the `comic.path` column, e.g. "/Saga/Saga 01.cbz" — not an absolute
// filesystem path). Used to seed a comic.Session with YACReaderLibrary's
// existing hash/currentPage/read before this app's Progress Store takes
// over. ok is false if no comic has that path.
func (db *DB) FindComicByPath(path string) (c Comic, ok bool, err error) {
	row := db.sql.QueryRow(`
		SELECT c.id, c.parentId, c.fileName, c.path, ci.hash, ci.title,
		       ci.numPages, ci.currentPage, ci.read, ci.hasBeenOpened
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		WHERE c.path = ?`, path)
	var title sql.NullString
	var numPages sql.NullInt64
	var rawCurrentPage int
	err = row.Scan(&c.ID, &c.FolderID, &c.FileName, &c.Path, &c.Hash,
		&title, &numPages, &rawCurrentPage, &c.Read, &c.HasBeenOpened)
	if err == sql.ErrNoRows {
		return Comic{}, false, nil
	}
	if err != nil {
		return Comic{}, false, fmt.Errorf("find comic by path %q: %w", path, err)
	}
	if title.Valid {
		c.Title = title.String
	}
	if numPages.Valid {
		c.NumPages = int(numPages.Int64)
	}
	c.CurrentPage = yacToZeroBasedPage(rawCurrentPage)
	return c, true, nil
}
```

- [ ] **Step 7: Run tests to confirm they pass**

```bash
go test ./engine/yacreader/... -v
```

Expected: PASS (`TestFolderTree`, `TestComicsInFolder`, `TestFindComicByPath`, `TestYacToZeroBasedPage`, `TestCoverPath`).

- [ ] **Step 8: Manually verify against the real library.ydb (not an automated test — a sanity check)**

```bash
cat > ./tmp_verify.go <<'EOF'
package main

import (
	"fmt"
	"longbox-reader/engine/yacreader"
)

func main() {
	db, err := yacreader.Open(`F:\Comics\Image\.yacreaderlibrary\library.ydb`)
	if err != nil {
		panic(err)
	}
	defer db.Close()
	folders, err := db.FolderTree()
	if err != nil {
		panic(err)
	}
	fmt.Println("folders:", len(folders))
}
EOF
go run ./tmp_verify.go
rm ./tmp_verify.go
```

(Uses a project-relative path rather than a leading `/`, which in Git Bash on Windows would otherwise resolve relative to the Git installation root instead of the current directory.)

Expected: `folders: 13` (matches the real library inspected during planning). Adjust the path if the real library lives elsewhere on the machine running this step.

- [ ] **Step 9: Commit**

```bash
go mod tidy
git add engine/yacreader/ go.mod go.sum
git commit -m "Add read-only YACReaderLibrary (library.ydb) reader"
```

---

### Task 7: Progress Store

**Files:**
- Create: `engine/progress/store.go`
- Test: `engine/progress/store_test.go`

This is the app-owned store: `currentPage`, read/unread, `lastOpened`, keyed by comic hash. `ImportIfMissing` seeds from YACReaderLibrary's existing state exactly once per comic; after that, this store is authoritative.

- [ ] **Step 1: Write the failing tests**

```go
// engine/progress/store_test.go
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
```

- [ ] **Step 2: Run to confirm it fails to compile**

```bash
go test ./engine/progress/... -v
```

Expected: FAIL — `Store`, `Open` undefined.

- [ ] **Step 3: Implement `store.go`**

```go
// engine/progress/store.go
package progress

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// Store is the app-owned record of reading progress, keyed by each
// comic's content hash so it survives YACReaderLibrary rescans.
type Store struct {
	sql *sql.DB
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS progress (
	hash         TEXT PRIMARY KEY,
	current_page INTEGER NOT NULL DEFAULT 0,
	read         INTEGER NOT NULL DEFAULT 0,
	last_opened  INTEGER
);`

// Open opens (creating if needed) the progress store at path, in WAL
// mode so a hard crash mid-write can't corrupt it.
func Open(path string) (*Store, error) {
	sqlDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s", path))
	if err != nil {
		return nil, fmt.Errorf("open progress store: %w", err)
	}
	var mode string
	if err := sqlDB.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("set WAL mode: %w", err)
	}
	if mode != "wal" {
		sqlDB.Close()
		return nil, fmt.Errorf("WAL mode not supported on this filesystem (got journal_mode=%q)", mode)
	}
	// SQLite allows only one writer at a time; pin the pool to a single
	// connection so database/sql serializes concurrent access instead of
	// racing goroutines into immediate SQLITE_BUSY errors.
	sqlDB.SetMaxOpenConns(1)
	if _, err := sqlDB.Exec(schemaSQL); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("create schema: %w", err)
	}
	return &Store{sql: sqlDB}, nil
}

func (s *Store) Close() error { return s.sql.Close() }

// Record is one comic's saved reading progress.
type Record struct {
	Hash        string
	CurrentPage int
	Read        bool
	LastOpened  int64
}

// Get returns the saved record for hash, or ok=false if none exists yet.
func (s *Store) Get(hash string) (rec Record, ok bool, err error) {
	row := s.sql.QueryRow(`SELECT hash, current_page, read, last_opened FROM progress WHERE hash = ?`, hash)
	var lastOpened sql.NullInt64
	err = row.Scan(&rec.Hash, &rec.CurrentPage, &rec.Read, &lastOpened)
	if err == sql.ErrNoRows {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, fmt.Errorf("get progress for %q: %w", hash, err)
	}
	rec.LastOpened = lastOpened.Int64
	return rec, true, nil
}

// ImportIfMissing seeds a record from YACReaderLibrary's existing state,
// but only if this app has never recorded progress for this hash
// before. After this call, the app owns this comic's progress going
// forward.
func (s *Store) ImportIfMissing(hash string, currentPage int, read bool) error {
	_, err := s.sql.Exec(`
		INSERT INTO progress (hash, current_page, read, last_opened)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(hash) DO NOTHING`,
		hash, currentPage, read, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("import progress for %q: %w", hash, err)
	}
	return nil
}

// SetCurrentPage records the page the user is currently on.
func (s *Store) SetCurrentPage(hash string, page int) error {
	_, err := s.sql.Exec(`
		INSERT INTO progress (hash, current_page, read, last_opened)
		VALUES (?, ?, 0, ?)
		ON CONFLICT(hash) DO UPDATE SET current_page = excluded.current_page, last_opened = excluded.last_opened`,
		hash, page, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("set current page for %q: %w", hash, err)
	}
	return nil
}

// SetRead marks a comic read or unread, overriding any automatic state.
func (s *Store) SetRead(hash string, read bool) error {
	_, err := s.sql.Exec(`
		INSERT INTO progress (hash, current_page, read, last_opened)
		VALUES (?, 0, ?, ?)
		ON CONFLICT(hash) DO UPDATE SET read = excluded.read, last_opened = excluded.last_opened`,
		hash, read, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("set read for %q: %w", hash, err)
	}
	return nil
}
```

- [ ] **Step 4: Run tests to confirm they pass**

```bash
go test ./engine/progress/... -v
```

Expected: PASS (`TestImportIfMissing_SeedsOnlyOnce`, `TestSetRead_ManualOverride`).

- [ ] **Step 5: Commit**

```bash
git add engine/progress/
git commit -m "Add app-owned reading progress store"
```

---

### Task 8: LRU cache

**Files:**
- Create: `engine/cache/lru.go`
- Test: `engine/cache/lru_test.go`

Capacity should cover lookahead + lookbehind + the current page (sized by the caller — see Task 10) so ordinary LRU touch-on-access semantics keep recently-seen pages warm, with no separate "retain last N" logic needed.

- [ ] **Step 1: Write the failing tests**

```go
// engine/cache/lru_test.go
package cache

import "testing"

func TestLRU_EvictsOldest(t *testing.T) {
	c := NewLRU(2)
	c.Put(1, []byte("a"))
	c.Put(2, []byte("b"))
	c.Put(3, []byte("c")) // should evict page 1

	if _, ok := c.Get(1); ok {
		t.Error("page 1 should have been evicted")
	}
	if data, ok := c.Get(2); !ok || string(data) != "b" {
		t.Errorf("page 2 = %q, %v; want \"b\", true", data, ok)
	}
	if data, ok := c.Get(3); !ok || string(data) != "c" {
		t.Errorf("page 3 = %q, %v; want \"c\", true", data, ok)
	}
}

func TestLRU_GetRefreshesRecency(t *testing.T) {
	c := NewLRU(2)
	c.Put(1, []byte("a"))
	c.Put(2, []byte("b"))
	c.Get(1)              // touch page 1, making page 2 the oldest
	c.Put(3, []byte("c")) // should evict page 2, not page 1

	if _, ok := c.Get(2); ok {
		t.Error("page 2 should have been evicted")
	}
	if _, ok := c.Get(1); !ok {
		t.Error("page 1 should still be cached (recently touched)")
	}
}
```

- [ ] **Step 2: Run to confirm it fails to compile**

```bash
go test ./engine/cache/... -run TestLRU -v
```

Expected: FAIL — `NewLRU` undefined.

- [ ] **Step 3: Implement `lru.go`**

```go
// engine/cache/lru.go
package cache

import (
	"container/list"
	"sync"
)

// LRU is a fixed-capacity, concurrency-safe cache of decoded page
// bytes keyed by page index. Every Get/Put marks the entry as
// most-recently-used.
type LRU struct {
	mu       sync.Mutex
	capacity int
	ll       *list.List
	items    map[int]*list.Element
}

type entry struct {
	page int
	data []byte
}

func NewLRU(capacity int) *LRU {
	return &LRU{
		capacity: capacity,
		ll:       list.New(),
		items:    make(map[int]*list.Element),
	}
}

func (c *LRU) Get(page int) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[page]
	if !ok {
		return nil, false
	}
	c.ll.MoveToFront(el)
	return el.Value.(*entry).data, true
}

func (c *LRU) Put(page int, data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[page]; ok {
		c.ll.MoveToFront(el)
		el.Value.(*entry).data = data
		return
	}
	el := c.ll.PushFront(&entry{page: page, data: data})
	c.items[page] = el
	if c.ll.Len() > c.capacity {
		oldest := c.ll.Back()
		if oldest != nil {
			c.ll.Remove(oldest)
			delete(c.items, oldest.Value.(*entry).page)
		}
	}
}
```

- [ ] **Step 4: Run tests to confirm they pass**

```bash
go test ./engine/cache/... -run TestLRU -v
```

Expected: PASS (both tests).

- [ ] **Step 5: Commit**

```bash
git add engine/cache/lru.go engine/cache/lru_test.go
git commit -m "Add concurrency-safe LRU page cache"
```

---

### Task 9: Prefetch pool

**Files:**
- Create: `engine/cache/prefetch.go`
- Test: `engine/cache/prefetch_test.go`

- [ ] **Step 1: Write the failing test**

```go
// engine/cache/prefetch_test.go
package cache

import (
	"fmt"
	"testing"
	"time"
)

type fakeDecoder struct {
	pages [][]byte
}

func (f *fakeDecoder) PageCount() int { return len(f.pages) }
func (f *fakeDecoder) PageBytes(i int) ([]byte, error) {
	if i < 0 || i >= len(f.pages) {
		return nil, fmt.Errorf("out of range")
	}
	return f.pages[i], nil
}

func TestPrefetcher_Ahead_PopulatesCache(t *testing.T) {
	decoder := &fakeDecoder{pages: [][]byte{[]byte("p0"), []byte("p1"), []byte("p2")}}
	c := NewLRU(10)
	p := NewPrefetcher(decoder, c, 2)

	p.Ahead([]int{1, 2})

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, ok1 := c.Get(1)
		_, ok2 := c.Get(2)
		if ok1 && ok2 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("prefetched pages did not appear in cache within timeout")
}
```

- [ ] **Step 2: Run to confirm it fails to compile**

```bash
go test ./engine/cache/... -run TestPrefetcher -v
```

Expected: FAIL — `NewPrefetcher` undefined.

- [ ] **Step 3: Implement `prefetch.go`**

```go
// engine/cache/prefetch.go
package cache

import "sync"

// PageDecoder decodes the raw bytes of a single page. Implementations
// wrap an archive.Archive.
type PageDecoder interface {
	PageCount() int
	PageBytes(i int) ([]byte, error)
}

// Prefetcher decodes pages ahead of the current reading position into
// an LRU cache using a small worker pool, so page turns hit a warm
// cache instead of blocking on decode. The worker pool is enforced by
// a semaphore shared across all calls to Ahead for the lifetime of the
// Prefetcher, so concurrent decodes stay capped at workers regardless
// of how many times Ahead is called or how quickly.
type Prefetcher struct {
	decoder PageDecoder
	cache   *LRU
	workers int
	sem     chan struct{}

	mu      sync.Mutex
	pending map[int]bool
}

// NewPrefetcher creates a Prefetcher backed by decoder and cache, with
// up to workers concurrent decodes in flight at once. workers is
// clamped to a minimum of 1: a value less than 1 would otherwise
// either block forever on first use (0, an unbuffered semaphore) or
// panic (negative, an invalid channel buffer size).
func NewPrefetcher(decoder PageDecoder, cache *LRU, workers int) *Prefetcher {
	if workers < 1 {
		workers = 1
	}
	return &Prefetcher{
		decoder: decoder,
		cache:   cache,
		workers: workers,
		sem:     make(chan struct{}, workers),
		pending: make(map[int]bool),
	}
}

// Ahead kicks off background decoding of the given page indices that
// aren't already cached or already in flight, and returns immediately;
// results land in the cache asynchronously.
func (p *Prefetcher) Ahead(pages []int) {
	go func() {
		var wg sync.WaitGroup
		for _, i := range pages {
			if i < 0 || i >= p.decoder.PageCount() {
				continue
			}
			if _, ok := p.cache.Get(i); ok {
				continue
			}
			p.mu.Lock()
			if p.pending[i] {
				p.mu.Unlock()
				continue
			}
			p.pending[i] = true
			p.mu.Unlock()

			wg.Add(1)
			p.sem <- struct{}{}
			go func(page int) {
				defer wg.Done()
				defer func() { <-p.sem }()
				data, err := p.decoder.PageBytes(page)
				if err != nil {
					p.mu.Lock()
					delete(p.pending, page)
					p.mu.Unlock()
					return // decode errors surface again on-demand at read time
				}
				p.cache.Put(page, data)
				p.mu.Lock()
				delete(p.pending, page)
				p.mu.Unlock()
			}(i)
		}
		wg.Wait()
	}()
}
```

- [ ] **Step 4: Run tests to confirm they pass**

```bash
go test ./engine/cache/... -v
```

Expected: PASS (all cache package tests).

- [ ] **Step 5: Commit**

```bash
git add engine/cache/prefetch.go engine/cache/prefetch_test.go
git commit -m "Add background prefetch pool"
```

---

### Task 10: Comic Session façade

**Files:**
- Create: `engine/comic/session.go`
- Test: `engine/comic/session_test.go`

This is the Engine's public API surface: the only thing a future UI (or a future HTTP server, per the spec's extensibility design) calls. Plain methods taking/returning simple data, no shared mutable state exposed.

- [ ] **Step 1: Write the failing test**

```go
// engine/comic/session_test.go
package comic

import (
	"path/filepath"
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
```

- [ ] **Step 2: Run to confirm it fails to compile**

```bash
go test ./engine/comic/... -v
```

Expected: FAIL — `Open` undefined.

- [ ] **Step 3: Implement `session.go`**

```go
// engine/comic/session.go
package comic

import (
	"fmt"
	"path/filepath"
	"strings"

	"longbox-reader/engine/archive"
	"longbox-reader/engine/cache"
	"longbox-reader/engine/progress"
)

const (
	lookahead  = 3
	lookbehind = 2
)

// Session represents one open comic: its pages, current position, and
// the prefetch cache backing fast navigation. Session methods are not
// safe for concurrent use — call them from a single goroutine (e.g. a
// UI's event/main thread).
type Session struct {
	hash     string
	arc      archive.Archive
	progress *progress.Store
	cache    *cache.LRU
	prefetch *cache.Prefetcher
	current  int
}

// Open opens the comic archive at path (identified by hash, the same
// content hash YACReaderLibrary computes). If this app has never seen
// this hash before, yacCurrentPage/yacRead seed the initial progress;
// after that, the app's own Progress Store is authoritative and this
// seed is ignored on subsequent opens. This is what fulfills the spec's
// "on first encounter, import YACReader's existing currentPage/read"
// requirement. yacCurrentPage must already be 0-based — callers get
// this from yacreader.Comic.CurrentPage, which has already converted it
// from YACReaderLibrary's 1-based on-disk column; do not pass the raw
// library.ydb value directly.
func Open(path, hash string, yacCurrentPage int, yacRead bool, store *progress.Store) (*Session, error) {
	if err := store.ImportIfMissing(hash, yacCurrentPage, yacRead); err != nil {
		return nil, fmt.Errorf("import progress for %q: %w", hash, err)
	}

	arc, err := openArchive(path)
	if err != nil {
		return nil, err
	}

	current := 0
	rec, ok, err := store.Get(hash)
	if err != nil {
		return nil, fmt.Errorf("get progress for %q: %w", hash, err)
	}
	if ok {
		current = rec.CurrentPage
	}
	if current < 0 || current >= len(arc.Pages()) {
		current = 0
	}

	c := cache.NewLRU(lookahead + lookbehind + 1)
	pf := cache.NewPrefetcher(pageDecoder{arc}, c, 2)

	s := &Session{hash: hash, arc: arc, progress: store, cache: c, prefetch: pf, current: current}
	s.prefetchAround(current)
	return s, nil
}

func openArchive(path string) (archive.Archive, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cbz":
		return archive.OpenZip(path)
	case ".cbr":
		return archive.OpenRar(path)
	default:
		return nil, fmt.Errorf("unsupported comic archive type: %s", path)
	}
}

type pageDecoder struct{ arc archive.Archive }

func (d pageDecoder) PageCount() int                  { return len(d.arc.Pages()) }
func (d pageDecoder) PageBytes(i int) ([]byte, error) { return d.arc.PageBytes(i) }

func (s *Session) PageCount() int   { return len(s.arc.Pages()) }
func (s *Session) CurrentPage() int { return s.current }

// CurrentPageImage returns the decoded bytes of the current page,
// serving from cache when available.
func (s *Session) CurrentPageImage() ([]byte, error) {
	return s.pageImage(s.current)
}

func (s *Session) pageImage(i int) ([]byte, error) {
	if data, ok := s.cache.Get(i); ok {
		return data, nil
	}
	data, err := s.arc.PageBytes(i)
	if err != nil {
		return nil, err
	}
	s.cache.Put(i, data)
	return data, nil
}

func (s *Session) prefetchAround(i int) {
	var pages []int
	for p := i + 1; p <= i+lookahead; p++ {
		pages = append(pages, p)
	}
	s.prefetch.Ahead(pages)
}

// SetCurrentPage moves to page i, returning its decoded bytes. Reaching
// the last page automatically marks the comic read. s.current never
// advances ahead of what's durably persisted in the Progress Store: it
// is only updated after the page has decoded successfully AND the
// current-page write has been committed. If marking the comic read (only
// attempted on the last page) fails, that's a best-effort step reported
// via the returned error, but the already-successfully-decoded page data
// is still returned rather than discarded.
func (s *Session) SetCurrentPage(i int) ([]byte, error) {
	if i < 0 || i >= s.PageCount() {
		return nil, fmt.Errorf("page index %d out of range (0-%d)", i, s.PageCount()-1)
	}
	data, err := s.pageImage(i)
	if err != nil {
		return nil, err
	}
	if err := s.progress.SetCurrentPage(s.hash, i); err != nil {
		return nil, fmt.Errorf("persist current page %d: %w", i, err)
	}
	s.current = i
	if i == s.PageCount()-1 {
		if err := s.progress.SetRead(s.hash, true); err != nil {
			s.prefetchAround(i)
			return data, fmt.Errorf("mark comic read: %w", err)
		}
	}
	s.prefetchAround(i)
	return data, nil
}

func (s *Session) NextPage() ([]byte, error) { return s.SetCurrentPage(s.current + 1) }
func (s *Session) PrevPage() ([]byte, error) { return s.SetCurrentPage(s.current - 1) }

// MarkRead/MarkUnread let the user override read status regardless of
// current page position.
func (s *Session) MarkRead() error   { return s.progress.SetRead(s.hash, true) }
func (s *Session) MarkUnread() error { return s.progress.SetRead(s.hash, false) }

// Close closes the underlying archive. Known limitation, accepted for
// v1 (like the RAR solid-compression note above): in-flight prefetch
// goroutines from Prefetcher.Ahead aren't cancelled or waited on here,
// so a decode already in progress may still touch the archive briefly
// after Close returns. Low real risk (Go's I/O surfaces this as an
// error rather than corrupting anything, and prefetch errors are
// silently dropped), so this is left as-is unless real usage shows
// otherwise.
func (s *Session) Close() error { return s.arc.Close() }
```

- [ ] **Step 4: Run tests to confirm they pass**

```bash
go test ./engine/comic/... -v
```

Expected: PASS (`TestSession_NavigationAndAutoRead`, `TestSession_ImportsYACReaderProgressOnFirstOpen`).

- [ ] **Step 5: Commit**

```bash
git add engine/comic/
git commit -m "Add Comic Session facade tying archive, progress, and cache together"
```

---

### Task 11: CLI smoke-test harness

**Files:**
- Create: `cmd/enginecli/main.go`

This exercises the whole engine against real files with no GUI at all — the concrete proof this subsystem is "working, testable software on its own."

- [ ] **Step 1: Implement `main.go`**

```go
// cmd/enginecli/main.go
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"longbox-reader/engine/comic"
	"longbox-reader/engine/progress"
	"longbox-reader/engine/yacreader"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}
	switch os.Args[1] {
	case "list":
		runList(os.Args[2:])
	case "page":
		runPage(os.Args[2:])
	default:
		usage()
		os.Exit(1)
	}
}

func usage() {
	fmt.Println("usage:")
	fmt.Println("  enginecli list <path-to-library.ydb>")
	fmt.Println("  enginecli page <path-to-comic.cbz-or-cbr> <page-index> <output-file>")
	fmt.Println("  enginecli page --library <path-to-library.ydb> <library-relative-comic-path> <page-index> <output-file>")
	fmt.Println(`    (the relative path is the one 'list' prints, e.g. "/Saga/Saga 01.cbz")`)
}

func runList(args []string) {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	fs.Parse(args)
	if fs.NArg() < 1 {
		usage()
		os.Exit(1)
	}
	db, err := yacreader.Open(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	defer db.Close()

	folders, err := db.FolderTree()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	for _, f := range folders {
		comics, err := db.ComicsInFolder(f.ID)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error listing", f.Path, ":", err)
			continue
		}
		fmt.Printf("%s (%d comics)\n", f.Path, len(comics))
		for _, c := range comics {
			fmt.Printf("  %s -> %s [hash=%s pages=%d currentPage=%d read=%v]\n",
				c.FileName, c.Path, c.Hash, c.NumPages, c.CurrentPage, c.Read)
		}
	}
}

// runPage has two modes:
//   - a bare archive path: opens it directly, with no YACReader-sourced
//     progress to import (hash is a fixed placeholder).
//   - "--library <ydb> <relative-path>": looks the comic up in
//     library.ydb first, so its real hash/currentPage/read get passed to
//     comic.Open and exercised through Session.Open's ImportIfMissing
//     call — this is the mode that actually proves the YACReader ->
//     Progress Store import path works end-to-end.
func runPage(args []string) {
	fs := flag.NewFlagSet("page", flag.ExitOnError)
	library := fs.String("library", "", "path to library.ydb; look up hash/progress for the comic instead of using a placeholder")
	fs.Parse(args)
	if fs.NArg() < 3 {
		usage()
		os.Exit(1)
	}
	comicArg := fs.Arg(0)
	var pageIndex int
	fmt.Sscanf(fs.Arg(1), "%d", &pageIndex)
	outPath := fs.Arg(2)

	store, err := progress.Open(filepath.Join(os.TempDir(), "enginecli-progress.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	defer store.Close()

	comicPath := comicArg
	hash := "enginecli-no-library"
	var yacCurrentPage int
	var yacRead bool

	if *library != "" {
		db, err := yacreader.Open(*library)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		defer db.Close()

		c, ok, err := db.FindComicByPath(comicArg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		if !ok {
			fmt.Fprintf(os.Stderr, "no comic found with path %q (use the path 'list' prints after \"->\")\n", comicArg)
			os.Exit(1)
		}
		libraryRoot := filepath.Dir(filepath.Dir(*library)) // parent of the .yacreaderlibrary folder
		comicPath = filepath.Join(libraryRoot, c.Path)
		hash = c.Hash
		yacCurrentPage = c.CurrentPage
		yacRead = c.Read
	}

	sess, err := comic.Open(comicPath, hash, yacCurrentPage, yacRead, store)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	defer sess.Close()

	data, err := sess.SetCurrentPage(pageIndex)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(outPath, data, 0644); err != nil {
		fmt.Fprintln(os.Stderr, "error writing output:", err)
		os.Exit(1)
	}
	fmt.Printf("wrote page %d of %d to %s (%d bytes); hash=%s imported currentPage=%d read=%v\n",
		pageIndex, sess.PageCount(), outPath, len(data), hash, yacCurrentPage, yacRead)
}
```

- [ ] **Step 2: Build it**

```bash
go build -o bin/enginecli.exe ./cmd/enginecli
```

Expected: builds with no errors, produces `bin/enginecli.exe`.

- [ ] **Step 3: Smoke-test against the real library**

```bash
./bin/enginecli.exe list "F:\Comics\Image\.yacreaderlibrary\library.ydb"
```

Expected: prints the folder tree and comics with hashes/page counts/read state, each with its library-relative path after `->` — should match the 13 folders / 408 comics inspected during planning.

- [ ] **Step 4: Smoke-test page decoding directly against a real archive**

Pick any `.cbz` or `.cbr` absolute path from the library (e.g. joining the library root with a relative path from Step 3), then:

```bash
./bin/enginecli.exe page "<path-to-a-real-comic>" 0 out.png
```

Expected: `wrote page 0 of N to out.png (...); hash=enginecli-no-library imported currentPage=0 read=false`. Open `out.png` to visually confirm it's a real comic page.

- [ ] **Step 5: Smoke-test the `--library` path (proves the YACReader import wiring end-to-end)**

Pick a relative path printed by Step 3 (the part after `->`, e.g. `/Saga/Saga 01.cbz`):

```bash
./bin/enginecli.exe page --library "F:\Comics\Image\.yacreaderlibrary\library.ydb" "/Saga/Saga 01.cbz" 0 out2.png
```

Expected: `wrote page 0 of N to out2.png (...); hash=<real hash> imported currentPage=<real value> read=<real value>` — the hash and imported values should match what `list` printed for that same comic, confirming `comic.Open` -> `progress.Store.ImportIfMissing` is actually wired to real YACReaderLibrary data, not just covered by a unit test in isolation.

- [ ] **Step 6: Commit**

```bash
git add cmd/enginecli/main.go
git commit -m "Add enginecli smoke-test harness for manual end-to-end verification"
```

---

### Task 12: Full suite verification

**Files:** none (verification only)

- [ ] **Step 1: Run the entire test suite**

```bash
go vet ./...
go test ./... -v -race
```

Expected: `go vet` reports nothing; every test across `engine/archive`, `engine/yacreader`, `engine/progress`, `engine/cache`, `engine/comic` passes. `-race` matters specifically for `engine/cache` (worker-pool goroutines + shared LRU) and `engine/comic` (prefetch running concurrently with foreground reads) — this is the concurrency-heavy part of the design.

- [ ] **Step 2: Confirm the module builds cleanly end-to-end**

```bash
go build ./...
```

Expected: no errors.

- [ ] **Step 3: Final commit (only if any of the above required fixes)**

```bash
git add -A
git commit -m "Fix issues found in full-suite verification pass"
```

(Skip this step if nothing needed changing.)

---

## Non-goals (this plan)

- The Fyne UI — a separate plan, written after this one is implemented, against the actual `comic.Session` / `yacreader.DB` / `progress.Store` APIs that emerge here.
- Any HTTP server wrapper (per the spec, this stays additive/future work).
- Bookmarks (out of scope per the spec).
