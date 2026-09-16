# Animated GIF Support — Design

## Goal

Comic pages that are animated GIFs currently fail to load at all: `engine/comic/session.go` only
blank-imports `image/jpeg` and `image/png` (lines 10-11), so `image.Decode` has no registered GIF
decoder and every `.gif` page — even a single-frame one — hits `ErrPageLoadFailed` and renders as the
inline "page can not be loaded" card added earlier this session. This design adds real support: a
`.gif` page decodes and plays back as an animation in the reader, looping for as long as it's the
displayed page.

## Behavior

- Every `.gif` page is treated as animated, with no frame-count check to special-case single-frame
  GIFs — simpler, and a single-frame GIF just "loops" on one frame with no visible difference from a
  static page. (Considered branching static vs. animated `.gif` files to preserve the normal
  decode/cache/prefetch path for single-frame ones; rejected as unneeded complexity for a case that's
  visually identical either way.)
- Playback is autoplay + loop, unconditionally, for as long as the page is on screen: no play/pause
  control, no user interaction required. Navigating away from the page stops it. This matches how an
  animated GIF behaves everywhere else (browsers, image viewers) and avoids adding UI for a case that
  doesn't need a decision.
- Border detection (`internal/reader/borders.go`'s `cropToContent`, the "Detect page borders" Reading
  Settings option) does not apply to GIF pages — it operates on a decoded `image.Image` via `SubImage`,
  and the animated-playback widget (see below) manages its own internal image privately, with no
  equivalent crop hook exposed. A GIF page always renders uncropped regardless of that setting.
- GIF pages still participate in two-page spread pairing and the existing "auto-detect double-page
  spreads" wide-page logic (`internal/reader/spread.go`) — not special-cased out of spreads.

## Current pipeline (for reference)

`engine/comic.Session`'s page-fetch methods (`CurrentPageImage`, `SetCurrentPage`, `PeekPage`,
`NextPage`, `PrevPage`) all return `image.Image`, backed by `pageImage`/`decodeArchivePage`
(`session.go:212-252`), which decode via the stdlib `image.Decode` registry and cache the result in
`engine/cache.LRU`; `Session.prefetchForward` keeps `lookahead` pages ahead warm via
`engine/cache.Prefetcher`. That return type also feeds `internal/reader/spread.go`'s wide-page
auto-detect (`isWidePage`, reading `img.Bounds()`) and `internal/reader/pagearea.go`'s spread-balancing
layout math (`layoutBalancedSpread`/`naturalWidthAtHeight`, also reading `.Bounds()`). This design keeps
that whole pipeline and its return type unchanged for non-GIF pages, and reuses its shape (rather than
replacing it) for GIF pages too — see API shape below.

## engine/comic changes

- New GIF-detection helper (extension-based, same pattern as `archive/imagefilter.go`'s `isImageName`):
  checks `archive.Page.Name` for a `.gif` suffix, case-insensitive.
- `pageImage`'s equivalent, for a GIF-classified index: skips `s.cache.Get`/`Put` and the full
  `image.Decode` path entirely. Instead reads just the GIF header via `image/gif`'s own
  `gif.DecodeConfig`, called directly against that package (not the generic `image.Decode`/
  `image.DecodeConfig` registry dispatch, which has no GIF decoder registered — this codebase
  blank-imports only `image/jpeg`/`image/png` today, per the Goal section above, and this design adds
  no blank `image/gif` import since every GIF-classified page bypasses the generic registry entirely).
  `gif.DecodeConfig` is cheap — header only, no pixel decode — and its result becomes a minimal
  placeholder `image.Image` whose `Bounds()` reflect that header's width/height. This placeholder's
  `At`/`ColorModel` are never meant to be called for real pixel data — documented clearly in its doc
  comment — it exists solely so `isWidePage` and the spread-layout math keep working unmodified against
  a page they don't know is a GIF.
- `Session.prefetchForward` excludes GIF-classified indices from the page list it hands to
  `Prefetcher.Ahead` — no wasted background decode, no frame buffer retained in the LRU. No change to
  `engine/cache` itself (`LRU`/`Prefetcher` stay exactly as they are; they're just never asked to handle
  a GIF page).
- Two new `Session` methods:
  - `IsAnimatedPage(i int) bool`
  - `AnimatedPageBytes(i int) ([]byte, error)` — fetches page `i`'s raw bytes fresh via
    `arc.PageBytes(i)` every call, no caching (this is the "no decode/buffer dance" the whole design
    hinges on — memory for an animated page's frames is never retained by the Engine layer). For a
    `.cbr` archive this re-pays the already-documented `rarArchive.PageBytes` full-rescan cost
    (`engine/archive/rar.go`) on every display, including revisits — accepted for the same reason that
    limitation was originally accepted (non-solid archives, "revisit only if profiling shows
    otherwise"), and inherently rarer here since it only affects `.gif` pages specifically. Both
    methods are only ever intended to be called for an index where `IsAnimatedPage` is true; behavior
    on a non-GIF index is not part of the contract (in practice `AnimatedPageBytes` would just return
    that page's raw bytes regardless, since `arc.PageBytes` doesn't care about content type — but
    callers shouldn't rely on that).
- `internal/reader`'s `Engine` interface (`view.go`), its `enginestate.State` pass-through
  implementation, and the `fakeEngine` test double in `view_test.go` all need `IsAnimatedPage`/
  `AnimatedPageBytes` added to reach these two new `Session` methods — mechanical 1:1 pass-throughs,
  matching `enginestate.State`'s existing method shapes, but a real edit in three places beyond
  `engine/comic` itself.

### API shape

`Session`'s existing page-fetch method signatures are unchanged — still `(image.Image, error)`. This
was a deliberate choice over introducing a richer return type (e.g. a struct carrying both an optional
decoded image and optional raw GIF bytes) everywhere in the public API: that alternative is more
explicit/type-safe (no "don't call this method" implicit contract on the placeholder), but would touch
every caller of Session's page methods across `engine/comic`, `internal/reader/spread.go`, `view.go`,
and their tests — a large diff against a documented "entire public API surface a future UI calls," for
what's a special case of one archive entry type out of the five `isImageName` recognizes. The additive
approach (unchanged signatures + two new opt-in methods) keeps that diff minimal.

## internal/reader changes

- New dependency: `fyne.io/x/fyne`'s `widget.AnimatedGif` (`xwidget.NewAnimatedGifFromResource`) —
  confirmed available and building cleanly against this project's `go 1.25.0` / Fyne v2.8.0. It decodes
  via `image/gif.DecodeAll` internally and manages its own playback loop (`Start()`/`Stop()`, frame
  timing driven by the GIF's own per-frame delay data, disposal-method-aware compositing) against a
  private internal `canvas.Image` — there's no external hook to read its current pixels or bounds, which
  is why the placeholder-bounds approach above exists.
- `pageArea` (`internal/reader/pagearea.go`) gains a second widget per slot: `leftGIF`, `rightGIF
  *xwidget.AnimatedGif`, alongside the existing `left`, `right *canvas.Image`. Each pair is stacked in
  the same layout cell; exactly one of the pair is visible at a time per slot, toggled the same way
  `leftError`/`rightError` already toggle opposite the page images (`SetLoadErrors`). `pageSpreadLayout`
  keeps computing each slot's position/size from the placeholder-or-real `image.Image` bounds already
  carried by `left`/`right` — the aspect-ratio math itself (`layoutBalancedSpread`/
  `naturalWidthAtHeight`/`layoutFlushAgainstSeam`) is unchanged. What does need real rework:
  `pageSpreadLayout.Layout`'s four existing branches (moreIcon-visible, right-hidden, error-visible,
  balanced-spread) each currently `Move`/`Resize` the slot's `*canvas.Image` directly by name; every
  branch needs to apply that same computed position/size to whichever of that slot's two widgets
  (`left` vs. `leftGIF`, `right` vs. `rightGIF`) is actually visible instead. This is a widget-generic
  positioning change threaded through all four branches, not a one-line swap. Two more things change in
  the same file, beyond positioning: (1) `pageSpreadLayout.Layout` picks *which* of the four branches to
  run by checking `Visible()` on specific hardcoded widgets (`moreIcon.Visible()`,
  `!right.Visible()`, `leftError.Visible() || rightError.Visible()`) — each of those conditions needs to
  also account for the new GIF widgets (e.g. `!right.Visible()` alone no longer correctly means
  "single-page mode" once a right-side GIF can be showing via `rightGIF` instead of `right`); and (2)
  `pageArea.CreateRenderer`'s `container.New(pageSpreadLayout{}, p.left, p.right, p.seamLine, p.moreIcon,
  p.leftError, p.rightError)` call and `Layout`'s corresponding index-based `objects[N].(*canvas.Image)`
  type assertions are both hardcoded to today's 6 objects — adding `leftGIF`/`rightGIF` means growing
  that list and reworking the index/assertion scheme to reach them.
- New `pageArea` method (name TBD at implementation time, e.g. `SetAnimated(leftGIF, rightGIF bool)`)
  to toggle which widget is visible per slot, called from `View.showSpread` alongside the existing
  `SetLoadErrors` call.
- `View.showSpread` (`view.go:508`): for a slot resolved as animated, skips `cropToContent` (per the
  Behavior section above), wraps that page's raw bytes (already fetched — see threading note below) in
  `fyne.NewStaticResource`, and calls `LoadResource` + `Start()` on that slot's `AnimatedGif` widget;
  calls `Stop()` on whatever was previously playing in a slot that's no longer showing it. Widgets are
  reused across navigations (not reconstructed per page) via repeated `LoadResource` calls, matching how
  `pageImageLeft`/`pageImageRight` are already reused via repeated `.Image =` assignment.
- **Threading**: every production call site of `showSpread` runs it inside `v.dispatch` on the Fyne UI
  goroutine, downstream of the actual engine fetch (`SetCurrentPage`/`PeekPage`/`resolveArbitrary`),
  which runs in `v.worker.Submit`'s background closure — the same split this file already uses
  everywhere else, keeping archive/decode work off the UI thread. `Session.AnimatedPageBytes` (the
  `arc.PageBytes` call, including a `.cbr` page's full non-solid-archive rescan) must be fetched inside
  that same background closure and threaded through to `showSpread` as `[]byte`, exactly how a resolved
  page's `image.Image` is threaded through today — not fetched fresh inside `showSpread` itself.
  `LoadResource`'s own `gif.DecodeAll` call, however, cannot be moved off the UI goroutine: the
  `fyne.io/x/fyne` widget performs the decode and its first `canvas.Image.Refresh()` in the same
  synchronous call with no split point exposed, and Fyne's own threading rules require canvas mutation
  to happen on the UI goroutine. This is a real, deliberate exception to this codebase's usual
  "decode never blocks the UI thread" discipline (see CLAUDE.md's `engine/cache` prefetch-architecture
  rationale) — accepted specifically for animated GIF pages, consistent with the earlier design
  decision that display speed "can take a back seat for animation purposes" in exchange for skipping
  the decode/cache/prefetch machinery entirely. Not expected to be a problem in practice (comic pages
  with many/large GIF frames are an edge case, not the common path this codebase's JPEG-decode
  profiling was done against), but worth confirming with a real large multi-frame GIF during manual
  verification rather than assuming it's fine.

## Error handling

A GIF page that fails to decode (corrupt frame data, truncated file) surfaces through the same
`ErrPageLoadFailed`-based inline error card already built this session (`pageLoadError` in
`pagearea.go`) — both the header-read (`gif.DecodeConfig`, for the placeholder bounds) and
`AnimatedPageBytes`/the widget's own `LoadResource` can fail, and either failure routes to the same
card, consistent with how a corrupt JPEG/PNG page already fails today.

**Known risk**: `xwidget.AnimatedGif.Stop()` is fire-and-forget — it flags its background playback
goroutine to stop but does not wait for it to actually exit before returning. If a slot is reloaded
(`LoadResource` for a new page) very soon after `Stop()` — e.g. rapid repeated page-turns landing on
GIF pages back-to-back — there's a narrow window where the old goroutine could still be reading the
widget's internal state as the new resource is loaded into it. This is third-party widget behavior, not
something to patch here. Given this codebase's established `-race` discipline (see CLAUDE.md's
"Concurrency gotchas"), the plan is to verify this specifically with a rapid-navigation stress test
under `go test -race` / manual rapid-key-repeat testing rather than assume it's fine, and treat any
finding as a scope decision at that point (accept as a cosmetic/rare glitch vs. find a mitigation) —
not solved preemptively here.

## Testing

- `engine/comic`: unit tests for GIF-extension detection, placeholder-bounds correctness (a known test
  GIF's `Bounds()` matches its real dimensions without a full pixel decode), and that
  `s.cache`/`Prefetcher.Ahead` are never invoked for GIF-classified indices.
- `internal/reader`: widget-level tests for the per-slot visibility toggle (mirroring
  `pagearea_test.go`'s existing `SetLoadErrors` test pattern) and that `showSpread` skips
  `cropToContent` for an animated slot.
- Manual GUI verification (per `CLAUDE.md`'s `run-gui.ps1`/`send-keys.ps1` scripts) that a real animated
  GIF page actually plays and loops, and that rapid navigation across consecutive GIF pages doesn't
  visibly glitch or crash — done by the user at the end of implementation, not automated as part of this
  design.

## Non-goals

- No play/pause control or other user-facing UI for animation — always autoplay+loop while displayed,
  per Behavior above.
- No border-detection support for GIF pages.
- No caching or prefetching of GIF frame data — every display re-fetches and re-decodes from scratch,
  by design (this is the memory-pressure trade-off explicitly chosen over reusing the existing
  decode/cache/prefetch pipeline).
- No change to progress persistence, read/unread tracking, or checkpoint behavior — a GIF page is just
  another page index as far as `engine/progress`/`engine/yacreader` are concerned.
- No special handling for single-frame `.gif` files — treated identically to multi-frame ones.
