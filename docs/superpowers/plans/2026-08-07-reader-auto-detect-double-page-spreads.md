# Reader Auto-Detect Double-Page Spreads Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add an "Auto-detect double-page spreads" Reading Settings option that, when on and the reader is in either two-page mode, detects pages wider than they are tall and always shows them alone, full width — splitting the mode's normal fixed pairing around them as needed, with a "more content" indicator when a pair's right-hand page turns out to be one.

**Architecture:** Pure, Engine-agnostic resolution functions (`isWidePage`, `resolveArbitrary`, `resolveFrom`) added to `internal/reader/spread.go`, fully unit-testable without any Fyne/Engine dependency. `internal/reader/view.go`'s `nextPage`/`prevPage`/`turnToSpread` each gate at the top on `pageMode == PageDisplaySingle || !autoDetectSpreads`: true runs today's existing code completely unchanged (`turnToSpreadPlain`, unmodified `spreadFor`); false delegates to new auto-detect-path methods in a new file, `internal/reader/view_autodetect.go`, which maintain an anchor stack (`spreadAnchors`) and the last-resolved spread (`curSpread`) so `nextPage`/`prevPage` can step from what's actually on screen instead of re-deriving it from broken-once-content-matters index math. Rendering gains a third `pageArea` visual element (a centered, fixed 48×48 `ContentRedo` icon) for the "more" indicator state.

**Tech Stack:** Go, Fyne v2.8.0, existing `engineworker.Worker`/channel-dispatch test patterns already used throughout `internal/reader`.

**Design doc:** `docs/superpowers/specs/2026-08-07-reader-auto-detect-double-page-spreads-design.md` — read this first; this plan implements it exactly, with a few implementation-level refinements noted inline where they arose naturally while writing precise code (never a behavior change from what the design specifies).

**Running tests/builds:** This repo needs `CGO_ENABLED=1` + a MinGW compiler on `PATH` for anything touching `cmd/longbox-reader` (Fyne's desktop driver), and `go test ./...`/`go build ./...`/`go vet ./...` all try to compile everything under `./...`. **Always use the checked-in wrapper scripts instead of typing `go test`/`go build` directly** — `.\test.ps1 <package-pattern> [flags]` for a fast subset-of-packages loop (used in every task below), `.\verify.ps1` for the full CI-equivalent check (build+vet+fmt+test), `.\build-gui.ps1` to build the GUI exe. Typing the env exports inline instead triggers a permission prompt every time; the scripts don't.

---

### Task 1: Config field — `ReaderSpreadAutoDetect`

**Files:**
- Modify: `internal/config/config.go`
- Modify: `internal/config/config_test.go`
- Modify: `cmd/longbox-reader/main.go:311-324` (brand-new-install branch)

- [ ] **Step 1: Update the round-trip test to include the new field**

In `internal/config/config_test.go`, add `ReaderSpreadAutoDetect: true` to `TestSave_ThenLoad_RoundTrips`'s `want` struct literal (after `ReaderPageDisplayMode: 2,`):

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
	}
```

- [ ] **Step 2: Run the test to confirm it fails**

Run: `.\test.ps1 ./internal/config/... -run TestSave_ThenLoad_RoundTrips -v`
Expected: FAIL — `Config` has no field `ReaderSpreadAutoDetect` (compile error).

- [ ] **Step 3: Add the field to `Config`**

In `internal/config/config.go`, add to the `Config` struct (after `ReaderPageDisplayMode`):

```go
	ReaderSpreadAutoDetect   bool            `json:"readerSpreadAutoDetect,omitempty"`
```

Extend the struct's doc comment (after the `ReaderPageDisplayMode` paragraph) with:

```go
// ReaderSpreadAutoDetect is the Reading Settings "Auto-detect double-page
// spreads" checkbox (see internal/reader's spread.go/view_autodetect.go):
// natural polarity, same shape as HideFileExtensions above (not
// ReaderBackgroundWhite's own natural-polarity choice of which state gets
// named "the zero value") -- cmd/longbox-reader's main() seeds this one
// to true only for a brand new install, same call site as
// HideFileExtensions. An existing user upgrading keeps Go's zero value
// false (the key is simply absent from their config.json) until they
// turn it on themselves -- deliberate opt-in, not a silent behavior
// change on upgrade (see
// docs/superpowers/specs/2026-08-07-reader-auto-detect-double-page-spreads-design.md).
```

- [ ] **Step 4: Run the test to confirm it passes**

Run: `.\test.ps1 ./internal/config/... -v`
Expected: PASS (all config tests, including the updated round-trip).

Also run `gofmt -l internal/config/config.go` — the new field's struct-tag column alignment may not match gofmt's canonical width now that it sits next to `HideDuplicateSeriesNames` (the longest existing field name). If it prints the filename, run `gofmt -w internal/config/config.go` to fix it now rather than leaving it for Task 10's full `verify.ps1` pass.

- [ ] **Step 5: Seed the field on brand-new installs in main.go**

In `cmd/longbox-reader/main.go`, in `main()`'s brand-new-install branch (currently around line 311-324), add the new seed line next to `HideFileExtensions`:

```go
		a.cfg.HideFileExtensions = true
		a.cfg.ReaderSpreadAutoDetect = true
		a.openSettings()
```

This won't compile yet on its own merits (nothing else changed), but there's nothing to test here in isolation — Task 9 wires the rest of main.go and is where this gets exercised. Leave it as a staged, uncommitted change for now (Go doesn't error on an unused *struct field* assignment, so `go build` still succeeds).

- [ ] **Step 6: Verify main.go still builds**

Run: `.\test.ps1 ./cmd/longbox-reader/... -run xxxNoSuchTest` (a build-only smoke check — see note)

> Note: `cmd/longbox-reader` has no test files, so `go test` on it just compiles the package and reports `[no test files]`. Any nonexistent `-run` pattern is fine; the point is confirming compilation.

Expected: `ok  	longbox-reader/cmd/longbox-reader	[no test files]` (or `[no tests to run]` — either confirms it compiled).

- [ ] **Step 7: Commit**

```bash
git add internal/config/config.go internal/config/config_test.go cmd/longbox-reader/main.go
git commit -m "Add ReaderSpreadAutoDetect config field"
```

---

### Task 2: `isWidePage` detection helper

**Files:**
- Modify: `internal/reader/spread.go`
- Modify: `internal/reader/spread_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `internal/reader/spread_test.go`:

```go
func TestIsWidePage_WiderThanTall_IsWide(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 20, 10))
	if !isWidePage(img) {
		t.Error("isWidePage(20x10) = false, want true")
	}
}

func TestIsWidePage_TallerThanWide_IsNotWide(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 10, 20))
	if isWidePage(img) {
		t.Error("isWidePage(10x20) = true, want false")
	}
}

func TestIsWidePage_Square_IsNotWide(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 15, 15))
	if isWidePage(img) {
		t.Error("isWidePage(15x15) = true, want false (strictly wider-than-tall only)")
	}
}

func TestIsWidePage_Nil_IsNotWide(t *testing.T) {
	if isWidePage(nil) {
		t.Error("isWidePage(nil) = true, want false")
	}
}
```

Add `"image"` to the file's imports (currently just `import "testing"`):

```go
import (
	"image"
	"testing"
)
```

- [ ] **Step 2: Run tests to confirm they fail**

Run: `.\test.ps1 ./internal/reader/... -run TestIsWidePage -v`
Expected: FAIL — `isWidePage` undefined (compile error).

- [ ] **Step 3: Implement `isWidePage`**

Add to `internal/reader/spread.go` (after `spreadFor`), and add `"image"` to its imports (currently has none):

```go
package reader

import "image"

// ... existing PageDisplayMode/spreadFor unchanged ...

// isWidePage reports whether img should be treated as a double-page
// spread under auto-detect: strictly wider than it is tall. nil-safe (a
// page that hasn't decoded yet is never treated as wide).
func isWidePage(img image.Image) bool {
	if img == nil {
		return false
	}
	b := img.Bounds()
	return b.Dx() > b.Dy()
}
```

- [ ] **Step 4: Run tests to confirm they pass**

Run: `.\test.ps1 ./internal/reader/... -run TestIsWidePage -v`
Expected: PASS (4 tests).

- [ ] **Step 5: Commit**

```bash
git add internal/reader/spread.go internal/reader/spread_test.go
git commit -m "Add isWidePage double-page-spread detection helper"
```

---

### Task 3: `spreadResolution` + `resolveArbitrary`

**Files:**
- Modify: `internal/reader/spread.go`
- Modify: `internal/reader/spread_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `internal/reader/spread_test.go` a small fetch-tracking test double and the test cases:

```go
// fetchTracker is a resolveArbitrary/resolveFrom fetchLeft/peekRight
// double: pages maps a page index to the image it should "fetch," and
// calls records every index actually requested, so tests can assert
// exactly which pages a resolution did/didn't touch (e.g. that a wide
// left page skips fetching its would-be right partner entirely).
type fetchTracker struct {
	pages map[int]image.Image
	calls []int
}

func (f *fetchTracker) fetch(i int) (image.Image, error) {
	f.calls = append(f.calls, i)
	return f.pages[i], nil
}

func wideTestImage() image.Image { return image.NewGray(image.Rect(0, 0, 20, 10)) }
func tallTestImage() image.Image { return image.NewGray(image.Rect(0, 0, 10, 20)) }

func TestResolveArbitrary_NormalPair_NeitherWide(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{0: tallTestImage(), 1: tallTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=0 right=1 hasRight=true showMore=false", res)
	}
}

func TestResolveArbitrary_LeftWide_ShownAlone_RightNeverFetched(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{0: wideTestImage(), 1: tallTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 0 || res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=0 hasRight=false showMore=false", res)
	}
	for _, c := range f.calls {
		if c == 1 {
			t.Error("page 1 (right) was fetched, want it skipped since left (page 0) is already wide")
		}
	}
}

func TestResolveArbitrary_RightWide_ShowsIndicator_RightDeferred(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{0: tallTestImage(), 1: wideTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 0 || res.right != 1 || res.hasRight || !res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=0 right=1 hasRight=false showMore=true", res)
	}
}

func TestResolveArbitrary_SingleDanglingPage_NoRightCandidate(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{4: tallTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 5, 4, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 4 || res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=4 hasRight=false showMore=false", res)
	}
}

func TestResolveArbitrary_FetchLeftError_Propagates(t *testing.T) {
	wantErr := errors.New("boom")
	failFetch := func(int) (image.Image, error) { return nil, wantErr }
	_, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, failFetch, failFetch)
	if !errors.Is(err, wantErr) {
		t.Errorf("resolveArbitrary() error = %v, want %v", err, wantErr)
	}
}
```

Add `"errors"` to the file's imports:

```go
import (
	"errors"
	"image"
	"testing"
)
```

- [ ] **Step 2: Run tests to confirm they fail**

Run: `.\test.ps1 ./internal/reader/... -run TestResolveArbitrary -v`
Expected: FAIL — `resolveArbitrary`/`spreadResolution` undefined (compile error).

- [ ] **Step 3: Implement `spreadResolution` and `resolveArbitrary`**

Add to `internal/reader/spread.go` (after `isWidePage`):

```go
// spreadResolution bundles a resolved spread's page indices, fetched
// images, and layout flags -- resolveArbitrary/resolveFrom fetch inline
// (an Engine round trip), so their caller gets both the indices/flags
// (to update View's curSpread/spreadAnchors and to drive the MarkRead
// fallback) and the already-fetched images (to render) back together, no
// re-fetching needed. rightImg is populated whenever peekRight was
// called (including the showMore case, a side effect of the wide-check
// peek) but is only ever rendered when hasRight is true.
type spreadResolution struct {
	left, right        int
	leftImg, rightImg  image.Image
	hasRight, showMore bool
}

// resolveArbitrary resolves the auto-detect-aware spread containing an
// arbitrary raw page index target: spreadFor(mode, total, target)'s
// naive candidate pair, then a local wide-check override (see
// isWidePage) -- if left is wide, it's shown alone and right is never
// fetched; if only right is wide, left is shown alone with the "more"
// indicator (right is deferred, though it's already been fetched by the
// wide-check itself); otherwise, the normal pair.
//
// Callers must only invoke this once mode is known to be
// PageDisplayTwoPage or PageDisplayTwoPageCover and auto-detect is on --
// see view.go's turnToSpread, which is what guarantees that.
func resolveArbitrary(mode PageDisplayMode, total, target int, fetchLeft, peekRight func(int) (image.Image, error)) (spreadResolution, error) {
	left, right, hasRight := spreadFor(mode, total, target)

	leftImg, err := fetchLeft(left)
	if err != nil {
		return spreadResolution{}, err
	}
	if isWidePage(leftImg) || !hasRight {
		return spreadResolution{left: left, leftImg: leftImg}, nil
	}

	rightImg, err := peekRight(right)
	if err != nil {
		return spreadResolution{}, err
	}
	if isWidePage(rightImg) {
		return spreadResolution{left: left, right: right, leftImg: leftImg, rightImg: rightImg, showMore: true}, nil
	}
	return spreadResolution{left: left, right: right, leftImg: leftImg, rightImg: rightImg, hasRight: true}, nil
}
```

- [ ] **Step 4: Run tests to confirm they pass**

Run: `.\test.ps1 ./internal/reader/... -run TestResolveArbitrary -v`
Expected: PASS (5 tests).

- [ ] **Step 5: Commit**

```bash
git add internal/reader/spread.go internal/reader/spread_test.go
git commit -m "Add spreadResolution and resolveArbitrary"
```

---

### Task 4: `resolveFrom`

**Files:**
- Modify: `internal/reader/spread.go`
- Modify: `internal/reader/spread_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `internal/reader/spread_test.go`:

```go
func TestResolveFrom_TreatsAnchorAsFreshLeft_NoParityMath(t *testing.T) {
	// anchor=3 would naively pair with 2 under spreadFor's index-parity
	// math (floor(3/2)*2=2) -- resolveFrom must NOT do that; it treats 3
	// as a fresh left boundary and pairs it with 4 instead.
	f := &fetchTracker{pages: map[int]image.Image{3: tallTestImage(), 4: tallTestImage()}}
	res, err := resolveFrom(6, 3, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v", err)
	}
	if res.left != 3 || res.right != 4 || !res.hasRight {
		t.Errorf("resolveFrom() = %+v, want left=3 right=4 hasRight=true", res)
	}
}

func TestResolveFrom_AnchorPlusOneOutOfBounds_DanglesAlone(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{5: tallTestImage()}}
	res, err := resolveFrom(6, 5, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v", err)
	}
	if res.left != 5 || res.hasRight || res.showMore {
		t.Errorf("resolveFrom() = %+v, want left=5 hasRight=false showMore=false", res)
	}
}

func TestResolveFrom_AnchorWide_ShownAlone_RightNeverFetched(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{2: wideTestImage(), 3: tallTestImage()}}
	res, err := resolveFrom(6, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v", err)
	}
	if res.left != 2 || res.hasRight || res.showMore {
		t.Errorf("resolveFrom() = %+v, want left=2 hasRight=false showMore=false", res)
	}
	for _, c := range f.calls {
		if c == 3 {
			t.Error("page 3 (right) was fetched, want it skipped since anchor (page 2) is already wide")
		}
	}
}

// TestResolveArbitraryThenResolveFrom_WorkedExample reproduces the
// design doc's full worked example end-to-end (0-based, PageDisplayTwoPage,
// page index 3 wide, total 6): 0-1 normal pair; next lands on 2
// (left-alone+indicator, page 3 deferred); next lands on 3 (the
// double-page, alone); next lands on 4-5 (normal pair, pairing resumed
// fresh, NOT re-paired with page 3 -- the exact bug caught in spec
// review round 1).
func TestResolveArbitraryThenResolveFrom_WorkedExample(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{
		0: tallTestImage(), 1: tallTestImage(),
		2: tallTestImage(), 3: wideTestImage(),
		4: tallTestImage(), 5: tallTestImage(),
	}}
	const total = 6

	res, err := resolveArbitrary(PageDisplayTwoPage, total, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary(0) error = %v", err)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight {
		t.Fatalf("resolveArbitrary(0) = %+v, want left=0 right=1 hasRight=true", res)
	}

	res, err = resolveFrom(total, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(2) error = %v", err)
	}
	if res.left != 2 || res.right != 3 || res.hasRight || !res.showMore {
		t.Fatalf("resolveFrom(2) = %+v, want left=2 right=3 hasRight=false showMore=true", res)
	}

	res, err = resolveFrom(total, 3, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(3) error = %v", err)
	}
	if res.left != 3 || res.hasRight || res.showMore {
		t.Fatalf("resolveFrom(3) = %+v, want left=3 hasRight=false showMore=false", res)
	}

	res, err = resolveFrom(total, 4, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(4) error = %v", err)
	}
	if res.left != 4 || res.right != 5 || !res.hasRight {
		t.Fatalf("resolveFrom(4) = %+v, want left=4 right=5 hasRight=true", res)
	}
}

// TestResolveFrom_ConsecutiveWidePages_EachShownAloneInTurn covers two
// adjacent double-page spreads (e.g. a multi-page foldout): stepping
// from the first wide page must land on the second one next, each shown
// alone on its own screen, with no attempt to pair them together (a wide
// left page is always shown alone regardless of what its neighbor is --
// resolveFrom/resolveArbitrary never even check a wide left's right
// candidate).
func TestResolveFrom_ConsecutiveWidePages_EachShownAloneInTurn(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{
		2: wideTestImage(), 3: wideTestImage(), 4: tallTestImage(),
	}}
	const total = 5

	res, err := resolveFrom(total, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(2) error = %v", err)
	}
	if res.left != 2 || res.hasRight || res.showMore {
		t.Fatalf("resolveFrom(2) = %+v, want left=2 hasRight=false showMore=false (wide, shown alone)", res)
	}

	res, err = resolveFrom(total, 3, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(3) error = %v", err)
	}
	if res.left != 3 || res.hasRight || res.showMore {
		t.Fatalf("resolveFrom(3) = %+v, want left=3 hasRight=false showMore=false (also wide, also shown alone)", res)
	}

	res, err = resolveFrom(total, 4, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(4) error = %v", err)
	}
	if res.left != 4 || res.hasRight || res.showMore {
		t.Fatalf("resolveFrom(4) = %+v, want left=4 hasRight=false showMore=false (dangling last page, not wide)", res)
	}
}
```

- [ ] **Step 2: Run tests to confirm they fail**

Run: `.\test.ps1 ./internal/reader/... -run TestResolveFrom -v`
Expected: FAIL — `resolveFrom` undefined (compile error).

- [ ] **Step 3: Implement `resolveFrom`**

Add to `internal/reader/spread.go` (after `resolveArbitrary`):

```go
// resolveFrom resolves the auto-detect-aware spread starting exactly at
// anchor, with no index-parity math: left is always anchor itself. This
// is what makes forward stepping past an override (see
// view_autodetect.go's nextPageAuto) advance to the deferred/next page
// correctly, rather than resolveArbitrary's naive-parity re-derivation
// recomputing the same spread it just left.
//
// Deliberately takes no mode parameter (unlike resolveArbitrary) -- with
// no parity math, there's nothing here that depends on which two-page
// pairing scheme is active. Same call-site gating requirement as
// resolveArbitrary; also does not (and must not) special-case
// PageDisplaySingle itself -- the caller's gate already guarantees this
// is never reached in that mode.
func resolveFrom(total, anchor int, fetchLeft, peekRight func(int) (image.Image, error)) (spreadResolution, error) {
	leftImg, err := fetchLeft(anchor)
	if err != nil {
		return spreadResolution{}, err
	}
	if isWidePage(leftImg) {
		return spreadResolution{left: anchor, leftImg: leftImg}, nil
	}

	right := anchor + 1
	if right >= total {
		return spreadResolution{left: anchor, leftImg: leftImg}, nil
	}

	rightImg, err := peekRight(right)
	if err != nil {
		return spreadResolution{}, err
	}
	if isWidePage(rightImg) {
		return spreadResolution{left: anchor, right: right, leftImg: leftImg, rightImg: rightImg, showMore: true}, nil
	}
	return spreadResolution{left: anchor, right: right, leftImg: leftImg, rightImg: rightImg, hasRight: true}, nil
}
```

- [ ] **Step 4: Run tests to confirm they pass**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS (all `internal/reader` tests — this also re-confirms Tasks 2-3's tests and every pre-existing test in the package still pass, since nothing else has changed yet).

- [ ] **Step 5: Commit**

```bash
git add internal/reader/spread.go internal/reader/spread_test.go
git commit -m "Add resolveFrom and the full worked-example trace test"
```

---

### Task 5: Rendering — pageArea's "more" indicator

**Files:**
- Modify: `internal/reader/pagearea.go`
- Modify: `internal/reader/pagearea_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `internal/reader/pagearea_test.go`:

```go
// TestPageArea_ShowMoreIndicator_TogglesIconVisibility covers the
// indicator's own show/hide lifecycle in isolation -- View.showSpread is
// what actually drives it in practice (see view_test.go).
func TestPageArea_ShowMoreIndicator_TogglesIconVisibility(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	p := newPageArea(left, right, color.Black, func(tapZone) {})

	if p.moreIcon.Visible() {
		t.Error("moreIcon.Visible() = true at construction, want false")
	}

	p.ShowMoreIndicator(true)
	if !p.moreIcon.Visible() {
		t.Error("moreIcon.Visible() = false after ShowMoreIndicator(true), want true")
	}

	p.ShowMoreIndicator(false)
	if p.moreIcon.Visible() {
		t.Error("moreIcon.Visible() = true after ShowMoreIndicator(false), want false")
	}
}

// TestPageArea_Layout_MoreIndicator_LeftAtHalfWidth_NotFullWidth confirms
// the branch-ordering fix from spec review: with the indicator showing,
// left must NOT take the full-width path (right is hidden in this state
// too, same as the plain single-page case, so the indicator check has to
// come first).
func TestPageArea_Layout_MoreIndicator_LeftAtHalfWidth_NotFullWidth(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newPageArea(left, right, color.Black, func(tapZone) {})
	p.ShowMoreIndicator(true)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if got := left.Size(); got != fyne.NewSize(150, 100) {
		t.Errorf("left.Size() = %v, want (150, 100) (half width, not full 300 -- indicator branch must run before the full-width catch-all)", got)
	}
}

// TestPageArea_Layout_MoreIndicator_MatchesLeftsRenderedWidth covers the
// visual-balance requirement from design review: the indicator's
// placeholder box must mirror left's actual rendered (contain-fit)
// width, not the raw half-box, so a letterboxed left page doesn't leave
// the spread looking lopsided. Icon itself stays a fixed 48x48, centered
// within that box.
func TestPageArea_Layout_MoreIndicator_MatchesLeftsRenderedWidth(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	left.Image = image.NewRGBA(image.Rect(0, 0, 100, 1000)) // tall, narrow
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newPageArea(left, right, color.Black, func(tapZone) {})
	p.ShowMoreIndicator(true)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	// Same height-constrained contain-fit math as
	// TestPageArea_Layout_RightVisible_LetterboxedImages_FlushAtSeam:
	// scale = 100/1000 = 0.1, so left's rendered content is 10x100, not
	// the full 150x100 half.
	wantLeftSize := fyne.NewSize(10, 100)
	if got := left.Size(); got != wantLeftSize {
		t.Fatalf("left.Size() = %v, want %v", got, wantLeftSize)
	}

	// The indicator's mirrored box is flush against the seam (x=150),
	// 10px wide (matching left's rendered width) -- the 48x48 icon is
	// centered within that box on both axes, even though the box itself
	// (10px) is narrower than the icon.
	wantIconX := float32(150) + (float32(10)-moreIndicatorIconSize)/2
	wantIconY := (float32(100) - moreIndicatorIconSize) / 2
	if got := p.moreIcon.Position(); got != fyne.NewPos(wantIconX, wantIconY) {
		t.Errorf("moreIcon.Position() = %v, want (%v, %v)", got, wantIconX, wantIconY)
	}
	if got := p.moreIcon.Size(); got != fyne.NewSize(moreIndicatorIconSize, moreIndicatorIconSize) {
		t.Errorf("moreIcon.Size() = %v, want (%v, %v)", got, moreIndicatorIconSize, moreIndicatorIconSize)
	}
}

// TestPageArea_Layout_MoreIndicator_SeamLineVisible confirms the seam
// divider stays shown in the indicator state, matching a normal pair's
// look (per design).
func TestPageArea_Layout_MoreIndicator_SeamLineVisible(t *testing.T) {
	left := canvas.NewImageFromResource(nil)
	right := canvas.NewImageFromResource(nil)
	right.Hide()
	p := newPageArea(left, right, color.Black, func(tapZone) {})
	p.ShowMoreIndicator(true)
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	if !p.seamLine.Visible() {
		t.Error("seamLine.Visible() = false with the indicator showing, want true")
	}
}
```

- [ ] **Step 2: Run tests to confirm they fail**

Run: `.\test.ps1 ./internal/reader/... -run TestPageArea_ShowMoreIndicator -v`
Run: `.\test.ps1 ./internal/reader/... -run TestPageArea_Layout_MoreIndicator -v`
Expected: FAIL — `p.moreIcon`/`p.ShowMoreIndicator`/`moreIndicatorIconSize` undefined (compile error).

- [ ] **Step 3: Implement the indicator**

In `internal/reader/pagearea.go`, add the import and constant:

```go
import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// moreIndicatorIconSize is the "more content" icon's fixed width/height
// in a right-wide-page indicator spread -- medium-sized (not a tiny
// glyph) per design review.
const moreIndicatorIconSize float32 = 48
```

Add `moreIcon` to the `pageArea` struct and construct/hide it in `newPageArea`:

```go
type pageArea struct {
	widget.BaseWidget
	left, right    *canvas.Image
	seamLine       *canvas.Rectangle
	moreIcon       *widget.Icon
	bg             *canvas.Rectangle
	dismissOverlay *canvas.Rectangle
	onZoneTapped   func(zone tapZone)
}

func newPageArea(left, right *canvas.Image, bgColor color.Color, onZoneTapped func(zone tapZone)) *pageArea {
	p := &pageArea{
		left:           left,
		right:          right,
		seamLine:       canvas.NewRectangle(pageSpreadSeamColor),
		moreIcon:       widget.NewIcon(theme.ContentRedoIcon()),
		bg:             canvas.NewRectangle(bgColor),
		dismissOverlay: canvas.NewRectangle(pageAreaDismissOverlayColor),
		onZoneTapped:   onZoneTapped,
	}
	p.seamLine.Hide()
	p.moreIcon.Hide()
	p.dismissOverlay.Hide()
	p.ExtendBaseWidget(p)
	return p
}

// ShowMoreIndicator shows/hides the "more content on the next page"
// icon -- called from View.showSpread whenever a resolved spread has
// showMore=true (see spread.go's spreadResolution).
func (p *pageArea) ShowMoreIndicator(show bool) {
	if show {
		p.moreIcon.Show()
	} else {
		p.moreIcon.Hide()
	}
}
```

Add `p.moreIcon` to `CreateRenderer`'s object set:

```go
func (p *pageArea) CreateRenderer() fyne.WidgetRenderer {
	spread := container.New(pageSpreadLayout{}, p.left, p.right, p.seamLine, p.moreIcon)
	return widget.NewSimpleRenderer(container.NewStack(p.bg, spread, p.dismissOverlay))
}
```

Rewrite `pageSpreadLayout.Layout` with the indicator branch checked first, and change `layoutFlushAgainstSeam` to return the `displaySize` it computes:

```go
func (pageSpreadLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	left, right, seam, moreIcon := objects[0].(*canvas.Image), objects[1].(*canvas.Image), objects[2].(*canvas.Rectangle), objects[3].(*widget.Icon)

	if moreIcon.Visible() {
		half := size.Width / 2
		leftSize := layoutFlushAgainstSeam(left, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), true)

		seam.Show()
		seam.Move(fyne.NewPos(half, 0))
		seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))

		iconX := half + (leftSize.Width-moreIndicatorIconSize)/2
		iconY := (size.Height - moreIndicatorIconSize) / 2
		moreIcon.Move(fyne.NewPos(iconX, iconY))
		moreIcon.Resize(fyne.NewSize(moreIndicatorIconSize, moreIndicatorIconSize))
		return
	}

	if !right.Visible() {
		seam.Hide()
		left.Move(fyne.NewPos(0, 0))
		left.Resize(size)
		return
	}

	half := size.Width / 2
	layoutFlushAgainstSeam(left, fyne.NewPos(0, 0), fyne.NewSize(half, size.Height), true)
	layoutFlushAgainstSeam(right, fyne.NewPos(half, 0), fyne.NewSize(size.Width-half, size.Height), false)

	seam.Show()
	seam.Move(fyne.NewPos(half, 0))
	seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))
}

func layoutFlushAgainstSeam(img *canvas.Image, boxPos fyne.Position, boxSize fyne.Size, seamSide bool) fyne.Size {
	displaySize := boxSize
	if img.Image != nil {
		bounds := img.Image.Bounds()
		imgW, imgH := float32(bounds.Dx()), float32(bounds.Dy())
		if imgW > 0 && imgH > 0 {
			if scaledWidth := imgW * (boxSize.Height / imgH); scaledWidth <= boxSize.Width {
				displaySize = fyne.NewSize(scaledWidth, boxSize.Height) // height-constrained
			} else {
				displaySize = fyne.NewSize(boxSize.Width, imgH*(boxSize.Width/imgW)) // width-constrained
			}
		}
	}

	x := boxPos.X
	if seamSide {
		x = boxPos.X + boxSize.Width - displaySize.Width
	}
	y := boxPos.Y + (boxSize.Height-displaySize.Height)/2
	img.Move(fyne.NewPos(x, y))
	img.Resize(displaySize)
	return displaySize
}
```

(Only the function signature/final `return` line and the new first `Layout` branch are new; the rest of `layoutFlushAgainstSeam`'s body and `Layout`'s other two branches are unchanged from today.)

- [ ] **Step 4: Run tests to confirm they pass**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS (all `internal/reader` tests, including every pre-existing `pagearea_test.go` case — confirms the branch reordering didn't disturb the plain single-page/normal-pair layouts).

- [ ] **Step 5: Commit**

```bash
git add internal/reader/pagearea.go internal/reader/pagearea_test.go
git commit -m "Add pageArea's more-content indicator rendering"
```

---

### Task 6: View wiring — config plumbing, `showSpread` signature, plain/auto split

**Files:**
- Modify: `internal/reader/view.go`
- Modify: `internal/reader/view_test.go`
- Modify: `cmd/longbox-reader/main.go` (constructor call site only — full wiring is Task 9)

This task wires the new constructor parameters and struct fields through, splits `turnToSpread` into a plain/auto dispatcher, and updates `showSpread`'s signature — without yet implementing the auto-detect navigation logic itself (that's Task 7). After this task, auto-detect mode will construct and render correctly but `nextPage`/`prevPage` will still use the plain path unconditionally (this task doesn't touch them) — Task 7 finishes the picture. This task's own tests only cover the plain path (unchanged) plus construction/rendering of the auto path, not full auto-detect navigation.

- [ ] **Step 1: Write the failing tests**

Add to `internal/reader/view_test.go`, near the top with the other page-image helpers:

```go
func testWidePage() image.Image { return image.NewRGBA(image.Rect(0, 0, 20, 10)) }
func testTallPage() image.Image { return image.NewRGBA(image.Rect(0, 0, 10, 20)) }
```

Add a new constructor test helper, alongside `newTestViewWithPages`:

```go
// newTestViewWithAutoDetect is newTestView plus explicit control over
// pageMode and autoDetectSpreads, for tests exercising the auto-detect
// path. Two-page modes route their initial render through the worker
// (same as newTestViewWithPages), so callers must drainOne(t, pending)
// once before asserting on the initial display.
func newTestViewWithAutoDetect(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, pageMode PageDisplayMode, autoDetectSpreads bool) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, func() {}, false, nil, pageMode, nil, autoDetectSpreads, nil, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	return v, pending
}
```

Add the construction/rendering test:

```go
// TestView_Construction_AutoDetectOn_WideFirstPage_ShowsAlone confirms
// the auto-detect path is actually wired up: opening a comic whose first
// spread's naive pair has a wide right-hand page renders the indicator
// state immediately, without needing any navigation first.
func TestView_Construction_AutoDetectOn_WideFirstPage_ShowsAlone(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testWidePage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, yacreader.Comic{}, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	if v.pageImageRight.Visible() {
		t.Error("pageImageRight.Visible() = true, want false (right, page index 1, is wide -- indicator expected instead)")
	}
}
```

- [ ] **Step 2: Run tests to confirm they fail**

Run: `.\test.ps1 ./internal/reader/... -run TestView_Construction_AutoDetectOn -v`
Expected: FAIL — `newView`'s call in the new helper has the wrong number of arguments (compile error), since `newView` hasn't gained the new params yet.

- [ ] **Step 3: Wire the new constructor params and split `turnToSpread`**

In `internal/reader/view.go`, add fields to `View` (after `onPageDisplayModeChanged`):

```go
	// onPageDisplayModeChanged reports a pages-per-screen dropdown
	// selection to the caller (cmd/longbox-reader persists it to
	// config.json) -- see setPageDisplayMode.
	onPageDisplayModeChanged func(mode PageDisplayMode)

	// autoDetectSpreads mirrors internal/config.Config.ReaderSpreadAutoDetect
	// -- gates nextPage/prevPage/turnToSpread between today's unchanged
	// plain path and the auto-detect path (view_autodetect.go). onSpreadAutoDetectChanged
	// reports a Reading Settings checkbox change to the caller, same
	// apply-immediately pattern as onBackgroundColorChanged.
	autoDetectSpreads         bool
	onSpreadAutoDetectChanged func(auto bool)

	// curSpread and spreadAnchors are populated only while running the
	// auto-detect path (pageMode is two-page AND autoDetectSpreads is
	// on) -- see view_autodetect.go. Untouched, and never read, while
	// running the plain path.
	curSpread     spreadResolution
	spreadAnchors []int
```

Update `New`/`newView` signatures (add `autoDetectSpreads bool, onSpreadAutoDetectChanged func(auto bool)` right after `onPageDisplayModeChanged`, before `onToggleFullScreen`):

```go
func New(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), pageMode PageDisplayMode, onPageDisplayModeChanged func(mode PageDisplayMode), autoDetectSpreads bool, onSpreadAutoDetectChanged func(auto bool), onToggleFullScreen func()) *View {
	return newView(win, worker, state, c, firstPage, onBack, backgroundWhite, onBackgroundColorChanged, pageMode, onPageDisplayModeChanged, autoDetectSpreads, onSpreadAutoDetectChanged, onToggleFullScreen, fyne.Do)
}

func newView(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), pageMode PageDisplayMode, onPageDisplayModeChanged func(mode PageDisplayMode), autoDetectSpreads bool, onSpreadAutoDetectChanged func(auto bool), onToggleFullScreen func(), dispatch func(func())) *View {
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
		onToggleFullScreen:        onToggleFullScreen,
	}
```

(Everything else in `newView`'s body is unchanged, except the single-page instant path's `showSpread` call — see below.)

Update `showSpread` to take the new `showMore` parameter:

```go
// showSpread displays left (and right, if hasRight -- or the "more"
// indicator instead of right, if showMore). Setting .Image directly
// rather than .Resource is what actually skips canvas.Image.Refresh()'s
// own image.Decode call -- the whole point of prefetching decoded pixels
// instead of raw bytes is wasted if Fyne just re-decodes them here
// anyway. pageArea.Refresh() (not just the two images' own Refresh) is
// what makes pageSpreadLayout recompute for right's new Visible() state
// -- same reasoning as showBars' v.barsLayer.Refresh() call: a child's
// own Show()/Hide() doesn't itself trigger its parent container's
// Layout.
func (v *View) showSpread(left, right image.Image, hasRight, showMore bool) {
	v.pageImageLeft.Image = left
	if hasRight {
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

Update the single-page instant path's call site in `newView` (the only other `showSpread` call today):

```go
	if v.pageMode == PageDisplaySingle {
		v.showSpread(firstPage, nil, false, false)
	} else {
		v.turnToSpread(state.CurrentPage())
	}
```

Split `turnToSpread` into a dispatcher plus the renamed plain path (this is today's `turnToSpread` body, unchanged except its name and `showSpread` call's new trailing `false`):

```go
// turnToSpread fetches and displays the spread containing target (any
// raw page index -- Home/End/slider-seek/mode-switch/Reading-Settings-
// auto-detect-toggle/open all funnel through this one path).
//
// Single-page mode, and two-page mode with auto-detect off, run
// turnToSpreadPlain: today's unmodified spreadFor-driven resolution,
// completely untouched by this function. Two-page mode with auto-detect
// on runs turnToSpreadAuto instead (view_autodetect.go), which
// additionally checks each candidate page's aspect ratio and may show
// fewer pages than spreadFor's naive pairing would.
func (v *View) turnToSpread(target int) {
	if v.pageMode == PageDisplaySingle || !v.autoDetectSpreads {
		v.turnToSpreadPlain(target)
		return
	}
	v.turnToSpreadAuto(target)
}

// spreadResult carries turnToSpreadPlain's worker-goroutine fetch back to
// its UI-goroutine callback (see engineworker.Worker.Submit's any-typed
// result convention). Used only by the plain path -- the auto-detect
// path uses spread.go's spreadResolution instead (see
// view_autodetect.go).
type spreadResult struct {
	left, right image.Image
	hasRight    bool
}

// turnToSpreadPlain is today's unmodified resolution -- pure
// index-parity pairing via spreadFor, no wide-page detection. Never
// reads or writes curSpread/spreadAnchors; those belong exclusively to
// the auto-detect path.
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
		if err != nil {
			return nil, err
		}
		var rightImg image.Image
		if hasRight {
			rightImg, err = v.state.PeekPage(right)
			if err != nil {
				return nil, err
			}
		}
		// Auto-mark-read fallback: SetCurrentPage(left) only auto-marks
		// read when left itself is the comic's last page (see
		// engine/comic.Session.SetCurrentPage). A full-pair final spread
		// persists left (the pair's lower index, always < total-1 -- see
		// spread.go) as current, so that check can never fire even
		// though the pair's right-hand page IS the comic's true last
		// page. This is what catches that case; a dangling-single-page
		// final spread (hasRight false, left == total-1) is already
		// handled by SetCurrentPage's own check, so this is skipped
		// then.
		if hasRight && right == total-1 {
			if err := v.state.MarkRead(); err != nil {
				return nil, err
			}
		}
		return spreadResult{left: leftImg, right: rightImg, hasRight: hasRight}, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			v.busy = false
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			res := result.(spreadResult)
			v.showSpread(res.left, res.right, res.hasRight, false)
		})
	})
}
```

`turnToSpreadAuto` doesn't exist yet — Task 7 adds it in the new `view_autodetect.go` file. This task's own test (`TestView_Construction_AutoDetectOn_WideFirstPage_ShowsAlone`) won't compile until then, which is expected: **Step 4 of this task is allowed to fail on that one test** as long as the failure is specifically "`turnToSpreadAuto` undefined," confirming everything else in this task is wired correctly. Task 7 makes it pass for real.

Update the `nextPage`/`prevPage`/`seekPage`/`setPageDisplayMode` call sites that referenced the old, now-renamed function — search for `turnToSpread(` inside `view.go` and leave every call exactly as-is (they all call the public dispatcher `turnToSpread`, not the renamed `turnToSpreadPlain`, so no changes needed there); this includes `setPageDisplayMode`'s existing `v.turnToSpread(v.state.CurrentPage())` call and `seekPage`'s `v.turnToSpread(page)`.

Add `setSpreadAutoDetect` (mirrors `setPageDisplayMode`) and wire it into `openReadingSettings` — Task 8 finishes the dialog side of this, but add the method now so it's available:

```go
// setSpreadAutoDetect applies a Reading Settings "Auto-detect double-page
// spreads" change immediately, reports it to the caller (persisted to
// config.json) via onSpreadAutoDetectChanged, and reflows the display to
// the current page under the new setting -- matching
// setPageDisplayMode's "no need to turn a page first" behavior. Routes
// through turnToSpread (the gated dispatcher), so the new setting takes
// effect immediately: turning it on establishes curSpread/spreadAnchors
// fresh; turning it off just leaves the plain path in charge, since it
// never reads them.
func (v *View) setSpreadAutoDetect(auto bool) {
	v.autoDetectSpreads = auto
	if v.onSpreadAutoDetectChanged != nil {
		v.onSpreadAutoDetectChanged(auto)
	}
	v.turnToSpread(v.state.CurrentPage())
}
```

- [ ] **Step 4: Run tests to confirm the expected build failure**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: **the whole package fails to build** (an undefined identifier fails compilation for the entire test binary, not just the one test that uses it — Go doesn't report per-test pass/fail when the package itself won't compile). You'll see something like:

```
# longbox-reader/internal/reader [longbox-reader/internal/reader.test]
./view_test.go:XXX:XX: undefined: turnToSpreadAuto
FAIL	longbox-reader/internal/reader [build failed]
```

This is expected and correct at this point — confirm the *only* compiler error mentioned is `turnToSpreadAuto` (or the identical error from `v.turnToSpreadAuto` inside `turnToSpread`'s new branch in `view.go`, if that's what the compiler surfaces first). If you see any *other* compile error (a typo, a mismatched signature, etc.), stop and fix it now — that's a real mistake in this task's own edits, not the expected gap.

- [ ] **Step 5: Update the other constructor-calling test helpers**

Update `newTestView`, `newTestViewWithBackground`, `newTestViewWithPages` in `internal/reader/view_test.go` to pass `false, nil` for the two new params (auto-detect off by default, matching how `backgroundWhite`/`onBackgroundColorChanged` already default to `false`/`nil` in `newTestView`):

```go
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, onBack, false, nil, PageDisplaySingle, nil, false, nil, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	return v, pending
}

func newTestViewWithBackground(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, backgroundWhite bool, onBackgroundColorChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, func() {}, backgroundWhite, onBackgroundColorChanged, PageDisplaySingle, nil, false, nil, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	return v, pending
}

func newTestViewWithPages(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, pageMode PageDisplayMode, onPageDisplayModeChanged func(PageDisplayMode)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, func() {}, false, nil, pageMode, onPageDisplayModeChanged, false, nil, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	return v, pending
}
```

> Note: this repo's `newTestView`/etc. helpers already have `testToggleFullScreen` woven in from the earlier fullscreen-sizing-bug fix — if your working tree predates that, the fourth-from-last argument in each call above is the fullscreen callback, not something this task introduces; keep whatever's already there and just insert `false, nil` in the position shown (right after the `pageMode`/`onPageDisplayModeChanged` pair).

- [ ] **Step 6: Run the full package test to confirm the same expected build failure**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: same as Step 4 — the package still fails to build, still citing `turnToSpreadAuto` as the only undefined reference (this step's helper-function edits don't add any new compile dependency, so the error should be unchanged).

- [ ] **Step 7: Update `cmd/longbox-reader/main.go`'s `reader.New` call site so the whole repo still builds**

This is a **temporary, incomplete** update just to keep `go build ./...`/`go vet ./...` green until Task 9 finishes main.go properly — pass `a.cfg.ReaderSpreadAutoDetect` and a placeholder `nil` for the callback (Task 9 replaces the `nil`):

In `cmd/longbox-reader/main.go`'s `onOpenComic`:

```go
			view := reader.New(a.win, a.worker, a.state, c, result.(image.Image), a.backToLibrary, a.cfg.ReaderBackgroundWhite, a.onReaderBackgroundColorChanged, reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode), a.onReaderPageDisplayModeChanged, a.cfg.ReaderSpreadAutoDetect, nil, a.toggleFullScreen)
```

This won't fully build yet either, since `turnToSpreadAuto` is still missing — that's expected and resolved in Task 7. Skip ahead to Task 7 now; **do not commit yet** — Task 6 has no commit step of its own. Tasks 6 and 7 commit together as one commit at the end of Task 7 (see Task 7's own Step 7).

---

### Task 7: Auto-detect navigation — `view_autodetect.go`

**Files:**
- Create: `internal/reader/view_autodetect.go`
- Modify: `internal/reader/view.go:485-499` (`nextPage`/`prevPage`)
- Modify: `internal/reader/view_test.go`
- Modify: `cmd/longbox-reader/main.go` (finish Task 6's placeholder — same temporary `nil` stays until Task 9)

This is the core of the feature: `turnToSpreadAuto`, `nextPageAuto`, `prevPageAuto`, the anchor stack, and the `nextPage`/`prevPage` gate. Builds directly on Task 6's `turnToSpread` dispatcher and Task 3/4's `resolveArbitrary`/`resolveFrom`.

- [ ] **Step 1: Write the failing tests**

First, a prerequisite fix to `fakeEngine` itself (`internal/reader/view_test.go`): today's `fakeEngine.SetCurrentPage` just moves `f.current` and returns the page — it never mirrors the real Engine's own auto-mark-read-on-last-page behavior (`engine/comic.Session.SetCurrentPage` calls `s.progress.SetRead(s.hash, true)` internally whenever `i == s.PageCount()-1`, confirmed in `engine/comic/session.go:250`). That's fine for every existing test (they only ever reach the fallback's explicit `MarkRead()` path, never the Engine's own internal one), but the deferred-last-page test below specifically needs to observe *that* path: a wide page shown alone via `resolveFrom` has `hasRight=false`, so `markReadFallback` (view_autodetect.go) never fires for it — by design, the real Session's own internal check is what's supposed to catch it once actually reached. Update `SetCurrentPage`:

```go
func (f *fakeEngine) SetCurrentPage(i int) (image.Image, error) {
	if f.seekErr != nil {
		return nil, f.seekErr
	}
	f.current = i
	if i == len(f.pages)-1 {
		f.markReadCalled = true
	}
	return f.pages[f.current], nil
}
```

This mirrors the real Session's contract at the level `markReadCalled` observes (both mean "the comic became read"), and doesn't change behavior for any existing test: `TestView_TwoPageCoverMode_FinalFullPair_MarksRead` (view_test.go:967) only ever calls `SetCurrentPage` with the pair's *left* index (always `< total-1`), never the true last index directly, so it still exercises the fallback path exactly as before; `TestView_KeyHomeEnd_JumpsToFirstAndLastPage` does reach the last index via `SetCurrentPage` but never asserts on `markReadCalled` either way.

Now add to `internal/reader/view_test.go`:

```go
// TestView_AutoDetectSpreads_WorkedExample reproduces the design doc's
// full worked example through real Next/Prev navigation: page index 3
// (1-based page 4) is a wide double-page spread. Also confirms the
// anchor stack reconstructs the exact same spreads going back as were
// shown going forward.
func TestView_AutoDetectSpreads_WorkedExample(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testWidePage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, yacreader.Comic{}, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // newView's construction-time turnToSpread

	if v.curSpread.left != 0 || v.curSpread.right != 1 || !v.curSpread.hasRight {
		t.Fatalf("initial curSpread = %+v, want left=0 right=1 hasRight=true", v.curSpread)
	}

	v.nextPage()
	drainOne(t, pending)
	if v.curSpread.left != 2 || v.curSpread.right != 3 || v.curSpread.hasRight || !v.curSpread.showMore {
		t.Fatalf("after 1st Next, curSpread = %+v, want left=2 right=3 hasRight=false showMore=true", v.curSpread)
	}

	v.nextPage()
	drainOne(t, pending)
	if v.curSpread.left != 3 || v.curSpread.hasRight || v.curSpread.showMore {
		t.Fatalf("after 2nd Next, curSpread = %+v, want left=3 hasRight=false showMore=false", v.curSpread)
	}

	v.nextPage()
	drainOne(t, pending)
	if v.curSpread.left != 4 || v.curSpread.right != 5 || !v.curSpread.hasRight {
		t.Fatalf("after 3rd Next, curSpread = %+v, want left=4 right=5 hasRight=true", v.curSpread)
	}

	// Walk all the way back via Prev; each spread must match exactly
	// what Next showed on the way forward.
	v.prevPage()
	drainOne(t, pending)
	if v.curSpread.left != 3 || v.curSpread.hasRight || v.curSpread.showMore {
		t.Fatalf("after 1st Prev, curSpread = %+v, want left=3 hasRight=false showMore=false", v.curSpread)
	}

	v.prevPage()
	drainOne(t, pending)
	if v.curSpread.left != 2 || v.curSpread.right != 3 || v.curSpread.hasRight || !v.curSpread.showMore {
		t.Fatalf("after 2nd Prev, curSpread = %+v, want left=2 right=3 hasRight=false showMore=true", v.curSpread)
	}

	v.prevPage()
	drainOne(t, pending)
	if v.curSpread.left != 0 || v.curSpread.right != 1 || !v.curSpread.hasRight {
		t.Fatalf("after 3rd Prev, curSpread = %+v, want left=0 right=1 hasRight=true", v.curSpread)
	}
}

// TestView_AutoDetectSpreads_MarkRead_DeferredLastPage guards the exact
// bug caught in spec review round 1: a wide page deferred by the "more"
// indicator, which then turns out to be the book's true last page, must
// still get marked read once actually reached -- the buggy first-draft
// anchor formula ("rightmost + 1") would have pushed past total and made
// this page permanently unreachable.
func TestView_AutoDetectSpreads_MarkRead_DeferredLastPage(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testWidePage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, yacreader.Comic{}, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	v.nextPage() // -> left=2, right=3 deferred (showMore)
	drainOne(t, pending)
	if engine.markReadCalled {
		t.Fatal("markReadCalled = true after landing on the indicator spread, want false (true last page not reached yet)")
	}

	v.nextPage() // -> left=3, the deferred wide page, which IS total-1
	drainOne(t, pending)
	if v.curSpread.left != 3 {
		t.Fatalf("curSpread.left = %d after 2nd Next, want 3 (must not skip past the deferred last page)", v.curSpread.left)
	}
	if !engine.markReadCalled {
		t.Error("markReadCalled = false after reaching the deferred true last page, want true")
	}
}

// TestView_AutoDetectSpreads_MarkRead_OrdinaryFinalPair guards against
// regressing the base two-page-spread design's existing MarkRead
// fallback while this code is restructured for auto-detect: an ordinary
// final pair (neither page wide) still needs it, since
// SetCurrentPage(left) alone can't auto-mark (left is always < total-1
// for a pair).
func TestView_AutoDetectSpreads_MarkRead_OrdinaryFinalPair(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, yacreader.Comic{}, pages[2], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	if v.curSpread.left != 2 || v.curSpread.right != 3 || !v.curSpread.hasRight {
		t.Fatalf("initial curSpread = %+v, want left=2 right=3 hasRight=true", v.curSpread)
	}
	if !engine.markReadCalled {
		t.Error("markReadCalled = false for a final full pair, want true (base design's existing fallback)")
	}
}

// TestView_AutoDetectSpreads_PrevPage_NoStackHistory_FallsBack covers a
// Prev pressed right after a fresh jump (no anchor-stack history yet):
// falls back to resolveArbitrary on left-1 rather than doing nothing.
func TestView_AutoDetectSpreads_PrevPage_NoStackHistory_FallsBack(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 2}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, yacreader.Comic{}, pages[2], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // lands on (2,3), no stack history before it

	v.prevPage()
	drainOne(t, pending)

	if v.curSpread.left != 0 || v.curSpread.right != 1 || !v.curSpread.hasRight {
		t.Fatalf("curSpread after fallback Prev = %+v, want left=0 right=1 hasRight=true", v.curSpread)
	}
}

// TestView_AutoDetectSpreads_PrevPage_AtBookStart_NoOp confirms there's
// truly nothing before the book's first page.
func TestView_AutoDetectSpreads_PrevPage_AtBookStart_NoOp(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithAutoDetect(win, worker, engine, yacreader.Comic{}, pages[0], PageDisplayTwoPage, true)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	v.prevPage() // no-op: already at the book's start

	select {
	case fn := <-pending:
		t.Fatalf("expected no dispatched work from Prev at the book's start, got one: %v", fn)
	default:
	}
}

// TestView_SetSpreadAutoDetect_ReflowsImmediately mirrors
// TestView_SetPageDisplayMode's "no need to turn a page first" behavior
// for the new checkbox: enabling auto-detect mid-read immediately
// reflows the current position under the new setting.
func TestView_SetSpreadAutoDetect_ReflowsImmediately(t *testing.T) {
	_ = test.NewApp()
	pages := []image.Image{testTallPage(), testWidePage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	pending := make(chan func(), 8)
	var gotChange bool
	v := newView(win, worker, engine, yacreader.Comic{}, pages[0], func() {}, false, nil, PageDisplayTwoPage, nil, false, func(auto bool) { gotChange = auto }, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // plain-path construction, auto-detect starts off: shows (0,1) normally

	if !v.pageImageRight.Visible() {
		t.Fatal("setup: right not visible before enabling auto-detect, want the plain (0,1) pair shown")
	}

	v.setSpreadAutoDetect(true)
	drainOne(t, pending)

	if !gotChange {
		t.Error("onSpreadAutoDetectChanged was not called with true")
	}
	if v.curSpread.left != 0 || v.curSpread.hasRight || !v.curSpread.showMore {
		t.Fatalf("curSpread after enabling auto-detect = %+v, want left=0 hasRight=false showMore=true (page index 1 is wide)", v.curSpread)
	}
	if v.pageImageRight.Visible() {
		t.Error("right still visible after enabling auto-detect, want hidden (indicator shown instead)")
	}
}
```

- [ ] **Step 2: Run tests to confirm they fail**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: same package build failure as Task 6 Steps 4/6 — `turnToSpreadAuto` still undefined (more tests now reference it, but the compiler still just reports the one undefined-identifier error; it doesn't enumerate every call site).

- [ ] **Step 3: Implement `view_autodetect.go`**

Create `internal/reader/view_autodetect.go`:

```go
// Auto-detect-path navigation: turnToSpreadAuto (arbitrary jumps),
// nextPageAuto/prevPageAuto (sequential stepping via the anchor stack),
// and the shared MarkRead fallback -- see view.go's turnToSpread/
// nextPage/prevPage for the gate that routes here only once mode is
// known to be two-page and autoDetectSpreads is on, and spread.go for
// the pure resolveArbitrary/resolveFrom functions this all builds on.
// See docs/superpowers/specs/2026-08-07-reader-auto-detect-double-page-spreads-design.md
// for the full design, including why nextPage/prevPage can't just
// recompute from v.state.CurrentPage() via spreadFor the way the plain
// path does once a wide page can force a spread to split.
package reader

import "fyne.io/fyne/v2/dialog"

// turnToSpreadAuto is turnToSpread's auto-detect-on branch (two-page
// mode only -- see turnToSpread's gate). Resolves target via
// resolveArbitrary and always resets spreadAnchors to the resolved
// spread, since an arbitrary jump has no reliable relationship to
// whatever spread was on screen before it -- nextPage/prevPage instead
// advance from spreadAnchors/curSpread directly (see below) rather than
// calling this.
func (v *View) turnToSpreadAuto(target int) {
	if v.busy {
		return
	}
	total := v.state.PageCount()
	if target < 0 || target >= total {
		return
	}

	v.busy = true
	v.worker.Submit(func() (any, error) {
		res, err := resolveArbitrary(v.pageMode, total, target, v.state.SetCurrentPage, v.state.PeekPage)
		if err != nil {
			return nil, err
		}
		if err := v.markReadFallback(res, total); err != nil {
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
			v.showSpread(res.leftImg, res.rightImg, res.hasRight, res.showMore)
		})
	})
}

// nextPageAuto computes the anchor to advance to from curSpread directly
// (not spreadFor) -- branching on whether the current spread's right was
// actually shown or merely deferred. Using "rightmost + 1" uniformly
// (the design's first draft, caught in spec review) would skip straight
// over a deferred wide page instead of landing on it, and could push the
// anchor out of bounds if that page is the book's true last page.
func (v *View) nextPageAuto() {
	if v.busy {
		return
	}
	total := v.state.PageCount()
	var newAnchor int
	switch {
	case v.curSpread.showMore:
		newAnchor = v.curSpread.right // the deferred page itself, not its successor
	case v.curSpread.hasRight:
		newAnchor = v.curSpread.right + 1
	default:
		newAnchor = v.curSpread.left + 1
	}
	if newAnchor >= total {
		return
	}
	v.resolveFromAndShow(newAnchor, true)
}

// prevPageAuto pops spreadAnchors back to the previous spread actually
// shown, re-resolving it via resolveFrom (cheap: the relevant pages'
// wide-ness was already established when they were first shown, so the
// Engine's own cache serves the fetch) -- exactly correct for any
// sequence of forward-then-backward navigation, since every entry on the
// stack is a spread this session genuinely displayed. If there's no
// history to pop (a fresh jump landed here with nothing before it, or
// repeated Prev has already walked all the way back), falls back to
// turnToSpreadAuto on curSpread.left-1, which resolves via
// resolveArbitrary and resets the stack -- can't always perfectly
// reconstruct spreads before territory this session never visited
// forward through first (see the design doc).
func (v *View) prevPageAuto() {
	if v.busy {
		return
	}
	if len(v.spreadAnchors) > 1 {
		v.spreadAnchors = v.spreadAnchors[:len(v.spreadAnchors)-1]
		anchor := v.spreadAnchors[len(v.spreadAnchors)-1]
		v.resolveFromAndShow(anchor, false)
		return
	}
	if v.curSpread.left <= 0 {
		return
	}
	v.turnToSpreadAuto(v.curSpread.left - 1)
}

// resolveFromAndShow resolves the spread starting at anchor via
// resolveFrom and displays it, updating curSpread; if push is true, also
// pushes the resolved left onto spreadAnchors (nextPageAuto, extending
// the stack forward) -- prevPageAuto instead manages spreadAnchors
// itself (popping) before calling this, so it passes push=false.
func (v *View) resolveFromAndShow(anchor int, push bool) {
	v.busy = true
	total := v.state.PageCount()
	v.worker.Submit(func() (any, error) {
		res, err := resolveFrom(total, anchor, v.state.SetCurrentPage, v.state.PeekPage)
		if err != nil {
			return nil, err
		}
		if err := v.markReadFallback(res, total); err != nil {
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
			v.showSpread(res.leftImg, res.rightImg, res.hasRight, res.showMore)
		})
	})
}

// markReadFallback is the auto-mark-read fallback the auto-detect path
// needs, mirroring turnToSpreadPlain's own inline version (view.go):
// SetCurrentPage only auto-marks read when the page it's given IS the
// comic's last page, so a full pair's lower index (always < total-1)
// can't trigger it on its own. Applies whenever the wide-check concludes
// "neither page is wide, normal pair" and that pair happens to be the
// book's final one -- not just an "overridden spread" concern, since
// those are already covered by each deferred page's own future
// SetCurrentPage call. Deliberately a separate copy of
// turnToSpreadPlain's check rather than a shared helper across both
// paths -- keeping the plain path's existing code completely untouched
// was a deliberate call-site-gating decision (see the design doc).
func (v *View) markReadFallback(res spreadResolution, total int) error {
	if res.hasRight && res.right == total-1 {
		return v.state.MarkRead()
	}
	return nil
}
```

Now update `view.go`'s `nextPage`/`prevPage` to gate:

```go
// nextPage/prevPage step from whatever's actually on screen. Single-page
// mode, and two-page mode with auto-detect off, recompute the current
// spread's boundary from v.state.CurrentPage() via spreadFor alone --
// exactly today's existing behavior, unchanged, since pure index-parity
// pairing never needs anything more than the current page number to
// know its neighbors. Two-page mode with auto-detect on can't do that
// (see view_autodetect.go's package doc), so it steps from
// spreadAnchors/curSpread directly instead.
func (v *View) nextPage() {
	if v.pageMode == PageDisplaySingle || !v.autoDetectSpreads {
		total := v.state.PageCount()
		left, right, hasRight := spreadFor(v.pageMode, total, v.state.CurrentPage())
		rightmost := left
		if hasRight {
			rightmost = right
		}
		v.turnToSpreadPlain(rightmost + 1)
		return
	}
	v.nextPageAuto()
}

func (v *View) prevPage() {
	if v.pageMode == PageDisplaySingle || !v.autoDetectSpreads {
		total := v.state.PageCount()
		left, _, _ := spreadFor(v.pageMode, total, v.state.CurrentPage())
		v.turnToSpreadPlain(left - 1)
		return
	}
	v.prevPageAuto()
}
```

- [ ] **Step 4: Run tests to confirm they pass**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS — every test in `internal/reader`, including all of Tasks 2-6's tests and every pre-existing test in the package (the plain-path regression guard: nothing in Tasks 6-7 changed `turnToSpreadPlain`'s behavior, so every pre-existing next/prev/seek/mode-switch test must still pass unchanged).

If `go vet`/the build complains about an unused `"image"` import in `view_autodetect.go`, remove it.

- [ ] **Step 5: Finish `cmd/longbox-reader/main.go`'s build**

The Task 6 Step 7 placeholder (`nil` callback) is still in place — leave it; Task 9 replaces it. Just confirm the whole repo builds now that `turnToSpreadAuto` exists:

Run: `.\test.ps1 ./cmd/longbox-reader/... -run xxxNoSuchTest`
Expected: `ok  	longbox-reader/cmd/longbox-reader	[no test files]`.

- [ ] **Step 6: Run the full test suite once more**

Run: `.\test.ps1 ./... -v`
Expected: PASS across every package (this also re-confirms Task 1's config changes and Task 6's temporary main.go edit didn't break anything else in the repo).

- [ ] **Step 7: Commit (Tasks 6 and 7 together)**

```bash
git add internal/reader/view.go internal/reader/view_autodetect.go internal/reader/view_test.go cmd/longbox-reader/main.go
git commit -m "Wire auto-detect spread navigation into the Reader view"
```

---

### Task 8: Reading Settings dialog checkbox

**Files:**
- Modify: `internal/reader/readingsettings.go`
- Modify: `internal/reader/readingsettings_test.go`
- Modify: `internal/reader/view.go` (`openReadingSettings`)

- [ ] **Step 1: Write the failing tests**

Update the two existing calls in `internal/reader/readingsettings_test.go` (both currently `showReadingSettings(win, <bool>, func(bool) {})`) to pass the two new params:

```go
func TestShowReadingSettings_SeedsToggleFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, true, func(bool) {}, false, func(bool) {})

	if !d.toggle.Toggled {
		t.Error("toggle.Toggled = false, want true (seeded from backgroundWhite=true)")
	}
}

func TestShowReadingSettings_ToggleChange_AppliesImmediately(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	var got bool
	d := showReadingSettings(win, false, func(white bool) { called = true; got = white }, false, func(bool) {})

	test.Tap(d.toggle)

	if !called || !got {
		t.Errorf("onChanged called = %v with %v, want true with true", called, got)
	}
}
```

Add the new tests to the same file:

```go
func TestShowReadingSettings_SeedsAutoDetectCheckFromCurrentValue(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	d := showReadingSettings(win, false, func(bool) {}, true, func(bool) {})

	if !d.autoDetectCheck.Checked {
		t.Error("autoDetectCheck.Checked = false, want true (seeded from autoDetectSpreads=true)")
	}
}

// TestShowReadingSettings_SeedingAutoDetectCheck_DoesNotFireOnChanged
// guards a real Fyne footgun: widget.Check.SetChecked fires OnChanged as
// a side effect whenever the new value differs from the current one --
// seeding must set the Checked field directly (see toggleSwitch's own
// construction-time seeding for precedent), not call SetChecked, or
// every dialog open would spuriously re-persist the setting.
func TestShowReadingSettings_SeedingAutoDetectCheck_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	showReadingSettings(win, false, func(bool) {}, true, func(bool) { called = true })

	if called {
		t.Error("onAutoDetectChanged was called during construction/seeding, want it to only fire on real user interaction")
	}
}

func TestShowReadingSettings_AutoDetectCheckChange_AppliesImmediately(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	var called bool
	var got bool
	d := showReadingSettings(win, false, func(bool) {}, false, func(auto bool) { called = true; got = auto })

	test.Tap(d.autoDetectCheck)

	if !called || !got {
		t.Errorf("onAutoDetectChanged called = %v with %v, want true with true", called, got)
	}
}
```

- [ ] **Step 2: Run tests to confirm they fail**

Run: `.\test.ps1 ./internal/reader/... -run TestShowReadingSettings -v`
Expected: FAIL to compile — `showReadingSettings` has the wrong number of args, `d.autoDetectCheck` undefined.

- [ ] **Step 3: Implement the checkbox**

Replace `internal/reader/readingsettings.go`'s contents:

```go
package reader

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

// readingSettingsDialog is the handle returned by showReadingSettings.
// Its unexported fields let tests drive the toggle/checkbox and Close
// button directly, the same way internal/settings.Dialog exposes its
// fields.
type readingSettingsDialog struct {
	dialog          *dialog.CustomDialog
	toggle          *toggleSwitch
	autoDetectCheck *widget.Check
	closeBtn        *widget.Button
}

// showReadingSettings displays the modal Reading Settings dialog over
// win: the "Background color" white/black toggle (seeded from
// backgroundWhite) and the "Auto-detect double-page spreads" checkbox
// (seeded from autoDetectSpreads). Like the background toggle, there's
// no Save/Cancel staging -- both onChanged callbacks fire immediately as
// their control is flipped, so changes apply live (see
// View.setBackgroundWhite/setSpreadAutoDetect), and the dialog just has
// a single Close button.
//
// autoDetectCheck is seeded by setting Checked directly (not via
// SetChecked, which fires OnChanged as a side effect whenever the value
// differs from the widget's own zero-value default -- see
// readingsettings_test.go's seeding-doesn't-fire-OnChanged test) --
// mirrors newToggleSwitch's identical reasoning for seeding Toggled via
// its own struct literal instead of SetToggled.
func showReadingSettings(win fyne.Window, backgroundWhite bool, onChanged func(white bool), autoDetectSpreads bool, onAutoDetectChanged func(auto bool)) *readingSettingsDialog {
	d := &readingSettingsDialog{}
	d.toggle = newToggleSwitch(backgroundWhite, onChanged)

	d.autoDetectCheck = widget.NewCheck("", onAutoDetectChanged)
	d.autoDetectCheck.Checked = autoDetectSpreads

	bgRow := container.NewHBox(widget.NewLabel("Black"), d.toggle, widget.NewLabel("White"))
	content := widget.NewForm(
		widget.NewFormItem("Background color", bgRow),
		widget.NewFormItem("Auto-detect double-page spreads", d.autoDetectCheck),
	)

	d.dialog = dialog.NewCustomWithoutButtons("Reading Settings", content, win)
	d.closeBtn = widget.NewButton("Close", func() { d.dialog.Hide() })
	d.dialog.SetButtons([]fyne.CanvasObject{d.closeBtn})
	d.dialog.Show()

	return d
}
```

Update `internal/reader/view.go`'s `openReadingSettings`:

```go
// openReadingSettings shows the Reading Settings dialog (the settings
// cog's only action -- see topbar.go), seeded with the current
// background-color/auto-detect state and wired to apply changes
// immediately via setBackgroundWhite/setSpreadAutoDetect.
func (v *View) openReadingSettings() {
	showReadingSettings(v.win, v.backgroundWhite, v.setBackgroundWhite, v.autoDetectSpreads, v.setSpreadAutoDetect)
}
```

- [ ] **Step 4: Run tests to confirm they pass**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS — every test in `internal/reader`.

- [ ] **Step 5: Commit**

```bash
git add internal/reader/readingsettings.go internal/reader/readingsettings_test.go internal/reader/view.go
git commit -m "Add Auto-detect double-page spreads checkbox to Reading Settings"
```

---

### Task 9: Finish `main.go` wiring

**Files:**
- Modify: `cmd/longbox-reader/main.go`

- [ ] **Step 1: Add the persistence callback**

Add a new method, next to `onReaderPageDisplayModeChanged`:

```go
// onReaderSpreadAutoDetectChanged persists the Reading Settings
// "Auto-detect double-page spreads" checkbox (see internal/reader.View's
// onSpreadAutoDetectChanged param) -- called immediately as it's
// flipped, matching onReaderBackgroundColorChanged/
// onReaderPageDisplayModeChanged's apply-immediately behavior.
func (a *application) onReaderSpreadAutoDetectChanged(auto bool) {
	a.cfg.ReaderSpreadAutoDetect = auto
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}
```

- [ ] **Step 2: Replace Task 6's placeholder `nil` with the real callback**

In `onOpenComic`, replace:

```go
			view := reader.New(a.win, a.worker, a.state, c, result.(image.Image), a.backToLibrary, a.cfg.ReaderBackgroundWhite, a.onReaderBackgroundColorChanged, reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode), a.onReaderPageDisplayModeChanged, a.cfg.ReaderSpreadAutoDetect, nil, a.toggleFullScreen)
```

with:

```go
			view := reader.New(a.win, a.worker, a.state, c, result.(image.Image), a.backToLibrary, a.cfg.ReaderBackgroundWhite, a.onReaderBackgroundColorChanged, reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode), a.onReaderPageDisplayModeChanged, a.cfg.ReaderSpreadAutoDetect, a.onReaderSpreadAutoDetectChanged, a.toggleFullScreen)
```

- [ ] **Step 3: Confirm the repo builds**

Run: `.\test.ps1 ./cmd/longbox-reader/... -run xxxNoSuchTest`
Expected: `ok  	longbox-reader/cmd/longbox-reader	[no test files]`.

- [ ] **Step 4: Commit**

```bash
git add cmd/longbox-reader/main.go
git commit -m "Wire ReaderSpreadAutoDetect persistence into main.go"
```

---

### Task 10: Full verification + manual smoke test

**Files:** none (verification only)

- [ ] **Step 1: Run the full CI-equivalent check**

Run: `.\verify.ps1`
Expected: `go build ./...`, `go vet ./...`, `gofmt -l .` (empty output — no unformatted files), and `go test ./...` all succeed. If `gofmt -l .` reports `internal\reader\view.go`, check whether that's the pre-existing trailing-whitespace line noted during the earlier fullscreen-sizing fix (a comment above `showSpread`, unrelated to this feature) — if so, leave it (out of scope); if it's a *new* line this feature's edits introduced, fix it.

- [ ] **Step 2: Build the GUI**

Run: `.\build-gui.ps1`
Expected: `Built bin\longbox-reader.exe (debug, console attached)`.

- [ ] **Step 3: Manual smoke test**

Run `bin\longbox-reader.exe`, open a comic, open Reading Settings (gear icon) and confirm the new "Auto-detect double-page spreads" checkbox is present, seeded correctly, and toggling it doesn't crash. Switch to a two-page mode. If a comic with an actual wide double-page spread is available, page through it and confirm: the page before it shows alone with the "more" indicator, the next turn shows the double-page centered full-width, and the turn after that resumes normal pairing — then page backward through the same sequence and confirm it reconstructs identically. If no such comic is available, this step is a basic no-crash/checkbox-presence check only — note that in your final report rather than claiming full behavioral verification.

- [ ] **Step 4: Report completion**

Summarize what was implemented, confirm `.\verify.ps1` passed, and note whether Step 3's double-page-spread behavior was actually exercised against a real comic or only smoke-tested.
