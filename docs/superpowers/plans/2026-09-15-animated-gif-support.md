# Animated GIF Support Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make `.gif` comic pages actually play as looping animations in the reader, instead of hitting the inline "page can not be loaded" card they hit today.

**Architecture:** `engine/comic.Session` classifies any `.gif` page as animated, skips the normal decode/cache/prefetch pipeline for it, and exposes two new methods (`IsAnimatedPage`, `AnimatedPageBytes`) so `internal/reader` can fetch raw bytes and hand them to a `fyne.io/x/fyne` `AnimatedGif` widget, which decodes and plays the frames itself. `Session`'s existing `image.Image`-returning methods are unchanged in shape — for a GIF page they return a bounds-only placeholder (from a cheap `gif.DecodeConfig` header read) so the reader's existing wide-page/spread-layout math keeps working unmodified.

**Tech Stack:** Go, Fyne v2.8.0, `fyne.io/x/fyne` (new dependency), stdlib `image/gif`.

**Spec:** `docs/superpowers/specs/2026-09-15-animated-gif-support-design.md` — read this first; this plan implements it task-by-task and doesn't repeat its rationale.

---

## Task 1: Add the `fyne.io/x/fyne` dependency

**Files:**
- Modify: `go.mod`, `go.sum`

- [ ] **Step 1: Add the dependency**

```bash
go get fyne.io/x/fyne@latest
```

This pulls in `fyne.io/x/fyne` (confirmed during design to resolve cleanly against this project's `go 1.25.0` / `fyne.io/fyne/v2 v2.8.0`, no version conflicts).

- [ ] **Step 2: Verify the build still works**

Run: `.\verify.ps1`
Expected: builds, vets, and tests all pass exactly as before (this step only adds an unused dependency to `go.mod`/`go.sum` — nothing imports it yet).

- [ ] **Step 3: Commit**

```bash
git add go.mod go.sum
git commit -m "$(cat <<'EOF'
build: add fyne.io/x/fyne dependency for animated GIF support

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 2: GIF-page detection in `engine/comic`

**Files:**
- Create: `engine/comic/animated.go`
- Test: `engine/comic/animated_test.go`

- [ ] **Step 1: Write the failing test**

```go
// engine/comic/animated_test.go
package comic

import "testing"

func TestIsAnimatedPageName(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"page1.gif", true},
		{"page1.GIF", true},
		{"folder/page1.gif", true},
		{"page1.png", false},
		{"page1.jpg", false},
		{"page1.gif.png", false},
	}
	for _, c := range cases {
		if got := isAnimatedPageName(c.name); got != c.want {
			t.Errorf("isAnimatedPageName(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `.\test.ps1 ./engine/comic/... -run TestIsAnimatedPageName -v`
Expected: FAIL with `undefined: isAnimatedPageName`

- [ ] **Step 3: Write minimal implementation**

```go
// engine/comic/animated.go
package comic

import "strings"

// isAnimatedPageName reports whether name (an archive entry's path) is a
// GIF page -- every .gif page is treated as animated, regardless of
// whether it actually has more than one frame. See
// docs/superpowers/specs/2026-09-15-animated-gif-support-design.md.
func isAnimatedPageName(name string) bool {
	return strings.HasSuffix(strings.ToLower(name), ".gif")
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `.\test.ps1 ./engine/comic/... -run TestIsAnimatedPageName -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add engine/comic/animated.go engine/comic/animated_test.go
git commit -m "$(cat <<'EOF'
engine/comic: add GIF-page extension detection

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 3: Bounds-only placeholder for GIF pages, wired into `pageImage`

This replaces the full decode/cache path for a GIF-classified index with a cheap header-only read, and skips the LRU cache entirely for it — the core of the "no decode/buffer dance" decision.

**Files:**
- Modify: `engine/comic/animated.go`
- Modify: `engine/comic/session.go:242-252` (`pageImage`)
- Test: `engine/comic/animated_test.go`

- [ ] **Step 1: Add a shared GIF-bytes test helper**

Add to `engine/comic/animated_test.go` (used by this task and Task 5):

```go
import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"testing"
)

// testGIFBytes returns w x h multi-frame GIF-encoded bytes (frames >= 1),
// small and solid-colored -- content doesn't matter for these tests, only
// that it's valid, decodable GIF data with known dimensions.
func testGIFBytes(t *testing.T, w, h, frames int) []byte {
	t.Helper()
	g := &gif.GIF{}
	for i := 0; i < frames; i++ {
		img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.White, color.Black})
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatalf("gif.EncodeAll() error = %v", err)
	}
	return buf.Bytes()
}
```

- [ ] **Step 2: Add a test archive builder combining static + GIF pages**

Add to `engine/comic/animated_test.go`:

```go
import (
	"archive/zip"
	"image/png"
	"os"
	"path/filepath"
)

// buildTestArchiveWithGIF creates a temp .cbz with pages in this order:
// page1.png (10x10), page2.gif (20x8, 3 frames), page3.png (10x10).
// Returns the archive's path.
func buildTestArchiveWithGIF(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "with_gif.cbz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("os.Create() error = %v", err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	writePNG := func(name string, w, h int) {
		fw, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip.Create(%q) error = %v", name, err)
		}
		if err := png.Encode(fw, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
			t.Fatalf("png.Encode(%q) error = %v", name, err)
		}
	}
	writePNG("page1.png", 10, 10)
	gw, err := zw.Create("page2.gif")
	if err != nil {
		t.Fatalf("zip.Create(page2.gif) error = %v", err)
	}
	if _, err := gw.Write(testGIFBytes(t, 20, 8, 3)); err != nil {
		t.Fatalf("write page2.gif error = %v", err)
	}
	writePNG("page3.png", 10, 10)

	if err := zw.Close(); err != nil {
		t.Fatalf("zip writer Close() error = %v", err)
	}
	return path
}
```

- [ ] **Step 3: Write the failing test**

```go
func TestSession_GIFPage_ReturnsPlaceholderBoundsAndSkipsCache(t *testing.T) {
	store := newTestStore(t)
	s, err := Open(buildTestArchiveWithGIF(t), "gifhash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	img, err := s.PeekPage(1) // page2.gif, 20x8
	if err != nil {
		t.Fatalf("PeekPage(1) error = %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 20 || b.Dy() != 8 {
		t.Errorf("PeekPage(1).Bounds() = %v, want 20x8", b)
	}
	if _, ok := s.cache.Get(1); ok {
		t.Error("cache.Get(1) ok = true, GIF page should never be cached")
	}
}
```

- [ ] **Step 4: Run test to verify it fails**

Run: `.\test.ps1 ./engine/comic/... -run TestSession_GIFPage_ReturnsPlaceholderBoundsAndSkipsCache -v`
Expected: FAIL — bounds will be wrong (the page currently fails to decode entirely via the generic `image.Decode` registry, since `image/gif` is never blank-imported)

- [ ] **Step 5: Implement the placeholder type and wire it into `pageImage`**

Add to `engine/comic/animated.go`:

```go
import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
)

// animatedPageBounds is a placeholder image.Image for a GIF page: its
// Bounds() reflect a cheap header-only read (gif.DecodeConfig, no pixel
// decode), used only by wide-page auto-detect and spread-layout math,
// which read nothing but Bounds(). At/ColorModel must never be called
// for real pixel data -- there is none behind this value.
type animatedPageBounds struct {
	w, h int
}

func (a animatedPageBounds) ColorModel() color.Model { return color.RGBAModel }
func (a animatedPageBounds) Bounds() image.Rectangle { return image.Rect(0, 0, a.w, a.h) }
func (a animatedPageBounds) At(x, y int) color.Color {
	panic("comic: animatedPageBounds.At called -- this placeholder carries no pixel data, see its doc comment")
}

// animatedPagePlaceholder returns page i's bounds-only placeholder,
// reading just the GIF header via image/gif's own gif.DecodeConfig --
// called directly against that package, not the generic
// image.Decode/image.DecodeConfig registry dispatch, which has no GIF
// decoder registered (this codebase blank-imports only image/jpeg and
// image/png -- see session.go's imports).
func (s *Session) animatedPagePlaceholder(i int) (image.Image, error) {
	data, err := s.arc.PageBytes(i)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	cfg, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	return animatedPageBounds{w: cfg.Width, h: cfg.Height}, nil
}
```

Modify `pageImage` in `engine/comic/session.go`:

```go
func (s *Session) pageImage(i int) (image.Image, error) {
	if isAnimatedPageName(s.arc.Pages()[i].Name) {
		return s.animatedPagePlaceholder(i)
	}
	if img, ok := s.cache.Get(i); ok {
		return img, nil
	}
	img, err := decodeArchivePage(s.arc, i)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	s.cache.Put(i, img)
	return img, nil
}
```

- [ ] **Step 6: Run test to verify it passes**

Run: `.\test.ps1 ./engine/comic/... -run TestSession_GIFPage_ReturnsPlaceholderBoundsAndSkipsCache -v`
Expected: PASS

- [ ] **Step 7: Run the full package suite (regression check)**

Run: `.\test-quiet.ps1 ./engine/comic/...`
Expected: `ok` — `sample.cbz`/`sample.cbr` have no `.gif` pages, so existing tests are unaffected.

- [ ] **Step 8: Commit**

```bash
git add engine/comic/animated.go engine/comic/animated_test.go engine/comic/session.go
git commit -m "$(cat <<'EOF'
engine/comic: bounds-only placeholder for GIF pages, skip cache

pageImage now returns a header-only-decoded placeholder for a GIF page
instead of failing (image/gif was never registered with the generic
image.Decode dispatch this codebase uses for jpg/png). The placeholder
carries real bounds but no pixel data -- it exists only so wide-page
auto-detect and spread-layout math keep working unmodified. GIF pages
are never put in the decoded-image LRU cache.

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 4: Exclude GIF pages from prefetch

**Files:**
- Modify: `engine/comic/session.go:257-263` (`prefetchForward`)
- Test: `engine/comic/animated_test.go`

- [ ] **Step 1: Write the failing test**

```go
func TestSession_PrefetchForward_SkipsGIFPages(t *testing.T) {
	store := newTestStore(t)
	// page1.png, page2.gif, page3.png -- current=0 puts both page2 (gif)
	// and page3 (static) within lookahead range.
	s, err := Open(buildTestArchiveWithGIF(t), "gifhash2", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if _, ok := s.cache.Get(2); ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, ok := s.cache.Get(2); !ok {
		t.Fatal("page3 (static, within lookahead) was never prefetched")
	}
	// Give any (incorrect) attempt to prefetch the GIF page time to land.
	time.Sleep(50 * time.Millisecond)
	if _, ok := s.cache.Get(1); ok {
		t.Error("cache.Get(1) ok = true, GIF page should never be prefetched/cached")
	}
}
```

Add `"time"` to `engine/comic/animated_test.go`'s imports.

- [ ] **Step 2: Run test to verify it fails**

Run: `.\test.ps1 ./engine/comic/... -run TestSession_PrefetchForward_SkipsGIFPages -v`
Expected: PASS on the first assertion, but this test should still be written before Step 3's fix -- run it now to confirm it at least compiles and page3 prefetches; the point of this task is to *guarantee* page2 is never attempted, which today happens to hold only because the generic decode fails silently, not because it's excluded. Proceed to Step 3 regardless.

- [ ] **Step 3: Update `prefetchForward` to skip GIF-classified indices**

```go
// prefetchForward kicks off background decoding of the pages ahead of i.
// It never prefetches backward -- "warmth" behind the current page comes
// entirely from the LRU cache's capacity, not from active prefetching.
// GIF-classified pages are excluded: they're never decoded into the
// cache at all (see pageImage), so asking the Prefetcher to attempt one
// would just waste an archive read every navigation for nothing.
func (s *Session) prefetchForward(i int) {
	total := len(s.arc.Pages())
	var pages []int
	for p := i + 1; p <= i+lookahead; p++ {
		if p < 0 || p >= total {
			continue
		}
		if isAnimatedPageName(s.arc.Pages()[p].Name) {
			continue
		}
		pages = append(pages, p)
	}
	s.prefetch.Ahead(pages)
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `.\test.ps1 ./engine/comic/... -run TestSession_PrefetchForward_SkipsGIFPages -v`
Expected: PASS

- [ ] **Step 5: Run the full package suite (regression check)**

Run: `.\test-quiet.ps1 ./engine/comic/...`
Expected: `ok`

- [ ] **Step 6: Commit**

```bash
git add engine/comic/session.go engine/comic/animated_test.go
git commit -m "$(cat <<'EOF'
engine/comic: exclude GIF pages from prefetch

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 5: `Session.IsAnimatedPage` / `AnimatedPageBytes`

**Files:**
- Modify: `engine/comic/animated.go`
- Test: `engine/comic/animated_test.go`

- [ ] **Step 1: Write the failing tests**

```go
func TestSession_IsAnimatedPage(t *testing.T) {
	store := newTestStore(t)
	s, err := Open(buildTestArchiveWithGIF(t), "gifhash3", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	cases := []struct {
		i    int
		want bool
	}{
		{0, false}, // page1.png
		{1, true},  // page2.gif
		{2, false}, // page3.png
		{-1, false},
		{99, false},
	}
	for _, c := range cases {
		if got := s.IsAnimatedPage(c.i); got != c.want {
			t.Errorf("IsAnimatedPage(%d) = %v, want %v", c.i, got, c.want)
		}
	}
}

func TestSession_AnimatedPageBytes(t *testing.T) {
	store := newTestStore(t)
	s, err := Open(buildTestArchiveWithGIF(t), "gifhash4", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	data, err := s.AnimatedPageBytes(1)
	if err != nil {
		t.Fatalf("AnimatedPageBytes(1) error = %v", err)
	}
	cfg, err := gif.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("returned bytes aren't valid GIF data: %v", err)
	}
	if cfg.Width != 20 || cfg.Height != 8 {
		t.Errorf("decoded GIF dims = %dx%d, want 20x8", cfg.Width, cfg.Height)
	}

	if _, err := s.AnimatedPageBytes(-1); err == nil {
		t.Error("AnimatedPageBytes(-1) error = nil, want out-of-range error")
	}
	if _, err := s.AnimatedPageBytes(99); err == nil {
		t.Error("AnimatedPageBytes(99) error = nil, want out-of-range error")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `.\test.ps1 ./engine/comic/... -run "TestSession_IsAnimatedPage|TestSession_AnimatedPageBytes" -v`
Expected: FAIL with `s.IsAnimatedPage undefined` / `s.AnimatedPageBytes undefined`

- [ ] **Step 3: Implement both methods**

Add to `engine/comic/animated.go`:

```go
// IsAnimatedPage reports whether page i is a GIF page. Out-of-range i
// returns false rather than panicking, matching this method's role as a
// cheap check callers make before deciding how to fetch a page.
func (s *Session) IsAnimatedPage(i int) bool {
	if i < 0 || i >= s.PageCount() {
		return false
	}
	return isAnimatedPageName(s.arc.Pages()[i].Name)
}

// AnimatedPageBytes returns page i's raw archive bytes, fetched fresh on
// every call -- no caching, no prefetch, by design (see the design doc's
// "no decode/buffer dance" decision: an animated page's frames are never
// retained by the Engine layer). Only ever intended to be called for an
// index where IsAnimatedPage(i) is true; behavior otherwise is not part
// of this method's contract.
func (s *Session) AnimatedPageBytes(i int) ([]byte, error) {
	if i < 0 || i >= s.PageCount() {
		return nil, fmt.Errorf("page index %d out of range (0-%d)", i, s.PageCount()-1)
	}
	data, err := s.arc.PageBytes(i)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	return data, nil
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `.\test.ps1 ./engine/comic/... -run "TestSession_IsAnimatedPage|TestSession_AnimatedPageBytes" -v`
Expected: PASS

- [ ] **Step 5: Run the full package suite and race detector**

Run: `.\test-quiet.ps1 ./engine/comic/...`
Expected: `ok`
Run: `.\verify.ps1 -Race`
Expected: full suite passes under `-race` (this package touches `*sql.DB`/cache concurrency, per CLAUDE.md's "Concurrency gotchas")

- [ ] **Step 6: Commit**

```bash
git add engine/comic/animated.go engine/comic/animated_test.go
git commit -m "$(cat <<'EOF'
engine/comic: add IsAnimatedPage/AnimatedPageBytes to Session

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 6: Thread the new methods through `Engine`, `enginestate.State`, `fakeEngine`

**Files:**
- Modify: `internal/reader/view.go:84-93` (`Engine` interface)
- Modify: `internal/enginestate/state.go:221-227`
- Modify: `internal/reader/view_test.go:77-146` (`fakeEngine`)

- [ ] **Step 1: Extend the `Engine` interface**

In `internal/reader/view.go`:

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
}
```

- [ ] **Step 2: Add pass-through methods to `enginestate.State`**

In `internal/enginestate/state.go`, alongside the existing pass-through block:

```go
func (s *State) IsAnimatedPage(i int) bool               { return s.session.IsAnimatedPage(i) }
func (s *State) AnimatedPageBytes(i int) ([]byte, error) { return s.session.AnimatedPageBytes(i) }
```

- [ ] **Step 3: Run build to confirm the interface is satisfied**

Run: `.\verify.ps1`
Expected: FAIL — `internal/reader/view_test.go`'s `fakeEngine` no longer satisfies `Engine` (missing methods)

- [ ] **Step 4: Extend `fakeEngine`**

In `internal/reader/view_test.go`:

```go
type fakeEngine struct {
	pages          []image.Image
	current        int
	nextErr        error
	prevErr        error
	seekErr        error
	peekErr        error
	markReadErr    error
	closeErr       error
	closeCalled    bool
	markReadCalled bool

	// animated maps a page index to whether it's a GIF page; animBytes
	// gives that page's raw bytes when animated is true. animBytesErr,
	// if set, is returned by AnimatedPageBytes for any index.
	animated      map[int]bool
	animBytes     map[int][]byte
	animBytesErr  error
}

func (f *fakeEngine) IsAnimatedPage(i int) bool { return f.animated[i] }

func (f *fakeEngine) AnimatedPageBytes(i int) ([]byte, error) {
	if f.animBytesErr != nil {
		return nil, f.animBytesErr
	}
	return f.animBytes[i], nil
}
```

- [ ] **Step 5: Run build to confirm it compiles**

Run: `.\verify.ps1`
Expected: builds and all existing tests pass (new `fakeEngine` fields default to nil maps/nil error, so `IsAnimatedPage` returns `false` and `AnimatedPageBytes` returns `(nil, nil)` for every existing test that doesn't set them -- no behavior change for them).

- [ ] **Step 6: Commit**

```bash
git add internal/reader/view.go internal/enginestate/state.go internal/reader/view_test.go
git commit -m "$(cat <<'EOF'
internal/reader: thread IsAnimatedPage/AnimatedPageBytes through Engine

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 7: `pageArea` gains animated-GIF widget slots

This is the largest single-file task: `pageArea`/`pageSpreadLayout` currently hardcode two `*canvas.Image` slots; this task adds a second widget per slot and reworks both positioning and mode-selection to be widget-generic.

**Files:**
- Modify: `internal/reader/pagearea.go`
- Modify: `internal/reader/pagearea_test.go`

- [ ] **Step 1: Add the `xwidget` import**

In `internal/reader/pagearea.go`, add to imports:

```go
xwidget "fyne.io/x/fyne/widget"
```

(Aliased because `fyne.io/x/fyne/widget`'s package name, `widget`, collides with `fyne.io/fyne/v2/widget`, already imported in this file.)

- [ ] **Step 2: Add the new fields and constructor params**

```go
type pageArea struct {
	widget.BaseWidget
	left, right           *canvas.Image
	leftGIF, rightGIF     *xwidget.AnimatedGif
	seamLine              *canvas.Rectangle
	moreIcon              *widget.Icon
	leftError, rightError *pageLoadError
	bg                    *canvas.Rectangle
	dismissOverlay        *canvas.Rectangle
	onZoneTapped          func(zone tapZone)
	onScrolled            func(deltaY float32)
	onMouseActivity       func()
}

func newPageArea(left, right *canvas.Image, leftGIF, rightGIF *xwidget.AnimatedGif, bgColor color.Color, onZoneTapped func(zone tapZone)) *pageArea {
	p := &pageArea{
		left:           left,
		right:          right,
		leftGIF:        leftGIF,
		rightGIF:       rightGIF,
		seamLine:       canvas.NewRectangle(pageSpreadSeamColor),
		moreIcon:       widget.NewIcon(theme.ContentRedoIcon()),
		leftError:      newPageLoadError(),
		rightError:     newPageLoadError(),
		bg:             canvas.NewRectangle(bgColor),
		dismissOverlay: canvas.NewRectangle(pageAreaDismissOverlayColor),
		onZoneTapped:   onZoneTapped,
	}
	p.seamLine.Hide()
	p.moreIcon.Hide()
	p.dismissOverlay.Hide()
	p.leftGIF.Hide()
	p.rightGIF.Hide()
	p.ExtendBaseWidget(p)
	return p
}
```

- [ ] **Step 3: Grow `CreateRenderer`'s object list**

```go
func (p *pageArea) CreateRenderer() fyne.WidgetRenderer {
	spread := container.New(pageSpreadLayout{}, p.left, p.right, p.leftGIF, p.rightGIF, p.seamLine, p.moreIcon, p.leftError, p.rightError)
	return widget.NewSimpleRenderer(container.NewStack(p.bg, spread, p.dismissOverlay))
}
```

- [ ] **Step 4: Rework `pageSpreadLayout.Layout`'s object extraction, dimension math, and mode-selection**

Replace `layoutFlushAgainstSeam` and `layoutBalancedSpread` to separate "what gets positioned" (a `fyne.CanvasObject`, either the static image or the GIF widget) from "what its bounds come from" (always the `*canvas.Image`, which View keeps populated with real-or-placeholder bounds regardless of which widget is actually visible):

```go
// activeSlot returns gif if it's the currently visible widget for this
// slot, else img -- exactly one of the two is ever visible at once (see
// View.showPageSlot in view.go).
func activeSlot(img *canvas.Image, gif *xwidget.AnimatedGif) fyne.CanvasObject {
	if gif.Visible() {
		return gif
	}
	return img
}

// layoutFlushAgainstSeam contain-fits dims' bounds into box and pushes
// obj (the slot's actually-visible widget -- a *canvas.Image or an
// *xwidget.AnimatedGif) flush against the seam side (right edge for the
// left page, seamSide=true; left edge for the right page, seamSide=false),
// so any letterbox leftover lands on the outer edge instead of splitting
// around obj. dims is always the slot's *canvas.Image, whose .Image field
// carries real-or-placeholder bounds even when obj is actually the GIF
// widget -- see View.showPageSlot.
func layoutFlushAgainstSeam(obj fyne.CanvasObject, dims *canvas.Image, boxPos fyne.Position, boxSize fyne.Size, seamSide bool) fyne.Size {
	displaySize := containFitSize(dims.Image, boxSize.Width, boxSize.Height)

	x := boxPos.X
	if seamSide {
		x = boxPos.X + boxSize.Width - displaySize.Width
	}
	y := boxPos.Y + (boxSize.Height-displaySize.Height)/2
	obj.Move(fyne.NewPos(x, y))
	obj.Resize(displaySize)
	return displaySize
}

// layoutBalancedSpread lays out leftObj/rightObj (each slot's actually-
// visible widget) at their own natural (full-height) widths, using
// leftDims/rightDims (always the *canvas.Image) for aspect-ratio math --
// see layoutFlushAgainstSeam's doc comment for why dims and obj can
// differ. Returns the seam x position, shifted off totalWidth's midpoint
// so the leftover space splits evenly as outer padding on both sides.
// Falls back to scaling both down together (by the same factor) if their
// combined natural width can't fit.
func layoutBalancedSpread(leftObj, rightObj fyne.CanvasObject, leftDims, rightDims *canvas.Image, totalWidth, boxHeight float32) float32 {
	fallback := totalWidth / 2
	leftWidth := naturalWidthAtHeight(leftDims.Image, boxHeight, fallback)
	rightWidth := naturalWidthAtHeight(rightDims.Image, boxHeight, fallback)

	height := boxHeight
	if sum := leftWidth + rightWidth; sum > totalWidth && sum > 0 {
		scale := totalWidth / sum
		leftWidth *= scale
		rightWidth *= scale
		height *= scale
	}

	outerPadding := (totalWidth - leftWidth - rightWidth) / 2
	y := (boxHeight - height) / 2
	seamX := outerPadding + leftWidth

	leftObj.Move(fyne.NewPos(outerPadding, y))
	leftObj.Resize(fyne.NewSize(leftWidth, height))

	rightObj.Move(fyne.NewPos(seamX, y))
	rightObj.Resize(fyne.NewSize(rightWidth, height))

	return seamX
}
```

Now rework `Layout` itself -- object indices shift (leftGIF/rightGIF inserted at 2,3), and every branch's positioning target plus the right-hidden mode-selection condition change:

```go
func (pageSpreadLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	left, right := objects[0].(*canvas.Image), objects[1].(*canvas.Image)
	leftGIF, rightGIF := objects[2].(*xwidget.AnimatedGif), objects[3].(*xwidget.AnimatedGif)
	seam, moreIcon := objects[4].(*canvas.Rectangle), objects[5].(*widget.Icon)
	leftError, rightError := objects[6].(*pageLoadError), objects[7].(*pageLoadError)

	leftObj := activeSlot(left, leftGIF)
	rightObj := activeSlot(right, rightGIF)
	rightVisible := right.Visible() || rightGIF.Visible()

	if moreIcon.Visible() {
		half := size.Width / 2
		leftSize := layoutFlushAgainstSeam(leftObj, left, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), true)

		seam.Show()
		seam.Move(fyne.NewPos(half, 0))
		seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))

		// moreIcon mirrors left's rendered width (leftSize); leftError
		// centers over the full half box instead -- deliberately different.
		centerIn(moreIcon, fyne.NewPos(half, 0), fyne.NewSize(leftSize.Width, size.Height), fyne.NewSize(moreIndicatorIconSize, moreIndicatorIconSize))
		if leftError.Visible() {
			centerIn(leftError, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), leftError.MinSize())
		}
		return
	}

	if !rightVisible {
		seam.Hide()
		leftObj.Move(fyne.NewPos(0, 0))
		leftObj.Resize(size)
		if leftError.Visible() {
			centerIn(leftError, fyne.NewPos(0, 0), size, leftError.MinSize())
		}
		return
	}

	if leftError.Visible() || rightError.Visible() {
		// A failed slot has no aspect ratio to negotiate width against --
		// layoutBalancedSpread's natural-width math squeezes the good
		// page into a narrow column instead. Use the same fixed-half-box
		// treatment as the moreIcon branch above.
		half := size.Width / 2
		layoutFlushAgainstSeam(leftObj, left, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), true)
		layoutFlushAgainstSeam(rightObj, right, fyne.NewPos(half, 0), fyne.NewSize(half, size.Height), false)

		seam.Show()
		seam.Move(fyne.NewPos(half, 0))
		seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))

		if leftError.Visible() {
			centerIn(leftError, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), leftError.MinSize())
		}
		if rightError.Visible() {
			centerIn(rightError, fyne.NewPos(half, 0), fyne.NewSize(half, size.Height), rightError.MinSize())
		}
		return
	}

	seamX := layoutBalancedSpread(leftObj, rightObj, left, right, size.Width, size.Height)

	seam.Show()
	seam.Move(fyne.NewPos(seamX, 0))
	seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))
}
```

- [ ] **Step 5: Update all existing `newPageArea(...)` call sites in `pagearea_test.go`**

Add a helper near the top of `internal/reader/pagearea_test.go` (add `xwidget "fyne.io/x/fyne/widget"` to its imports):

```go
// newTestPageArea builds a pageArea with throwaway AnimatedGif widgets,
// for the many existing tests here that don't exercise animated-page
// behavior specifically (see TestPageArea_Layout_Animated* below for
// those).
func newTestPageArea(t *testing.T, left, right *canvas.Image, bgColor color.Color, onZoneTapped func(tapZone)) *pageArea {
	t.Helper()
	leftGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) (left) error = %v", err)
	}
	rightGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) (right) error = %v", err)
	}
	return newPageArea(left, right, leftGIF, rightGIF, bgColor, onZoneTapped)
}
```

Then replace every existing call. All 28 existing call sites match one of two exact patterns; use your editor's find-and-replace (both replacements add `t, ` as the new first argument and switch the function name):

- `newPageArea(left, right, color.Black, func(zone tapZone) {` → `newTestPageArea(t, left, right, color.Black, func(zone tapZone) {`
- `newPageArea(left, right, color.Black, func(tapZone) {})` → `newTestPageArea(t, left, right, color.Black, func(tapZone) {})`

- [ ] **Step 6: Run build to confirm it compiles**

Run: `.\verify.ps1`
Expected: builds; `pagearea_test.go`'s existing tests should all still pass unmodified in behavior (a freshly-constructed, `Hide()`-defaulted `AnimatedGif` never becomes the active slot unless a test explicitly shows it).

- [ ] **Step 7: Write new tests for the animated-slot behavior**

Add to `internal/reader/pagearea_test.go`:

```go
// TestPageArea_Layout_LeftAnimated_PositionsGIFWidgetUsingImageBounds
// covers the core new mechanism: when leftGIF is the visible widget for
// the left slot (left itself hidden), pageSpreadLayout must still read
// aspect-ratio bounds from left.Image and apply the resulting position/
// size to leftGIF, not to left.
func TestPageArea_Layout_LeftAnimated_PositionsGIFWidgetUsingImageBounds(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 20, 10)) // 2:1 aspect
	left.Hide()
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	leftGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}
	leftGIF.Show()
	rightGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}

	p := newPageArea(left, right, leftGIF, rightGIF, color.Black, func(tapZone) {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	// Single-page mode: leftGIF should fill the whole area, matching
	// TestPageArea_Layout_RightHidden_LeftFillsFullWidth's expectation for
	// the static-image equivalent.
	if got := leftGIF.Size(); got != fyne.NewSize(300, 100) {
		t.Errorf("leftGIF.Size() = %v, want (300, 100)", got)
	}
	if got := leftGIF.Position(); got != (fyne.Position{}) {
		t.Errorf("leftGIF.Position() = %v, want (0, 0)", got)
	}
}

// TestPageArea_Layout_RightAnimated_CountsAsVisibleForSpreadMode covers
// the mode-selection fix: a right slot showing rightGIF (not right
// itself) must still be treated as two-page mode, not single-page.
func TestPageArea_Layout_RightAnimated_CountsAsVisibleForSpreadMode(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	leftGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}
	rightGIF, err := xwidget.NewAnimatedGifFromResource(nil)
	if err != nil {
		t.Fatalf("NewAnimatedGifFromResource(nil) error = %v", err)
	}
	rightGIF.Show()

	p := newPageArea(left, right, leftGIF, rightGIF, color.Black, func(tapZone) {})
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if !p.seamLine.Visible() {
		t.Error("seamLine.Visible() = false with rightGIF shown, want true (two-page mode)")
	}
}
```

- [ ] **Step 8: Run test to verify both pass**

Run: `.\test.ps1 ./internal/reader/... -run "TestPageArea_Layout_LeftAnimated_PositionsGIFWidgetUsingImageBounds|TestPageArea_Layout_RightAnimated_CountsAsVisibleForSpreadMode" -v`
Expected: PASS

- [ ] **Step 9: Run the full package suite**

Run: `.\test-quiet.ps1 ./internal/reader/...`
Expected: `ok` (this will still show build errors from `view.go`'s now-stale `newPageArea` call site -- that's fixed in Task 9; if this fails only on `view.go`/`view_test.go` compile errors, that's expected at this point in the plan and not a regression in `pagearea.go` itself. If you want a clean `ok` here, you can temporarily skip ahead and do Task 9's `newPageArea` call-site fix first, then return -- either order is fine since these are independent files.)

- [ ] **Step 10: Commit**

```bash
git add internal/reader/pagearea.go internal/reader/pagearea_test.go
git commit -m "$(cat <<'EOF'
internal/reader: add animated-GIF widget slots to pageArea

pageArea now holds an AnimatedGif widget alongside each static image
slot. pageSpreadLayout's positioning and right-hidden/single-page-mode
detection both generalize to whichever of the pair is actually visible,
while aspect-ratio math keeps reading bounds from the (possibly hidden)
canvas.Image, which View always keeps populated with real-or-placeholder
dimensions.

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 8: `spreadResolution` carries animated-page bytes

**Files:**
- Modify: `internal/reader/spread.go:96-101` (`spreadResolution`)

- [ ] **Step 1: Add the new fields**

`resolveArbitrary`/`resolveFrom` themselves are unchanged (per the design's "additive, minimal diff" decision) -- these fields are populated by their View-level callers in Task 10, not inside spread.go.

```go
type spreadResolution struct {
	left, right             int
	leftImg, rightImg       image.Image
	hasRight, showMore      bool
	leftFailed, rightFailed bool
	// leftAnimBytes/rightAnimBytes hold a slot's raw GIF bytes when it's
	// an animated page, populated by the View-level caller after
	// resolution (see view_autodetect.go) -- nil for a static page or
	// for a slot that's not actually displayed (hasRight false, or the
	// showMore deferred-page case).
	leftAnimBytes, rightAnimBytes []byte
}
```

- [ ] **Step 2: Run build to confirm it still compiles**

Run: `.\verify.ps1`
Expected: builds (new fields default to nil, unused by anything yet)

- [ ] **Step 3: Commit**

```bash
git add internal/reader/spread.go
git commit -m "$(cat <<'EOF'
internal/reader: add animated-bytes fields to spreadResolution

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 9: `View` gains GIF widgets and `showSpread` routes to them

**Files:**
- Modify: `internal/reader/view.go`

- [ ] **Step 1: Add the `xwidget` import**

Add `xwidget "fyne.io/x/fyne/widget"` to `internal/reader/view.go`'s imports.

- [ ] **Step 2: Add `View` fields and a constructor helper**

```go
pageImageLeft     *canvas.Image
pageImageRight    *canvas.Image
pageGIFLeft       *xwidget.AnimatedGif
pageGIFRight      *xwidget.AnimatedGif
pageArea          *pageArea
```

(Insert `pageGIFLeft`/`pageGIFRight` right after `pageImageRight` in the existing field block, `view.go:202-204`.)

Add next to `newReaderPageImage` (`view.go:445-450`):

```go
// newReaderPageGIF constructs an initially-empty AnimatedGif widget --
// mirrors newReaderPageImage's role for the static path. The
// nil-resource error case can't occur (fyne.io/x/fyne's LoadResource
// always returns a nil error for a nil resource), so it's deliberately
// discarded here rather than threaded through every call site.
func newReaderPageGIF() *xwidget.AnimatedGif {
	g, _ := xwidget.NewAnimatedGifFromResource(nil)
	return g
}
```

- [ ] **Step 3: Wire construction in `newView`**

Replace `view.go:371-374`:

```go
v.pageImageLeft = newReaderPageImage()
v.pageImageRight = newReaderPageImage()
v.pageImageRight.Hide()
v.pageGIFLeft = newReaderPageGIF()
v.pageGIFRight = newReaderPageGIF()
v.pageArea = newPageArea(v.pageImageLeft, v.pageImageRight, v.pageGIFLeft, v.pageGIFRight, backgroundColor(!opts.BackgroundBlack), v.pageAreaTapped)
```

- [ ] **Step 4: Rework `showSpread`'s signature and body**

Replace `view.go:498-530`:

```go
// showSpread displays left (and right, if hasRight -- or the "more"
// indicator instead of right, if showMore). leftAnimBytes/rightAnimBytes
// are non-nil exactly when that slot is an animated GIF page (see
// View.fetchAnimBytes) -- showPageSlot routes each slot to either the
// static canvas.Image (setting .Image directly, which skips
// canvas.Image.Refresh()'s own image.Decode call -- the whole point of
// prefetching decoded pixels instead of raw bytes is wasted if Fyne just
// re-decodes them here anyway) or the AnimatedGif widget. pageArea.Refresh()
// (not just the child widgets' own Refresh) is what makes pageSpreadLayout
// recompute for right's new Visible() state -- same reasoning as showBars'
// v.barsLayer.Refresh() call: a child's own Show()/Hide() doesn't itself
// trigger its parent container's Layout.
func (v *View) showSpread(left, right image.Image, hasRight, showMore, leftFailed, rightFailed bool, leftAnimBytes, rightAnimBytes []byte) {
	leftFailed = v.showPageSlot(v.pageImageLeft, v.pageGIFLeft, left, leftFailed, leftAnimBytes)
	if hasRight {
		rightFailed = v.showPageSlot(v.pageImageRight, v.pageGIFRight, right, rightFailed, rightAnimBytes)
	} else {
		v.pageImageRight.Image = nil
		v.pageImageRight.Hide()
		v.pageGIFRight.Stop()
		v.pageGIFRight.Hide()
	}
	v.pageArea.ShowMoreIndicator(showMore)
	v.pageArea.SetLoadErrors(leftFailed, rightFailed)
	v.pageArea.Refresh()
	v.progressBar.SetCurrentPage(v.state.CurrentPage())
	v.progressRing.SetProgress(float64(v.state.CurrentPage()+1) / float64(v.state.PageCount()))
	v.progressRing.SetPage(v.state.CurrentPage())
	v.syncContinueIndicator()
}

// showPageSlot displays one spread slot: a static image (img, optionally
// border-cropped) when animBytes is nil, or an animated GIF (raw bytes,
// no border-crop -- see the design's border-detection decision) when
// animBytes is non-nil. Returns the slot's actual failed state, which can
// differ from the failed argument: a GIF page whose bytes fetched fine
// but whose frame data doesn't actually decode (a LoadResource error, or
// an empty byte slice -- see below) is also a failure, even though every
// earlier SetCurrentPage/PeekPage/AnimatedPageBytes call already
// succeeded -- gif.DecodeConfig's header-only read (see engine/comic's
// animatedPagePlaceholder) can succeed on data whose frame blocks are
// later found corrupt.
//
// pageImg.Image is always set to img, even on the animated path, since
// pageArea's spread-layout math reads bounds off pageImg regardless of
// which widget ends up visible (see pagearea.go's activeSlot). img is
// only ever the bounds-only GIF placeholder (whose At() panics if
// Fyne's render pass actually samples it) when the slot is animated --
// but animBytes and failed are set independently (AnimatedPageBytes is a
// second, separate arc.PageBytes read from the one behind the
// placeholder, and can fail on its own -- see View.fetchAnimBytes), so a
// failed slot must never call pageImg.Show() even when animBytes is nil:
// img could still be that placeholder from an animated page whose
// second read failed.
func (v *View) showPageSlot(pageImg *canvas.Image, pageGIF *xwidget.AnimatedGif, img image.Image, failed bool, animBytes []byte) bool {
	pageImg.Image = img
	if failed {
		pageGIF.Stop()
		pageGIF.Hide()
		pageImg.Hide()
		return true
	}
	if animBytes == nil {
		if v.detectBorders {
			pageImg.Image = cropToContent(img, v.borderSensitive)
		}
		pageGIF.Stop()
		pageGIF.Hide()
		pageImg.Show()
		return false
	}

	pageGIF.Stop()
	// LoadResource silently no-ops (nil error, pageGIF's internal image
	// stays nil) for a zero-length resource -- fyne.io/x/fyne's own
	// LoadResource treats "no content" as "nothing to show," not an
	// error. Treat it as a failure here too: Start() would otherwise
	// nil-pointer-panic reading that internal image's bounds.
	if len(animBytes) == 0 {
		pageGIF.Hide()
		pageImg.Hide()
		return true
	}
	if err := pageGIF.LoadResource(fyne.NewStaticResource("page.gif", animBytes)); err != nil {
		pageGIF.Hide()
		pageImg.Hide()
		return true
	}
	pageImg.Hide()
	pageGIF.Show()
	pageGIF.Start()
	// Start() is a no-op if this widget's previous animation (the same
	// instance is reused across navigations -- see the design's "widgets
	// are reused" decision) hasn't yet noticed the Stop() call above and
	// exited its background goroutine. That goroutine only checks
	// isStopping() once per frame, right before drawing it (see
	// fyne.io/x/fyne's AnimatedGif.Start()), so a same-tick Stop()-then-
	// Start() on a still-playing widget reliably loses that race -- it's
	// not the rare timing window the design doc's "Known risk" section
	// describes, it's the deterministic common case for consecutive
	// animated-page navigation, and left unaddressed it would freeze
	// every animated-to-animated page turn on the new GIF's first frame.
	// Retry shortly after, comfortably past a typical GIF frame delay;
	// if the first Start() actually succeeded (arriving from a static
	// page, or this slot's widget was never running), the retry's
	// Start() is a safe no-op too (also isRunning()-guarded). This is a
	// single-shot heuristic, not a guarantee -- a GIF whose current frame
	// has an unusually long delay (well past 200ms) could still lose the
	// race. Accepted for v1 given real comic-page GIFs are typically fast
	// frame-rate; Task 11's manual verification step specifically checks
	// for this, and a second/longer retry is a reasonable follow-up if
	// that check ever finds it wanting.
	//
	// The retry checks Visible() before calling Start() -- without that
	// guard, a Stop() that actually lands (the goroutine really exits,
	// isRunning() flips back to false) just before this retry fires would
	// have the retry resurrect a fresh playback goroutine regardless of
	// whether anything still wants this widget showing. That matters most
	// right after closeComicThen (see Task 9 Step 7): Stop() there is the
	// same fire-and-forget call, so it can easily still be "pending" when
	// the user backs out, only to actually succeed a moment later --
	// exactly when this retry would otherwise fire and leak a new
	// goroutine on a widget whose View has already been handed off.
	// closeComicThen also Hide()s both widgets for this reason, so the
	// retry sees Visible()==false and skips. In the legitimate two-GIFs-
	// in-a-row case this guards nothing unwanted: the slot is still
	// Show()n by the time its own retry fires.
	go func() {
		time.Sleep(200 * time.Millisecond)
		v.dispatch(func() {
			if pageGIF.Visible() {
				pageGIF.Start()
			}
		})
	}()
	return false // failed is already known false here -- the top-of-function check returned early otherwise
}
```

- [ ] **Step 5: Add `fetchAnimBytes` and update the initial single-page-mode call site**

Add near `showSpread`:

```go
// fetchAnimBytes returns page i's raw GIF bytes if it's an animated
// page, or (nil, nil) for a static one. Called from every worker-
// goroutine closure that resolves a spread (turnToSpreadPlain,
// turnToSpreadAuto, resolveFromAndShow), alongside the existing
// SetCurrentPage/PeekPage calls, so the archive fetch (including a .cbr
// page's full non-solid-archive rescan, see engine/archive/rar.go) stays
// off the UI goroutine like every other Engine round trip in this file --
// AnimatedGif.LoadResource's own decode, called later from showPageSlot
// on the UI goroutine, can't be avoided the same way (see the design
// doc's Error handling/Threading section).
func (v *View) fetchAnimBytes(i int) ([]byte, error) {
	if !v.state.IsAnimatedPage(i) {
		return nil, nil
	}
	return v.state.AnimatedPageBytes(i)
}
```

Replace `view.go:412-417`'s single-page-mode branch:

```go
if v.pageMode == PageDisplaySingle {
	// Single-page mode keeps this instant, zero-round-trip path:
	// firstPage was already fetched by enginestate.State.OpenComic
	// before this View was constructed (see this func's own doc
	// comment), so there's nothing left to fetch for the static case.
	// The animated-bytes fetch below is a small synchronous exception
	// (same accepted one-time-UI-thread-cost precedent as border
	// detection's crop in this same call) -- a failure here folds into
	// firstFailed, routing to the same inline error card.
	firstFailed := opts.FirstPageFailed
	var firstAnimBytes []byte
	if !firstFailed && v.state.IsAnimatedPage(v.state.CurrentPage()) {
		b, err := v.state.AnimatedPageBytes(v.state.CurrentPage())
		if err != nil {
			firstFailed = true
		} else {
			firstAnimBytes = b
		}
	}
	v.showSpread(opts.FirstPage, nil, false, false, firstFailed, false, firstAnimBytes, nil)
} else {
```

- [ ] **Step 6: Update `spreadResult` and `turnToSpreadPlain`**

Replace `view.go:1000-1061`:

```go
type spreadResult struct {
	left, right             image.Image
	hasRight                bool
	leftFailed, rightFailed bool
	leftAnimBytes, rightAnimBytes []byte
}

func (v *View) turnToSpreadPlain(target int) {
	if v.busy {
		return
	}
	total := v.state.PageCount()
	if target < 0 || target >= total {
		return
	}
	left, right, hasRight := spreadFor(v.pageMode, total, target)

	v.busy = true
	v.worker.Submit(func() (any, error) {
		leftImg, err := v.state.SetCurrentPage(left)
		leftFailed := false
		if err != nil {
			if !errors.Is(err, comic.ErrPageLoadFailed) {
				return nil, err
			}
			leftFailed = true
		}
		leftAnimBytes, err := v.fetchAnimBytes(left)
		if err != nil {
			leftFailed = true
			leftAnimBytes = nil
		}

		var rightImg image.Image
		var rightAnimBytes []byte
		rightFailed := false
		if hasRight {
			rightImg, err = v.state.PeekPage(right)
			if err != nil {
				if !errors.Is(err, comic.ErrPageLoadFailed) {
					return nil, err
				}
				rightFailed = true
			}
			rightAnimBytes, err = v.fetchAnimBytes(right)
			if err != nil {
				rightFailed = true
				rightAnimBytes = nil
			}
		}
		if err := v.syncCurrentPageForSpread(target, left, right, hasRight, total); err != nil {
			return nil, err
		}
		return spreadResult{left: leftImg, right: rightImg, hasRight: hasRight, leftFailed: leftFailed, rightFailed: rightFailed,
			leftAnimBytes: leftAnimBytes, rightAnimBytes: rightAnimBytes}, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			v.busy = false
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			res := result.(spreadResult)
			v.showSpread(res.left, res.right, res.hasRight, false, res.leftFailed, res.rightFailed, res.leftAnimBytes, res.rightAnimBytes)
		})
	})
}
```

- [ ] **Step 7: Stop both GIF widgets when the reader closes**

Nothing else in this task ever calls `Stop()` on `pageGIFLeft`/`pageGIFRight` after construction. `AnimatedGif.Start()`'s background goroutine loops forever for a `LoopCount == 0` GIF (`image/gif`'s "loop forever" default, the common case for real animated GIFs) — leaving the reader (`back()` or `skipComic()`, both funneled through `closeComicThen`) while an animated page is on screen would otherwise leak that goroutine, plus the decoded frame data and the whole `View`/`pageArea` tree it keeps alive, for the rest of the process's life. This is the everyday "read a comic, its GIF page is on screen, press Back" path, not an edge case — given CLAUDE.md's documented low tolerance for exactly this bug class, fix it now rather than deferring to manual QA.

`closeComicThen` must also `Hide()` both widgets here, not just `Stop()` them — `showPageSlot`'s delayed-retry `Start()` (Step 4 above) checks `pageGIF.Visible()` before resurrecting a widget specifically so that a `Stop()` landing successfully (goroutine actually exits, `isRunning()` flips back to `false`) just before a pending retry fires doesn't get followed by that retry calling `Start()` again on a widget whose `View` has already been torn down -- see Step 4's comment for why `Stop()` alone can't prevent this (it's fire-and-forget, and a retry that lands *after* `Stop()` has actually taken effect is exactly the case the retry exists to handle for a still-open reader). `Hide()`-ing here is what tells that same retry the slot is no longer active, regardless of timing.

Also amend `closeComicThen`'s existing doc comment (`view.go:1138-1148`, directly above the function) to add a sentence noting it now stops/hides both GIF widgets too, alongside its existing description of clearing the key handler and stopping the bars-hide timer.

Add to the top of `closeComicThen` (`view.go:1149`), alongside the existing timer-stopping calls:

```go
func (v *View) closeComicThen(then func()) {
	v.win.Canvas().SetOnTypedKey(nil)
	if v.barsHideTimer != nil {
		v.barsHideTimer.Stop()
	}
	if v.cursorHideTimer != nil {
		v.cursorHideTimer.Stop()
	}
	v.pageGIFLeft.Stop()
	v.pageGIFLeft.Hide()
	v.pageGIFRight.Stop()
	v.pageGIFRight.Hide()
	v.forceShowCursor()
	v.worker.Submit(func() (any, error) {
		return nil, v.state.CloseComic()
	}, func(_ any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
			}
			then()
		})
	})
}
```

- [ ] **Step 8: Update the two direct `showSpread` calls in `view_test.go`**

Besides `view_autodetect.go` (fixed in Task 10), two existing tests in `internal/reader/view_test.go` also call `v.showSpread(...)` directly with the old 6-arg form and must be updated now or the build stays broken after Task 10 too:

`view_test.go:503`, inside `TestView_ShowSpread_LoadErrors_DrivePageAreaCard`:

```go
v.showSpread(nil, testPage(), true, false, true, false, nil, nil)
```

`view_test.go:905`, inside `TestView_ShowSpread_ShowMoreCase_RightStaysHiddenWhenDetectBordersOn`:

```go
v.showSpread(testBorderedPage(), testBorderedPage(), false, true, false, false, nil, nil)
```

Both just append `, nil, nil` (no animated content in either test) — neither test's assertions change.

- [ ] **Step 9: Run build**

Run: `.\verify.ps1`
Expected: FAIL — `view_autodetect.go`'s two `showSpread` calls still pass the old 6-arg form. Fixed in Task 10; confirm the *only* remaining errors are in `view_autodetect.go` before moving on.

- [ ] **Step 10: Commit**

```bash
git add internal/reader/view.go internal/reader/view_test.go
git commit -m "$(cat <<'EOF'
internal/reader: View routes animated GIF pages to AnimatedGif widgets

showSpread/showPageSlot now decide per-slot whether to show a static
image or start an AnimatedGif's playback loop, skipping border-crop for
the animated case. Raw GIF bytes are fetched inside each worker-goroutine
closure (turnToSpreadPlain here; view_autodetect.go next), keeping the
archive read off the UI goroutine -- only the widget's own decode+first
paint, which fyne-x performs synchronously inside LoadResource, remains
on the UI thread by third-party design (see the spec's Threading note).
A LoadResource decode failure now surfaces as a normal failed slot
instead of panicking on a nil image in Start(); a reused widget's
Start() also gets a delayed retry, since it reliably no-ops if the
previous animation's background goroutine hasn't yet noticed Stop().
closeComicThen now stops and hides both GIF widgets too, so leaving the
reader while an animated page is on screen doesn't leak its playback
goroutine -- the delayed retry above also checks Visible() before
resurrecting a widget, so a Stop() that lands just after the reader has
already closed can't undo this by restarting a new goroutine on it.

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 10: Auto-detect path (`view_autodetect.go`) fetches animated bytes

**Files:**
- Modify: `internal/reader/view_autodetect.go`

- [ ] **Step 1: Update `turnToSpreadAuto`**

Replace `view_autodetect.go:34-55`:

```go
v.busy = true
v.worker.Submit(func() (any, error) {
	res, err := resolveArbitrary(v.pageMode, total, target, v.state.SetCurrentPage, v.state.PeekPage)
	if err != nil {
		return nil, err
	}
	res.leftAnimBytes, err = v.fetchAnimBytes(res.left)
	if err != nil {
		res.leftFailed = true
		res.leftAnimBytes = nil
	}
	if res.hasRight {
		res.rightAnimBytes, err = v.fetchAnimBytes(res.right)
		if err != nil {
			res.rightFailed = true
			res.rightAnimBytes = nil
		}
	}
	if err := v.syncCurrentPageForSpread(target, res.left, res.right, res.hasRight, total); err != nil {
		return nil, err
	}
	return res, nil
}, func(result any, err error) {
	v.dispatch(func() {
		v.busy = false
		if err != nil {
			dialog.ShowError(err, v.win)
			return
		}
		res := result.(spreadResolution)
		v.spreadAnchors = []int{res.left}
		v.curSpread = res
		v.showSpread(res.leftImg, res.rightImg, res.hasRight, res.showMore, res.leftFailed, res.rightFailed, res.leftAnimBytes, res.rightAnimBytes)
	})
})
```

- [ ] **Step 2: Update `resolveFromAndShow`**

Replace `view_autodetect.go:119-146`:

```go
func (v *View) resolveFromAndShow(anchor int, push bool) {
	v.busy = true
	total := v.state.PageCount()
	v.worker.Submit(func() (any, error) {
		res, err := resolveFrom(v.pageMode, total, anchor, v.state.SetCurrentPage, v.state.PeekPage)
		if err != nil {
			return nil, err
		}
		res.leftAnimBytes, err = v.fetchAnimBytes(res.left)
		if err != nil {
			res.leftFailed = true
			res.leftAnimBytes = nil
		}
		if res.hasRight {
			res.rightAnimBytes, err = v.fetchAnimBytes(res.right)
			if err != nil {
				res.rightFailed = true
				res.rightAnimBytes = nil
			}
		}
		if err := v.syncCurrentPageForSpread(anchor, res.left, res.right, res.hasRight, total); err != nil {
			return nil, err
		}
		return res, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			v.busy = false
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			res := result.(spreadResolution)
			if push {
				v.spreadAnchors = append(v.spreadAnchors, res.left)
			}
			v.curSpread = res
			v.showSpread(res.leftImg, res.rightImg, res.hasRight, res.showMore, res.leftFailed, res.rightFailed, res.leftAnimBytes, res.rightAnimBytes)
		})
	})
}
```

- [ ] **Step 3: Run full build and test suite**

Run: `.\verify.ps1`
Expected: builds clean, `go vet`/`gofmt -l .` clean, all tests pass.

- [ ] **Step 4: Commit**

```bash
git add internal/reader/view_autodetect.go
git commit -m "$(cat <<'EOF'
internal/reader: auto-detect spread path fetches animated GIF bytes

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

---

## Task 11: End-to-end reader test + full regression pass

**Files:**
- Test: `internal/reader/view_test.go`

- [ ] **Step 1: Write an end-to-end test using `fakeEngine`'s new fields**

These follow `TestView_ShowSpread_LoadErrors_DrivePageAreaCard`'s existing construction pattern (`view_test.go:498-509`): `newTestView(win, worker, state, firstPage, onBack) (*View, chan func())`, with a plain `test.NewTempWindow(t, widget.NewLabel(""))` window and a `nil` worker (these tests call `showSpread` directly, never going through `v.worker.Submit`).

```go
func TestView_ShowSpread_AnimatedPage_StartsGIFWidgetAndHidesStaticImage(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	v.showSpread(testPage(), nil, false, false, false, false, testGIFBytes(t, 8, 8, 2), nil)

	if !v.pageGIFLeft.Visible() {
		t.Error("pageGIFLeft.Visible() = false, want true for an animated page")
	}
	if v.pageImageLeft.Visible() {
		t.Error("pageImageLeft.Visible() = true, want false while pageGIFLeft is showing")
	}
	if v.pageArea.leftError.Visible() {
		t.Error("leftError.Visible() = true, want false for valid GIF data")
	}
}

func TestView_ShowSpread_StaticPage_HidesGIFWidget(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	// First show an animated page, then a static one -- pageGIFLeft must
	// end up hidden and stopped, not left showing a stale frame.
	v.showSpread(testPage(), nil, false, false, false, false, testGIFBytes(t, 4, 4, 2), nil)
	v.showSpread(testPage(), nil, false, false, false, false, nil, nil)

	if v.pageGIFLeft.Visible() {
		t.Error("pageGIFLeft.Visible() = true, want false after switching to a static page")
	}
	if !v.pageImageLeft.Visible() {
		t.Error("pageImageLeft.Visible() = false, want true for a static page")
	}
}

// TestView_ShowSpread_CorruptGIFBytes_ShowsErrorCard covers
// showPageSlot's LoadResource error path: gif.DecodeConfig (the header
// read behind IsAnimatedPage/the placeholder) can succeed on data whose
// frame blocks are later found corrupt by gif.DecodeAll (which
// LoadResource calls internally) -- that must surface as a normal failed
// slot, not panic.
func TestView_ShowSpread_CorruptGIFBytes_ShowsErrorCard(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	validHeader := testGIFBytes(t, 8, 8, 1)
	corrupt := validHeader[:len(validHeader)-4] // truncate past the header, into frame data

	v.showSpread(testPage(), nil, false, false, false, false, corrupt, nil)

	if !v.pageArea.leftError.Visible() {
		t.Error("leftError.Visible() = false, want true for corrupt GIF frame data")
	}
	if v.pageGIFLeft.Visible() {
		t.Error("pageGIFLeft.Visible() = true, want false when LoadResource failed")
	}
}

// TestView_ShowSpread_ConsecutiveAnimatedPages_NoRace exercises exactly
// the scenario the delayed-retry Start() in showPageSlot targets: two
// different animated GIFs shown back-to-back on the same reused widget,
// with no wall-clock gap between Stop() and the next LoadResource()+
// Start(). This doesn't assert the retry actually lands (Start()'s
// running state isn't observable from this package -- see the design's
// manual-verification step for that); it exists to catch a data race or
// panic under `go test -race`, not to prove playback resumes.
func TestView_ShowSpread_ConsecutiveAnimatedPages_NoRace(t *testing.T) {
	win := test.NewTempWindow(t, widget.NewLabel(""))
	engine := &fakeEngine{pages: testPages(3)}
	v, _ := newTestView(win, nil, engine, testPage(), func() {})

	for i := 0; i < 5; i++ {
		v.showSpread(testPage(), nil, false, false, false, false, testGIFBytes(t, 4, 4, 3), nil)
	}
}
```

`testGIFBytes` needs a local copy in `internal/reader` (test helpers aren't shared across packages) -- add it near `testPage()`/`testWidePage()` in `view_test.go`:

```go
// testGIFBytes returns w x h multi-frame GIF-encoded bytes -- mirrors
// engine/comic's animated_test.go helper of the same name/purpose (not
// shared across packages; both are small enough to duplicate rather than
// export just for this).
func testGIFBytes(t *testing.T, w, h, frames int) []byte {
	t.Helper()
	g := &gif.GIF{}
	for i := 0; i < frames; i++ {
		img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.White, color.Black})
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatalf("gif.EncodeAll() error = %v", err)
	}
	return buf.Bytes()
}
```

Add `"bytes"` and `"image/gif"` to `view_test.go`'s imports.

Note on `TestView_ShowSpread_CorruptGIFBytes_ShowsErrorCard`'s `corrupt` fixture: truncating 4 bytes off the end of a valid 1-frame GIF is expected to leave `gif.DecodeConfig`'s header-only read (which only consumes the logical screen descriptor + global color table, near the very start of the file) succeeding while `gif.DecodeAll` (which must read through to the trailer byte) fails on the now-incomplete data. If it doesn't reliably fail with this exact truncation amount when you run it, truncate further (e.g. `[:len(validHeader)-20]`) until `LoadResource` actually returns an error -- the point of the test is exercising the error path, not the specific byte count.

- [ ] **Step 2: Run the new tests**

Run: `.\test.ps1 ./internal/reader/... -run "TestView_ShowSpread_AnimatedPage|TestView_ShowSpread_StaticPage|TestView_ShowSpread_CorruptGIFBytes|TestView_ShowSpread_ConsecutiveAnimatedPages" -v`
Expected: PASS

- [ ] **Step 3: Full repo verification, including race detector**

Run: `.\verify.ps1`
Expected: clean build, vet, gofmt, all tests pass
Run: `.\verify.ps1 -Race`
Expected: clean under `-race`. Note that `showPageSlot`'s delayed-retry `Start()` (Task 9 Step 4) spawns a real goroutine reading `pageGIF` and calling `v.dispatch` -- if a GIF page is navigated away from and a *different* comic is opened within that same 200ms window, confirm the retry doesn't touch a `View` that's since been torn down. This is unlikely to be exercised by the automated suite (nothing in it holds a View open across a real 200ms wall-clock gap); treat any `-race` finding here as a real bug to fix, not noise.

- [ ] **Step 4: Commit**

```bash
git add internal/reader/view_test.go
git commit -m "$(cat <<'EOF'
internal/reader: add showSpread animated-page end-to-end tests

Covers the static/animated slot toggle, a corrupt-GIF LoadResource
failure surfacing as a normal failed slot instead of panicking, and a
consecutive-animated-page sequence under -race (targets the delayed-
retry Start() mitigation for a reused, still-playing widget).

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
Claude-Session: https://claude.ai/code/session_01G8fwuThv4xSjnPNBEt3H8P
EOF
)"
```

- [ ] **Step 5: Manual GUI verification (not automated -- per design doc's Testing section)**

The user has said they'll do this step themselves. For reference, it needs:
1. `.\build-gui.ps1`
2. A test library containing a `.cbz`/`.cbr` with at least one real animated `.gif` page.
3. `.\run-gui.ps1`, open that comic, confirm the GIF page actually plays and loops (a screenshot can't show animation — this needs eyes-on).
4. Navigate rapidly back and forth across consecutive GIF pages (rapid key-repeat). This specifically exercises `showPageSlot`'s delayed-retry `Start()` (Task 9 Step 4) — confirm each animated page actually ends up animating (not frozen on its first frame after the retry lands ~200ms later) and that nothing glitches or crashes.
5. Open a comic, navigate to an animated GIF page, then press Back **immediately** (not after a pause) to return to the Library view — this specific timing is what exercises the interaction between `closeComicThen`'s `Stop()`/`Hide()` and `showPageSlot`'s pending delayed retry (Task 9 Steps 4 and 7), not just the leak fix in isolation. Repeat this a handful of times, then check the process's goroutine count hasn't climbed (e.g. via the pprof setup referenced in this codebase's debugging notes, or simply watching Task Manager's handle/thread count stay flat across repeats) — confirms an animated page's playback goroutine is actually gone after backing out, and doesn't get silently resurrected a moment later by the retry.
5. Confirm a static (non-animated) `.gif` page also displays correctly (single frame, no crash) and that switching between a GIF page and a regular jpg/png page looks right in both directions, including in two-page spread mode.

---

## Notes for whoever executes this plan

- Tasks 2-5 (`engine/comic`) and Task 1 (dependency) can happen in any relative order once Task 1 is done, but Tasks 6-11 (`internal/reader`) all depend on Task 5's `Session` methods existing.
- Task 7 (`pagearea.go`) and Task 8 (`spread.go`'s struct field) are independent of each other; both must land before Task 9.
- Steps that say "run `.\verify.ps1` and expect FAIL — fixed in Task N" are intentional: this plan interleaves a few build-breaking intermediate states because the interface (`Engine`) and its two implementations (`enginestate.State`, `fakeEngine`) can't all be updated in a single atomic file edit. Don't stop and debug those expected failures — confirm the failure is exactly the one named, then proceed to the task that fixes it.
