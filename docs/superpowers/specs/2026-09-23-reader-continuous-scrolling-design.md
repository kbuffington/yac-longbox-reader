# Reader continuous scrolling

New "Continuous scrolling" option in the Reader's page-display dropdown: pages stacked top to bottom, flowing through the window as the user scrolls (wheel, Up/Down), with pages partially offscreen as needed.

## Mode

- `PageDisplayContinuous` appended to `PageDisplayMode` (spread.go); "Continuous scrolling" appended to `dropdownPagesPerScreenOptions` (index == constant, same as today). Persisted via existing `config.ReaderPageDisplayMode` int -- no migration.
- `pageArea` remains the paged renderer. While continuous is active, `View` shows a new `continuousArea` widget in its place in `v.container`'s stack; bars, ring, back button, continue indicators, cover panel unchanged.
- Auto-detect spreads: ignored in this mode. Detect page borders: applied per page (`cropToContent`), same as paged.
- Animated GIF pages: static first frame only (YAGNI; per-page `AnimatedGif` widgets possible later). Note `animatedPagePlaceholder` is bounds-only and panics if sampled -- continuous mode must fetch the real first frame (decode the GIF bytes via `AnimatedPageBytes` + `gif.Decode`) or show the page as a load error, never render the placeholder.

## Approach

Custom virtualized widget (`internal/reader/continuous.go`), not `container.Scroll`:
- `container.Scroll` wheel scrolling is instant (no easing), it needs every page's height up front, it does its own key/scroll handling, and it would hold a canvas object per page.
- A full-viewport `canvas.Raster` composite would CPU-rescale every frame.

`continuousArea` owns a float scroll offset and a small pool of `canvas.Image`s, one per page intersecting viewport ± 1 window height. Everything else is pure layout math, kept in separate functions so it can be unit-tested without Fyne.

## Layout

- Page width `pw = min(windowWidth, windowHeight * continuousWidthFactor)`, horizontally centered; sides show the letterbox background color (`backgroundColor`, follows Black/White setting).
- Page i height = `pw / aspect(i)`. Aspect known once page i has decoded; unknown pages use the most recently learned aspect (initial default `continuousDefaultAspect`, ~2:3).
- Fixed `continuousPageGap` between pages, background-colored.
- Tunable consts at top of continuous.go: `continuousWidthFactor` (start 1.0), `continuousPageGap` (start 8), `continuousDefaultAspect`, step fractions and animation duration (below).

**Height correction anchoring:** when a page's real aspect replaces an estimate and it lies entirely above the viewport top, adjust the scroll offset by the height delta so visible content doesn't jump. Pages at/below the viewport top just reflow.

## Scrolling

- Wheel notch / Up / Down: step `continuousLineStep` (~15% of window height).
- Space / PageDown / PageUp: `continuousPageStep` (~90% of window height). Space is forward only, as today.
- Each step eases to its target over `continuousScrollDuration` (~120ms) with a `fyne.Animation`. New input during an animation retargets from the current *target*, not the current position, so held keys and fast wheel spins accumulate smoothly. Replaces `scrollPageTurnCooldown` throttling in this mode.
- Left/Right keys and left/right tap zones: animate to previous/next page's top (flipped in manga mode, same as `turnLeft`/`turnRight`). Center tap toggles the bars as today; while the bars are shown, taps behave as today (dismiss).
- Home/End and progress-bar seek: jump instantly (no animation) to that page's top.
- Offset clamped to `[0, totalHeight - windowHeight]` (0 if content shorter than window). Scrolling down while already at the bottom runs `showBarsOrContinueToNextIssue`; scrolling up at the top runs `showBarsOrContinueToPreviousIssue`.
- Resize: preserve the current page and its relative position in the viewport (fraction of that page scrolled past), recompute offset.

## Current page / progress

- The current page is the page covering the viewport's vertical center line (in a gap, use the page below).
- When it changes, `SetCurrentPage(i)` runs on the engine worker. It persists progress and prefetches forward from i, and it auto-marks read when the last page becomes current (existing Session logic, unchanged). The UI side updates `progressBar.SetCurrentPage`, the progress ring, and `syncContinueIndicator` the same way `showSpread` does.
- Current-page changes coalesce: while a `SetCurrentPage` is in flight, only the latest pending index is submitted next. Scrolling is never blocked on it, unlike paged mode's `v.busy`.
- Opening a comic, or switching into continuous mode, aligns the current page's top with the window top.
- Switching out of continuous mode goes through `turnToSpread(CurrentPage())` as today.

## Fetching / memory

- A page entering the fetch window (viewport ± 1 window height) submits `PeekPage(i)` on the engine worker. Until it arrives the page shows an empty background-colored slot at its estimated height. A failure shows a `pageLoadError` card centered in the slot.
- A page leaving the fetch window drops its image reference (`canvas.Image.Image = nil`, object returned to the pool). Results that arrive for a page that has already left the window are discarded.
- A per-page request-in-flight set stops duplicate submits.
- Engine LRU (7 pages) and forward prefetch unchanged. Scrolling backward fetches pages above on demand, the same as a backward seek today.
- Display cap: `downscaleToFit` only applies when both w and h are > 0, so continuous mode calls `SetDisplayCap(pw, pw*continuousCapHeightFactor)` (e.g. 4 -- effectively width-bound for any real comic page) instead of the window size. Mode switches re-call `SetDisplayCap` with the new mode's cap (clears the cache once, acceptable).

## Threading

All `continuousArea` state is touched only on the Fyne UI goroutine. Worker callbacks go through `v.dispatch`, and animation ticks already run on the UI goroutine (confirmed for the backdrop fade). Engine calls go only through `v.worker.Submit`, same as existing paths.

## Testing

- Unit (pure functions): page offsets from aspects/gap/width; current page from offset; anchoring adjustment on height correction; clamping; next/prev page-top targets; fetch-window page range.
- View-level (existing fake engine + channel dispatch in view_test.go): switching into/out of continuous mode; scroll to last page triggers `SetCurrentPage(last)` (auto-read); scroll past bottom calls continue-to-next behavior; out-of-window fetch results discarded.
- `-race` via `verify.ps1 -Race` (new worker/animation interplay).
- Manual: build-gui/run-gui/send-keys/screenshot scripts -- Down/Up/wheel flow, Left/Right page jumps, manga flip, resize, border detection on.
