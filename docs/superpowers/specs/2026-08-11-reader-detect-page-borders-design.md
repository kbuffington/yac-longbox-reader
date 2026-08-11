# Reader Detect Page Borders — Design

## Goal

Add a "Detect page borders" Reading Settings option, off by default. When on, each page image is
cropped to its actual artwork content — trimming a uniform-colored margin around the art, plus a
small fixed padding — before being shown. Pages that are already edge-to-edge (no border, on some or
all sides) are left untouched on those sides. This is a pure display-time transform: the underlying
archive, decoded cache, and persisted progress/page-count are all completely unaffected.

## Behavior

Detection is per-page, per-edge, and color-agnostic (not white-only): each page's background color is
sampled from its own corners, so the same feature handles plain white margins, black letterboxing, and
off-white/aged-paper scans without separate modes. A page with no border at all on a given edge (art
already touches that edge) is left uncropped on that edge — this falls out of the algorithm naturally,
with no separate "is this an edge-to-edge page" special case.

In a two-page spread, the left and right page images are cropped independently (each is a distinct
page in the archive).

Out of scope: the "now reading" cover-panel thumbnail (`internal/reader/coverpanel.go`) — this feature
only touches the main page-display path.

### Interaction with auto-detect double-page spreads

No interaction, by construction: the existing "Auto-detect double-page spreads" feature
(`internal/reader/spread.go`'s `isWidePage`, `resolveArbitrary`, `resolveFrom` — see
`docs/superpowers/specs/2026-08-07-reader-auto-detect-double-page-spreads-design.md`) classifies a page
as wide from the raw decoded image it fetches, before this feature's cropping ever runs (cropping only
happens in `View.showSpread`, downstream of that classification — see Rendering below). This is a
deliberate choice, confirmed during design: keeping the two features decoupled avoids a border-detection
edge case ever flipping spread classification, at the cost of (in theory) a page with a very large outer
margin being classified by its uncropped aspect ratio. Both toggles remain independently on/off.

## Config

`internal/config.Config` gains `ReaderDetectBorders bool` (`json:"readerDetectBorders,omitempty"`).
Zero value `false` = off, matching the requested default — no first-run seeding needed (unlike
`ReaderSpreadAutoDetect`/`HideFileExtensions`, which seed `true` for brand-new installs; this field
needs no such special-casing since Go's own zero value already is the wanted default). An existing
user's `config.json` without this key simply reads as off, same as a fresh install.

## Settings UI

`internal/reader/readingsettings.go`'s form gains a third row: a `widget.Check` labeled "Detect page
borders", alongside the existing "Background color" toggle and "Auto-detect double-page spreads"
checkbox. Same dialog, same apply-immediately behavior (no Save/Cancel staging) — flipping it fires
`onDetectBordersChanged` immediately, which `cmd/longbox-reader/main.go` persists to `config.json`,
mirroring `onSpreadAutoDetectChanged`/`setSpreadAutoDetect`'s existing wiring exactly. Seeded the same
way `autoDetectCheck` is: `d.detectBordersCheck.Checked = detectBorders` set directly, not via
`SetChecked` (which would fire `OnChanged` as a side effect whenever the seed value differs from the
widget's zero-value default). Flipping it mid-read immediately reflows the current spread (calls
`v.turnToSpread(v.state.CurrentPage())`), matching the auto-detect checkbox's own "no need to turn a
page first" behavior.

`showReadingSettings`'s signature gains `detectBorders bool, onDetectBordersChanged func(detect bool)`,
appended after the existing `autoDetectSpreads bool, onAutoDetectChanged func(auto bool)` params.

## Cropping algorithm

New file `internal/reader/borders.go`:

```go
// borderPadding is the fixed number of pixels of margin left around a
// page's detected content box after cropping -- not user-configurable
// (kept simple per design), tunable by changing this constant if real
// scans ever show it needs adjusting.
const borderPadding = 5

// cropToContent returns img cropped to its detected content box (the
// smallest rectangle enclosing everything that isn't the page's own
// background margin), padded by borderPadding pixels and clamped to
// img's own bounds. nil-safe. Returns img unchanged (not a copy) if no
// border is detected on any edge, if the detected box is degenerate
// (e.g. a blank/solid page), or if img's concrete type doesn't support
// SubImage.
func cropToContent(img image.Image) image.Image
```

Steps:

1. **Sample the background color**: average a small pixel patch (e.g. 8×8, clamped for images smaller
   than that) at each of the image's 4 corners, then average those 4 corner-averages into one reference
   color. Deliberately a single global reference rather than a separate one per edge — see the
   fail-safe note below.
2. **Scan inward from each of the 4 edges independently**: for the top edge, walk rows from `Min.Y`
   downward; for each row, compute the fraction of its pixels within a per-channel color-distance
   tolerance of 24 (out of 255, checked independently per R/G/B channel — a row counts as matching only
   if all three channels are within tolerance) of the reference color. While that fraction is ≥ 97%, the
   row still counts as border and scanning continues inward; the first row that falls below 97% is that
   edge's content boundary, and becomes the new rectangle's `Min.Y` directly (Go's `image.Rectangle.Min`
   is inclusive, so no adjustment needed). Bottom/right scan the mirror image: walking upward/leftward
   from `Max.Y`/`Max.X`, the first (from that direction) non-border row/column's index *plus one* becomes
   the new rectangle's `Max.Y`/`Max.X`, since `image.Rectangle.Max` is exclusive — this +1 is easy to get
   wrong (this codebase has a documented history with exactly this class of off-by-one, see CLAUDE.md's
   1-based/0-based `currentPage` note) and must be handled explicitly, not left implicit. Left scans
   `Min.X` the same way top scans `Min.Y`. Each edge is independent, so a page with a border on only two
   sides crops only those two sides.
3. **Pad and clamp**: expand the resulting content box by `borderPadding` (5px) on all sides, then clamp
   to img's original `Bounds()`.
4. **Safety nets** (return `img` unchanged):
   - Any edge's scan reaches the opposite edge without finding a content row/column (the whole page
     reads as background — a blank or solid-color page).
   - The computed box, after padding and clamping, equals img's original bounds (nothing to trim).
5. **Apply the crop**: type-assert `img` to `interface{ SubImage(image.Rectangle) image.Image }` and
   return the sub-image — a cheap bounds-adjusted view, no pixel copy. Satisfied by every concrete
   decoder output type this app produces (`image/jpeg` → `*image.YCbCr`/`*image.Gray`; `image/png` →
   `*image.NRGBA`/`*image.RGBA`/`*image.Gray`/`*image.Paletted`, etc.). If the assertion fails
   (shouldn't happen with this app's supported formats), return `img` unchanged rather than writing a
   manual pixel-copy fallback for a case that can't occur in practice.

**Fail-safe direction**: using one blended background reference (step 1) rather than a per-edge sample
means that if a page's corners genuinely disagree (e.g. art bleeds into one corner but not others), the
blended reference is less likely to closely match any single real edge, so that edge ends up
under-cropped rather than risking a cut into actual art. When in doubt, the algorithm crops less, never
more.

Tolerance (24/255 per channel) and the 97% threshold are unexported constants, not user-exposed —
reasonable starting values for typical JPEG scan noise around a solid margin, adjustable later if
real-world scans show they need tuning.

**Known limitation**: the fail-safe described above only catches the *corners disagreeing with each
other* case. It does not catch a page whose corners all happen to sample the same color as real
content elsewhere on the page (e.g. a flat-color splash panel that happens to match the page's actual
margin color) — that page isn't blank, so the "whole page reads as background" safety net doesn't fire,
and the algorithm could crop into what is actually intended art. Accepted as a known edge case for v1,
not solved here; not expected to be common in practice for typical comic-page layouts.

## Rendering

`internal/reader/view.go`:

- `View` gains `detectBorders bool` and `onDetectBordersChanged func(detect bool)` fields.
- `New`/`newView` gain `detectBorders bool, onDetectBordersChanged func(detect bool)` params, inserted
  after the existing `autoDetectSpreads bool, onSpreadAutoDetectChanged func(auto bool)` pair, before
  `onToggleFullScreen`.
- `showSpread(left, right image.Image, hasRight, showMore bool)` is the single choke point every
  navigation path (plain, auto-detect, and the initial-open direct call in `newView`) already funnels
  through before an image reaches `pageImageLeft`/`pageImageRight`. It gains the crop step, gated on
  `v.detectBorders`: `left` is always cropped when the setting is on; `right` is cropped only when
  `hasRight` is true (the `showMore` "more content" case never actually displays `right`, so cropping it
  would be wasted work).
- New `setDetectBorders(detect bool)` method: sets `v.detectBorders`, reports the change via
  `onDetectBordersChanged` (if non-nil), then calls `v.turnToSpread(v.state.CurrentPage())` to reflow
  the currently-shown page(s) immediately — identical pattern to `setSpreadAutoDetect`.
- `openReadingSettings` passes `v.detectBorders, v.setDetectBorders` through to `showReadingSettings`.

`cmd/longbox-reader/main.go` gains `onReaderDetectBordersChanged(detect bool)`, mirroring
`onReaderSpreadAutoDetectChanged` exactly (persist `detect` to `a.cfg.ReaderDetectBorders`, save
`config.json`, no other side effect) — threaded into the `reader.New(...)` call site as
`a.cfg.ReaderDetectBorders, a.onReaderDetectBordersChanged`, inserted immediately after the existing
`a.cfg.ReaderSpreadAutoDetect, a.onReaderSpreadAutoDetectChanged` pair and before `a.toggleFullScreen`
(matching `New`'s own param ordering above).

## Performance

No caching layer: `cropToContent` runs fresh every time `showSpread` displays a page, including
revisits. This is a deliberate simplicity choice, not an oversight — considered and confirmed during
design against an alternative (compute once in `engine/comic`, cache the detected content rectangle per
page, apply via `SubImage` on every subsequent display). Reasoning:

- The decoded-pixel cache in `engine/comic`/`engine/cache` exists because JPEG decode is the real cost
  (~200ms, per this codebase's own profiling notes) — a border scan is far cheaper: edge-to-edge pages
  short-circuit almost immediately (the scan stops at the first non-border row/column on each edge), and
  even a page with a deep border only pays for the rows/columns actually scanned, not a full-image pass.
- All but one call site already runs off the Fyne UI goroutine: `turnToSpreadPlain`, `turnToSpreadAuto`,
  and `resolveFromAndShow` all fetch and resolve via `v.worker.Submit`, so the crop (called from inside
  `showSpread`, itself called from each of those workers' dispatched-to-UI callback) executes on that
  same background round trip. The one exception is `newView`'s direct `v.showSpread(firstPage, ...)`
  call for a freshly-opened comic in single-page mode, which runs synchronously wherever `reader.New` is
  constructed (already on the UI goroutine, since it's building Fyne widgets) — a minor one-time cost
  for that first page only, accepted as-is.
- Toggling the setting live needs no cache invalidation — nothing is cached to invalidate.
- If profiling ever shows this is actually a hot cost (e.g. very large scans, or heavy back-and-forth
  navigation), the engine-level cached-rectangle approach remains available as a follow-up — same
  "revisit only if profiling shows otherwise" precedent already applied to `engine/archive`'s RAR
  re-scan-per-page behavior.

## Testing

- **`borders_test.go`**: table-driven tests for `cropToContent` using synthetic `image.Image` values
  (e.g. `image.NewNRGBA` with hand-painted pixels — no real archive/decode needed): edge-to-edge image
  (no crop on any edge), uniform border on all sides (crop matches expected content box + 5px padding,
  clamped correctly), asymmetric borders (only some edges have margin), a black (non-white) uniform
  border (verifies color auto-detection, not a white-only check), a blank/solid-color page (safety net:
  returned unchanged), a small image where padding would otherwise push the box past the original bounds
  (clamping holds), a scan-noise case (a few stray off-color pixels within an otherwise uniform
  border don't prevent the crop, verifying the 97%-fraction threshold rather than a "some pixels" strict
  check), disagreeing corners (verifies the fail-safe under-crops rather than cropping into content when
  the blended background reference doesn't closely match any single edge), and an image type that
  doesn't implement `SubImage` (verifies the unchanged-image fallback).
- **`view_test.go`**: `showSpread` crops `left`/`right` when `detectBorders` is true and leaves them
  untouched when false; `right` is not cropped in the `showMore` (deferred page) case; toggling
  `detectBorders` mid-read reflows the current page immediately.
- **`readingsettings_test.go`**: new checkbox seeds from `detectBorders` without firing `OnChanged`,
  and toggling it invokes the callback — mirroring the existing `autoDetectCheck` tests.
- **`config_test.go`**: round-trip save/load for `ReaderDetectBorders`.

## Non-goals

- No user-configurable padding amount or color-tolerance/threshold — fixed constants, per design
  decision (matches the request's literal "+5 pixels," avoids adding UI for values that don't need
  tuning yet).
- No engine-level caching of detected crop rectangles — see Performance above; a possible follow-up, not
  part of this design.
- No cropping of the cover-panel "now reading" thumbnail — main page display only.
- No effect on persisted progress, page count, or the underlying archive/cache — purely a display-time
  transform applied after a page's pixels are already in hand.
