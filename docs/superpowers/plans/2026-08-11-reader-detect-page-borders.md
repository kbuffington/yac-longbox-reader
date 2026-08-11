# Reader Detect Page Borders Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a "Detect page borders" Reading Settings option, off by default, that crops each displayed comic page to its detected artwork content (trimming a uniform-colored margin, auto-detected per page rather than white-only) plus a small fixed padding, before it's shown.

**Architecture:** A pure, Engine-agnostic `cropToContent(img image.Image) image.Image` function in a new `internal/reader/borders.go`, fully unit-testable without any Fyne dependency: samples background color from the page's 4 corners, scans inward from each of the 4 edges independently to find the content box, pads and clamps it, and applies it via `image.Image`'s `SubImage` (a cheap bounds-adjusted view, no pixel copy). `internal/reader/view.go`'s `showSpread` — the single choke point every navigation path already funnels through before an image reaches the screen — gains the crop step, gated on a new `detectBorders` field. No `engine/comic`/`engine/cache` changes, and no caching layer: the crop is cheap enough, and nearly every call site already runs off the Fyne UI goroutine (see the design doc's Performance section for the reasoning).

**Tech Stack:** Go, Fyne v2.8.0, existing `engineworker.Worker`/channel-dispatch test patterns already used throughout `internal/reader`.

**Design doc:** `docs/superpowers/specs/2026-08-11-reader-detect-page-borders-design.md` — read this first; this plan implements it exactly.

**Running tests/builds:** This repo needs `CGO_ENABLED=1` + a MinGW compiler on `PATH` for anything touching `cmd/longbox-reader` (Fyne's desktop driver), and `go test ./...`/`go build ./...`/`go vet ./...` all try to compile everything under `./...`. **Always use the checked-in wrapper scripts instead of typing `go test`/`go build` directly** — `.\test.ps1 <package-pattern> [flags]` for a fast subset-of-packages loop (used in every task below), `.\verify.ps1` for the full CI-equivalent check (build+vet+fmt+test), `.\build-gui.ps1` to build the GUI exe. Typing the env exports inline instead triggers a permission prompt every time; the scripts don't.

---

### Task 1: Config field — `ReaderDetectBorders`

**Files:**
- Modify: `internal/config/config.go`
- Modify: `internal/config/config_test.go`

- [ ] **Step 1: Update the round-trip test to include the new field**

In `internal/config/config_test.go`, add `ReaderDetectBorders: true` to `TestSave_ThenLoad_RoundTrips`'s `want` struct literal (after `ReaderSpreadAutoDetect: true,`, currently line 79):

```go
	want := Config{
		Libraries:                []LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}},
		WindowWidth:              1280,
		WindowHeight:             800,
		WindowMaximized:          true,
		LastFolderPath:           "/Image/Saga",
		HideDuplicateSeriesNames: true,
		HideFileExtensions:       true,
		ReaderBackgroundWhite:    true,
		ReaderPageDisplayMode:    2,
		ReaderSpreadAutoDetect:   true,
		ReaderDetectBorders:      true,
	}
```

- [ ] **Step 2: Run the test to confirm it fails**

Run: `.\test.ps1 ./internal/config/... -run TestSave_ThenLoad_RoundTrips -v`
Expected: FAIL — `Config` has no field `ReaderDetectBorders` (compile error).

- [ ] **Step 3: Add the field to `Config`**

In `internal/config/config.go`, add to the `Config` struct (after `ReaderSpreadAutoDetect`, currently line 84):

```go
	ReaderDetectBorders      bool            `json:"readerDetectBorders,omitempty"`
```

Extend the struct's doc comment (after the `ReaderSpreadAutoDetect` paragraph) with:

```go
// ReaderDetectBorders is the Reading Settings "Detect page borders"
// checkbox (see internal/reader's borders.go/view.go): zero value false
// = off, matching the requested default, so unlike
// ReaderSpreadAutoDetect/HideFileExtensions this field needs no
// brand-new-install seeding -- Go's own zero value already is the
// wanted default, for both new installs and existing users upgrading
// (see docs/superpowers/specs/2026-08-11-reader-detect-page-borders-design.md).
```

- [ ] **Step 4: Run the test to confirm it passes**

Run: `.\test.ps1 ./internal/config/... -v`
Expected: PASS (all config tests, including the updated round-trip).

Also run `gofmt -l internal/config/config.go` — if it prints the filename, run `gofmt -w internal/config/config.go` to fix struct-tag column alignment now.

- [ ] **Step 5: Commit**

```bash
git add internal/config/config.go internal/config/config_test.go
git commit -m "Add ReaderDetectBorders config field"
```

---

### Task 2: `cropToContent` border-detection algorithm

**Files:**
- Create: `internal/reader/borders.go`
- Create: `internal/reader/borders_test.go`

- [ ] **Step 1: Write the failing tests**

Create `internal/reader/borders_test.go`:

```go
package reader

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

// solidImage returns an NRGBA image of size w×h filled with bg, with
// each rectangle in rects painted its given color -- used to build
// synthetic pages with a known, hand-computed content box for
// cropToContent's tests.
func solidImage(w, h int, bg color.NRGBA, rects map[image.Rectangle]color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	for r, c := range rects {
		draw.Draw(img, r, &image.Uniform{c}, image.Point{}, draw.Src)
	}
	return img
}

var (
	testWhite = color.NRGBA{255, 255, 255, 255}
	testBlack = color.NRGBA{0, 0, 0, 255}
	testRed   = color.NRGBA{255, 0, 0, 255}
)

func TestCropToContent_UniformBorder_CropsToContentPlusPadding(t *testing.T) {
	img := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(10, 12, 30, 28): testBlack,
	})

	got := cropToContent(img)

	want := image.Rect(5, 7, 35, 33) // content (10,12)-(30,28) padded by 5, within bounds
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v", got.Bounds(), want)
	}
}

func TestCropToContent_BlackBorder_DetectsNonWhiteBackground(t *testing.T) {
	img := solidImage(40, 40, testBlack, map[image.Rectangle]color.NRGBA{
		image.Rect(15, 15, 25, 25): testWhite,
	})

	got := cropToContent(img)

	want := image.Rect(10, 10, 30, 30) // content (15,15)-(25,25) padded by 5
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v (color-agnostic detection, not white-only)", got.Bounds(), want)
	}
}

// TestCropToContent_AsymmetricBorder_TopEdgeToEdge covers two cases at
// once: content touching one edge directly (no crop on that side) and a
// border present on the other three -- content is a black rect flush
// against the top edge (y starts at 0) but inset from every other edge.
func TestCropToContent_AsymmetricBorder_TopEdgeToEdge(t *testing.T) {
	img := solidImage(30, 30, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(8, 0, 22, 20): testBlack,
	})

	got := cropToContent(img)

	// content = (8,0)-(22,20) itself (matches the black rect exactly);
	// padding by 5 on top would go to y=-5, clamped back to 0 -- top
	// stays uncropped, the other three sides get the full 5px pad.
	want := image.Rect(3, 0, 27, 25)
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v", got.Bounds(), want)
	}
}

// TestCropToContent_EdgeToEdgeOnAllSides_ReturnsUnchanged covers a page
// with no border at all: content (black) fills everything except four
// 8x8 corner squares (left white so sampleBackgroundColor still reads a
// clean "white" reference), so every edge's very first row/column
// already fails the border test -- distinct from the blank-page case
// below (that one hits the "top >= bottom" safety net because the
// *background* sample itself IS the content; this one hits the
// "nothing to trim" safety net because content is genuinely detected on
// every side simultaneously).
func TestCropToContent_EdgeToEdgeOnAllSides_ReturnsUnchanged(t *testing.T) {
	img := solidImage(30, 30, testBlack, map[image.Rectangle]color.NRGBA{
		image.Rect(0, 0, 8, 8):     testWhite,
		image.Rect(22, 0, 30, 8):   testWhite,
		image.Rect(0, 22, 8, 30):   testWhite,
		image.Rect(22, 22, 30, 30): testWhite,
	})

	got := cropToContent(img)

	if got != image.Image(img) {
		t.Error("cropToContent() cropped a page with content touching every edge, want it left unchanged")
	}
}

func TestCropToContent_BlankPage_ReturnsUnchanged(t *testing.T) {
	img := solidImage(20, 20, testWhite, nil)

	got := cropToContent(img)

	if got != image.Image(img) {
		t.Error("cropToContent() returned a different image for a blank page, want the original unchanged")
	}
}

func TestCropToContent_ScanNoiseInBorder_StillCrops(t *testing.T) {
	img := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(10, 12, 30, 28): testBlack,
		image.Rect(2, 2, 3, 3):     testBlack, // a single stray dark pixel in the margin
	})

	got := cropToContent(img)

	want := image.Rect(5, 7, 35, 33) // same box as the clean uniform-border case
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v (a single stray pixel should not prevent the crop)", got.Bounds(), want)
	}
}

func TestCropToContent_TinyImage_PaddingClampsToBounds(t *testing.T) {
	img := solidImage(10, 10, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(4, 4, 6, 6): testBlack,
	})

	got := cropToContent(img)

	want := image.Rect(0, 0, 10, 10) // content (4,4)-(6,6) padded by 5 would overshoot on every side
	if got.Bounds() != want {
		t.Errorf("cropToContent().Bounds() = %v, want %v", got.Bounds(), want)
	}
}

// TestCropToContent_DisagreeingCorners_FailsSafeToNoCrop exercises the
// fail-safe: one corner sample disagreeing with the other three skews
// the single blended background reference enough that it no longer
// closely matches the real (white) margin anywhere, so every edge scan
// reads as "content already at the edge" and no crop happens at all --
// the deliberate "crop less, never risk cutting into art" direction
// described in the design doc, taken to its extreme here.
func TestCropToContent_DisagreeingCorners_FailsSafeToNoCrop(t *testing.T) {
	img := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(0, 0, 8, 8):     testRed,   // one corner sample disagrees with the other three
		image.Rect(15, 15, 25, 25): testBlack, // real content, well clear of every edge
	})

	got := cropToContent(img)

	if got != image.Image(img) {
		t.Error("cropToContent() cropped an image with disagreeing corners, want it left unchanged")
	}
}

// nonSubImageImage wraps an image.Image without exposing SubImage, even
// though the underlying type would otherwise support it -- exercises
// cropToContent's fallback for a hypothetical decoder output type that
// doesn't implement SubImage. Embedding the image.Image interface
// (rather than the concrete *image.NRGBA) means only image.Image's own
// three methods (ColorModel/Bounds/At) are promoted -- SubImage is not
// part of that interface, so it's deliberately NOT promoted here.
type nonSubImageImage struct {
	image.Image
}

func TestCropToContent_TypeWithoutSubImage_ReturnsUnchanged(t *testing.T) {
	inner := solidImage(40, 40, testWhite, map[image.Rectangle]color.NRGBA{
		image.Rect(10, 12, 30, 28): testBlack,
	})
	img := nonSubImageImage{inner}

	got := cropToContent(img)

	if got != image.Image(img) {
		t.Error("cropToContent() should return the original image unchanged when its type doesn't implement SubImage")
	}
}

func TestCropToContent_Nil_ReturnsNil(t *testing.T) {
	if got := cropToContent(nil); got != nil {
		t.Errorf("cropToContent(nil) = %v, want nil", got)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/reader/... -run TestCropToContent -v`
Expected: FAIL — `cropToContent` (and `solidImage`) undefined (compile error).

- [ ] **Step 3: Implement `cropToContent` and its helpers**

Create `internal/reader/borders.go`:

```go
// Package reader's border-detection feature (the "Detect page borders"
// Reading Settings option -- see readingsettings.go/view.go) crops a
// decoded page image down to its actual artwork, trimming a uniform-
// colored margin plus a small fixed padding. See
// docs/superpowers/specs/2026-08-11-reader-detect-page-borders-design.md
// for the full design.
package reader

import "image"

// borderPadding is the fixed number of pixels of margin left around a
// page's detected content box after cropping -- not user-configurable
// (kept simple per design), tunable by changing this constant if real
// scans ever show it needs adjusting.
const borderPadding = 5

// borderColorTolerance is the maximum per-channel (R, G, B) difference,
// out of 255, for a pixel to still count as matching the page's
// detected background color -- tuned for typical JPEG scan noise
// around a solid margin.
const borderColorTolerance = 24

// borderRowFractionThreshold is the fraction of a row's (or column's)
// pixels that must match the background color for that row/column to
// still count as border -- less than 1.0 so a handful of scan-noise/
// dust pixels don't prevent a crop.
const borderRowFractionThreshold = 0.97

// cornerSampleSize is the side length, in pixels, of the square patch
// sampled at each of a page's 4 corners to estimate its background
// color -- clamped down for images smaller than this.
const cornerSampleSize = 8

// cropToContent returns img cropped to its detected content box (the
// smallest rectangle enclosing everything that isn't the page's own
// background margin), padded by borderPadding pixels on all sides and
// clamped to img's own bounds. nil-safe. Returns img unchanged (not a
// copy) if no border is detected on any edge, if the detected box is
// degenerate (e.g. a blank/solid page), or if img's concrete type
// doesn't support SubImage.
func cropToContent(img image.Image) image.Image {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	if b.Empty() {
		return img
	}

	bg := sampleBackgroundColor(img, b)

	top := scanTop(img, b, bg)
	bottom := scanBottom(img, b, bg)
	left := scanLeft(img, b, bg)
	right := scanRight(img, b, bg)
	if top >= bottom || left >= right {
		return img // whole page reads as background
	}

	content := image.Rect(left, top, right, bottom)
	padded := image.Rect(
		content.Min.X-borderPadding, content.Min.Y-borderPadding,
		content.Max.X+borderPadding, content.Max.Y+borderPadding,
	).Intersect(b)
	if padded == b {
		return img
	}

	sub, ok := img.(interface {
		SubImage(image.Rectangle) image.Image
	})
	if !ok {
		return img
	}
	return sub.SubImage(padded)
}

// rgb is a plain 8-bit-per-channel color used for background-matching
// math -- deliberately not color.Color, since every comparison here
// wants integer arithmetic on already-8-bit values, not color.Color's
// 16-bit premultiplied-alpha model.
type rgb struct{ r, g, b int }

// sampleBackgroundColor estimates a page's background color by
// averaging a small square patch at each of its 4 corners, then
// averaging those 4 corner averages into one reference color. A single
// blended reference (rather than a separate one per edge) is
// deliberate: if the corners disagree, the blended color is less
// likely to closely match any single real edge, so that edge ends up
// under-cropped rather than risking a cut into actual art -- see the
// design doc's fail-safe note.
func sampleBackgroundColor(img image.Image, b image.Rectangle) rgb {
	n := cornerSampleSize
	if w := b.Dx(); w < n {
		n = w
	}
	if h := b.Dy(); h < n {
		n = h
	}

	corners := [4]image.Rectangle{
		image.Rect(b.Min.X, b.Min.Y, b.Min.X+n, b.Min.Y+n),
		image.Rect(b.Max.X-n, b.Min.Y, b.Max.X, b.Min.Y+n),
		image.Rect(b.Min.X, b.Max.Y-n, b.Min.X+n, b.Max.Y),
		image.Rect(b.Max.X-n, b.Max.Y-n, b.Max.X, b.Max.Y),
	}

	var sumR, sumG, sumB, count int
	for _, c := range corners {
		for y := c.Min.Y; y < c.Max.Y; y++ {
			for x := c.Min.X; x < c.Max.X; x++ {
				r, g, bl, _ := img.At(x, y).RGBA()
				sumR += int(r >> 8)
				sumG += int(g >> 8)
				sumB += int(bl >> 8)
				count++
			}
		}
	}
	if count == 0 {
		return rgb{}
	}
	return rgb{sumR / count, sumG / count, sumB / count}
}

// matches reports whether the pixel at (x, y) in img is within
// borderColorTolerance of bg on every channel.
func (bg rgb) matches(img image.Image, x, y int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return absDiff(int(r>>8), bg.r) <= borderColorTolerance &&
		absDiff(int(g>>8), bg.g) <= borderColorTolerance &&
		absDiff(int(b>>8), bg.b) <= borderColorTolerance
}

func absDiff(a, b int) int {
	if a > b {
		return a - b
	}
	return b - a
}

// rowIsBorder reports whether row y (within b) still counts as border:
// at least borderRowFractionThreshold of its pixels match bg.
func rowIsBorder(img image.Image, b image.Rectangle, bg rgb, y int) bool {
	matchCount := 0
	for x := b.Min.X; x < b.Max.X; x++ {
		if bg.matches(img, x, y) {
			matchCount++
		}
	}
	return float64(matchCount)/float64(b.Dx()) >= borderRowFractionThreshold
}

// colIsBorder is rowIsBorder's column counterpart.
func colIsBorder(img image.Image, b image.Rectangle, bg rgb, x int) bool {
	matchCount := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		if bg.matches(img, x, y) {
			matchCount++
		}
	}
	return float64(matchCount)/float64(b.Dy()) >= borderRowFractionThreshold
}

// scanTop returns the content rectangle's Min.Y: the first row,
// scanning downward from b.Min.Y, that is not border (image.Rectangle's
// Min is inclusive, so no adjustment is needed). Returns b.Max.Y if
// every row is border.
func scanTop(img image.Image, b image.Rectangle, bg rgb) int {
	for y := b.Min.Y; y < b.Max.Y; y++ {
		if !rowIsBorder(img, b, bg, y) {
			return y
		}
	}
	return b.Max.Y
}

// scanBottom returns the content rectangle's Max.Y: the first non-
// border row's index, scanning upward from b.Max.Y-1, plus one, since
// image.Rectangle's Max is exclusive. Returns b.Min.Y if every row is
// border.
func scanBottom(img image.Image, b image.Rectangle, bg rgb) int {
	for y := b.Max.Y - 1; y >= b.Min.Y; y-- {
		if !rowIsBorder(img, b, bg, y) {
			return y + 1
		}
	}
	return b.Min.Y
}

// scanLeft is scanTop's column counterpart (Min.X).
func scanLeft(img image.Image, b image.Rectangle, bg rgb) int {
	for x := b.Min.X; x < b.Max.X; x++ {
		if !colIsBorder(img, b, bg, x) {
			return x
		}
	}
	return b.Max.X
}

// scanRight is scanBottom's column counterpart (Max.X).
func scanRight(img image.Image, b image.Rectangle, bg rgb) int {
	for x := b.Max.X - 1; x >= b.Min.X; x-- {
		if !colIsBorder(img, b, bg, x) {
			return x + 1
		}
	}
	return b.Min.X
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/reader/... -run TestCropToContent -v`
Expected: PASS, all subtests.

Run `gofmt -l internal/reader/borders.go internal/reader/borders_test.go` and fix with `gofmt -w` if it prints anything.

- [ ] **Step 5: Commit**

```bash
git add internal/reader/borders.go internal/reader/borders_test.go
git commit -m "Add cropToContent border-detection algorithm"
```

---

### Task 3: Wire `detectBorders` into `View` and `showSpread`

**Files:**
- Modify: `internal/reader/view.go`
- Modify: `internal/reader/view_test.go`
- Modify: `cmd/longbox-reader/main.go` (temporary placeholder, finished in Task 5)

- [ ] **Step 1: Add the field and constructor params (plumbing only, no behavior change yet)**

In `internal/reader/view.go`, add to the `View` struct (after `onSpreadAutoDetectChanged func(auto bool)`, currently line 98):

```go
	// detectBorders mirrors internal/config.Config.ReaderDetectBorders --
	// gates whether showSpread crops each displayed page to its detected
	// content box (see borders.go's cropToContent). onDetectBordersChanged
	// reports a Reading Settings checkbox change to the caller, same
	// apply-immediately pattern as onSpreadAutoDetectChanged.
	detectBorders          bool
	onDetectBordersChanged func(detect bool)
```

Update `New` and `newView` (currently lines 143/150) to add `detectBorders bool, onDetectBordersChanged func(detect bool)` right after `autoDetectSpreads bool, onSpreadAutoDetectChanged func(auto bool)`, before `onToggleFullScreen func()`:

```go
func New(win fyne.Window, worker *engineworker.Worker, state Engine, title string, coverPath string, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), pageMode PageDisplayMode, onPageDisplayModeChanged func(mode PageDisplayMode), autoDetectSpreads bool, onSpreadAutoDetectChanged func(auto bool), detectBorders bool, onDetectBordersChanged func(detect bool), onToggleFullScreen func()) *View {
	return newView(win, worker, state, title, coverPath, firstPage, onBack, backgroundWhite, onBackgroundColorChanged, pageMode, onPageDisplayModeChanged, autoDetectSpreads, onSpreadAutoDetectChanged, detectBorders, onDetectBordersChanged, onToggleFullScreen, fyne.Do)
}

func newView(win fyne.Window, worker *engineworker.Worker, state Engine, title string, coverPath string, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), pageMode PageDisplayMode, onPageDisplayModeChanged func(mode PageDisplayMode), autoDetectSpreads bool, onSpreadAutoDetectChanged func(auto bool), detectBorders bool, onDetectBordersChanged func(detect bool), onToggleFullScreen func(), dispatch func(func())) *View {
	v := &View{
		worker:                    worker,
		state:                     state,
		win:                       win,
		dispatch:                  dispatch,
		onBack:                    onBack,
		onBackgroundColorChanged:  onBackgroundColorChanged,
		backgroundWhite:           backgroundWhite,
		onPageDisplayModeChanged:  onPageDisplayModeChanged,
		pageMode:                  pageMode,
		autoDetectSpreads:         autoDetectSpreads,
		onSpreadAutoDetectChanged: onSpreadAutoDetectChanged,
		detectBorders:             detectBorders,
		onDetectBordersChanged:    onDetectBordersChanged,
		onToggleFullScreen:        onToggleFullScreen,
	}
```

(The rest of `newView`'s body is unchanged.)

- [ ] **Step 2: Update every existing call site so the package compiles**

In `internal/reader/view_test.go`, insert `false, nil` (the two new params, all still off/nil at this point) into every `newView(...)` call, right after the existing `autoDetectSpreads`/`onAutoDetectChanged`-position args and before the `onToggleFullScreen`/`testToggleFullScreen(win)` arg:

- `newTestView` (line 114): `..., PageDisplaySingle, nil, false, nil, false, nil, testToggleFullScreen(win), ...`
- `newTestViewWithBackground` (line 132): `..., PageDisplaySingle, nil, false, nil, false, nil, testToggleFullScreen(win), ...`
- `newTestViewWithPages` (line 144): `..., pageMode, onPageDisplayModeChanged, false, nil, false, nil, testToggleFullScreen(win), ...`
- `newTestViewWithAutoDetect` (line 155): `..., pageMode, nil, autoDetectSpreads, nil, false, nil, testToggleFullScreen(win), ...`
- `TestView_SetSpreadAutoDetect_ReflowsImmediately`'s direct call (line 370): `..., PageDisplayTwoPage, nil, false, func(auto bool) { gotChange = auto }, false, nil, testToggleFullScreen(win), ...`

In `cmd/longbox-reader/main.go`, update the `reader.New(...)` call in `onOpenComic` (currently line 149) to pass the new config field with a temporary `nil` callback (Task 5 replaces `nil`):

```go
			view := reader.New(a.win, a.worker, a.state, issueDisplayName(c), a.state.CoverPath(c.Hash), result.(image.Image), a.backToLibrary, a.cfg.ReaderBackgroundWhite, a.onReaderBackgroundColorChanged, reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode), a.onReaderPageDisplayModeChanged, a.cfg.ReaderSpreadAutoDetect, a.onReaderSpreadAutoDetectChanged, a.cfg.ReaderDetectBorders, nil, a.toggleFullScreen)
```

- [ ] **Step 3: Run the full existing suite to confirm no regressions**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS, every existing test (this is a pure plumbing change — no behavior should differ yet).

Run: `.\test.ps1 ./cmd/longbox-reader/... -run xxxNoSuchTest` (build-only smoke check — `cmd/longbox-reader` has no test files, so this just confirms compilation)
Expected: `ok  	longbox-reader/cmd/longbox-reader	[no test files]`.

- [ ] **Step 4: Commit the plumbing-only change**

```bash
git add internal/reader/view.go internal/reader/view_test.go cmd/longbox-reader/main.go
git commit -m "Add detectBorders plumbing to reader.View (inert)"
```

- [ ] **Step 5: Write the failing tests for the actual crop behavior**

In `internal/reader/view_test.go`, add a helper (near `newTestViewWithAutoDetect`) and a bordered test-page builder (near `testWidePage`/`testTallPage`). Add `"image/draw"` to the file's import block.

```go
// newTestViewWithDetectBorders is newTestView plus explicit control
// over the detectBorders constructor param and its change callback,
// for tests exercising the "Detect page borders" feature.
func newTestViewWithDetectBorders(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, detectBorders bool, onDetectBordersChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, "", "", firstPage, func() {}, false, nil, PageDisplaySingle, nil, false, nil, detectBorders, onDetectBordersChanged, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	return v, pending
}

// testBorderedPage returns a 30x30 image: a white background with a
// 10x10 black square at (10,10)-(20,20). cropToContent detects that
// square as content and, padded by borderPadding (5), crops to
// testBorderedPageCropped -- hand-verified against borders.go's
// algorithm; borders_test.go covers the detection algorithm itself in
// depth, this is only used to confirm showSpread's crop *gating*.
func testBorderedPage() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, 30, 30))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(10, 10, 20, 20), &image.Uniform{color.Black}, image.Point{}, draw.Src)
	return img
}

var testBorderedPageCropped = image.Rect(5, 5, 25, 25)
```

Then add the new tests:

```go
// TestView_ShowSpread_CropsLeftPage_WhenDetectBordersOn confirms
// showSpread applies cropToContent to the left page image when the
// "Detect page borders" setting is on.
func TestView_ShowSpread_CropsLeftPage_WhenDetectBordersOn(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithDetectBorders(win, worker, engine, testBorderedPage(), true, nil)
	win.SetContent(v.CanvasObject())

	if got := v.pageImageLeft.Image.Bounds(); got != testBorderedPageCropped {
		t.Errorf("pageImageLeft.Image.Bounds() = %v, want %v (cropped)", got, testBorderedPageCropped)
	}
}

// TestView_ShowSpread_LeavesLeftPageUncropped_WhenDetectBordersOff
// confirms the page is displayed at full size when the setting is off.
func TestView_ShowSpread_LeavesLeftPageUncropped_WhenDetectBordersOff(t *testing.T) {
	_ = test.NewApp()
	page := testBorderedPage()
	engine := &fakeEngine{pages: []image.Image{page}, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithDetectBorders(win, worker, engine, page, false, nil)
	win.SetContent(v.CanvasObject())

	if got := v.pageImageLeft.Image.Bounds(); got != page.Bounds() {
		t.Errorf("pageImageLeft.Image.Bounds() = %v, want %v (unchanged)", got, page.Bounds())
	}
}

// TestView_ShowSpread_CropsRightPage_WhenHasRightAndDetectBordersOn
// confirms both halves of a two-page spread are cropped independently.
func TestView_ShowSpread_CropsRightPage_WhenHasRightAndDetectBordersOn(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testBorderedPage(), testBorderedPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	pending := make(chan func(), 8)
	v := newView(win, worker, engine, "", "", pages[0], func() {}, false, nil, PageDisplayTwoPage, nil, false, nil, true, nil, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // initial turnToSpread from opening in two-page mode

	if got := v.pageImageRight.Image.Bounds(); got != testBorderedPageCropped {
		t.Errorf("pageImageRight.Image.Bounds() = %v, want %v (cropped)", got, testBorderedPageCropped)
	}
}

// TestView_ShowSpread_ShowMoreCase_RightStaysHiddenWhenDetectBordersOn
// guards against a naive gate that crops right regardless of hasRight:
// the deferred "more content" page must never be displayed (or need
// cropping) even when the setting is on.
func TestView_ShowSpread_ShowMoreCase_RightStaysHiddenWhenDetectBordersOn(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithDetectBorders(win, worker, engine, testBorderedPage(), true, nil)
	win.SetContent(v.CanvasObject())

	v.showSpread(testBorderedPage(), testBorderedPage(), false, true)

	if v.pageImageRight.Image != nil {
		t.Error("pageImageRight.Image != nil for the showMore case, want nil (right is deferred, never displayed)")
	}
	if v.pageImageRight.Visible() {
		t.Error("pageImageRight.Visible() = true for the showMore case, want false")
	}
}
```

- [ ] **Step 6: Run tests to verify the new "on" tests fail**

Run: `.\test.ps1 ./internal/reader/... -run TestView_ShowSpread_Crops -v`
Expected: FAIL for `TestView_ShowSpread_CropsLeftPage_WhenDetectBordersOn` and `TestView_ShowSpread_CropsRightPage_WhenHasRightAndDetectBordersOn` (bounds are still the full, uncropped page — `showSpread` doesn't call `cropToContent` yet).

- [ ] **Step 7: Implement the crop gate in `showSpread`**

In `internal/reader/view.go`, update `showSpread` (currently lines 287-299):

```go
func (v *View) showSpread(left, right image.Image, hasRight, showMore bool) {
	if v.detectBorders {
		left = cropToContent(left)
	}
	v.pageImageLeft.Image = left
	if hasRight {
		if v.detectBorders {
			right = cropToContent(right)
		}
		v.pageImageRight.Image = right
		v.pageImageRight.Show()
	} else {
		v.pageImageRight.Image = nil
		v.pageImageRight.Hide()
	}
	v.pageArea.ShowMoreIndicator(showMore)
	v.pageArea.Refresh()
	v.progressBar.SetCurrentPage(v.state.CurrentPage())
}
```

- [ ] **Step 8: Run tests to verify everything passes**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS, full package.

- [ ] **Step 9: Commit**

```bash
git add internal/reader/view.go internal/reader/view_test.go
git commit -m "Apply border cropping in View.showSpread when detectBorders is on"
```

---

### Task 4: Reading Settings dialog checkbox + `setDetectBorders`

**Files:**
- Modify: `internal/reader/readingsettings.go`
- Modify: `internal/reader/readingsettings_test.go`
- Modify: `internal/reader/view.go`
- Modify: `internal/reader/view_test.go`

- [ ] **Step 1: Update existing Reading Settings dialog tests to the new signature, and add the new ones**

In `internal/reader/readingsettings_test.go`, add `, false, func(bool) {}` (or the specific value/callback each test needs) to every existing `showReadingSettings(...)` call — e.g. line 14 becomes:

```go
	d := showReadingSettings(win, true, func(bool) {}, false, func(bool) {}, false, func(bool) {})
```

Apply the same two-arg insertion to the calls at (previously) lines 30, 43, 61, and 74.

Then add the new tests:

```go
func TestShowReadingSettings_SeedsDetectBordersCheckFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, true, func(bool) {})

	if !d.detectBordersCheck.Checked {
		t.Error("detectBordersCheck.Checked = false, want true (seeded from detectBorders=true)")
	}
}

func TestShowReadingSettings_SeedingDetectBordersCheck_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, true, func(bool) { called = true })

	if called {
		t.Error("onDetectBordersChanged was called during construction/seeding, want it to only fire on real user interaction")
	}
}

func TestShowReadingSettings_DetectBordersCheckChange_AppliesImmediately(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	var got bool
	d := showReadingSettings(win, false, func(bool) {}, false, func(bool) {}, false, func(detect bool) { called = true; got = detect })

	test.Tap(d.detectBordersCheck)

	if !called || !got {
		t.Errorf("onDetectBordersChanged called = %v with %v, want true with true", called, got)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/reader/... -run TestShowReadingSettings -v`
Expected: FAIL — `showReadingSettings` still has the old 5-param signature and `readingSettingsDialog` has no `detectBordersCheck` field (compile errors).

- [ ] **Step 3: Update `readingsettings.go`**

In `internal/reader/readingsettings.go`, update the struct and function:

```go
type readingSettingsDialog struct {
	dialog             *dialog.CustomDialog
	toggle             *toggleSwitch
	autoDetectCheck    *widget.Check
	detectBordersCheck *widget.Check
	closeBtn           *widget.Button
}

func showReadingSettings(win fyne.Window, backgroundWhite bool, onChanged func(white bool), autoDetectSpreads bool, onAutoDetectChanged func(auto bool), detectBorders bool, onDetectBordersChanged func(detect bool)) *readingSettingsDialog {
	d := &readingSettingsDialog{}
	d.toggle = newToggleSwitch(backgroundWhite, onChanged)

	d.autoDetectCheck = widget.NewCheck("", onAutoDetectChanged)
	d.autoDetectCheck.Checked = autoDetectSpreads

	d.detectBordersCheck = widget.NewCheck("", onDetectBordersChanged)
	d.detectBordersCheck.Checked = detectBorders

	bgRow := container.NewHBox(widget.NewLabel("Black"), d.toggle, widget.NewLabel("White"))
	content := widget.NewForm(
		widget.NewFormItem("Background color", bgRow),
		widget.NewFormItem("Auto-detect double-page spreads", d.autoDetectCheck),
		widget.NewFormItem("Detect page borders", d.detectBordersCheck),
	)

	d.dialog = dialog.NewCustomWithoutButtons("Reading Settings", content, win)
	d.closeBtn = widget.NewButton("Close", func() { d.dialog.Hide() })
	d.dialog.SetButtons([]fyne.CanvasObject{d.closeBtn})
	d.dialog.Show()

	return d
}
```

`detectBordersCheck` is seeded the same way `autoDetectCheck` is (direct `.Checked` assignment, not `SetChecked`) for the same reason: `widget.Check.SetChecked` fires `OnChanged` as a side effect whenever the seed value differs from the widget's zero-value default.

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/reader/... -run TestShowReadingSettings -v`
Expected: PASS.

- [ ] **Step 5: Add `View.setDetectBorders` and wire `openReadingSettings`, with a test**

In `internal/reader/view_test.go`, add (near `TestView_SetSpreadAutoDetect_ReflowsImmediately`):

```go
// TestView_SetDetectBorders_ReflowsImmediately mirrors
// TestView_SetSpreadAutoDetect_ReflowsImmediately for the new checkbox:
// enabling border detection mid-read immediately reflows the current
// page under the new setting.
func TestView_SetDetectBorders_ReflowsImmediately(t *testing.T) {
	_ = test.NewApp()
	page := testBorderedPage()
	engine := &fakeEngine{pages: []image.Image{page}, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	var gotChange bool
	v, pending := newTestViewWithDetectBorders(win, worker, engine, page, false, func(detect bool) { gotChange = detect })
	win.SetContent(v.CanvasObject())

	v.setDetectBorders(true)
	drainOne(t, pending)

	if !gotChange {
		t.Error("onDetectBordersChanged was not called with true")
	}
	if got := v.pageImageLeft.Image.Bounds(); got != testBorderedPageCropped {
		t.Errorf("pageImageLeft.Image.Bounds() = %v after enabling detect-borders, want %v (cropped)", got, testBorderedPageCropped)
	}
}
```

Run: `.\test.ps1 ./internal/reader/... -run TestView_SetDetectBorders_ReflowsImmediately -v`
Expected: FAIL — `v.setDetectBorders` undefined.

In `internal/reader/view.go`, add `setDetectBorders` (near `setSpreadAutoDetect`):

```go
// setDetectBorders applies a Reading Settings "Detect page borders"
// change immediately, reports it to the caller (persisted to
// config.json) via onDetectBordersChanged, and reflows the display to
// the current page under the new setting -- matching
// setSpreadAutoDetect's "no need to turn a page first" behavior.
func (v *View) setDetectBorders(detect bool) {
	v.detectBorders = detect
	if v.onDetectBordersChanged != nil {
		v.onDetectBordersChanged(detect)
	}
	v.turnToSpread(v.state.CurrentPage())
}
```

Update `openReadingSettings` (currently line 399) to pass the new state/callback through:

```go
func (v *View) openReadingSettings() {
	showReadingSettings(v.win, v.backgroundWhite, v.setBackgroundWhite, v.autoDetectSpreads, v.setSpreadAutoDetect, v.detectBorders, v.setDetectBorders)
}
```

- [ ] **Step 6: Run tests to verify everything passes**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS, full package.

- [ ] **Step 7: Commit**

```bash
git add internal/reader/readingsettings.go internal/reader/readingsettings_test.go internal/reader/view.go internal/reader/view_test.go
git commit -m "Add Detect page borders checkbox to Reading Settings dialog"
```

---

### Task 5: Wire `main.go` persistence

**Files:**
- Modify: `cmd/longbox-reader/main.go`

- [ ] **Step 1: Add `onReaderDetectBordersChanged`**

In `cmd/longbox-reader/main.go`, add after `onReaderSpreadAutoDetectChanged` (currently lines 214-224):

```go
// onReaderDetectBordersChanged persists the Reading Settings "Detect
// page borders" checkbox (see internal/reader.View's
// onDetectBordersChanged param) -- called immediately as it's flipped,
// matching onReaderSpreadAutoDetectChanged's apply-immediately pattern.
func (a *application) onReaderDetectBordersChanged(detect bool) {
	a.cfg.ReaderDetectBorders = detect
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}
```

- [ ] **Step 2: Replace Task 3's placeholder `nil` at the `reader.New(...)` call site**

In `onOpenComic` (currently line 149):

```go
			view := reader.New(a.win, a.worker, a.state, issueDisplayName(c), a.state.CoverPath(c.Hash), result.(image.Image), a.backToLibrary, a.cfg.ReaderBackgroundWhite, a.onReaderBackgroundColorChanged, reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode), a.onReaderPageDisplayModeChanged, a.cfg.ReaderSpreadAutoDetect, a.onReaderSpreadAutoDetectChanged, a.cfg.ReaderDetectBorders, a.onReaderDetectBordersChanged, a.toggleFullScreen)
```

- [ ] **Step 3: Verify the build**

Run: `.\test.ps1 ./cmd/longbox-reader/... -run xxxNoSuchTest`
Expected: `ok  	longbox-reader/cmd/longbox-reader	[no test files]`.

- [ ] **Step 4: Commit**

```bash
git add cmd/longbox-reader/main.go
git commit -m "Persist Detect page borders setting to config.json"
```

---

### Task 6: Final verification

**Files:** none (verification only)

- [ ] **Step 1: Run the full CI-equivalent check**

Run: `.\verify.ps1`
Expected: build, vet, gofmt, and the full test suite all pass with no output from the gofmt check.

- [ ] **Step 2: Build the GUI and manually confirm the feature**

Run: `.\build-gui.ps1`, then launch `bin\longbox-reader.exe` against a real library, open a comic, open Reading Settings (gear icon), and toggle "Detect page borders" on. Confirm: a page with visible white margins visibly tightens around the art; a page that's already edge-to-edge is unaffected; toggling off immediately restores the full page. This is a manual sanity check the automated tests can't cover (no real scanned comic art in the test suite) — not a substitute for Task 1-5's tests, which are the actual correctness gate.

- [ ] **Step 3: Report completion**

Summarize what was built and confirm all tasks' checkboxes are checked.
