# Reader Fit Mode Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Top-bar Fit height / Fit width / Fit both dropdown for paged (non-continuous) reading, with overflow scrolled by keys/wheel/taps before turning the page.

**Architecture:** Pure geometry (`fit_layout.go`) computes slot rects + content size per fit mode. `pageArea` gains a one-axis scroll viewport (offset, pending start/end edge, eased animation) that `pageSpreadLayout` applies as a translation. `View` routes input through a pan-then-turn helper guarded by the existing fresh-gesture gap. Spec: `docs/superpowers/specs/2026-09-24-reader-fit-mode-design.md`.

**Tech Stack:** Go, Fyne v2.8.0. Tests via `.\test-quiet.ps1 ./internal/reader/...`; final `.\verify.ps1` and `.\verify.ps1 -Race`.

---

## File map

- Create `internal/reader/fit_layout.go` / `fit_layout_test.go` — `FitMode`, `fitSpread`, `fitAxis`.
- Create `internal/reader/fiticons.go` — dropdown option icons.
- Modify `internal/reader/pagearea.go` / `pagearea_test.go` — viewport state, `SetFitMode`, `JumpToEdge`, `ScrollBy`, `Overflows`, fit branch in `pageSpreadLayout`.
- Modify `internal/reader/topbar.go` / `topbar_test.go`, `mangabutton_test.go` — fit dropdown, `SetFitVisible`.
- Modify `internal/reader/view.go`, `view_autodetect.go`, `view_continuous.go` — Options, input routing, land-at-end, display cap, `setFitMode`.
- Create `internal/reader/view_fit_test.go`.
- Modify `internal/config/config.go`, `cmd/longbox-reader/main.go` — persist `ReaderFitMode`.
- Modify `CLAUDE.md` — short section.

---

### Task 1: Fit geometry

**Files:** Create `internal/reader/fit_layout.go`, `internal/reader/fit_layout_test.go`

- [ ] **Step 1: Write failing tests** covering: fit height single page wider than viewport (content wider, x=0); fit height narrow page centered; fit height two pages natural widths touching, seam at left width; fit width single tall page (content taller, y=0); fit width two-page each exactly W/2 with shorter page vertically centered; fit width short page centered in viewport; nil dims fallback (W/2 or W wide at fit height, viewport height at fit width); `fitAxis` per mode.

- [ ] **Step 2: Run** `.\test-quiet.ps1 ./internal/reader/... -run TestFit` — expect build FAIL (undefined).

- [ ] **Step 3: Implement**

```go
// FitMode selects how paged (non-continuous) reading scales a spread;
// persisted via config.Config.ReaderFitMode. Order matches the dropdown.
type FitMode int

const (
	FitHeight FitMode = iota
	FitWidth
	FitBoth
)

type fitRect struct {
	pos  fyne.Position
	size fyne.Size
}

// fitResult is a spread's slot rects in content coordinates.
type fitResult struct {
	left, right fitRect
	seamX       float32
	content     fyne.Size
}

// fitSpread lays out one or two slots at viewport height (FitHeight) or
// width (FitWidth, each slot half the width when two). Content never
// shrinks below the viewport; smaller content is centered. Nil dims
// fall back to the slot box. Not used for FitBoth.
func fitSpread(fit FitMode, view fyne.Size, left, right image.Image, two bool) fitResult
```

FitHeight: `h := view.Height`, `box := view.Width` (or `/2` when two); `lw := naturalWidthAtHeight(left, h, box)`, `rw` likewise when two; `cw := max(lw+rw, view.Width)`, `pad := (cw-lw-rw)/2`; left at `(pad,0,lw,h)`, right at `(pad+lw,0,rw,h)`, `seamX = pad+lw`, content `(cw,h)`.

FitWidth: `w := view.Width` (or `/2`); `lh := naturalHeightAtWidth(left, w, view.Height)`, `rh` likewise; `ch := max(lh, rh, view.Height)`; left at `(0,(ch-lh)/2,w,lh)`, right at `(w,(ch-rh)/2,w,rh)`, `seamX = w`, content `(view.Width, ch)`.

`fitAxis(fit) (horizontal, vertical bool)`: FitHeight → horizontal; FitWidth → vertical; FitBoth → neither.

- [ ] **Step 4: Run tests** — PASS.

### Task 2: pageArea viewport

**Files:** Modify `internal/reader/pagearea.go`, `pagearea_test.go`

- [ ] **Step 1: Failing tests**: default fit is FitBoth (existing layout tests unchanged); FitHeight wide page in 100x100 overflows, starts at x=0, `ScrollBy(+50,false)` moves page to x=-50, clamps at max, returns false at edge; `JumpToEdge(true)` lands at max; manga (`SetRightToLeft(true)`) start edge is max offset on horizontal axis; FitWidth tall page scrolls vertically; resize keeps fractional offset; more-indicator in FitHeight puts icon centered in phantom right rect; `Overflows()` false when content fits.

- [ ] **Step 2: Run** — FAIL.

- [ ] **Step 3: Implement** on `pageArea`:

```go
fit                 FitMode
offset, target      float32 // along the overflow axis; target = animation end
maxOffset           float32
frac                float32 // offset/maxOffset, kept across geometry changes
pendingEdge         fitEdge // edgeNone / edgeStart / edgeEnd
scrollAnim          *fyne.Animation
```

- `newPageArea` sets `fit = FitBoth`, `pendingEdge = edgeStart`.
- `SetFitMode(f)`: stop anim, set fit, `pendingEdge = edgeStart`, Refresh spread.
- `JumpToEdge(end bool)`: stop anim, set pending edge (resolved on next Layout).
- `Overflows() bool`: `maxOffset > 0`.
- `ScrollBy(delta float32, animate bool) bool`: clamp `target+delta` to `[0,maxOffset]`; false if unchanged; else animate (`continuousScrollDuration`, `AnimationEaseOut`, same shape as `continuousArea.animateTo`) or `setOffset`.
- `setOffset`/tick: update offset (+frac), `relayout()` = `p.spread.Layout.Layout(p.spread.Objects, p.spread.Size())` then `p.bg.Refresh()` only (no image Refresh — frees textures).
- `resolveViewport(content, view fyne.Size) fyne.Position`: new max on the axis; pending edge → 0 or max (reading-start = max when horizontal && rightToLeft); else if max changed, `offset = frac*max`; clamp; returns translation `(-offset,0)` or `(0,-offset)`.
- `pageSpreadLayout` gets `area *pageArea` (replacing the `rightToLeft` func). `Layout`: if `area == nil || area.fit == FitBoth` → existing code unchanged. Else `layoutFit`: build `fitSpread` (more-indicator: `fitSpread(fit, size, left.Image, left.Image, true)`, page in left rect or right rect if rtl, icon centered in the other; two-page; single), translate by `resolveViewport`, Move/Resize active slot widgets, seam at `seamX` full viewport height when two slots, error cards centered in slot rect ∩ viewport.

- [ ] **Step 4: Run** `.\test-quiet.ps1 ./internal/reader/...` — PASS.

### Task 3: Settings plumbing + dropdown

**Files:** `internal/config/config.go`, `cmd/longbox-reader/main.go`, `internal/reader/topbar.go`, `fiticons.go`, `view.go`, `topbar_test.go`, `mangabutton_test.go`

- [ ] **Step 1: Failing tests**: `newTopBar(PageDisplaySingle, FitWidth, …)` selects index 1 in `fitDropdown`; choosing index 2 calls `onFitChanged(FitBoth)`; `SetFitVisible(false)` hides it.
- [ ] **Step 2: Run** — FAIL.
- [ ] **Step 3: Implement**
  - `config.Config.ReaderFitMode int \`json:"readerFitMode,omitempty"\`` (0 = fit height; doc comment next to ReaderPageDisplayMode's).
  - `dropdownFitOptions = []string{"Fit height", "Fit width", "Fit both"}`; `newTopBar(mode, fit, onSettings, onPagesChanged, onFitChanged)`; HBox order `fitDropdown, pagesDropdown, mangaBtn, settingsBtn`; `SetFitVisible(bool)`. `fitIcons` in `fiticons.go` (16×16 fill-only SVGs: bars top/bottom + vertical arrow; bars left/right + horizontal arrow; outline + both arrows; all subpaths clockwise).
  - `Options.FitMode`/`OnFitModeChanged`; View fields `fitMode`, `onFitModeChanged`; `newView` passes them, calls `v.pageArea.SetFitMode(opts.FitMode)` and `v.topBar.SetFitVisible(pageMode != PageDisplayContinuous)`.
  - `setPageDisplayMode` toggles `SetFitVisible`.
  - main.go: `FitMode: reader.FitMode(a.cfg.ReaderFitMode)`, `OnFitModeChanged: a.onReaderFitModeChanged` at both `reader.Options` sites; `onReaderFitModeChanged` saves config like `onReaderPageDisplayModeChanged`.
- [ ] **Step 4: Run** — PASS (update existing `newTopBar` callers).

### Task 4: Display cap + setFitMode

**Files:** `view_continuous.go` (`displayCapFor`), `view.go`, `view_fit_test.go`

- [ ] **Step 1: Failing tests**: `displayCapFor(800x600)` → FitWidth `(800, 3200)`, FitHeight `(2400, 600)`, FitBoth `(800,600)`, continuous unchanged; `setFitMode(FitWidth)` calls `onFitModeChanged`, `SetDisplayCap` immediately with the new cap, and re-shows the current spread.
- [ ] **Step 2: Run** — FAIL.
- [ ] **Step 3: Implement** `displayCapFor` switch on `v.fitMode` for non-continuous; `setFitMode(f)`: set field, report, `pageArea.SetFitMode(f)`, `v.state.SetDisplayCap(v.displayCapFor(v.pageArea.Size()))`, `v.turnToSpread(v.state.CurrentPage())` (skip reflow in continuous). Also update `setPageDisplayMode`'s cap refresh condition to always refresh (cap now differs between fits as well as continuous).
- [ ] **Step 4: Run** — PASS.

### Task 5: Input routing + landing edge

**Files:** `view.go`, `view_autodetect.go`, `view_fit_test.go`

- [ ] **Step 1: Failing tests** (FitHeight, wide page, small window): Right pans (page x decreases, current page unchanged); repeated Right within `continuousEdgeGap` at edge doesn't turn; after gap, Right turns; Left at start edge after gap turns back and new spread lands at end edge; manga: Right pans toward offset 0 and start is max; tap right zone == Right; wheel down pans forward; Space pans then turns. FitWidth, tall page: Down scrolls, PgDn page step, Down at bottom after gap turns; Up at top after gap turns back landing at bottom; Left/Right turn immediately. Non-overflowing FitHeight: Right turns immediately (no gap needed).
- [ ] **Step 2: Run** — FAIL.
- [ ] **Step 3: Implement**
  - `v.landAtEnd bool`: `prevPage` (plain) and `prevPageAuto` set it true right before submitting a turn. `turnToSpreadPlain`, `turnToSpreadAuto`, `resolveFromAndShow` capture-and-clear it at submit, and in their success callback call `v.pageArea.JumpToEdge(atEnd)` before `showSpread`.
  - `v.lastFitInput time.Time`; `fitPan(delta float32, animate bool, turn func())`: if `!pageArea.Overflows()` → `turn()`; else pan; if not moved and fresh (≥ `continuousEdgeGap` since last fit input) → `turn()`; always update `lastFitInput`.
  - `fitKey(name) bool` (called in `typedKey` after the continuous branch, before the switch):
    - vertical axis: Down/Up `±continuousLineStep*H`, PgDn/PgUp/Space `±continuousPageStep*H` (Space forward), turning `nextPage`/`prevPage`.
    - horizontal axis: Right `+0.9W` turn `turnRight`, Left `-0.9W` turn `turnLeft`; Space forward (`+` LTR, `-` manga) `0.9W` → `nextPage`.
    - FitBoth: false.
  - `pageAreaScrolled`: vertical axis → `fitPan(-deltaY/continuousWheelNotchDY*continuousLineStep*H, false, next/prev by sign)`; horizontal → same magnitude on width, forward sign flipped in manga. FitBoth → existing cooldown behavior.
  - `pageAreaTapped` bars-hidden branch: horizontal axis → left zone `fitKey(KeyLeft)`, right zone `fitKey(KeyRight)`.
- [ ] **Step 4: Run** `.\test-quiet.ps1 ./internal/reader/...` — PASS.

### Task 6: Docs + verification

- [ ] Add a short "Reader fit mode" section to `CLAUDE.md` (design doc link, geometry in `fit_layout.go`, viewport in `pageArea`, `landAtEnd`, cap per fit, no image Refresh per frame).
- [ ] `.\verify.ps1` and `.\verify.ps1 -Race` — all pass, gofmt clean.
- [ ] `.\build-gui.ps1`, `.\run-gui.ps1`, drive with `send-keys.ps1`, `screenshot.ps1` each fit in single, two-page, manga.
- [ ] No commit without user approval.
