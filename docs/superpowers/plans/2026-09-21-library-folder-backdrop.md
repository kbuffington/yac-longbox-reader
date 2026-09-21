# Library Folder Backdrop Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Dimmed, cached, full-size cover image (first child comic's page 0, top 30% cropped) behind the Library grid, one per folder.

**Architecture:** New Fyne-free `engine/backdrop.Store` (cache-hit decodes `<hash>.jpg`; miss renders page 0 → crop → ≤1500px → JPEG q50 → best-effort atomic write → decode the bytes). `yacreader.DB.ComicArchivePath` resolves a hash to its archive. `library.View` gains two layers (image + tint, between `bgRect` and `outerTheme`) driven by `showBackdrop` on every folder change.

**Tech Stack:** Go, Fyne v2.8.0 (`canvas.ImageFillCover`), `golang.org/x/image/draw`, stdlib `image/jpeg`, modernc SQLite.

**Spec:** `docs/superpowers/specs/2026-09-21-library-folder-backdrop-design.md`

---

## Ground rules (read first)

- **No commits without explicit user approval that turn** (project memory). No worktrees. A "Suggested commits" list is at the end; use it only if asked.
- **Dirty working tree:** the user has uncommitted edits in `internal/library/view.go`, `tree.go`, `view_test.go`, and an untracked `loadingdots.go`. Edit in place. Never `git checkout`/`stash`/`restore` those files. Anchor edits on the quoted code, not line numbers.
- **Use the repo scripts**, not bare `go` commands: `.\test-quiet.ps1 <pkgs> [-run X]` (filtered), `.\test.ps1 <pkgs> -v` (full output), `.\verify.ps1` / `.\verify.ps1 -Race`, `.\build-gui.ps1`. Temp logs go in `scratch\` (gitignored).
- Comments: tight Go doc comments, no "todo item N" references.
- After editing Go files run `gofmt -w <files>` before verifying.

### Clarifications vs. the spec (all consistent with its intent)

1. Tint is hidden together with the image when nothing is loaded (a visible white tint over the plain window would change the no-backdrop look).
2. White-mode tint uses `theme.Color(theme.ColorNameBackground)` (the actual active theme background) rather than a hard-coded white, so a dark OS theme with the "White" setting doesn't get a white slab under light text.
3. Cache dir helper lives in `internal/config` (`BackdropCacheDir()`, testable like `Path()`), not inline in `main.go`.
4. `View.backdrops` is a small unexported `backdropLoader` interface (test seam); `backdrop.go` holds the View-side logic to keep `view.go` from growing.
5. A load failure is remembered per session even if that request was already stale.

---

## File structure

| File | Change |
|---|---|
| `engine/yacreader/query.go` | add `DB.ComicArchivePath` |
| `engine/yacreader/query_test.go` | tests for it |
| `internal/enginestate/state.go` | add `State.ComicArchivePath` |
| `internal/enginestate/state_test.go` | test for it |
| `engine/backdrop/backdrop.go` | **new**: `render`, `Store`, `Load` |
| `engine/backdrop/backdrop_test.go` | **new** |
| `internal/config/config.go` | add `BackdropCacheDir()` |
| `internal/config/config_test.go` | test for it |
| `internal/library/backdrop.go` | **new**: interface, tint, layers, `showBackdrop` |
| `internal/library/backdrop_test.go` | **new** |
| `internal/library/view.go` | `Engine` iface method, `Options.BackdropCacheDir`, View fields, layer wiring, 2 `showBackdrop` calls, tint update in `SetBlackBackground` |
| `internal/library/view_test.go` | 2 fields on `fakeEngine` only |
| `cmd/longbox-reader/main.go` | pass `BackdropCacheDir` |
| `CLAUDE.md` | short section |

---

### Task 0: Baseline

**Files:** none

- [ ] **Step 1: Capture current verify state** (the tree is dirty and a recent commit notes pre-existing test breakage — know what's already red)

Run: `.\verify.ps1 *> scratch\verify-baseline.log; Get-Content scratch\verify-baseline.log -Tail 40`
Expected: note any pre-existing FAIL/vet/gofmt output. Anything listed here is not caused by this plan.

---

### Task 1: `yacreader.DB.ComicArchivePath`

**Files:**
- Modify: `engine/yacreader/query.go` (add after `FolderPath`)
- Test: `engine/yacreader/query_test.go` (append)

- [ ] **Step 1: Write the failing tests** — append to `engine/yacreader/query_test.go`:

```go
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
```

- [ ] **Step 2: Run to verify failure**

Run: `.\test-quiet.ps1 ./engine/yacreader/... -run TestComicArchivePath`
Expected: FAIL (build error: `db.ComicArchivePath undefined`).

- [ ] **Step 3: Implement** — insert in `engine/yacreader/query.go` right after `FolderPath`:

```go
// ComicArchivePath returns the library-relative folder path and file name
// of the comic with the given hash, for resolving its archive on disk.
// Uses folder.path + fileName, not comic.path (see Comic.Path's doc
// comment). ok is false if no comic has that hash. Duplicate hashes: the
// first row wins (same content by ComputeHash's definition).
func (db *DB) ComicArchivePath(hash string) (folderPath, fileName string, ok bool, err error) {
	err = db.sql.QueryRow(`
		SELECT f.path, c.fileName
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		JOIN folder f ON c.parentId = f.id
		WHERE ci.hash = ? LIMIT 1`, hash).Scan(&folderPath, &fileName)
	if err == sql.ErrNoRows {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, wrapQueryErr(fmt.Sprintf("query archive path for hash %q", hash), err)
	}
	return folderPath, fileName, true, nil
}
```

- [ ] **Step 4: Run to verify pass**

Run: `.\test-quiet.ps1 ./engine/yacreader/...`
Expected: `ok  longbox-reader/engine/yacreader`

---

### Task 2: `enginestate.State.ComicArchivePath`

**Files:**
- Modify: `internal/enginestate/state.go` (add after `UnindexedComicPath`)
- Test: `internal/enginestate/state_test.go` (append)

- [ ] **Step 1: Write the failing test** — append to `internal/enginestate/state_test.go`:

```go
func TestComicArchivePath(t *testing.T) {
	dir := newTestLibrary(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	got, ok, err := s.ComicArchivePath("saga-01-hash")
	if err != nil || !ok {
		t.Fatalf("ComicArchivePath() = (%q, %v, %v), want a path", got, ok, err)
	}
	want := filepath.Join(filepath.Dir(dir), "Saga", "Saga 01.cbz")
	if got != want {
		t.Errorf("ComicArchivePath() = %q, want %q", got, want)
	}

	if got, ok, err := s.ComicArchivePath("no-such-hash"); err != nil || ok {
		t.Errorf("ComicArchivePath(unknown) = (%q, %v, %v), want (\"\", false, nil)", got, ok, err)
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `.\test-quiet.ps1 ./internal/enginestate/... -run TestComicArchivePath`
Expected: FAIL (build error: `s.ComicArchivePath undefined`).

- [ ] **Step 3: Implement** — in `internal/enginestate/state.go` after `UnindexedComicPath`:

```go
// ComicArchivePath returns the on-disk archive path of the indexed comic
// with the given hash. ok is false if library.ydb has no such comic.
func (s *State) ComicArchivePath(hash string) (string, bool, error) {
	folderPath, fileName, ok, err := s.db.ComicArchivePath(hash)
	if err != nil || !ok {
		return "", false, err
	}
	libraryRoot := filepath.Dir(s.libraryDir)
	return filepath.Join(libraryRoot, folderPath, fileName), true, nil
}
```

- [ ] **Step 4: Run to verify pass**

Run: `.\test-quiet.ps1 ./internal/enginestate/...`
Expected: `ok  longbox-reader/internal/enginestate`

---

### Task 3: `engine/backdrop` — `render`

**Files:**
- Create: `engine/backdrop/backdrop.go`
- Create: `engine/backdrop/backdrop_test.go`

- [ ] **Step 1: Write the failing tests** — create `engine/backdrop/backdrop_test.go`:

```go
package backdrop

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"testing"
)

// bandedPage returns a w x h page of three horizontal bands: top 30% red,
// next 35% green, rest blue -- so a test can tell exactly which rows
// survived the crop.
func bandedPage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		c := color.RGBA{R: 30, G: 30, B: 220, A: 255}
		switch {
		case y < h*30/100:
			c = color.RGBA{R: 220, G: 30, B: 30, A: 255}
		case y < h*65/100:
			c = color.RGBA{R: 30, G: 200, B: 30, A: 255}
		}
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func rgbAt(img image.Image, x, y int) (r, g, b uint8) {
	r16, g16, b16, _ := img.At(x, y).RGBA()
	return uint8(r16 >> 8), uint8(g16 >> 8), uint8(b16 >> 8)
}

func isRed(r, g, b uint8) bool   { return r > 150 && g < 100 && b < 100 }
func isGreen(r, g, b uint8) bool { return g > 150 && r < 100 && b < 100 }
func isBlue(r, g, b uint8) bool  { return b > 150 && r < 100 && g < 100 }

func renderDecoded(t *testing.T, src image.Image) image.Image {
	t.Helper()
	data, err := render(src)
	if err != nil {
		t.Fatalf("render() error = %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("rendered bytes are not a valid JPEG: %v", err)
	}
	return img
}

func TestRender_CropsTopThirtyPercent(t *testing.T) {
	img := renderDecoded(t, bandedPage(400, 1000))

	if got := img.Bounds(); got.Dx() != 400 || got.Dy() != 700 {
		t.Fatalf("bounds = %v, want 400x700 (top 300 of 1000 rows cropped)", got)
	}
	if r, g, b := rgbAt(img, 200, 10); !isGreen(r, g, b) {
		t.Errorf("row 10 = (%d,%d,%d), want green: the red top band must be gone", r, g, b)
	}
	if r, g, b := rgbAt(img, 200, 690); !isBlue(r, g, b) {
		t.Errorf("row 690 = (%d,%d,%d), want blue", r, g, b)
	}
}

// Decoded pages can carry a non-zero Min (e.g. a SubImage) -- the crop
// must be relative to it.
func TestRender_HonorsNonZeroBoundsOrigin(t *testing.T) {
	page := bandedPage(600, 1100).SubImage(image.Rect(100, 50, 500, 1050))

	img := renderDecoded(t, page)

	if got := img.Bounds(); got.Dx() != 400 || got.Dy() != 700 {
		t.Fatalf("bounds = %v, want 400x700", got)
	}
	// The SubImage's own top 300 rows (page rows 50-349) are cropped, so
	// output row 10 is page row 360 (green band: 330-714) and row 690 is
	// page row 1040 (blue).
	if r, g, b := rgbAt(img, 200, 10); !isGreen(r, g, b) {
		t.Errorf("row 10 = (%d,%d,%d), want green", r, g, b)
	}
	if r, g, b := rgbAt(img, 200, 690); !isBlue(r, g, b) {
		t.Errorf("row 690 = (%d,%d,%d), want blue", r, g, b)
	}
}

func TestRender_DownscalesToMaxWidth(t *testing.T) {
	img := renderDecoded(t, bandedPage(1800, 2000))

	cropH := 2000 - 600 // top 30% of 2000
	wantH := int(math.Round(float64(cropH) * maxWidth / 1800))
	if got := img.Bounds(); got.Dx() != maxWidth || got.Dy() != wantH {
		t.Errorf("bounds = %v, want %dx%d", got, maxWidth, wantH)
	}
}

func TestRender_NeverUpscales(t *testing.T) {
	img := renderDecoded(t, bandedPage(800, 1200))

	if got := img.Bounds(); got.Dx() != 800 || got.Dy() != 840 {
		t.Errorf("bounds = %v, want 800x840 (unscaled, only cropped)", got)
	}
}

func TestRender_EmptyPage_Errors(t *testing.T) {
	if _, err := render(image.NewRGBA(image.Rect(0, 0, 0, 0))); err == nil {
		t.Error("render(empty) error = nil, want an error")
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `.\test-quiet.ps1 ./engine/backdrop/...`
Expected: FAIL (build error: `undefined: render`, `undefined: maxWidth`).

- [ ] **Step 3: Implement** — create `engine/backdrop/backdrop.go` (render only for now; `Store` comes in Task 4):

```go
// Package backdrop renders and caches the Library view's per-folder
// background images: a comic's first page with its top cropped off,
// downscaled and re-encoded as a small JPEG. Fyne-free, like the rest of
// engine/.
package backdrop

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"math"

	"golang.org/x/image/draw"
)

const (
	cropTopFraction = 0.30 // top share of the page dropped: titles/logos
	maxWidth        = 1500 // px; wider pages are downscaled, narrower never upscaled
	jpegQuality     = 50   // size over fidelity; the image sits under a heavy tint
)

// render crops src's top cropTopFraction, downscales to at most maxWidth
// wide (aspect kept, never upscaled) and returns it JPEG-encoded. Crop is
// the source rectangle of the single scale call, so it works on any
// decoded image type and honors a non-zero Bounds().Min. ApproxBiLinear,
// not bicubic: one-time background work, and quality is irrelevant under
// the tint.
func render(src image.Image) ([]byte, error) {
	b := src.Bounds()
	top := b.Min.Y + int(math.Round(float64(b.Dy())*cropTopFraction))
	crop := image.Rect(b.Min.X, top, b.Max.X, b.Max.Y)
	if crop.Empty() {
		return nil, fmt.Errorf("page too small to crop: %v", b)
	}

	w, h := crop.Dx(), crop.Dy()
	if w > maxWidth {
		h = int(math.Round(float64(h) * maxWidth / float64(w)))
		if h < 1 {
			h = 1
		}
		w = maxWidth
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, fmt.Errorf("encode backdrop: %w", err)
	}
	return buf.Bytes(), nil
}
```

- [ ] **Step 4: Run to verify pass**

Run: `.\test-quiet.ps1 ./engine/backdrop/...`
Expected: `ok  longbox-reader/engine/backdrop`
(If `TestRender_HonorsNonZeroBoundsOrigin` or a color assertion is flaky at JPEG edges, sample further from a band boundary rather than loosening thresholds.)

---

### Task 4: `engine/backdrop` — `Store`

**Files:**
- Modify: `engine/backdrop/backdrop.go`
- Modify: `engine/backdrop/backdrop_test.go`

- [ ] **Step 1: Write the failing tests** — add these imports to the test file's import block (`errors`, `os`, `path/filepath`, `sync`, `sync/atomic`) and append:

```go
// countingDecoder stands in for comic.DecodeCoverPage.
type countingDecoder struct {
	calls atomic.Int32
	page  image.Image
	err   error
}

func (d *countingDecoder) decode(string) (image.Image, error) {
	d.calls.Add(1)
	return d.page, d.err
}

func newTestStore(dir string, d *countingDecoder) *Store {
	s := NewStore(dir)
	s.decode = d.decode
	return s
}

func TestLoad_Miss_GeneratesAndPersists(t *testing.T) {
	dir := t.TempDir()
	d := &countingDecoder{page: bandedPage(400, 1000)}

	img, err := newTestStore(dir, d).Load("abc", "ignored.cbz")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if _, ok := img.(*image.YCbCr); !ok {
		t.Errorf("Load() image type = %T, want *image.YCbCr (memory-light 4:2:0)", img)
	}
	if _, err := os.Stat(filepath.Join(dir, "abc.jpg")); err != nil {
		t.Errorf("cache file not written: %v", err)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(leftovers) != 0 {
		t.Errorf("temp files left behind: %v", leftovers)
	}
}

func TestLoad_Hit_SkipsArchiveAndMatchesMissPixels(t *testing.T) {
	dir := t.TempDir()
	missImg, err := newTestStore(dir, &countingDecoder{page: bandedPage(400, 1000)}).Load("abc", "x.cbz")
	if err != nil {
		t.Fatalf("Load() miss error = %v", err)
	}

	// A fresh store on the same dir (an app restart) must not touch the archive.
	d := &countingDecoder{err: errors.New("archive must not be opened on a cache hit")}
	hitImg, err := newTestStore(dir, d).Load("abc", "x.cbz")
	if err != nil {
		t.Fatalf("Load() hit error = %v", err)
	}
	if n := d.calls.Load(); n != 0 {
		t.Errorf("archive decoder called %d times on a cache hit, want 0", n)
	}

	a, b := missImg.(*image.YCbCr), hitImg.(*image.YCbCr)
	if !bytes.Equal(a.Y, b.Y) || !bytes.Equal(a.Cb, b.Cb) || !bytes.Equal(a.Cr, b.Cr) {
		t.Error("hit and miss returned different pixels")
	}
}

func TestLoad_CorruptCacheFile_Regenerated(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "abc.jpg"), []byte("not a jpeg"), 0o644); err != nil {
		t.Fatalf("write corrupt cache file: %v", err)
	}
	d := &countingDecoder{page: bandedPage(400, 1000)}

	if _, err := newTestStore(dir, d).Load("abc", "x.cbz"); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if n := d.calls.Load(); n != 1 {
		t.Errorf("archive decoder called %d times, want 1 (regenerate)", n)
	}

	broken := &countingDecoder{err: errors.New("must be a cache hit now")}
	if _, err := newTestStore(dir, broken).Load("abc", "x.cbz"); err != nil {
		t.Errorf("Load() after regeneration error = %v, want the repaired file to hit", err)
	}
}

func TestLoad_UnwritableCacheDir_StillReturnsImage(t *testing.T) {
	// A regular file where the cache dir should be: MkdirAll fails.
	dir := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(dir, []byte("x"), 0o644); err != nil {
		t.Fatalf("create blocker file: %v", err)
	}

	img, err := newTestStore(dir, &countingDecoder{page: bandedPage(400, 1000)}).Load("abc", "x.cbz")
	if err != nil {
		t.Fatalf("Load() error = %v, want nil (cache write is best-effort)", err)
	}
	if img == nil {
		t.Error("Load() image = nil, want the generated image")
	}
}

func TestLoad_DecodeFailure_ReturnsErrorAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	d := &countingDecoder{err: errors.New("corrupt archive")}

	if _, err := newTestStore(dir, d).Load("abc", "x.cbz"); err == nil {
		t.Fatal("Load() error = nil, want the decode error")
	}
	if _, err := os.Stat(filepath.Join(dir, "abc.jpg")); !os.IsNotExist(err) {
		t.Errorf("cache file exists after a failed decode (stat err = %v)", err)
	}
}

func TestLoad_ConcurrentSameHash(t *testing.T) {
	dir := t.TempDir()
	s := newTestStore(dir, &countingDecoder{page: bandedPage(400, 1000)})

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Load("abc", "x.cbz")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent Load() error = %v", err)
		}
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(leftovers) != 0 {
		t.Errorf("temp files left behind: %v", leftovers)
	}
	if _, err := decodeFile(filepath.Join(dir, "abc.jpg")); err != nil {
		t.Errorf("cache file unreadable after concurrent writes: %v", err)
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `.\test-quiet.ps1 ./engine/backdrop/...`
Expected: FAIL (build error: `undefined: Store` / `NewStore`).

- [ ] **Step 3: Implement** — in `engine/backdrop/backdrop.go`: add imports `"errors"`, `"os"`, `"path/filepath"`, `"longbox-reader/engine/comic"` to the import block, then append:

```go
// Store loads backdrop images from an on-disk cache, generating and
// caching one from a comic's archive on a miss. Safe for concurrent use.
type Store struct {
	dir    string
	decode func(archivePath string) (image.Image, error) // comic.DecodeCoverPage; a field so tests can inject
}

// NewStore returns a Store caching JPEGs under dir (created on first
// write).
func NewStore(dir string) *Store {
	return &Store{dir: dir, decode: comic.DecodeCoverPage}
}

// Load returns hash's backdrop. A cached <hash>.jpg is decoded directly;
// on a miss (or an undecodable cache file) archivePath's first page is
// decoded, rendered, written to the cache best-effort (a write failure
// still returns the image), and the JPEG bytes decoded -- so a hit and a
// miss always yield identical pixels, as *image.YCbCr (4:2:0), a fraction
// of an RGBA's memory.
func (s *Store) Load(hash, archivePath string) (image.Image, error) {
	cachePath := filepath.Join(s.dir, hash+".jpg")
	if img, err := decodeFile(cachePath); err == nil {
		return img, nil
	}

	page, err := s.decode(archivePath)
	if err != nil {
		return nil, err
	}
	data, err := render(page)
	if err != nil {
		return nil, err
	}
	_ = s.write(cachePath, data)
	return jpeg.Decode(bytes.NewReader(data))
}

func decodeFile(path string) (image.Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return jpeg.Decode(bytes.NewReader(data))
}

// write stores data at path via a temp file + rename, so a crash mid-write
// never leaves a truncated <hash>.jpg.
func (s *Store) write(path string, data []byte) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
```

- [ ] **Step 4: Run to verify pass, including race**

Run: `.\test-quiet.ps1 ./engine/backdrop/...` → `ok`
Run: `.\verify.ps1 -Race *> scratch\race-backdrop.log; Select-String -Path scratch\race-backdrop.log -Pattern "backdrop|DATA RACE|FAIL"`
Expected: `ok longbox-reader/engine/backdrop`, no `DATA RACE`.

---

### Task 5: `config.BackdropCacheDir`

**Files:**
- Modify: `internal/config/config.go` (add after `Path`)
- Test: `internal/config/config_test.go` (append)

- [ ] **Step 1: Write the failing test** — append:

```go
func TestBackdropCacheDir_UnderUserCacheDir(t *testing.T) {
	userCacheDir, err := os.UserCacheDir()
	if err != nil {
		t.Skipf("os.UserCacheDir() unavailable in this environment: %v", err)
	}
	want := filepath.Join(userCacheDir, "longbox-reader", "backdrops")
	if got := BackdropCacheDir(); got != want {
		t.Errorf("BackdropCacheDir() = %q, want %q", got, want)
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `.\test-quiet.ps1 ./internal/config/... -run TestBackdropCacheDir`
Expected: FAIL (build error: `undefined: BackdropCacheDir`).

- [ ] **Step 3: Implement** — after `Path` in `config.go`:

```go
// BackdropCacheDir returns where folder backdrop images are cached, under
// the OS user-cache dir -- not the (on Windows, roaming) config dir: the
// cache is disposable and can grow large. Empty if the OS reports no user
// cache dir (backdrops are then simply off). Doesn't create it.
func BackdropCacheDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "longbox-reader", "backdrops")
}
```

- [ ] **Step 4: Run to verify pass**

Run: `.\test-quiet.ps1 ./internal/config/...`
Expected: `ok  longbox-reader/internal/config`

---

### Task 6: Library view — `Engine` method, layers, tint

**Files:**
- Modify: `internal/library/view.go`
- Modify: `internal/library/view_test.go` (2 struct fields only)
- Create: `internal/library/backdrop.go` (layers + tint here; `showBackdrop` in Task 7)
- Create: `internal/library/backdrop_test.go`

- [ ] **Step 1: Add fields to `fakeEngine`** — in `internal/library/view_test.go`, inside `type fakeEngine struct {`, after the `openUnindexedCalls     []openUnindexedCall` line add:

```go
	archivePaths           map[string]string // hash -> ComicArchivePath result; missing -> not found
	comicArchivePathCalls  []string          // hashes ComicArchivePath was called with
```

(then `gofmt -w internal/library/view_test.go` to realign the block).

- [ ] **Step 2: Write the failing tests** — create `internal/library/backdrop_test.go`:

```go
package library

import (
	"errors"
	"image"
	"image/color"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/engine/yacreader"
	"longbox-reader/internal/engineworker"
)

func (f *fakeEngine) ComicArchivePath(hash string) (string, bool, error) {
	f.comicArchivePathCalls = append(f.comicArchivePathCalls, hash)
	p, ok := f.archivePaths[hash]
	return p, ok, nil
}

// fakeBackdropLoader serves preset images by hash; hashes with no entry
// fail. A hash in block waits for its channel to close before returning.
type fakeBackdropLoader struct {
	images map[string]image.Image
	block  map[string]chan struct{}

	mu    sync.Mutex
	calls []string // "hash@archivePath", in completion order
}

func (f *fakeBackdropLoader) Load(hash, archivePath string) (image.Image, error) {
	if ch := f.block[hash]; ch != nil {
		<-ch
	}
	f.mu.Lock()
	f.calls = append(f.calls, hash+"@"+archivePath)
	img, ok := f.images[hash]
	f.mu.Unlock()
	if !ok {
		return nil, errors.New("no backdrop")
	}
	return img, nil
}

func (f *fakeBackdropLoader) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// backdropTestEngine: root -> A (first child a1) -> B (first child b1).
func backdropTestEngine() *fakeEngine {
	return &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A", FirstChildHash: "a1"},
			{ID: 3, ParentID: 2, Name: "B", Path: "/A/B", FirstChildHash: "b1"},
		},
		comics:       map[int64][]yacreader.Comic{},
		archivePaths: map[string]string{"a1": "/lib/A/A 1.cbz", "b1": "/lib/A/B/B 1.cbz"},
	}
}

// startBackdropTestView builds a View with loader as its backdrop source
// (nil = feature off) and drains startup's two dispatches. Assigning
// v.backdrops after newView is safe: it's only read from dispatched
// closures (run on this goroutine) and goroutines they start.
func startBackdropTestView(t *testing.T, engine *fakeEngine, loader backdropLoader) (*View, chan func()) {
	t.Helper()
	_ = test.NewApp()
	worker := engineworker.New()
	t.Cleanup(worker.Close)

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	v.backdrops = loader
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // folder tree load
	drainOne(t, pending) // root's comics load
	return v, pending
}

// drainQuiet runs dispatched closures until none arrives for d -- for
// asserting something did NOT change.
func drainQuiet(pending chan func(), d time.Duration) {
	for {
		select {
		case fn := <-pending:
			fn()
		case <-time.After(d):
			return
		}
	}
}

func TestNewView_BackdropLayersStartHidden(t *testing.T) {
	v, _ := startBackdropTestView(t, backdropTestEngine(), nil)

	if v.backdropImage.Visible() || v.backdropTint.Visible() {
		t.Error("backdrop image/tint should start hidden")
	}
	if v.backdropImage.FillMode != canvas.ImageFillCover {
		t.Errorf("backdropImage.FillMode = %v, want ImageFillCover", v.backdropImage.FillMode)
	}
}

func TestSetBlackBackground_UpdatesBackdropTint(t *testing.T) {
	v, _ := startBackdropTestView(t, backdropTestEngine(), nil)

	want := color.NRGBAModel.Convert(theme.Color(theme.ColorNameBackground)).(color.NRGBA)
	want.A = backdropTintAlpha
	if got := v.backdropTint.FillColor; got != want {
		t.Errorf("tint in White mode = %v, want the theme background at alpha %#x (%v)", got, backdropTintAlpha, want)
	}

	v.SetBlackBackground(true)
	if got, want := v.backdropTint.FillColor, (color.NRGBA{A: backdropTintAlpha}); got != want {
		t.Errorf("tint in Black mode = %v, want %v", got, want)
	}
}
```

- [ ] **Step 3: Run to verify failure**

Run: `.\test-quiet.ps1 ./internal/library/... -run "TestNewView_BackdropLayers|TestSetBlackBackground_UpdatesBackdropTint"`
Expected: FAIL (build error: `v.backdrops`, `v.backdropImage`, `backdropTintAlpha`, `backdropLoader` undefined).

- [ ] **Step 4: Create `internal/library/backdrop.go`**

```go
package library

import (
	"image"
	"image/color"

	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"

	"longbox-reader/engine/backdrop"
)

// backdropTintAlpha is the tint overlay's opacity (0-255) over the folder
// backdrop image. Hand-tuned by eye.
const backdropTintAlpha = 0xD9

// backdropLoader is *backdrop.Store's surface, an interface so tests can
// inject a fake.
type backdropLoader interface {
	Load(hash, archivePath string) (image.Image, error)
}

// newBackdropLoader returns a real store caching under dir, or nil
// (backdrops off) if dir is empty.
func newBackdropLoader(dir string) backdropLoader {
	if dir == "" {
		return nil
	}
	return backdrop.NewStore(dir)
}

// newBackdropImage builds the hidden, fill-the-window backdrop layer.
func newBackdropImage() *canvas.Image {
	img := &canvas.Image{FillMode: canvas.ImageFillCover}
	img.Hide()
	return img
}

// backdropTintColor is the active background color (black in Black mode,
// the theme's own background otherwise) at backdropTintAlpha: dims the
// image toward black in Black mode and washes it out in White mode, so
// text stays readable either way.
func (v *View) backdropTintColor() color.Color {
	var bg color.Color = libraryDarkBackgroundColor
	if !v.blackBackground {
		bg = theme.Color(theme.ColorNameBackground)
	}
	r, g, b, _ := bg.RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: backdropTintAlpha}
}

// setBackdrop shows img under the tint, or (nil) clears and hides both
// layers -- the tint too, so the no-backdrop look is unchanged.
func (v *View) setBackdrop(img image.Image) {
	if img == nil {
		v.backdropImage.Image = nil
		v.backdropImage.Refresh()
		v.backdropImage.Hide()
		v.backdropTint.Hide()
		return
	}
	v.backdropImage.Image = img
	v.backdropImage.Refresh()
	v.backdropImage.Show()
	v.backdropTint.Show()
}
```

- [ ] **Step 5: Wire `view.go`** — five edits:

(a) `Engine` interface — after the `UnindexedComicPath(folderPath, fileName string) string` line add:

```go
	// ComicArchivePath: see backdrop.go's showBackdrop.
	ComicArchivePath(hash string) (path string, ok bool, err error)
```

(b) `View` struct — after `loadingIndicator *loadingDots` add:

```go

	// Folder backdrop -- see backdrop.go. backdrops is nil when disabled.
	// backdropWanted is the hash last requested (or "" for none);
	// backdropFailed remembers hashes that failed this session. UI
	// goroutine only.
	backdrops      backdropLoader
	backdropImage  *canvas.Image
	backdropTint   *canvas.Rectangle
	backdropWanted string
	backdropFailed map[string]bool
```

(c) `Options` — before the `// OnToggleFullScreen is the shared F-key handler (see typedKey).` comment add:

```go
	// BackdropCacheDir is where folder backdrop images are cached (see
	// engine/backdrop); empty disables backdrops.
	BackdropCacheDir string
```

(d) `newView` — replace

```go
	v.bgRect = canvas.NewRectangle(v.backgroundFillColor())
	v.container = container.New(windowResizeObserverLayout{onResize: v.onWindowResized}, v.bgRect, v.outerTheme)
```

with

```go
	v.bgRect = canvas.NewRectangle(v.backgroundFillColor())
	v.backdrops = newBackdropLoader(opts.BackdropCacheDir)
	v.backdropFailed = make(map[string]bool)
	v.backdropImage = newBackdropImage()
	v.backdropTint = canvas.NewRectangle(v.backdropTintColor())
	v.backdropTint.Hide()
	v.container = container.New(windowResizeObserverLayout{onResize: v.onWindowResized}, v.bgRect, v.backdropImage, v.backdropTint, v.outerTheme)
```

(e) `SetBlackBackground` — after

```go
	v.bgRect.FillColor = v.backgroundFillColor()
	v.bgRect.Refresh()
```

add

```go
	v.backdropTint.FillColor = v.backdropTintColor()
	v.backdropTint.Refresh()
```

- [ ] **Step 6: Run to verify pass**

Run: `gofmt -w internal/library/backdrop.go internal/library/backdrop_test.go internal/library/view.go internal/library/view_test.go` then `.\test-quiet.ps1 ./internal/library/...`
Expected: `ok  longbox-reader/internal/library` (all pre-existing library tests still pass — with `backdrops == nil` nothing new dispatches).

---

### Task 7: Library view — `showBackdrop`

**Files:**
- Modify: `internal/library/backdrop.go`
- Modify: `internal/library/view.go` (two call sites)
- Modify: `internal/library/backdrop_test.go`

- [ ] **Step 1: Write the failing tests** — append to `backdrop_test.go`:

```go
func TestShowBackdrop_NilStore_NoRequests(t *testing.T) {
	engine := backdropTestEngine()
	v, pending := startBackdropTestView(t, engine, nil)

	v.activateItem(0) // enter "A"
	drainQuiet(pending, 100*time.Millisecond)

	if len(engine.comicArchivePathCalls) != 0 {
		t.Errorf("ComicArchivePath called %v with backdrops off", engine.comicArchivePathCalls)
	}
	if v.backdropImage.Visible() {
		t.Error("backdropImage visible with backdrops off")
	}
}

func TestShowBackdrop_EnteringFolder_ShowsItsBackdrop(t *testing.T) {
	imgA := image.NewRGBA(image.Rect(0, 0, 4, 4))
	loader := &fakeBackdropLoader{images: map[string]image.Image{"a1": imgA}}
	v, pending := startBackdropTestView(t, backdropTestEngine(), loader)

	v.activateItem(0) // enter "A"
	drainUntil(t, pending, func() bool { return v.backdropImage.Visible() })

	if v.backdropImage.Image != image.Image(imgA) {
		t.Error("backdropImage.Image is not A's backdrop")
	}
	if !v.backdropTint.Visible() {
		t.Error("backdropTint should show with the image")
	}
	if got := loader.callList(); len(got) != 1 || got[0] != "a1@/lib/A/A 1.cbz" {
		t.Errorf("loader calls = %v, want [a1@/lib/A/A 1.cbz]", got)
	}
}

func TestShowBackdrop_FolderWithoutHash_ClearsBackdrop(t *testing.T) {
	loader := &fakeBackdropLoader{images: map[string]image.Image{"a1": image.NewRGBA(image.Rect(0, 0, 4, 4))}}
	v, pending := startBackdropTestView(t, backdropTestEngine(), loader)
	v.activateItem(0) // enter "A"
	drainUntil(t, pending, func() bool { return v.backdropImage.Visible() })

	v.openBreadcrumb(0) // back to root: no FirstChildHash

	if v.backdropImage.Visible() || v.backdropTint.Visible() {
		t.Error("backdrop should be hidden at the root")
	}
	if v.backdropImage.Image != nil {
		t.Error("backdropImage.Image should be released at the root")
	}
}

func TestShowBackdrop_KeepsPreviousWhileNextLoads(t *testing.T) {
	imgA := image.NewRGBA(image.Rect(0, 0, 4, 4))
	imgB := image.NewRGBA(image.Rect(0, 0, 8, 8))
	releaseB := make(chan struct{})
	loader := &fakeBackdropLoader{
		images: map[string]image.Image{"a1": imgA, "b1": imgB},
		block:  map[string]chan struct{}{"b1": releaseB},
	}
	v, pending := startBackdropTestView(t, backdropTestEngine(), loader)
	v.activateItem(0) // enter "A"
	drainUntil(t, pending, func() bool { return v.backdropImage.Visible() })

	v.openFolder(v.path[len(v.path)-1].Children[0]) // enter "B"; its backdrop blocks
	drainQuiet(pending, 100*time.Millisecond)
	if !v.backdropImage.Visible() || v.backdropImage.Image != image.Image(imgA) {
		t.Error("A's backdrop should stay up while B's loads")
	}

	close(releaseB)
	drainUntil(t, pending, func() bool { return v.backdropImage.Image == image.Image(imgB) })
}

func TestShowBackdrop_StaleResultDropped(t *testing.T) {
	imgA := image.NewRGBA(image.Rect(0, 0, 4, 4))
	imgB := image.NewRGBA(image.Rect(0, 0, 8, 8))
	releaseA := make(chan struct{})
	loader := &fakeBackdropLoader{
		images: map[string]image.Image{"a1": imgA, "b1": imgB},
		block:  map[string]chan struct{}{"a1": releaseA},
	}
	v, pending := startBackdropTestView(t, backdropTestEngine(), loader)

	v.activateItem(0)                               // enter "A"; its backdrop load blocks
	v.openFolder(v.path[len(v.path)-1].Children[0]) // navigate on to "B" before A's lands
	drainUntil(t, pending, func() bool { return v.backdropImage.Visible() })
	if v.backdropImage.Image != image.Image(imgB) {
		t.Fatal("B's backdrop should be showing")
	}

	close(releaseA) // A's now-stale load completes
	drainQuiet(pending, 200*time.Millisecond)
	if v.backdropImage.Image != image.Image(imgB) {
		t.Error("stale A backdrop replaced B's")
	}
}

func TestShowBackdrop_LoadFailure_ClearsAndIsNotRetried(t *testing.T) {
	engine := backdropTestEngine()
	loader := &fakeBackdropLoader{images: map[string]image.Image{}} // every Load fails
	v, pending := startBackdropTestView(t, engine, loader)

	v.activateItem(0) // enter "A"
	drainUntil(t, pending, func() bool { return v.backdropFailed["a1"] })
	if v.backdropImage.Visible() {
		t.Error("backdrop visible after a failed load")
	}

	v.openBreadcrumb(0)
	drainQuiet(pending, 100*time.Millisecond)
	v.activateItem(0) // re-enter "A": must not retry a known-bad archive
	drainQuiet(pending, 100*time.Millisecond)

	if n := len(loader.callList()); n != 1 {
		t.Errorf("loader called %d times, want 1", n)
	}
	if n := len(engine.comicArchivePathCalls); n != 1 {
		t.Errorf("ComicArchivePath called %d times, want 1", n)
	}
}

func TestShowBackdrop_ComicNotInLibrary_TreatedAsFailure(t *testing.T) {
	engine := backdropTestEngine()
	engine.archivePaths = map[string]string{} // lookup finds nothing
	loader := &fakeBackdropLoader{images: map[string]image.Image{}}
	v, pending := startBackdropTestView(t, engine, loader)

	v.activateItem(0) // enter "A"
	drainUntil(t, pending, func() bool { return v.backdropFailed["a1"] })

	if v.backdropImage.Visible() {
		t.Error("backdrop visible though the comic wasn't found")
	}
	if n := len(loader.callList()); n != 0 {
		t.Errorf("loader called %d times, want 0 (no archive path)", n)
	}
}
```

- [ ] **Step 2: Run to verify failure**

Run: `.\test-quiet.ps1 ./internal/library/... -run TestShowBackdrop`
Expected: FAIL — compiles, but the "shows"/"clears" tests fail (timeouts "condition was not met") because `showBackdrop` doesn't exist and nothing calls it.

- [ ] **Step 3: Implement** — append to `internal/library/backdrop.go` (add `"fmt"` to its imports):

```go
// showBackdrop displays n's folder backdrop, called wherever v.path's tail
// changes. n.FirstChildHash is empty for the library root and unindexed
// folders -> no backdrop. While a new one loads the previous one stays up
// (a cache hit is one small JPEG decode; clearing first would flash).
// Latest request wins: a load landing after the user navigated on is
// dropped. No-op with backdrops off.
func (v *View) showBackdrop(n *Node) {
	if v.backdrops == nil {
		return
	}
	hash := n.FirstChildHash
	if hash == v.backdropWanted {
		return
	}
	v.backdropWanted = hash
	if hash == "" || v.backdropFailed[hash] {
		v.setBackdrop(nil)
		return
	}

	// The lookup stays on the engine worker like every other state call,
	// but Submit's callback runs *on* that goroutine, so the decode gets
	// its own goroutine rather than stalling other engine calls.
	v.worker.Submit(func() (any, error) {
		path, ok, err := v.state.ComicArchivePath(hash)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("no comic with hash %q", hash)
		}
		return path, nil
	}, func(result any, err error) {
		if err != nil {
			v.dispatch(func() { v.backdropLoaded(hash, nil, err) })
			return
		}
		path := result.(string)
		go func() {
			img, err := v.backdrops.Load(hash, path)
			v.dispatch(func() { v.backdropLoaded(hash, img, err) })
		}()
	})
}

// backdropLoaded applies a finished load on the UI goroutine. A failure is
// remembered for the session (even if stale) so revisiting doesn't reopen
// a known-bad archive; silent otherwise, never a dialog.
func (v *View) backdropLoaded(hash string, img image.Image, err error) {
	failed := err != nil || img == nil
	if failed {
		v.backdropFailed[hash] = true
	}
	if v.backdropWanted != hash {
		return
	}
	if failed {
		v.setBackdrop(nil)
		return
	}
	v.setBackdrop(img)
}
```

Then in `view.go`:

(a) `refreshTree`'s success callback — after `v.notifyFolderChanged()` (the one directly above `v.refreshComicsAndGrid(true, func() {})` inside the `v.dispatch` closure) add:

```go
				v.showBackdrop(v.path[len(v.path)-1])
```

(b) `enterFolder` — after `current := v.path[len(v.path)-1]` add:

```go
	v.showBackdrop(current)
```

- [ ] **Step 4: Run to verify pass + race**

Run: `gofmt -w internal/library/backdrop.go internal/library/backdrop_test.go internal/library/view.go`
Run: `.\test-quiet.ps1 ./internal/library/...` → `ok`
Run: `.\verify.ps1 -Race *> scratch\race-library.log; Select-String -Path scratch\race-library.log -Pattern "library|DATA RACE|FAIL"`
Expected: `ok longbox-reader/internal/library`, no `DATA RACE`.

---

### Task 8: Wire `main.go`

**Files:**
- Modify: `cmd/longbox-reader/main.go`

- [ ] **Step 1: Pass the cache dir** — in `openLibrary`'s `library.Options{...}` literal, after `OnToggleFullScreen:       a.toggleFullScreen,` add:

```go
		BackdropCacheDir:         config.BackdropCacheDir(),
```

(`config` is already imported.) Run `gofmt -w cmd/longbox-reader/main.go`.

- [ ] **Step 2: Build**

Run: `.\build-gui.ps1`
Expected: builds `bin\longbox-reader.exe` with no errors.

---

### Task 9: Docs

**Files:**
- Modify: `CLAUDE.md`

- [ ] **Step 1: Add a section** after the "Reader border detection" section (before "Concurrency gotchas"):

```markdown
## Library folder backdrop (`engine/backdrop`, `internal/library/backdrop.go`)

Dimmed cover image behind the Library grid, one per folder: the folder's `FirstChildHash` comic's page 0, top 30% cropped, ≤1500px wide, JPEG q50. Design doc: `docs/superpowers/specs/2026-09-21-library-folder-backdrop-design.md`.

- `backdrop.Store.Load(hash, archivePath)`: hit decodes `<hash>.jpg` from `config.BackdropCacheDir()` (`os.UserCacheDir()`, deliberately not the roaming config dir); miss decodes page 0 full-size, renders, writes atomically (best-effort), then decodes the JPEG bytes -- so hit/miss pixels are identical and the held image is 4:2:0 YCbCr.
- `View.showBackdrop` runs on every folder change: hash→path lookup on the engine worker; `Submit`'s callback runs *on* that worker goroutine, so the decode is spawned onto its own goroutine. Latest request wins, previous image stays up while the next loads, failures are silent and remembered per session.
- The dim is a runtime tint (active background color at `backdropTintAlpha`), not baked into the cached JPEG, so it follows Black/White mode and can be retuned without invalidating the cache. No cache pruning yet.
```

---

### Task 10: Full verification + visual tuning

- [ ] **Step 1: Full check**

Run: `.\verify.ps1` then `.\verify.ps1 -Race`
Expected: `All checks passed` on both (modulo anything recorded in Task 0's baseline).

- [ ] **Step 2: Look at it for real** (native Fyne window — see the screenshot scripts in CLAUDE.md)

```powershell
.\build-gui.ps1
.\run-gui.ps1 -LogPath scratch\gui.log
.\send-keys.ps1 -Keys "{DOWN}{ENTER}"          # enter a folder that has a first child
.\screenshot.ps1 -Path scratch\backdrop-black.png
```
Read the PNG. Check: image visible, dimmed, no titles/logos from the cropped area, text/tiles legible; folder with no hash (root) looks unchanged. Toggle Settings → Background color to White and screenshot again (`scratch\backdrop-white.png`); confirm it reads as a washed-out image with legible dark text. Also confirm tile selection/hover fills don't paint opaque boxes over the image (the spec's unverified item).

- [ ] **Step 3: Tune** — adjust `backdropTintAlpha` (`internal/library/backdrop.go`) and, if warranted, `jpegQuality`/`maxWidth` (`engine/backdrop/backdrop.go`), rebuild, re-screenshot. Existing tests reference the constants by name and don't need edits. If `jpegQuality` changes from 50, update the spec + CLAUDE.md mentions.

- [ ] **Step 4: Measure real cache size/time** (spec: measured, not estimated). Browse ~10–20 folders, then:

```powershell
Get-ChildItem "$env:LOCALAPPDATA\longbox-reader\backdrops\*.jpg" | Measure-Object Length -Sum -Average -Maximum
```
Report count/avg/max KB to the user. Note perceived first-visit latency vs. revisit (cache hit).

- [ ] **Step 5: Stop the GUI** — `.\stop-gui.ps1`

---

## Suggested commits (only if the user approves)

1. `feat: resolve comic hash to archive path (yacreader + enginestate)` — Tasks 1–2
2. `feat: engine/backdrop — cached cropped cover JPEGs` — Tasks 3–4
3. `feat: Library folder backdrop layers, tint, and loading` — Tasks 5–8
4. `docs: CLAUDE.md backdrop section` — Task 9

Do **not** stage `view.go`/`tree.go`/`view_test.go` wholesale without checking `git diff` first: they also carry the user's own uncommitted work (use `git add -p` or ask).
