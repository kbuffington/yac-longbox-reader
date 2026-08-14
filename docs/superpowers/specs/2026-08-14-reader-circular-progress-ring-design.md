# Reader Circular Progress Ring — Design

## Goal

Add a "Show circular progress bar" Reading Settings option, on by default for new installs. When on, a
small ring in the bottom-right corner of the Reader screen fills clockwise as the reader progresses
through the comic — a sliver on the first page, a full circle on the last. Unlike the existing bottom
progress bar (`internal/reader/progressbar.go`), which only shows while the menus are up, this ring is
always visible, giving a persistent at-a-glance sense of how far through the issue the reader is without
needing to bring up the menus. It's a pure display overlay: no effect on the archive, decoded-pixel
cache, or persisted progress.

## Behavior

- Position: fixed 60×60px circle, anchored 50px from the bottom edge and 50px from the right edge of the
  window, regardless of window size or resizing.
- Ring: 10px-thick stroke, round line caps, starting at 12 o'clock and filling clockwise. Color is
  literal white or black — never a theme color — chosen for contrast against the reading background:
  white ring on a black background, black ring on white. This mirrors `backButton`'s existing
  `!pageWhite` contrast rule (`internal/reader/backbutton.go`'s `colors()`), not a new color scheme.
- Fill fraction: `(currentPage + 1) / totalPages` — identical to `progressBar`'s existing
  current/total-label convention (see `progressBar.SetCurrentPage`). No separate "minimum sliver" logic
  is needed: on any multi-page comic, page 1 already yields a small non-zero fraction, and because of the
  round line cap, a very small arc naturally renders as a small dot rather than a discernible arc-with-two-
  flat-ends — which reads as the requested "sliver" for free. A single-page comic renders full
  immediately, which is correct: that page is simultaneously first and last.
- Visibility: always shown while the setting is on, independent of the existing show/hide-menus
  interaction (Enter/Escape/tap — see `View.showBars`/`hideBars`). It does not participate in
  `barsLayer`'s fade cycle at all.
- Interaction: passive display only. Not clickable or draggable — seeking a page still goes exclusively
  through the existing bottom progress bar's slider (`seekSlider`), shown only when the menus are up.
- Two-page spread modes: tracks `v.state.CurrentPage()` exactly like `progressBar` does today — no
  special per-spread handling.

## Config

`internal/config.Config` gains `ReaderShowProgressRing bool` (`json:"readerShowProgressRing,omitempty"`).

Seeded to `true` only in `cmd/longbox-reader/main.go`'s existing new-install branch (`len(cfg.Libraries)
== 0`), alongside `HideFileExtensions`/`ReaderSpreadAutoDetect`'s identical seeding. An existing user
upgrading keeps Go's zero value (`false`, off) — their `config.json` simply lacks the key — until they
opt in themselves via Reading Settings, same deliberate "no silent behavior change on upgrade" precedent
used for `ReaderSpreadAutoDetect`.

## Settings UI

`internal/reader/readingsettings.go`'s form gains a fifth row: a `widget.Check` labeled "Show circular
progress bar", alongside "Background color", "Auto-detect double-page spreads", "Detect page borders",
and "Border sensitivity". Same dialog, same apply-immediately behavior (no Save/Cancel staging) — flipping it fires
`onShowProgressRingChanged` immediately, which `cmd/longbox-reader/main.go` persists to `config.json`,
mirroring `onDetectBordersChanged`/`setDetectBorders`'s existing wiring exactly. Seeded the same way
`detectBordersCheck` is: `d.showProgressRingCheck.Checked = showProgressRing` set directly, not via
`SetChecked` (which would fire `OnChanged` as a side effect whenever the seed value differs from the
widget's zero-value default).

`showReadingSettings`'s signature gains `showProgressRing bool, onShowProgressRingChanged func(show
bool)`, appended after the existing `borderSensitive bool, onBorderSensitivityChanged func(sensitive
bool)` params.

## The ring widget

New file `internal/reader/progressring.go`:

```go
// progressRingDiameter is the ring's fixed outer size in both dimensions.
const progressRingDiameter float32 = 60

// progressRingThickness is the stroke width requested by design -- the
// circle's drawn radius is set so this stroke's outer edge lands exactly
// on progressRingDiameter's boundary (radius = diameter/2 - thickness/2).
const progressRingThickness float32 = 10

// progressRingBottomInset/progressRingRightInset position the ring
// relative to the window's bottom-right corner -- see bottomRightLayout.
const progressRingBottomInset float32 = 50
const progressRingRightInset float32 = 50

// progressRing is the Reader's always-visible page-progress indicator: a
// partial ring that fills clockwise from 12 o'clock as the reader
// advances through the comic. Rendered as an SVG string turned into a
// canvas.Image via Fyne's existing SVG rasterization path -- the same
// mechanism theme.NavigateBackIcon() already goes through elsewhere in
// this package (see backbutton.go's backArrowIcons) -- rather than a
// hand-rolled pixel raster, since a stroked arc with round caps and
// anti-aliasing is exactly what an SVG stroke-dasharray/dashoffset
// already gives for free.
type progressRing struct {
	widget.BaseWidget
	image *canvas.Image

	fraction float64 // 0 < fraction <= 1; see SetProgress

	// pageWhite mirrors View.backgroundWhite verbatim; the ring's actual
	// drawn color is derived as its opposite at render time
	// (backgroundColor(!pageWhite)), same as backButton.colors() does for
	// its own icon color (backbutton.go:129-131) -- not stored pre-inverted.
	pageWhite bool
}

func newProgressRing(pageWhite bool) *progressRing
func (r *progressRing) SetProgress(fraction float64)          // regenerates the SVG for a new fill amount
func (r *progressRing) SetPageBackgroundWhite(pageWhite bool) // regenerates the SVG for a new ring color
func (r *progressRing) CreateRenderer() fyne.WidgetRenderer
```

`ringSVG(fraction float64, ringColor string) []byte` builds the SVG document string: a single `<circle>`
with `stroke-dasharray`/`stroke-dashoffset` computed from `fraction` and the circle's circumference,
`stroke-linecap="round"`, `transform="rotate(-90 ...)"` so 0 progress starts at 12 o'clock, and
`stroke-dashoffset` sized so the arc fills clockwise as `fraction` grows. `SetProgress`/
`SetPageBackgroundWhite` each rebuild this string, wrap it in `fyne.NewStaticResource`, assign it to
`r.image.Resource`, and call `r.image.Refresh()` — cheap, and only invoked once per page turn or
background-color toggle, never per-frame.

`CreateRenderer` returns a custom `progressRingRenderer` (not `widget.NewSimpleRenderer`), mirroring
`backButtonRenderer` (`backbutton.go:156-204`): `widget.BaseWidget` alone doesn't provide a fixed-size
renderer, so a custom `WidgetRenderer.MinSize()` returning `(progressRingDiameter,
progressRingDiameter)` is what makes `bottomRightLayout` see a fixed 60×60 footprint for this widget.

## Wiring into `View`

`internal/reader/view.go`:

- `View` gains `progressRing *progressRing`, `showProgressRing bool`, and `onShowProgressRingChanged
  func(show bool)` fields.
- `New`/`newView` gain `showProgressRing bool, onShowProgressRingChanged func(show bool)` params, inserted
  after the existing `borderSensitive bool, onBorderSensitivityChanged func(sensitive bool)` pair, before
  `onToggleFullScreen`.
- `newView` constructs `v.progressRing = newProgressRing(backgroundWhite)` unconditionally (always
  built, matching `backButton`'s always-constructed-then-toggled pattern) and calls `v.progressRing.Show()`
  or `.Hide()` based on the initial `showProgressRing` value.
- New `bottomRightLayout` type (`internal/reader/progressring.go`, alongside the widget — same file
  organization as `pagearea.go` keeping `pageSpreadLayout` next to `pageArea`): a `fyne.Layout` with
  `bottom, right float32` fields whose `Layout` positions its single child at `(size.Width - right -
  child.MinSize().Width, size.Height - bottom - child.MinSize().Height)`, sized to the child's own
  `MinSize()`. `progressRing.MinSize()` reports `(progressRingDiameter, progressRingDiameter)` via its
  custom `progressRingRenderer.MinSize()` (see The ring widget section above).
- `v.container` gains a new overlay layer: `ringLayer := container.New(bottomRightLayout{bottom:
  progressRingBottomInset, right: progressRingRightInset}, v.progressRing)`, added to the outer
  `container.NewStack(...)` after `v.barsLayer` (so it renders above the semi-transparent dismiss overlay
  when the menus are shown, staying crisp) — same reasoning already documented for `backLayer`'s position
  in that stack.
- Progress updates: `showSpread` calls `v.progressRing.SetProgress(float64(v.state.CurrentPage()+1) /
  float64(v.state.PageCount()))` right next to the existing `v.progressBar.SetCurrentPage(...)` call, so
  both stay in lockstep.
- Color updates: `setBackgroundWhite` calls `v.progressRing.SetPageBackgroundWhite(white)` right next to
  the existing `v.backButton.SetPageBackgroundWhite(white)` call.
- New `setShowProgressRing(show bool)` method: sets `v.showProgressRing`, calls
  `v.progressRing.Show()`/`.Hide()`, reports the change via `onShowProgressRingChanged` (if non-nil) —
  same shape as `setDetectBorders`, minus the reflow step (nothing to reflow; showing/hiding the ring
  doesn't change how any page is rendered).
- `openReadingSettings` passes `v.showProgressRing, v.setShowProgressRing` through to
  `showReadingSettings`.

`cmd/longbox-reader/main.go` gains `onReaderShowProgressRingChanged(show bool)`, mirroring
`onReaderDetectBordersChanged` exactly (persist `show` to `a.cfg.ReaderShowProgressRing`, save
`config.json`, no other side effect) — threaded into the `reader.New(...)` call site as
`a.cfg.ReaderShowProgressRing, a.onReaderShowProgressRingChanged`, inserted immediately after the existing
`a.cfg.ReaderBorderDetectionSensitive, a.onReaderBorderSensitivityChanged` pair and before
`a.toggleFullScreen`. The new-install branch also gains `a.cfg.ReaderShowProgressRing = true`, alongside
the existing `HideFileExtensions`/`ReaderSpreadAutoDetect` seeding.

## Testing

- **`progressring_test.go`**: fraction→arc math at boundary values (first page of a multi-page comic
  yields a small non-zero fraction, last page yields exactly 1.0, a single-page comic yields 1.0
  immediately); `SetPageBackgroundWhite` flips the rendered color between literal white and black;
  `SetProgress`/`SetPageBackgroundWhite` update `r.image.Resource` (verified by re-parsing the generated
  SVG string, not a live render) without needing a running Fyne window — mirrors `backbutton_test.go`'s
  style of testing a Fyne widget's internal state directly.
- **`view_test.go`**: turning pages updates the ring's progress in lockstep with `progressBar`; toggling
  the Reading Settings checkbox shows/hides the ring immediately; toggling background color updates the
  ring's color alongside `backButton`'s; the ring remains visible while the menus are hidden (unlike
  `topBar`/`progressBar`) and while they're shown.
- **`readingsettings_test.go`**: new checkbox seeds from `showProgressRing` without firing `OnChanged`,
  and toggling it invokes the callback — mirroring the existing `detectBordersCheck` tests.
- **`config_test.go`**: round-trip save/load for `ReaderShowProgressRing`.

## Non-goals

- Not clickable/draggable — no seek-by-ring interaction; the existing bottom progress bar's slider
  remains the only way to seek by dragging/tapping a progress control.
- Not tied to the show/hide-menus interaction — always visible while the setting is on, by design (the
  point is a persistent cue that doesn't require bringing up the menus).
- No user-configurable size, thickness, position, or color — fixed constants matching the approved
  mockup, same "no UI for values that don't need tuning yet" precedent as `borders.go`'s padding/tolerance
  constants.
- No effect on the underlying archive, decoded-pixel cache, or persisted progress — purely a display-time
  overlay computed from values `View` already has on hand (`CurrentPage()`/`PageCount()`).
