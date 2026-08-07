# Reader Auto-Detect Double-Page Spreads — Design

## Goal

Add a "Auto-detect double-page spreads" Reading Settings option. When it's on and the reader is in
either two-page mode (`PageDisplayTwoPage`/`PageDisplayTwoPageCover`), a page wider than it is tall
is treated as a double-page spread: it's always shown alone, full width, never sharing a screen with
another page — breaking the mode's normal fixed pairing around it as needed. No effect in single-page
mode.

## Behavior

Detection rule: `isWidePage(img)` — a decoded page's bounds strictly wider than tall (`Dx() > Dy()`),
no tolerance/threshold.

For any two-page candidate pair (`left`, `right`) that today's fixed pairing (`spreadFor`, unchanged)
would normally show together:

- **If `left` is wide**: shown alone, full width, centered — no "more" indicator (there's nothing to
  defer *from*; the wide page itself is what's on screen). `right` is not even fetched this turn.
- **If `left` is normal but `right` is wide**: `left` is shown in its normal half; the right half shows
  a blank placeholder — sized to `left`'s actual rendered width (not the raw half-box; see Rendering)
  and flush against the seam, so it stays visually balanced even when `left` letterboxes — with a
  centered 48×48 `theme.ContentRedoIcon()` signaling more content is next. `right` itself is deferred,
  not fetched for display purposes beyond the wide-check that already required decoding it.
- **If neither is wide**: today's unchanged normal-pair display.

Worked example (`PageDisplayTwoPage`, 1-based pages): spread shows 1-2. Turning the page targets 3-4,
but page 4 is wide — the reader shows page 3 alone with the indicator. Turning again reveals page 4
alone, full width, centered (this reuses single-page mode's existing full-width render path exactly —
no new rendering code needed for the double-page itself). Turning again resumes normal pairing fresh:
5-6, assuming neither is wide.

"Current page" (persisted progress) remains whatever page is the left-hand/only page of whatever's
currently displayed — unchanged rule from the base two-page-spread design, still holds through every
auto-detect override since every resolved spread still has a well-defined `left`.

Auto-mark-read on reaching the comic's true last page still works with no new special-casing: every
override still ultimately calls `state.SetCurrentPage` (or leaves a deferred page to be reached via
its own future `SetCurrentPage` call) with that exact page's raw index, so the existing
`i == total-1` check in `engine/comic.Session.SetCurrentPage` fires naturally whenever that page is
actually reached — the two-page-spread design's existing "hasRight && right == total-1" pair-ending
fallback is simply never needed for an overridden spread, since overridden spreads never persist
anything other than the single page actually being shown.

## Config

`internal/config.Config` gains `ReaderSpreadAutoDetect bool` (`json:"readerSpreadAutoDetect,omitempty"`),
natural polarity, seeded only on a brand-new install — same shape as `HideFileExtensions`, not
`ReaderBackgroundWhite` (which is also natural-polarity; it just happens to name its `false`/zero-value
state "black" specifically because black is the wanted default, not an inversion of anything).
`cmd/longbox-reader/main.go`'s brand-new-install branch (where `HideFileExtensions` is seeded
`true`) seeds this `true` too. Existing users upgrading get Go's zero value `false` (the key is simply
absent from their `config.json`) until they turn it on themselves in Reading Settings — deliberate,
confirmed with the user: this is an opt-in for existing installs, not a silent behavior change on
upgrade.

## Settings UI

`internal/reader/readingsettings.go`'s form gains a second row: a `widget.Check` labeled "Auto-detect
double-page spreads", alongside the existing "Background color" toggle row. Same dialog, same
apply-immediately behavior (no Save/Cancel staging) — flipping it fires `onAutoDetectChanged`
immediately, which `cmd/longbox-reader/main.go` persists to `config.json`, mirroring
`onBackgroundColorChanged`/`setBackgroundWhite`'s existing wiring exactly. Flipping it mid-read
immediately reflows the current spread (re-resolves the current position as a fresh jump), matching
the pages-per-screen dropdown's existing "no need to turn a page first" behavior.

## Detection helper

`internal/reader/spread.go` gains:

```go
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

Lives entirely in `internal/reader` — no `engine/comic`/`engine/cache` changes. `PeekPage`/
`SetCurrentPage` already hand back a fully-decoded `image.Image`; checking its bounds is free once
it's in hand. The pages that need checking (a candidate pair's `left`, and `right` if a natural
partner exists) are exactly the pages `turnToSpread` already fetches/peeks today for a normal pair —
auto-detect never causes an *extra* fetch beyond that baseline. It can cause *fewer*: when `left`
turns out wide, `right` is never fetched at all that turn (it isn't needed for display, and gets
fetched fresh — cache-warm if the prefetcher got to it first — whenever it's actually reached).

## Navigation architecture

Pure index-parity math (`spreadFor`) can't correctly resolve spreads once content can force a spread
to split across two screens: stepping forward past a "left shown alone + indicator" spread by
re-running `spreadFor` on the newly-revealed page recomputes the *same* spread instead of advancing
(confirmed by hand-tracing the worked example above); and once a page has ever been shown
*immediately* alone (the "left is wide" case, which consumes only one raw page for that screen instead
of the two a normal pair would), every later page's naive pairing is permanently offset by one for the
rest of the book, making backward reconstruction from index math alone ambiguous.

**Gating happens at the call site, not inside the resolution functions.** `nextPage`, `prevPage`, and
the arbitrary-jump entry point (Home/End/slider-seek/mode-switch/open) each start with the same check:
`v.pageMode == PageDisplaySingle || !v.autoDetectSpreads`. When true, they run **exactly today's
existing code, completely unchanged** — `spreadFor`, `turnToSpread`, `spreadResult`, and the existing
`hasRight && right == total-1 → MarkRead` fallback all stay exactly as they are, byte-for-byte, for
single-page mode and for every two-page-mode reader who has auto-detect off. This is deliberate: it
makes "no effect when the setting's off" true by construction (same code path, not a flag threaded
through new code that has to be trusted not to diverge), and it's the reason `resolveArbitrary`/
`resolveFrom` below never need a mode or auto-detect parameter — by the time either is called, the
caller has already established `mode` is one of the two two-page values and auto-detect is on. When
false, they run the new logic described below.

Both `resolveArbitrary`/`resolveFrom` run on the worker goroutine (fetching is an Engine round trip),
and their caller needs two things back together: the resolved indices/flags (to update `curSpread`/
`spreadAnchors`, to decide bounds for the *next* navigation call, and to run the `MarkRead` fallback —
see below) and the already-fetched images (to render — re-fetching them separately would defeat the "no
extra fetches" property this whole design leans on). Rather than a growing tuple of returns, both
return one struct, used only on this new path (the unchanged old path keeps using today's
`spreadResult`, not this):

```go
type spreadResolution struct {
    left, right        int
    leftImg, rightImg  image.Image // rightImg is populated whenever it was fetched (including the
                                    // showMore case, as a side effect of the wide-check peek) but is
                                    // only ever rendered when hasRight is true
    hasRight, showMore bool
}
```

- **`resolveArbitrary(mode PageDisplayMode, total, target int, fetchLeft, peekRight func(int)
  (image.Image, error)) (spreadResolution, error)`** — `spreadFor(mode, total, target)`'s naive
  candidate, then the local override described above. Used only for **arbitrary jumps**: Home/End,
  slider-seek, mode-switch, and opening/resuming a comic — each of these resets `v.spreadAnchors` (see
  below) to `[]int{left}`. `mode` here is always `PageDisplayTwoPage`/`PageDisplayTwoPageCover` (the
  call-site gate above ensures this); `spreadFor` itself still needs `mode` to pick the right pairing
  scheme between the two.
- **`resolveFrom(mode PageDisplayMode, total, anchor int, fetchLeft, peekRight func(int) (image.Image,
  error)) (spreadResolution, error)`** — no index-parity math: `left = anchor` unconditionally
  (bounds-checked against `total` by the caller before this is invoked, same as today's
  `target < 0 || target >= total` guard), then the same wide-check override applied starting there,
  including `resolveFrom`'s own `anchor+1 >= total` bounds check on the locally-constructed candidate
  `right` — mirroring the bounds check `spreadFor` already does internally, since there's no
  naive-pairing math here to inherit it from. This is what makes forward stepping past an override
  advance instead of stalling. Like `resolveArbitrary`, only ever called with `mode` already known to
  be one of the two two-page values — it does not (and must not) special-case
  `mode == PageDisplaySingle` itself; doing so would risk this function being reachable from
  single-page mode in the first place, which the call-site gate above already prevents by construction.

**`MarkRead` fallback**: today's `turnToSpread` calls `state.MarkRead()` when `hasRight && right ==
total-1` — a full final pair, which `SetCurrentPage(left)` alone can't auto-mark since `left < total-1`
for any pair. This still applies on the new path whenever the wide-check concludes "neither page is
wide, normal pair" and that pair happens to be the book's final one — it's not just an "overridden
spread" concern (those never need the fallback at all, since each deferred page is reached via its own
future `SetCurrentPage` call, which trips the Session's own `i == total-1` check directly). The new
path's caller runs the identical check against `spreadResolution`'s fields
(`result.hasRight && result.right == total-1 → MarkRead()`) after every `resolveArbitrary`/
`resolveFrom` call — the same three-line check duplicated rather than shared with the old path's
version, a deliberate trade-off for keeping the old path completely untouched.

`View` gains two pieces of in-memory (not persisted) state, populated only on the new path — never
read or written while running the unchanged old path (mode switches and the auto-detect checkbox both
route through a fresh arbitrary-jump resolve whenever the reader moves *into* the new path, so nothing
needs to be reconciled on the way in):

- `spreadAnchors []int` — a stack of left-boundaries actually shown, in visiting order, cleared on
  every arbitrary jump.
- `curSpread spreadResolution` — kept in sync with whatever's actually on screen after every resolve.
  `spreadAnchors`' top entry always equals `curSpread.left`, but the stack itself only needs to
  remember `left` values (history for `prevPage`'s pop); `curSpread` additionally carries the *current*
  spread's `right`/`hasRight`/`showMore`, which `nextPage` needs and a bare `left`-only stack can't
  provide without re-resolving.

- **`nextPage()`** (new-path branch): computes `newAnchor` from `curSpread`, branching on whether
  `right` was actually *shown* or merely *deferred* — this distinction is exactly where the design's
  first draft had a bug (caught in spec review): using `rightmost + 1` uniformly skips straight over a
  deferred wide page instead of landing on it, and if that page happens to be the book's true last
  page, push the anchor out of bounds and make it permanently unreachable (silently breaking the
  `MarkRead`-on-deferred-last-page case the Testing section requires).
  ```go
  var newAnchor int
  switch {
  case curSpread.showMore:
      newAnchor = curSpread.right // the deferred page itself, not its successor
  case curSpread.hasRight:
      newAnchor = curSpread.right + 1
  default:
      newAnchor = curSpread.left + 1
  }
  ```
  No-op if `newAnchor >= total`; otherwise resolve via `resolveFrom(newAnchor)`, run the `MarkRead`
  fallback check, push the resolved `left` onto `spreadAnchors`, and update `curSpread`.

  Hand-traced against the full worked example (0-based, `PageDisplayTwoPage`, page index 3 wide,
  total 6): `(0,1)` shown → next lands on `2` (index 2 not wide, index 3 wide → left-alone+indicator,
  `curSpread={left:2,right:3,hasRight:false,showMore:true}`) → next uses the `showMore` branch,
  `newAnchor=3` (not 4) → resolves to page-index-3 alone (the double-page, matching "turning the page
  again will display the double page centered") → next uses the `hasRight`-false/`showMore`-false
  branch, `newAnchor=4` → resolves to the normal pair `(4,5)`, matching "moving forward again will
  display 5-6." Popping back via `prevPage()` from there reconstructs each of those spreads exactly,
  in reverse.
- **`prevPage()`** (new-path branch): if `spreadAnchors` has more than one entry, pop the current one
  and re-resolve the entry now on top via `resolveFrom` (cheap — those pages' wide-ness was already
  established moments ago, so the Engine's own cache serves the fetch), updating `curSpread`. If the
  stack has only one entry — meaning there's no history to pop, either because this is the very first
  spread shown after a fresh jump, or because sequential `prevPage()` calls have already walked all the
  way back to it — and `curSpread.left > 0`, fall back to `resolveArbitrary(left - 1)` and reset the
  stack to the new result. If the stack has only one entry and `curSpread.left == 0`, it's a true
  no-op: there's nothing before the book's first page.
- **Home/End/slider-seek/mode-switch/open** (new-path branch): all resolve via
  `resolveArbitrary(target)`, run the `MarkRead` fallback check, reset the stack to `[]int{left}`, and
  set `curSpread` to the result.

This is exactly correct for all sequential forward-then-backward reading (the dominant reading
pattern) since every step is either derived fresh from a known-good anchor or popped from exact
history. Only a genuine random jump into territory never sequentially visited this session can't
account for double-pages between where the reader was and where they jumped to — self-corrects
immediately once sequential navigation resumes from there, since forward/backward stepping is always
exactly correct from whatever anchor it starts at.

No changes to `lookahead`/`lookbehind` — both primitives only ever look at a candidate's `left` and
`left+1`, the same distance the base two-page-spread design already established as within the existing
prefetch window.

## Rendering

`internal/reader/pagearea.go`:

- `pageArea` gains a third visual element: a `widget.Icon` using `theme.ContentRedoIcon()`, fixed at
  48×48, hidden by default and added to `CreateRenderer`'s `pageSpreadLayout` object set (currently
  `{left, right, seamLine}`, becoming `{left, right, seamLine, moreIcon}`). New setter
  `ShowMoreIndicator(bool)`, called from `View.showSpread`, toggling the icon's `Show()`/`Hide()` the
  same way `right`'s visibility is already toggled today.
- `pageSpreadLayout.Layout`'s existing first branch (`if !right.Visible() { ...full width... return }`)
  would also be true while the indicator is showing (`right` is hidden in that state too, not just in
  the plain single-page case) — so the `moreIcon.Visible()` check must come **before** that catch-all,
  not alongside/after it, or the indicator would never render and would silently fall back to a
  full-width `left`. Order becomes: (1) indicator showing → the new branch below; (2) `right` hidden and
  no indicator → today's existing full-width branch, unchanged; (3) `right` visible → today's existing
  paired-layout branch, unchanged.
- `layoutFlushAgainstSeam` starts **returning** the `displaySize` it computes for the image passed to
  it (currently void) — the actual contain-fit rendered size, letterboxing already accounted for.
- `pageSpreadLayout.Layout` gains a third branch: when the indicator is showing, `left` is laid out
  exactly as in a normal pair (via `layoutFlushAgainstSeam`, capturing its returned width), and the
  indicator's placeholder box is positioned flush against the seam on the right side — mirroring how a
  real right-hand page would sit — sized to `left`'s actual returned width rather than the raw
  half-box, so the spread stays visually balanced even when `left` letterboxes. The 48×48 icon is
  centered within that mirrored box on both axes. The seam line stays visible, matching a normal
  pair's look.
- The double-page itself needs **no new rendering path** — it's `hasRight=false` with an ordinary
  `left` image, rendered via `pageSpreadLayout`'s existing `!right.Visible()` full-width branch,
  exactly like single-page mode already does today.
- No tap-zone changes — `pageArea.Tapped`'s existing left/center/right-third zones are geometric
  thirds of the whole widget, unrelated to which visual state is showing.
- `View.showSpread`'s signature gains a `showMore bool` parameter, calling
  `pageArea.ShowMoreIndicator(showMore)` alongside its existing `right.Show()`/`Hide()` toggling.

## Testing

- **`spread_test.go`**: table-driven tests for `resolveArbitrary` and `resolveFrom`, using minimal
  synthetic `image.Image` values with contrived `Bounds()` (e.g. `image.NewGray` sized wide vs. tall —
  no real archive/decode needed) to drive `isWidePage`, covering: normal pair, left wide (right never
  fetched), right wide (indicator case), the full worked example end-to-end
  (1-2 → 3+indicator → 4 alone → 5-6), consecutive wide pages, and a wide page as the book's true last
  page (verifies the `MarkRead` fallback fires through the deferred path) — plus the ordinary
  non-overridden final-full-pair `MarkRead` case, to guard against regressing the base
  two-page-spread design's existing behavior while this code is being restructured. Auto-detect-off and
  single-page mode don't need coverage *here*, since the call-site gate means `resolveArbitrary`/
  `resolveFrom` are never reached in either case — that's instead an assertion in `view_test.go` (below)
  that the existing, already-covered `turnToSpread`/`spreadFor` path is what actually runs.
- **`view_test.go`**: next/next/prev/prev sequences around a detected double-page reconstruct the
  exact same spreads going back as were shown going forward (anchor stack); a `prevPage()` with no
  stack history right after a fresh jump falls back correctly; toggling auto-detect mid-read reflows
  immediately.
- **`pagearea_test.go`**: indicator shown/hidden correctly; placeholder box width matches `left`'s
  actual rendered width (not the raw half-box) for a letterboxed `left` page; icon is 48×48.
- **`config_test.go`**: round-trip save/load for `ReaderSpreadAutoDetect`.
- Reading Settings dialog test (wherever the existing background-color toggle is covered): same
  pattern for the new checkbox.

## Non-goals

- No manual override to force/undo an auto-detected spread (e.g. shifting alignment by one page to
  recover from a misdetection) — not requested; same precedent as the base two-page-spread design's
  own non-goal on this point.
- No tolerance/threshold on the aspect-ratio check — literal `width > height`.
- No change to `lookahead`/`lookbehind` prefetch constants.
- No persisted/cross-session memory of detected wide pages — `spreadAnchors` is purely in-memory per
  open comic.
- No attempt at globally-correct alignment for an arbitrary jump into never-visited territory —
  best-effort, self-correcting once sequential navigation resumes, as agreed during design.
