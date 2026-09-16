# Prefetch Display-Size Cap Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Cap the pixel resolution `engine/cache.Prefetcher`'s background decode path produces to the reader window's current content size, so pages decoded ahead of where the user actually is (which may never be reached) don't hold full native-resolution pixel data nobody will see. The synchronous on-demand decode path (`Session.pageImage`'s cache-miss fallback) is untouched -- always full resolution, as today.

**Architecture:** A new `displayCap` type (`engine/comic`) holds the current target size, shared by pointer between `Session` and its `pageDecoder`. `pageDecoder.DecodePage` (the Prefetcher's only decode entry point) downscales through it after decoding; `decodeArchivePage` itself (used directly by the on-demand path) is untouched, which is exactly what keeps the two paths asymmetric. `internal/reader.pageArea` gains a `Resize` override that reports real size changes; `View` debounces those (300ms) before pushing them down via a new `Engine.SetDisplayCap(w, h)`, which `Session.SetDisplayCap` implements by updating the cap and, if it actually changed, clearing the whole page cache (`engine/cache.LRU.Clear`, new) and re-triggering prefetch from the current page.

**Tech Stack:** Go, `golang.org/x/image/draw` (already a direct dependency, used identically by `internal/library/coverloader.go`'s `scaleToFit`), Fyne v2.8.

**Design doc:** `docs/superpowers/specs/2026-09-16-prefetch-display-cap-design.md` -- read this first for the full rationale; this plan exists to make each change mechanically precise, not to re-argue the design.

---

## Task 1: `engine/cache` -- `LRU.Clear()`

**Files:**
- Modify: `engine/cache/lru.go`
- Test: `engine/cache/lru_test.go`

- [ ] **Step 1: Write the failing test**

Add to `engine/cache/lru_test.go`:

```go
// TestLRU_Clear_RemovesAllEntriesAndAllowsNormalReuse covers both halves
// of Clear()'s contract: every existing entry is gone immediately
// afterward, and the cache behaves exactly like a fresh one afterward --
// capacity/LRU-ordering bookkeeping must not be left in some
// half-reset state.
func TestLRU_Clear_RemovesAllEntriesAndAllowsNormalReuse(t *testing.T) {
	c := NewLRU(2)
	c.Put(1, testImage())
	c.Put(2, testImage())

	c.Clear()

	if _, ok := c.Get(1); ok {
		t.Error("page 1 still present after Clear()")
	}
	if _, ok := c.Get(2); ok {
		t.Error("page 2 still present after Clear()")
	}

	a, b, cc := testImage(), testImage(), testImage()
	c.Put(3, a)
	c.Put(4, b)
	c.Put(5, cc) // should evict page 3, the oldest since Clear()

	if _, ok := c.Get(3); ok {
		t.Error("page 3 should have been evicted after Clear() + 3 Puts at capacity 2")
	}
	if got, ok := c.Get(4); !ok || got != b {
		t.Errorf("page 4 = %v, %v; want %v, true", got, ok, b)
	}
	if got, ok := c.Get(5); !ok || got != cc {
		t.Errorf("page 5 = %v, %v; want %v, true", got, ok, cc)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `.\test-quiet.ps1 ./engine/cache/... -run TestLRU_Clear -v`
Expected: FAIL with `c.Clear undefined (type *LRU has no field or method Clear)`

- [ ] **Step 3: Implement Clear()**

Add to `engine/cache/lru.go`, after `Put`:

```go
// Clear removes every cached entry, resetting the LRU to empty --
// capacity and all other state are unaffected, so a fresh Put/eviction
// cycle afterward behaves exactly like on a brand-new cache.
func (c *LRU) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ll = list.New()
	c.items = make(map[int]*list.Element)
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `.\test-quiet.ps1 ./engine/cache/... -v`
Expected: `ok` (all of `engine/cache`, not just the new test -- confirms nothing else broke)

- [ ] **Step 5: Commit**

```bash
git add engine/cache/lru.go engine/cache/lru_test.go
git commit -m "engine/cache: add LRU.Clear()"
```

---

## Task 2: `engine/comic` -- `downscaleToFit`

**Files:**
- Create: `engine/comic/downscale.go`
- Test: `engine/comic/downscale_test.go`

- [ ] **Step 1: Write the failing test**

Create `engine/comic/downscale_test.go`:

```go
package comic

import (
	"image"
	"testing"
)

func TestDownscaleToFit(t *testing.T) {
	tests := []struct {
		name       string
		w, h       int
		maxW, maxH int
		wantW      int
		wantH      int
		wantSame   bool // true: must return the original image unchanged (same underlying object, never upscaled)
	}{
		{name: "already fits both dimensions, returned unchanged", w: 100, h: 80, maxW: 200, maxH: 200, wantSame: true},
		{name: "width-bound", w: 1000, h: 100, maxW: 200, maxH: 200, wantW: 200, wantH: 20},
		{name: "height-bound", w: 100, h: 1000, maxW: 200, maxH: 200, wantW: 20, wantH: 200},
		{name: "both dimensions exceeded together, scaled by the same factor", w: 800, h: 600, maxW: 400, maxH: 300, wantW: 400, wantH: 300},
		{name: "degenerate result clamps to 1x1 instead of collapsing to 0 on one axis", w: 10000, h: 1, maxW: 1, maxH: 1, wantW: 1, wantH: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := image.NewRGBA(image.Rect(0, 0, tt.w, tt.h))
			got := downscaleToFit(src, tt.maxW, tt.maxH)
			if tt.wantSame {
				if got != image.Image(src) {
					t.Errorf("downscaleToFit() returned a different image for one already within bounds, want the original unchanged")
				}
				return
			}
			b := got.Bounds()
			if b.Dx() != tt.wantW || b.Dy() != tt.wantH {
				t.Errorf("downscaleToFit() bounds = %v, want %dx%d", b, tt.wantW, tt.wantH)
			}
		})
	}
}

// TestDownscaleToFit_ScaledResult_StaysRGBA confirms downscaleToFit does
// NOT also convert to YCbCr the way internal/library/coverloader.go's
// scaleToFit does -- deliberate, since comic pages can be lossless-PNG-
// sourced (not just JPEG-sourced), where forcing 4:2:0 chroma
// subsampling would be a real quality cost rather than free. See the
// design doc's Non-goals for the full rationale; this test just locks
// in that the omission doesn't silently regress back to matching
// coverloader.go's behavior.
func TestDownscaleToFit_ScaledResult_StaysRGBA(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 800, 600))
	got := downscaleToFit(src, 400, 300)
	if _, ok := got.(*image.RGBA); !ok {
		t.Errorf("downscaleToFit() returned %T, want *image.RGBA (no YCbCr conversion)", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `.\test-quiet.ps1 ./engine/comic/... -run TestDownscaleToFit -v`
Expected: FAIL with `undefined: downscaleToFit`

- [ ] **Step 3: Implement downscaleToFit**

Create `engine/comic/downscale.go`:

```go
package comic

import (
	"image"
	"math"

	"golang.org/x/image/draw"
)

// downscaleToFit returns img unchanged if it already fits within
// maxW x maxH in both dimensions, or a copy scaled down -- aspect ratio
// preserved, never upscaled -- to fit within that box otherwise. Mirrors
// internal/library/coverloader.go's scaleToFit (same contain-fit math,
// same ApproxBiLinear choice -- that package's own doc comment notes it
// switched from the higher-quality CatmullRom specifically for decode
// speed, and this path has the same background-worker-decoding-many-
// images shape Prefetcher already has). Deliberately does not also
// convert to YCbCr the way coverloader.go's scaleToFit does afterward
// -- that trick assumes JPEG-sourced (already-4:2:0-native) input, but
// comic pages can be lossless-PNG-sourced too, where forcing 4:2:0
// chroma subsampling would be a real (if small) new quality cost rather
// than "free" -- left as a possible follow-up, not applied here.
func downscaleToFit(img image.Image, maxW, maxH int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW && h <= maxH {
		return img
	}

	scale := math.Min(float64(maxW)/float64(w), float64(maxH)/float64(h))
	newW := int(math.Round(float64(w) * scale))
	newH := int(math.Round(float64(h) * scale))
	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `.\test-quiet.ps1 ./engine/comic/... -v`
Expected: `ok` (all of `engine/comic`)

- [ ] **Step 5: Commit**

```bash
git add engine/comic/downscale.go engine/comic/downscale_test.go
git commit -m "engine/comic: add downscaleToFit helper"
```

---

## Task 3: `engine/comic` -- `displayCap` + `Session.SetDisplayCap`

Depends on Task 1 (`LRU.Clear`) and Task 2 (`downscaleToFit`).

**Files:**
- Create: `engine/comic/displaycap.go`
- Modify: `engine/comic/session.go`
- Test: `engine/comic/displaycap_test.go`

- [ ] **Step 1: Write the failing tests**

Create `engine/comic/displaycap_test.go`:

```go
package comic

import (
	"archive/zip"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// newRealImagePageZip creates a temp .cbz with one real PNG-encoded page
// per entry in sizes (page i sized sizes[i].X x sizes[i].Y). Unlike
// session_test.go's newBadPageZip (placeholder bytes that never decode),
// these must decode successfully -- the tests below inspect actual
// decoded pixel bounds to confirm capping.
func newRealImagePageZip(t *testing.T, sizes []image.Point) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "real.cbz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create real.cbz: %v", err)
	}
	zw := zip.NewWriter(f)
	for i, size := range sizes {
		entry, err := zw.Create(fmt.Sprintf("page%d.png", i+1))
		if err != nil {
			t.Fatalf("create zip entry %d: %v", i, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
		if err := png.Encode(entry, img); err != nil {
			t.Fatalf("encode page %d: %v", i, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close real.cbz: %v", err)
	}
	return path
}

func sixLargePages() []image.Point {
	sizes := make([]image.Point, 6)
	for i := range sizes {
		sizes[i] = image.Point{X: 800, Y: 600}
	}
	return sizes
}

// waitForCachedPage polls s's page cache for page i, matching
// engine/cache/prefetch_test.go's deadline-loop idiom for waiting on
// background prefetch to land.
func waitForCachedPage(t *testing.T, s *Session, i int) image.Image {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if img, ok := s.cache.Get(i); ok {
			return img
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("page %d did not appear in cache within timeout", i)
	return nil
}

// TestSession_SetDisplayCap_CapsSubsequentlyPrefetchedPages_NotOnDemand
// is the central behavior this whole feature exists for: a page reached
// via prefetch gets downscaled to the cap, but a page reached via the
// synchronous on-demand path (PeekPage/SetCurrentPage on a cache miss)
// never does, regardless of the cap.
func TestSession_SetDisplayCap_CapsSubsequentlyPrefetchedPages_NotOnDemand(t *testing.T) {
	store := newTestStore(t)
	path := newRealImagePageZip(t, sixLargePages())
	s, err := Open(path, "displaycap-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	// Let Open's own initial (uncapped) prefetch of page 1 land first --
	// otherwise SetDisplayCap's re-prefetch below could race an
	// in-flight uncapped decode that Prefetcher's pending-set dedup has
	// already claimed, which would land in the cache after the capped
	// one and make this test flaky for reasons unrelated to what it's
	// actually checking.
	waitForCachedPage(t, s, 1)

	s.SetDisplayCap(200, 150)

	img := waitForCachedPage(t, s, 1)
	if b := img.Bounds(); b.Dx() != 200 || b.Dy() != 150 {
		t.Fatalf("prefetched page 1 bounds = %v, want exactly 200x150 (capped, aspect-preserving scale of 800x600)", b)
	}

	// Page 5 sits outside prefetch's lookahead window from page 0
	// (lookahead=4 reaches only pages 1-4), so it's never been
	// prefetched -- PeekPage decodes it synchronously via the uncapped
	// on-demand path.
	onDemand, err := s.PeekPage(5)
	if err != nil {
		t.Fatalf("PeekPage(5) error = %v", err)
	}
	if b := onDemand.Bounds(); b.Dx() != 800 || b.Dy() != 600 {
		t.Errorf("on-demand page 5 bounds = %v, want unchanged 800x600 (on-demand decode must stay uncapped)", b)
	}
}

// TestSession_SetDisplayCap_NoOp_DoesNotClearCache confirms a
// SetDisplayCap call with the same w,h as the current cap (e.g. a
// window resize that settles back to its previous size) is a true
// no-op -- checked synchronously, with no polling needed, precisely
// because a real cap change WOULD clear the cache immediately.
func TestSession_SetDisplayCap_NoOp_DoesNotClearCache(t *testing.T) {
	store := newTestStore(t)
	path := newRealImagePageZip(t, sixLargePages())
	s, err := Open(path, "displaycap-noop-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	s.SetDisplayCap(200, 150)
	waitForCachedPage(t, s, 1)

	s.SetDisplayCap(200, 150) // same values again -- must be a no-op

	if _, ok := s.cache.Get(1); !ok {
		t.Error("page 1 evicted by a same-value SetDisplayCap call, want the cache left untouched (no-op)")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `.\test-quiet.ps1 ./engine/comic/... -run TestSession_SetDisplayCap -v`
Expected: FAIL to compile: `s.SetDisplayCap undefined (type *Session has no field or method SetDisplayCap)`

- [ ] **Step 3: Create displaycap.go**

Create `engine/comic/displaycap.go`:

```go
package comic

import "sync"

// displayCap is the shared, mutable target size Prefetcher-sourced page
// decodes are downscaled to fit within -- 0,0 means uncapped (decode at
// full native resolution, today's behavior). Shared by pointer between
// Session and its pageDecoder so a later SetDisplayCap call is visible
// to in-flight and future Prefetcher.Ahead calls without re-constructing
// either.
type displayCap struct {
	mu   sync.Mutex
	w, h int
}

func (d *displayCap) get() (w, h int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.w, d.h
}

// set reports whether w,h actually differ from the previous value --
// Session.SetDisplayCap uses this to skip clearing the cache on a
// no-op call (e.g. a resize that settles back to the same size).
func (d *displayCap) set(w, h int) (changed bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	changed = d.w != w || d.h != h
	d.w, d.h = w, h
	return changed
}

// SetDisplayCap sets the target size Prefetcher-sourced page decodes
// are downscaled to fit within -- called by internal/reader whenever
// the reader window's content size changes (debounced there). w,h <= 0
// means uncapped. A no-op if the cap didn't actually change (e.g. a
// resize that settles back to its previous size) -- otherwise clears
// the whole page cache (since every previously-cached prefetched page
// was sized for the *old* cap, and may now be too small -- or, if the
// cap shrank, unnecessarily large, though that case isn't incorrect,
// just wasteful until it's naturally evicted) and re-triggers prefetch
// from the current page so nearby pages are redecoded at the new cap
// promptly.
func (s *Session) SetDisplayCap(w, h int) {
	if !s.displayCap.set(w, h) {
		return
	}
	s.cache.Clear()
	s.prefetchForward(s.current)
}
```

- [ ] **Step 4: Wire displayCap through session.go**

In `engine/comic/session.go`, add a `displayCap` field to the `Session` struct:

```go
type Session struct {
	hash       string
	arc        archive.Archive
	progress   *progress.Store
	writer     *yacreader.Writer
	cache      *cache.LRU
	prefetch   *cache.Prefetcher
	displayCap *displayCap
	current    int
	read       bool // mirrors the Progress Store's row; see SetCurrentPage's auto-unmark
}
```

In `Open`, construct it and pass it to `pageDecoder` before constructing the `Prefetcher`:

```go
	c := cache.NewLRU(lookahead + lookbehind + 1)
	dc := &displayCap{}
	pf := cache.NewPrefetcher(pageDecoder{arc: arc, cap: dc}, c, 2)

	s := &Session{hash: hash, arc: arc, progress: store, writer: writer, cache: c, prefetch: pf, displayCap: dc, current: current, read: read}
	s.prefetchForward(current)
	return s, nil
}
```

Update `pageDecoder` and its `DecodePage` method:

```go
type pageDecoder struct {
	arc archive.Archive
	cap *displayCap
}

func (d pageDecoder) PageCount() int { return len(d.arc.Pages()) }

func (d pageDecoder) DecodePage(i int) (image.Image, error) {
	img, err := decodeArchivePage(d.arc, i)
	if err != nil {
		return nil, err
	}
	if w, h := d.cap.get(); w > 0 && h > 0 {
		img = downscaleToFit(img, w, h)
	}
	return img, nil
}
```

Update `decodeArchivePage`'s doc comment (it currently promises identical pixels between a prefetch-sourced hit and an on-demand decode -- no longer true):

```go
// decodeArchivePage fetches page i's raw bytes from arc and decodes them
// into pixels, at full native resolution. This is the one place archive
// I/O and image decoding are combined -- both pageDecoder.DecodePage
// (the Prefetcher's background path, which additionally downscales to
// the current displayCap afterward -- see SetDisplayCap) and
// Session.pageImage's synchronous on-demand fallback go through it. A
// prefetch-sourced cache hit is therefore NOT always pixel-identical to
// an on-demand decode of the same page: prefetch-sourced entries may be
// downscaled to fit the reader window, while on-demand decodes never
// are.
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `.\test-quiet.ps1 ./engine/comic/... -v`
Expected: `ok` (all of `engine/comic`)

- [ ] **Step 6: Commit**

```bash
git add engine/comic/displaycap.go engine/comic/displaycap_test.go engine/comic/session.go
git commit -m "engine/comic: cap prefetch-sourced page decodes to display size"
```

---

## Task 4: `internal/reader` -- `pageArea` reports real size changes

**Files:**
- Modify: `internal/reader/pagearea.go`
- Test: `internal/reader/pagearea_test.go`

- [ ] **Step 1: Write the failing test**

Add to `internal/reader/pagearea_test.go`:

```go
func TestPageArea_Resize_FiresOnSizeChangedOnlyOnActualChange(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newTestPageArea(t, left, right, color.Black, func(tapZone) {})
	var got []fyne.Size
	p.SetOnSizeChanged(func(size fyne.Size) { got = append(got, size) })
	_ = test.NewTempWindow(t, p)
	got = nil // discard whatever size the window's own initial layout produced

	p.Resize(fyne.NewSize(300, 100))
	if len(got) != 1 || got[0] != fyne.NewSize(300, 100) {
		t.Fatalf("after first Resize(300,100), got = %v, want exactly one call with (300,100)", got)
	}

	p.Resize(fyne.NewSize(300, 100)) // identical size again
	if len(got) != 1 {
		t.Errorf("after a same-size Resize, got = %v, want still just the one earlier call (no new firing)", got)
	}

	p.Resize(fyne.NewSize(400, 150))
	if len(got) != 2 || got[1] != fyne.NewSize(400, 150) {
		t.Fatalf("after a real size change, got = %v, want a second call with (400,150)", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `.\test-quiet.ps1 ./internal/reader/... -run TestPageArea_Resize -v`
Expected: FAIL to compile: `p.SetOnSizeChanged undefined (type *pageArea has no field or method SetOnSizeChanged)`

- [ ] **Step 3: Implement**

In `internal/reader/pagearea.go`, add `onSizeChanged` to the `pageArea` struct's callback fields:

```go
	onZoneTapped          func(zone tapZone)
	onScrolled            func(deltaY float32)
	onMouseActivity       func()
	onSizeChanged         func(size fyne.Size)
```

Add the setter, next to `SetOnMouseActivity`:

```go
func (p *pageArea) SetOnSizeChanged(f func(size fyne.Size)) {
	p.onSizeChanged = f
}
```

Add the `Resize` override, after `MouseOut`:

```go
// Resize overrides widget.BaseWidget's default so an actual size change
// (not e.g. a same-size layout re-run) can notify onSizeChanged --
// pageArea is the sole layer that determines the window's content size
// (see newView's doc comment), so Fyne already calls this on every
// window resize.
func (p *pageArea) Resize(size fyne.Size) {
	changed := size != p.Size()
	p.BaseWidget.Resize(size)
	if changed && p.onSizeChanged != nil {
		p.onSizeChanged(size)
	}
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `.\test-quiet.ps1 ./internal/reader/... -run TestPageArea -v`
Expected: `ok`

- [ ] **Step 5: Commit**

```bash
git add internal/reader/pagearea.go internal/reader/pagearea_test.go
git commit -m "internal/reader: pageArea reports real size changes"
```

---

## Task 5: `internal/reader`/`internal/enginestate` -- debounced resize wiring

Depends on Task 3 (`Session.SetDisplayCap`) and Task 4 (`pageArea.SetOnSizeChanged`).

**Files:**
- Modify: `internal/reader/view.go`
- Modify: `internal/enginestate/state.go`
- Test: `internal/reader/view_test.go`

- [ ] **Step 1: Extend the Engine interface and fakeEngine**

In `internal/reader/view.go`, add to the `Engine` interface:

```go
type Engine interface {
	NextPage() (image.Image, error)
	PrevPage() (image.Image, error)
	SetCurrentPage(i int) (image.Image, error)
	PeekPage(i int) (image.Image, error)
	PageCount() int
	CurrentPage() int
	MarkRead() error
	CloseComic() error
	IsAnimatedPage(i int) bool
	AnimatedPageBytes(i int) ([]byte, error)
	SetDisplayCap(w, h int)
}
```

In `internal/enginestate/state.go`, add the pass-through right after the existing `AnimatedPageBytes` one-liner:

```go
func (s *State) SetDisplayCap(w, h int) { s.session.SetDisplayCap(w, h) }
```

In `internal/reader/view_test.go`, add tracking fields to `fakeEngine` (next to `closeCalled`/`markReadCalled`):

```go
	setDisplayCapCalls int
	lastDisplayCapW    int
	lastDisplayCapH    int
```

And the method, next to `CloseComic`:

```go
func (f *fakeEngine) SetDisplayCap(w, h int) {
	f.setDisplayCapCalls++
	f.lastDisplayCapW = w
	f.lastDisplayCapH = h
}
```

Run: `.\test-quiet.ps1 ./internal/reader/... ./internal/enginestate/... ./cmd/... -v`
Expected: builds clean (this step only restores compilation after the interface change -- no new test yet)

- [ ] **Step 2: Write the failing View-level tests**

Add to `internal/reader/view_test.go`:

```go
// TestView_RapidResizes_CollapseToSingleSetDisplayCap confirms the
// debounce actually collapses a burst of resizes (e.g. a drag-resize)
// into one Engine.SetDisplayCap call carrying only the final settled
// size, not one call per intermediate frame.
func TestView_RapidResizes_CollapseToSingleSetDisplayCap(t *testing.T) {
	original := resizeDebounceDelay
	resizeDebounceDelay = 20 * time.Millisecond
	defer func() { resizeDebounceDelay = original }()

	_ = test.NewApp()
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, pending := newTestView(win, worker, engine, testPage(), func() {})

	v.pageArea.Resize(fyne.NewSize(300, 200))
	v.pageArea.Resize(fyne.NewSize(310, 205))
	v.pageArea.Resize(fyne.NewSize(320, 210))

	drainOne(t, pending)

	if engine.setDisplayCapCalls != 1 {
		t.Fatalf("SetDisplayCap called %d times, want 1 (rapid resizes must collapse into one)", engine.setDisplayCapCalls)
	}
	if engine.lastDisplayCapW != 320 || engine.lastDisplayCapH != 210 {
		t.Errorf("SetDisplayCap(%d, %d), want (320, 210) (the final settled size)", engine.lastDisplayCapW, engine.lastDisplayCapH)
	}
}

// TestView_CloseComicThen_StopsResizeDebounceTimer is the regression
// test for a real, easily-reachable bug: without stopping
// resizeDebounceTimer, resizing the window and then immediately backing
// out of the comic within the debounce window leaves the timer pending.
// It fires after CloseComic has already cleared enginestate.State's
// session, and SetDisplayCap's pass-through has no nil-guard (matching
// this codebase's established convention that Session methods assume an
// open comic is the caller's responsibility) -- so the stale callback
// would panic on a nil session if closeComicThen didn't Stop() it, the
// same way it already stops barsHideTimer/cursorHideTimer.
func TestView_CloseComicThen_StopsResizeDebounceTimer(t *testing.T) {
	original := resizeDebounceDelay
	resizeDebounceDelay = 20 * time.Millisecond
	defer func() { resizeDebounceDelay = original }()

	_ = test.NewApp()
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, pending := newTestView(win, worker, engine, testPage(), func() {})

	v.pageArea.Resize(fyne.NewSize(300, 200)) // schedules a pending debounce timer

	v.closeComicThen(func() {})
	drainOne(t, pending) // the CloseComic dispatch itself

	// Long enough for the debounce timer to have fired if it wasn't
	// stopped -- if it fires, onPageAreaResized's v.dispatch lands here.
	time.Sleep(resizeDebounceDelay + 20*time.Millisecond)

	select {
	case <-pending:
		t.Fatal("resizeDebounceTimer fired after closeComicThen -- must be stopped, else a stale SetDisplayCap call could panic on a nil session")
	default:
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `.\test-quiet.ps1 ./internal/reader/... -run TestView_RapidResizes -v`
Expected: FAIL -- `engine.setDisplayCapCalls` stays 0 (nothing wired up yet)

- [ ] **Step 4: Implement the debounce wiring**

In `internal/reader/view.go`, add `resizeDebounceDelay` next to the file's other shrinkable-for-tests `var` delays (after `scrollPageTurnCooldown`):

```go
// resizeDebounceDelay is how long a window resize must settle before
// onPageAreaResized actually pushes the new size down to the Engine --
// a drag-resize fires many Resize calls in quick succession, and
// clearing+re-prefetching the whole page cache on every single one
// would be wasteful and could visibly stall the UI. A var, not a
// const, so tests can shrink it instead of actually waiting.
var resizeDebounceDelay = 300 * time.Millisecond
```

Add `resizeDebounceTimer` to the `View` struct, next to `barsHideTimer`:

```go
	barsHideTimer         *time.Timer
	resizeDebounceTimer   *time.Timer
```

In `newView`, wire the callback and the one-time bootstrap call right after the existing `pageArea` callback wiring:

```go
	v.pageArea.SetOnScrolled(v.pageAreaScrolled)
	v.pageArea.SetOnMouseActivity(v.showCursor)
	v.pageArea.SetOnSizeChanged(v.onPageAreaResized)
	v.onPageAreaResized(win.Canvas().Size())
```

Add `onPageAreaResized` as a method, next to `pageAreaScrolled`:

```go
// onPageAreaResized is pageArea's onSizeChanged callback -- called
// whenever the reader window's content size actually changes (see
// pageArea.Resize). Debounced: only the last size within
// resizeDebounceDelay of quiet actually reaches the Engine via
// Engine.SetDisplayCap, so a drag-resize doesn't clear+re-prefetch the
// whole page cache on every intermediate frame. time.AfterFunc's own
// callback runs on its own goroutine, not the UI goroutine, so it's
// wrapped in v.dispatch before touching v.state.
func (v *View) onPageAreaResized(size fyne.Size) {
	if v.resizeDebounceTimer != nil {
		v.resizeDebounceTimer.Stop()
	}
	v.resizeDebounceTimer = time.AfterFunc(resizeDebounceDelay, func() {
		v.dispatch(func() {
			v.state.SetDisplayCap(int(size.Width), int(size.Height))
		})
	})
}
```

In `closeComicThen`, stop the timer alongside the existing two:

```go
	if v.cursorHideTimer != nil {
		v.cursorHideTimer.Stop()
	}
	if v.resizeDebounceTimer != nil {
		v.resizeDebounceTimer.Stop()
	}
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `.\test-quiet.ps1 ./internal/reader/... -v`
Expected: `ok` (all of `internal/reader` -- confirms the interface/wiring change didn't break any existing test)

Also run: `.\test-quiet.ps1 ./internal/enginestate/... -v`
Expected: `ok`

- [ ] **Step 6: Commit**

```bash
git add internal/reader/view.go internal/reader/view_test.go internal/enginestate/state.go
git commit -m "internal/reader: debounce window resize into Engine.SetDisplayCap"
```

---

## Task 6: Full verification

**Files:** none (verification only)

- [ ] **Step 1: Run the full CI-equivalent check**

Run: `.\verify.ps1`
Expected: `go build ./...`, `go vet ./...`, `gofmt -l .` (no output), and `go test ./...` all pass.

- [ ] **Step 2: Run with the race detector**

This change touches `engine/cache` (`LRU.Clear`, called from a different goroutine path than `Get`/`Put` normally see) and adds a new `sync.Mutex`-protected type (`displayCap`) read from `Prefetcher`'s background workers and written from the UI goroutine -- exactly the shape CLAUDE.md calls out as needing `-race`, not just a plain pass.

Run: `.\verify.ps1 -Race`
Expected: passes with no data races reported.

- [ ] **Step 3: Manual GUI smoke test**

This is a background/memory behavior change with (per the design doc) no intended visible difference, so a screenshot comparison isn't the useful check here -- the useful check is that resizing doesn't break navigation or crash the app.

```bash
.\build-gui.ps1
.\run-gui.ps1 -LogPath scratch\gui.log
```

Manually (or via `send-keys.ps1`): open a comic, resize the window a few times (including a drag-resize, if doing this by hand), navigate forward/back several pages across a resize. Confirm: no crash, pages still display, `scratch\gui.log` has no unexpected errors/panics.

- [ ] **Step 4: Report results to the user**

No commit for this task -- it's verification-only. Summarize the `verify.ps1` / `verify.ps1 -Race` / manual smoke test results back to the user.
