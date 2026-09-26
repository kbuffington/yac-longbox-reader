# Reader fit mode

Top-bar "fit" dropdown for every page-display mode except Continuous scrolling (which gets its own entries later): **Fit height** (default), **Fit width**, **Fit both**. Fit height/width can make a spread larger than the window; the overflow is scrolled with keys, wheel, and taps before the page turns.

## Settings

- `FitMode` in `internal/reader`: `FitHeight` (0), `FitWidth`, `FitBoth`. Dropdown option order matches the constants.
- Persisted globally as `config.ReaderFitMode` (int, `omitempty`; 0 = fit height), wired via `Options.FitMode` / `Options.OnFitModeChanged`, same as `ReaderPageDisplayMode`. Applies immediately.
- Dropdown sits next to the pages-per-screen dropdown, with per-option icons (`pageicons.go` style). Hidden while page mode is Continuous; reappears when switching back.

## Geometry

Pure `fit_layout.go` (unit-tested without Fyne, like `continuous_layout.go`): given fit mode, viewport size, and each visible slot's image dims, returns slot rects in content coordinates plus the content size.

| Fit | Single page | Two-page spread | Overflow axis |
|---|---|---|---|
| Height | scaled to viewport height | each page at viewport height, natural widths, touching at the seam | horizontal |
| Width | scaled to viewport width | each page exactly 50% of viewport width, seam at center; shorter page vertically centered against the taller | vertical |
| Both | contain-fit (today) | today's `layoutBalancedSpread` | none |

- Content smaller than the viewport on either axis is centered (fit height's balanced outer padding, no scale-down fallback).
- More-indicator spread (lone page + icon) and error-card spreads: the fit applies to the page within its half box; the card/icon centers in the visible viewport.
- Manga mode's slot swap (`showSpread`) happens before layout, unchanged.
- Upscaling past the image's native size is allowed (same as today's contain-fit).
- Helpers: `clampOffset`, `atStart`/`atEnd` on the overflow axis.

## Viewport

- `pageArea` gains a scroll `offset` on the overflow axis; `pageSpreadLayout` applies it as a translation of the content-coordinate rects.
- Key-driven scrolls step 66% of the viewport along the overflow axis, ease-in-out over 250ms (`fitKeyStep`/`fitScrollDuration`); wheel moves directly by `continuousLineStep` per notch.
- Per-frame updates only re-`Move` objects. Never `Refresh` page images per frame (frees the texture, forcing a full re-upload -- same gotcha as continuous).
- Resize or fit change: re-clamp, keeping the fractional position along the overflow axis.
- Fit width scroll thumb: any vertical scroll input on an overflowing spread shows a non-interactive 6px 50%-gray pill 4px from the right edge (length = visible share of the page, min 24px); it fades out over 200ms, 0.5s after the last input (`View.flashScrollbar`, `pageArea.ShowScrollbar`/`HideScrollbar`). Not in continuous mode or for horizontal overflow.

## Input (only when the spread overflows; otherwise unchanged)

**Fit width (vertical overflow)**
- Up/Down/PgUp/PgDn scroll 66% of viewport height; wheel scrolls like continuous.
- Space scrolls down 66%, then turns forward at the bottom.
- At the top/bottom edge, a fresh gesture (≥ `continuousEdgeGap` since the previous input) turns the page; wheel momentum / key repeat into the edge is swallowed.
- Left/Right keys and left/right tap zones scroll back/forward (up/down; mirrored in manga) the same way, turning only at the edge.

**Fit height (horizontal overflow)**
- Left/Right pan up to 66% of viewport width in their physical direction; at that edge, a fresh gesture turns the page (via `turnLeft`/`turnRight`, so manga mapping holds).
- Left/right tap zones behave exactly like the Left/Right keys.
- Wheel pans: down = reading-forward (rightward LTR, leftward manga), turning at the edge with the same fresh-gesture guard.
- Space pans reading-forward, then turns forward at the edge.

**Start position of a newly shown spread**
- Forward turn: reading-start edge -- top (fit width); left edge, or right edge in manga (fit height).
- Backward turn: the opposite edge, so going back resumes at the end of the previous spread.
- Open, seek, Home/End, fit or page-mode change: reading-start edge.

## Display cap

`displayCapFor` must not cap to window-contain in fit width/height, or pages upscale from blurry pixels:
- Fit width: `(W, W*continuousCapHeightFactor)`.
- Fit height: `(H*continuousCapHeightFactor, H)`.
- Fit both: `(W, H)` (today).

Changing fit mode updates the cap through the existing `SetDisplayCap` path.

## Testing

- Unit (`fit_layout_test.go`): every fit × single / two-page / mismatched heights / more-indicator / error cards; centering when content fits; clamp and edge helpers; `displayCapFor` per fit.
- View tests: arrow pans then turns at the edge; fresh-gesture guard; backward turn lands at the end edge; manga mirroring of pan direction and start edge; tap zones match keys; dropdown hidden in Continuous; `OnFitModeChanged` fires.
- Manual: `run-gui.ps1` / `send-keys.ps1` / `screenshot.ps1` pass over each fit in single, two-page, and manga modes.
