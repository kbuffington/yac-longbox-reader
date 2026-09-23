# Reader Continuous Scrolling Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a "Continuous scrolling" page-display mode: pages stacked vertically, scrolled smoothly by wheel/keys.

**Architecture:** Pure geometry (`pageStack`, continuous_layout.go) + a virtualized Fyne widget (`continuousArea`, continuous.go) owning scroll offset/animation/slot pool + View glue (view_continuous.go) for engine fetches, current-page sync, input routing. Spec: `docs/superpowers/specs/2026-09-23-reader-continuous-scrolling-design.md`.

**Tech Stack:** Go, Fyne v2.8.0.

**Fyne facts relied on (verified in v2.8.0 source):**
- `common.Canvas.Refresh(obj)` queues obj, and `FreeDirtyTextures` frees queued objects' textures -- refreshing a `canvas.Image` every scroll frame would re-upload it. Per-frame repaint is triggered by refreshing only the background rect; page images are refreshed once, when their pixels change.
- `canvas.Image.Resize` with a non-nil raster `Image` does not refresh.
- `layout.stackLayout.Layout` resizes all children, hidden or not.
- glfw wheel notch = `ScrollEvent.DY` 25 (`scroll_speed_default.go`), 10 on darwin.
- Test driver ticks `fyne.Animation` to completion synchronously inside `Start()`.

Commands: `.\test-quiet.ps1 ./internal/reader/...` for the loop; `.\verify.ps1` and `.\verify.ps1 -Race` before done.

---

### Task 1: Mode constant + dropdown option

**Files:** Modify `internal/reader/spread.go`, `internal/reader/topbar.go`; test `internal/reader/topbar_test.go`.

- [ ] Test: `dropdownPagesPerScreenOptions[PageDisplayContinuous] == "Continuous scrolling"`.
- [ ] Append `PageDisplayContinuous` after `PageDisplayTwoPageCover`; append `"Continuous scrolling"` to options.
- [ ] Run tests, expect PASS.

### Task 2: `pageStack` geometry

**Files:** Create `internal/reader/continuous_layout.go`, `internal/reader/continuous_layout_test.go`.

Consts: `continuousWidthFactor=1.0`, `continuousPageGap=0` (was 8; retuned by eye -- tests derive from it), `continuousDefaultAspect=2/3`, `continuousLineStep=0.15`, `continuousPageStep=0.9`, `continuousScrollDuration=120ms`, `continuousWheelNotchDY=25`, `continuousCapHeightFactor=4`.

API:
- `continuousPageWidth(w, h) = min(w, h*continuousWidthFactor)`
- `newPageStack(n)`, `setWidth(w)`, `setAspect(i, a)` (also becomes fallback), `height(i)`, `tops[i]`, `total`
- `pageAt(y)` -- gap counts as page below; clamps to [0,n-1]
- `maxOffset(viewH)`, `clamp(y, viewH)`
- `currentPage(offset, viewH)` -- last page at maxOffset; page 0 at offset<=0; else the top page until less than `min(viewH, pageH)/2` of it remains (a center-line rule reports i+1 after jumping to a short page i)
- `visibleRange(offset, viewH, margin)`
- `nextTop(offset, viewH)` / `prevTop(offset, viewH)` -- first page top below/above offset (±0.5 tolerance), clamped; ok=false if no movement
- `anchorAt(offset) stackAnchor{page, frac}` / `offsetFor(anchor)`

- [ ] Write table tests for each (3 pages, width 100, known aspects → exact tops/heights).
- [ ] Run, expect FAIL (undefined).
- [ ] Implement.
- [ ] Run, expect PASS.

### Task 3: `continuousArea` widget

**Files:** Create `internal/reader/continuous.go`, `internal/reader/continuous_test.go`; modify `internal/reader/pagearea.go` (extract `zoneAt(x, width) tapZone`, reused by both widgets' `Tapped`).

Widget: bg rect + `pages` (NewWithoutLayout container of slot images/error cards) + dismiss overlay, stacked. State: `stack`, `offset`, `target`, `anim`, `slots map[int]*continuousSlot`, `free` pool, `gen`, `pendingPage`, `reported`. Callbacks: `onZoneTapped`, `onScrolled(dy)`, `onMouseActivity`, `onFetch(gen, page)`, `onCurrentPage(page)`.

Methods: `Open(total, page)`, `Release()`, `Reload()`, `CurrentPage()`, `ScrollBy(dy) bool`, `NextPage() bool`, `PrevPage() bool`, `JumpToPage(i)`, `SetPageImage(gen, page, img, failed)`, `SetBackgroundColor`, `SetOverlayVisible`, `Resize` (reanchors), `Tapped`, `Scrolled`, `MouseIn/Moved/Out`.

Behavior: `layoutPages` releases slots outside viewport±1 window, acquires+fetches entering pages, positions slots, refreshes bg only, reports current page on change. `reanchor(mutate)` preserves page-fraction anchor of both offset and in-flight target (restarting the animation toward the re-anchored target). `animateTo` retargets from `target`, EaseOut.

- [ ] Tests (test driver, `Resize(600x400)`): Open requests fetches only for window pages; Open before sizing honors page on first Resize; ScrollBy moves offset and returns false at bottom edge; NextPage lands on next page top; SetPageImage with taller aspect above viewport keeps anchor page position; stale gen ignored; current page reported at bottom = last.
- [ ] Run FAIL → implement → PASS.

### Task 4: View glue

**Files:** Create `internal/reader/view_continuous.go`, `internal/reader/view_continuous_test.go`; modify `internal/reader/view.go`.

- `View.continuous` built in newView, added to the container stack right above `pageArea`, hidden unless mode is continuous.
- `enterContinuous(page)` / `exitContinuous()`; `setPageDisplayMode` routes between them (reads current page from `continuous.CurrentPage()` when leaving).
- `fetchContinuousPage(gen, i)`: worker closure captures `detectBorders`/`borderSensitive`; animated pages decode first GIF frame from `AnimatedPageBytes` (never the placeholder); PeekPage otherwise; any error → failed card (no dialog).
- `syncContinuousCurrentPage(i)`: coalesced `SetCurrentPage` on worker (one in flight, latest pending wins); skip when equal to engine's current and nothing in flight; non-load errors → dialog; UI via new `syncPageIndicators(page)` (extracted from showSpread).
- Display cap: `displayCapFor(size)` -- continuous → `(pw, pw*continuousCapHeightFactor)`; `onPageAreaResized` uses it; mode switch re-pushes.
- showBars/hideBars/setBackgroundBlack mirror to continuous; closeComicThen calls `continuous.Release()`.
- setDetectBorders/setBorderSensitivity → `continuous.Reload()` in continuous; setSpreadAutoDetect/setMangaMode skip reflow in continuous.

- [ ] Tests: switching to continuous hides pageArea, shows continuous, fetches; scroll to bottom calls SetCurrentPage(last) → markReadCalled; switching back shows pageArea at continuous's current page; display cap uses page width.
- [ ] FAIL → implement → PASS.

### Task 5: Input routing

**Files:** Modify `internal/reader/view.go`, `internal/reader/view_continuous.go`; test `view_continuous_test.go`.

- typedKey: in continuous, Down/Up = ±lineStep, PageDown/Space = +pageStep, PageUp = −pageStep; at edge → showBarsOrContinueToNext/PreviousIssue.
- Wheel: `continuousScrolled(dy)` = ScrollBy(−dy/notch·lineStep·viewH).
- Edge actions go through `continuousInput`: only a fresh gesture (≥ `continuousEdgeGap` since the previous input) shows bars or continues. Wheel momentum or key repeat into an edge otherwise skipped into the neighboring comic during manual testing.
- Jumps (Open/JumpToPage) pin the page as current until the user scrolls; input at an edge first releases the pin.
- nextPage/prevPage (Left/Right/taps via turnLeft/turnRight/pageAreaTapped): continuous → `NextPage()/PrevPage()`, false → showBarsOrContinue.
- turnToSpread (Home/End/seek): continuous → `JumpToPage`.

- [ ] Tests: Down key scrolls; Down at bottom shows bars; Right jumps a page; End jumps to last page.
- [ ] FAIL → implement → PASS.

### Task 6: Docs + verification

- [ ] CLAUDE.md: short "Reader continuous scrolling" section (texture-refresh gotcha, anchoring, cap).
- [ ] `.\verify.ps1`, `.\verify.ps1 -Race`.
- [ ] Manual: `build-gui.ps1`, `run-gui.ps1`, select mode, `send-keys.ps1 -Keys "{DOWN}..."`, `screenshot.ps1`.
