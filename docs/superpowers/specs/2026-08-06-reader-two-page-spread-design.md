# Reader Two-Page Spread Mode — Design

## Goal

Make the reader's pages-per-screen dropdown (`internal/reader/topbar.go`/`dropdown.go`) actually
change how pages render — today selecting "2 pages" only persists a preference that nothing reads
back (see `docs/superpowers/specs/2026-08-06-reader-dropdown-widget-design.md`'s Non-goals). Add a
third option, "2 pages, first is cover", and implement real two-page-spread layout for both
two-page options.

## Behavior

Three modes, selected via the top bar's pages-per-screen dropdown:

- **1 page** — today's behavior, unchanged: one page fills the screen.
- **2 pages** — pages pair up in fixed, non-overlapping spreads starting from page 1: 1-2, 3-4,
  5-6, … Next/Prev move a full spread at a time. If the comic has an odd page count, the final
  page has no partner and is shown alone, centered.
- **2 pages, first is cover** — page 1 is always shown alone (the cover). Pairing resumes from
  page 2: 2-3, 4-5, 6-7, … If the comic has an even page count, the final page has no partner in
  this pairing and is shown alone, centered (e.g. a 24-page comic: pairs run 2-3 … 22-23, and page
  24 is shown alone).

In both two-page modes, "current page" (the value persisted for resume, and shown in the progress
bar's page counter) is always the **left-hand** page of the current spread — except when a spread
is a single dangling page, where that page is both left and only, so the same rule still applies
unchanged.

Reaching the comic's actual last page auto-marks it read, matching today's single-page-mode
behavior — regardless of whether that last page ends up as a dangling single spread or as the
right-hand page of a normal pair.

Switching the dropdown mid-read immediately reflows the display to the new mode's spread
containing the current page — no need to turn a page first.

## Config & dropdown

`internal/config.Config.ReaderTwoPageMode bool` is replaced with `ReaderPageDisplayMode int`
(`json:"readerPageDisplayMode,omitempty"`), since a bool can't represent three states. Zero value
`0` means single-page, continuing this file's existing convention (see `ReaderBackgroundWhite`'s
doc comment) of letting Go's zero value be the default with no first-run special-casing.

This is a breaking rename with **no migration** from the old `readerTwoPageMode` key — consistent
with this codebase's existing precedent (`Config.Load`'s doc comment: no migration from the older
flat `libraryDir` field either). A user who had "2 pages" selected under the old key silently sees
"1 page" once after upgrading and re-picks their preference; acceptable for a minor reader display
preference, not data loss.

`internal/reader` exports the mode type so `cmd/longbox-reader/main.go` can pass it across the
package boundary without main.go needing reader-internal knowledge:

```go
type PageDisplayMode int

const (
    PageDisplaySingle PageDisplayMode = iota
    PageDisplayTwoPage
    PageDisplayTwoPageCover
)
```

`main.go` casts directly between `int` (config) and `PageDisplayMode` (reader) at the one call site
that already threads `ReaderBackgroundWhite`/`onReaderBackgroundColorChanged` through — same
pattern, no new cross-package type dependency.

`dropdownPagesPerScreenOptions` (topbar.go) becomes
`[]string{"1 page", "2 pages", "2 pages, first is cover"}`; option index already equals the mode's
integer value, so `newTopBar`'s `newDropdown(...)` callback becomes
`func(i int) { onPagesChanged(PageDisplayMode(i)) }` — no separate index-to-bool translation.

`topBar`, `View`, and `main.go`'s field/method names drop the now-inaccurate "twoPage"/"TwoPage"
naming in favor of "pageMode"/"PageDisplayMode" throughout (`v.pageMode`, `setPageDisplayMode`,
`onPageDisplayModeChanged`, `a.onReaderPageDisplayModeChanged`).

## Spread math

A new `internal/reader/spread.go` holds the one function the whole feature is built on:

```go
// spreadFor returns the spread containing page index (0-based) out of
// total pages under mode. left is always the spread's lower page index --
// the value persisted as progress (see turnToSpread). right and hasRight
// describe its higher-indexed companion, if any.
func spreadFor(mode PageDisplayMode, total, index int) (left, right int, hasRight bool) {
    switch mode {
    case PageDisplayTwoPage:
        left = (index / 2) * 2
    case PageDisplayTwoPageCover:
        if index == 0 {
            return 0, 0, false
        }
        left = ((index-1)/2)*2 + 1
    default:
        return index, 0, false
    }
    right = left + 1
    if right >= total {
        return left, 0, false
    }
    return left, right, true
}
```

Given *any* page index (not just spread-aligned ones), this returns the spread that contains it.
That's what lets every navigation entry point — Next/Prev, Home/End, slider seek, opening a comic
mid-book, switching modes — share one code path instead of each re-deriving pairing logic.

Verified by hand against the design conversation's worked example: cover mode, 24 total pages,
`spreadFor(cover, 24, 23)` → `left=23, hasRight=false` (page 24 alone, 0-based index 23 = 1-based
page 24). Going back one spread from there: the previous spread's boundary is `left-1 = 22`, and
`spreadFor(cover, 24, 22)` → `left=21, right=22, hasRight=true` — 0-based indices 21-22 are 1-based
pages 22-23, matching "going back should show 22-23."

If `PeekPage(right)` fails after `SetCurrentPage(left)` already succeeded (e.g. a corrupt page
elsewhere in the archive), `turnToSpread` falls through to the same `dialog.ShowError` pattern
`turnPage` already uses today for any fetch failure — no new error-handling path.

## Engine additions

Additive only — no changes to existing `engine/comic` navigation/persistence logic:

- **`Session.PeekPage(i int) (image.Image, error)`** (`engine/comic/session.go`) — a new exported
  wrapper around the existing private `pageImage` fetch-and-cache path, with the same bounds check
  `SetCurrentPage` already does. Returns page `i`'s decoded pixels **without** touching `current`
  or persisted progress — used to fetch a spread's right-hand page for display only.
- **`State.PeekPage`/`State.MarkRead`** (`internal/enginestate/state.go`) — thin delegating
  wrappers to the open session, matching the existing `NextPage`/`PrevPage` delegation style.
  `Session.MarkRead` already exists (used today only by engine-level tests) — this just wires it
  through to the UI layer for the first time.
- **`reader.Engine` interface** (`internal/reader/view.go`) gains
  `PeekPage(i int) (image.Image, error)` and `MarkRead() error`.

## Navigation — one unified path

Today `nextPage`/`prevPage`/`seekPage` each call the Engine directly and assume a single target
page. They're replaced with one `turnToSpread(target int)`:

1. Compute `left, right, hasRight := spreadFor(v.pageMode, total, target)`.
2. On the worker goroutine: fetch `left`'s image via `state.SetCurrentPage(left)` (unchanged
   persistence/auto-mark-read behavior); if `hasRight`, also fetch `right`'s image via
   `state.PeekPage(right)`.
3. **Auto-mark-read fallback**: if the spread's rightmost visible index (`right` if `hasRight`,
   else `left`) equals `total-1` but `left != total-1`, call `state.MarkRead()` — this is the case
   `SetCurrentPage`'s own `i==total-1` check can't catch, because a full pair as the final spread
   persists `left`, not the true last index. (When the final spread is a dangling single page,
   `left == total-1` already, so `SetCurrentPage`'s existing check fires on its own and this
   fallback is skipped.)
4. Dispatch back to the UI goroutine, call `v.showSpread(leftImg, rightImg, hasRight)`.

Callers of `turnToSpread`:

- **Next**: `left, right, hasRight := spreadFor(mode, total, state.CurrentPage())`; target is
  `(right if hasRight else left) + 1`; no-op if `target >= total`.
- **Prev**: target is `left - 1` (from the same computation); no-op if `target < 0`.
- **Home/End/slider-seek**: target is `0`/`total-1`/the slider's raw index, respectively, passed
  straight through — `turnToSpread` resolves whatever spread contains it.
- **Mode switch** (dropdown's `onPagesChanged`): after updating `v.pageMode`, immediately call
  `turnToSpread(state.CurrentPage())` under the new mode, so the display reflows without waiting
  for the next page turn.
- **Opening a comic** (`newView`): single-page mode keeps today's instant path — `showPage(firstPage)`
  with zero extra round trips, since `firstPage` was already fetched by
  `enginestate.State.OpenComic` before the View exists. Two-page modes skip that and call
  `turnToSpread(state.CurrentPage())` instead, so a resumed page that isn't spread-aligned for the
  selected mode snaps to its correct spread immediately (this re-fetches `left`, but it's cache-warm
  from `OpenComic`'s own fetch, so the round trip is cheap).

In single-page mode, `spreadFor` always returns `hasRight=false` with `left=index`, so Next/Prev's
target math reduces to exactly today's `current±1` — no behavior change there.

**Boundary behavior change, flagged explicitly**: `turnToSpread`'s `target >= total`/`target < 0`
check means pressing Next on the last page (or Prev on the first) is now a silent no-op. Today,
`nextPage`/`prevPage` call the Engine unconditionally, so `SetCurrentPage` returns an out-of-range
error that surfaces as an error dialog. The bounds check falls out naturally from needing to know
whether a next/previous spread exists at all, and reads as a strict improvement, but it's a
behavior change beyond what was asked for, applying to single-page mode too.

No changes to `lookahead`/`lookbehind` (`engine/comic/session.go`'s constants, currently 4/2): a
spread's right-hand page is always `current+1`, already inside the existing forward-prefetch
window, so no prefetch/cache sizing changes are needed.

## Rendering

`newPageArea` (`internal/reader/pagearea.go`) takes `left, right *canvas.Image` instead of one
`img`. A new small custom `fyne.Layout` (`pagespread.go` or inline in pagearea.go) lays out the two
images: when `right.Visible()`, each gets half the width, no gap between them (an open book, not
letterboxed halves); when it's not, `left` gets the full width, matching today's single-image
layout exactly. `View` gains `showSpread(left image.Image, right image.Image, hasRight bool)`
replacing `showPage`, setting both canvas images' `.Image` field directly (same reasoning as
today's `showPage` — skips Fyne's own re-decode) and toggling `right`'s `Show()`/`Hide()`.

Tap zones (left/center/right thirds of the whole `pageArea`, from the recent three-way tap-zone
redesign) and the progress bar (`state.CurrentPage()+1` label, `state.PageCount()`-sized slider)
are both unchanged — they already only depend on `state.CurrentPage()`, which continues to mean
"the left-hand/resume page" exactly as before.

## Testing

- New `internal/reader/spread_test.go`: table-driven tests of `spreadFor` covering all three modes,
  including the cover-mode 24-page worked example (final page dangles alone) and its odd-count
  counterpart (final spread is a full pair), plus the plain-two-page mode's even/odd equivalents,
  plus single-page mode (`hasRight` always false).
- `fakeEngine` (`view_test.go`) gains `PeekPage`/`MarkRead` methods.
- `pagearea_test.go`: updated for the two-image constructor; existing tap-zone/background/overlay
  tests keep their current assertions, adjusted only for the new construction signature.
- `view_test.go` new cases: Next/Prev jump a full spread in two-page mode; slider-seek to a
  mid-spread index snaps to that spread's left page; navigating to a final full-pair spread invokes
  `MarkRead`; switching `pageMode` mid-read reflows the current display immediately; Next at the
  last page (single-page mode) is a no-op rather than showing an error dialog.
- `config_test.go`: round-trip save/load case for `ReaderPageDisplayMode`, replacing the old
  `ReaderTwoPageMode` case.
- `topbar_test.go`: updated for the 3-option dropdown and `PageDisplayMode`-typed callback.

## Non-goals

- Page-turn animation.
- Changing `lookahead`/`lookbehind` prefetch constants.
- A "shift spread alignment by one page" control (e.g. to recover from a misdetected cover) —
  not requested; the two fixed pairing schemes are the whole feature.
- Any change to `engine/comic`'s existing navigation/persistence logic beyond the one new
  additive `PeekPage` export.
