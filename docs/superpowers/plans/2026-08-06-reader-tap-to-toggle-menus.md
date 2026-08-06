# Reader Tap-to-Toggle Menus Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the reader's "menus appear on Up, auto-hide after 3s" model with explicit
show/hide: Enter/Return or a center-third tap shows the menus (plus a semi-transparent
page overlay); Escape or any tap while shown hides them. Auto-hide is paused behind a flag,
not deleted.

**Architecture:** Two dependent changes, in order: `pageArea`'s click geometry moves from a
stateless left/right half-split to a stateless left/center/right third-split plus a new
dismiss-overlay layer (Task 1, self-contained — nothing else in the package references its
internals). `View` then owns all the state-dependent interpretation (does a tap turn a page
or dismiss the menus? is Enter showing or hiding?) on top of that new API, plus the
`typedKey`/auto-hide-flag/initial-state changes and a sweep of now-stale doc comments
(Task 2 — must land as one commit, since `view.go`'s new code and `view_test.go`'s updated
tests only compile together).

**Tech Stack:** Go, Fyne v2.8.0 (`canvas`, `container`, `widget`).

**Design doc:** `docs/superpowers/specs/2026-08-06-reader-tap-to-toggle-menus-design.md` —
read this first for the *why*; this plan only restates what's needed to implement it.

---

### Task 1: `pageArea` — three-zone tap geometry + dismiss overlay

**Files:**
- Modify: `internal/reader/pagearea.go` (whole file)
- Modify: `internal/reader/pagearea_test.go` (whole file)

`pageArea` stays a stateless geometry sensor — it reports *which* zone was tapped, with no
knowledge of whether the reader's menus are currently shown. That interpretation lives in
`View` (Task 2).

- [ ] **Step 1: Write the full replacement test file**

Replace the full contents of `internal/reader/pagearea_test.go`:

```go
package reader

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/test"
)

func TestPageArea_TapLeftZone_InvokesOnZoneTappedWithLeft(t *testing.T) {
	var got []tapZone
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(zone tapZone) { got = append(got, zone) })
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	test.TapAt(p, fyne.NewPos(40, 50))

	if len(got) != 1 || got[0] != tapZoneLeft {
		t.Errorf("onZoneTapped calls = %v, want [tapZoneLeft]", got)
	}
}

func TestPageArea_TapCenterZone_InvokesOnZoneTappedWithCenter(t *testing.T) {
	var got []tapZone
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(zone tapZone) { got = append(got, zone) })
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	test.TapAt(p, fyne.NewPos(150, 50))

	if len(got) != 1 || got[0] != tapZoneCenter {
		t.Errorf("onZoneTapped calls = %v, want [tapZoneCenter]", got)
	}
}

func TestPageArea_TapRightZone_InvokesOnZoneTappedWithRight(t *testing.T) {
	var got []tapZone
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(zone tapZone) { got = append(got, zone) })
	w := test.NewTempWindow(t, p)
	w.Resize(fyne.NewSize(300, 100))
	p.Resize(fyne.NewSize(300, 100))

	test.TapAt(p, fyne.NewPos(260, 50))

	if len(got) != 1 || got[0] != tapZoneRight {
		t.Errorf("onZoneTapped calls = %v, want [tapZoneRight]", got)
	}
}

// TestPageArea_InitialBackgroundColor confirms the letterbox background
// behind the page image starts at whatever color newPageArea was given
// -- the Reading Settings "Background color" toggle's initial state (see
// readingsettings.go).
func TestPageArea_InitialBackgroundColor(t *testing.T) {
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(tapZone) {})

	if p.bg.FillColor != color.Black {
		t.Errorf("bg.FillColor = %v, want %v", p.bg.FillColor, color.Black)
	}
}

// TestPageArea_SetBackgroundColor_UpdatesRectangle covers live updates
// from the Reading Settings dialog: flipping the toggle applies
// immediately (see the design's "apply immediately" decision), so
// SetBackgroundColor must actually change the rendered rectangle, not
// just be accepted.
func TestPageArea_SetBackgroundColor_UpdatesRectangle(t *testing.T) {
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(tapZone) {})

	p.SetBackgroundColor(color.White)

	if p.bg.FillColor != color.White {
		t.Errorf("bg.FillColor = %v after SetBackgroundColor(White), want %v", p.bg.FillColor, color.White)
	}
}

// TestPageArea_DismissOverlay_StartsHiddenAndTogglesWithSetOverlayVisible
// covers the semi-transparent dismiss overlay's own lifecycle in
// isolation -- View.showBars/hideBars are what actually drive it in
// practice (see view_test.go).
func TestPageArea_DismissOverlay_StartsHiddenAndTogglesWithSetOverlayVisible(t *testing.T) {
	img := canvas.NewImageFromResource(nil)
	p := newPageArea(img, color.Black, func(tapZone) {})

	if p.dismissOverlay.Visible() {
		t.Error("dismissOverlay.Visible() = true at construction, want false")
	}

	p.SetOverlayVisible(true)
	if !p.dismissOverlay.Visible() {
		t.Error("dismissOverlay.Visible() = false after SetOverlayVisible(true), want true")
	}

	p.SetOverlayVisible(false)
	if p.dismissOverlay.Visible() {
		t.Error("dismissOverlay.Visible() = true after SetOverlayVisible(false), want false")
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `.\test.ps1 ./internal/reader/... -run TestPageArea -v`
Expected: FAIL — compile errors (`tapZone` undefined, `newPageArea` called with wrong
arg count, `dismissOverlay` field doesn't exist).

- [ ] **Step 3: Rewrite `pagearea.go`**

Replace the full contents of `internal/reader/pagearea.go`:

```go
package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// tapZone identifies which third of pageArea's width a tap landed in --
// see pageArea.Tapped and View.pageAreaTapped, which interprets a zone
// differently depending on whether the reader's menus are currently
// shown (see view.go).
type tapZone int

const (
	tapZoneLeft tapZone = iota
	tapZoneCenter
	tapZoneRight
)

// pageAreaDismissOverlayColor is the semi-transparent dark layer shown
// over the page art while the menus are up, signaling that a tap now
// dismisses them rather than turning a page -- literal, not
// theme-derived, same as progressBarRed/backgroundColor elsewhere in
// this package. ~40% black (A: 0x66 of 0xff).
var pageAreaDismissOverlayColor = color.NRGBA{A: 0x66}

// pageArea wraps the page image with three equal-width, full-height tap
// zones: tapping reports which one (tapZoneLeft/Center/Right) via
// onZoneTapped. pageArea itself stays a stateless geometry sensor with
// no knowledge of whether the menus are currently shown -- that
// state-dependent interpretation (previous/next page vs. show vs.
// dismiss) lives entirely in View.pageAreaTapped (see view.go), so
// there's exactly one place tracking that state instead of two that
// could drift out of sync.
//
// A background rectangle sits behind the image so the letterbox gaps
// left by canvas.Image's ImageFillContain (whenever the page's aspect
// ratio doesn't match the window's) show a deliberate color rather than
// whatever happens to be behind the canvas -- see SetBackgroundColor,
// driven by the Reading Settings dialog (readingsettings.go).
// dismissOverlay is the semi-transparent layer described above --
// toggled by SetOverlayVisible, in lockstep with the menus themselves
// (View.showBars/hideBars).
type pageArea struct {
	widget.BaseWidget
	image          *canvas.Image
	bg             *canvas.Rectangle
	dismissOverlay *canvas.Rectangle
	onZoneTapped   func(zone tapZone)
}

func newPageArea(image *canvas.Image, bgColor color.Color, onZoneTapped func(zone tapZone)) *pageArea {
	p := &pageArea{
		image:          image,
		bg:             canvas.NewRectangle(bgColor),
		dismissOverlay: canvas.NewRectangle(pageAreaDismissOverlayColor),
		onZoneTapped:   onZoneTapped,
	}
	p.dismissOverlay.Hide()
	p.ExtendBaseWidget(p)
	return p
}

func (p *pageArea) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(p.bg, p.image, p.dismissOverlay))
}

// SetBackgroundColor updates the letterbox background color, applying
// immediately -- the Reading Settings dialog has no Save/Cancel staging.
func (p *pageArea) SetBackgroundColor(c color.Color) {
	p.bg.FillColor = c
	p.bg.Refresh()
}

// SetOverlayVisible shows/hides the semi-transparent dismiss overlay --
// called from View.showBars/hideBars in lockstep with the menus
// themselves.
func (p *pageArea) SetOverlayVisible(visible bool) {
	if visible {
		p.dismissOverlay.Show()
	} else {
		p.dismissOverlay.Hide()
	}
}

func (p *pageArea) Tapped(e *fyne.PointEvent) {
	third := p.Size().Width / 3
	switch {
	case e.Position.X < third:
		p.onZoneTapped(tapZoneLeft)
	case e.Position.X < third*2:
		p.onZoneTapped(tapZoneCenter)
	default:
		p.onZoneTapped(tapZoneRight)
	}
}
```

- [ ] **Step 4: Run the tests to confirm the *expected* build failure**

Run: `.\test.ps1 ./internal/reader/... -run TestPageArea -v`
Expected: **still FAILS to build** -- same cause as Step 2, not a new problem. `view.go`
(untouched until Task 2) still calls the old 4-arg
`newPageArea(v.pageImage, backgroundColor(backgroundWhite), v.prevPage, v.nextPage)`, and
Go compiles a package as a whole regardless of `-run` filtering, so the whole
`internal/reader` package fails to build until Task 2's `view.go` edit lands. This step
exists to confirm the *reason* for the failure changed (it's now solely `view.go`'s stale
call site, not anything in `pagearea.go`/`pagearea_test.go`) -- not to see a passing run.
`pagearea_test.go`'s new tests will actually run and pass once Task 2 finishes; there's no
way to observe that in isolation before then, and that's expected, not a gap.

- [ ] **Step 5: `gofmt` check on the two changed files**

Run: `gofmt -l internal/reader/pagearea.go internal/reader/pagearea_test.go`
Expected: prints nothing (already formatted). `go vet ./internal/reader/...` is skipped
here on purpose -- it still fails on `view.go`'s stale `newPageArea` call site, for the
same reason Steps 2 and 4 do; it's covered once for the whole package in Task 2 Step 8's
`verify.ps1` run instead of repeating the same expected-failure note a third time. Don't
try to make the package build in isolation by touching `view.go` early -- Task 2's diff is
written against `view.go`'s current (pre-Task-1) content and expects to apply to it
unmodified.

- [ ] **Step 6: Commit**

```bash
git add internal/reader/pagearea.go internal/reader/pagearea_test.go
git commit -m "Redesign pageArea's tap zones to three-way with a dismiss overlay"
```

---

### Task 2: `View` — show/hide interaction, auto-hide flag, and doc-comment sweep

**Files:**
- Modify: `internal/reader/view.go` (whole file)
- Modify: `internal/reader/view_test.go`
- Modify: `internal/reader/topbar.go` (doc comment only)
- Modify: `internal/reader/backbutton.go` (doc comments only)

This lands as one commit: `view.go`'s new code and `view_test.go`'s updated tests only
compile together (the old `newTestView`/etc. helpers already call `newView` — this task
doesn't change `newView`'s signature, only its body, so those helpers are untouched).

- [ ] **Step 1: Update `view_test.go`**

**1a.** Delete `TestView_KeyUp_ShowsBothBars` entirely (there's no `KeyUp` binding left to
test):

```go
// TestView_KeyUp_ShowsBothBars confirms pressing Up re-shows both the
// top bar (back arrow, comic title, settings cog) and the bottom
// progress bar together -- they share a single show/hide timer (see
// View.showBars).
func TestView_KeyUp_ShowsBothBars(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.progressBar.Hide() // simulate both having already auto-hidden
	v.topBar.Hide()

	win.Canvas().OnTypedKey()(&fyne.KeyEvent{Name: fyne.KeyUp})

	if !v.progressBar.Visible() {
		t.Error("progressBar.Visible() = false after KeyUp, want true")
	}
	if !v.topBar.Visible() {
		t.Error("topBar.Visible() = false after KeyUp, want true")
	}
}
```

Delete this whole function and its doc comment (nothing replaces it in-place — the new
tests in Step 3 below are added separately, later in the file).

**1b.** Fix `TestView_KeyF_TogglesFullScreen`'s doc comment (test body unchanged):

```go
// TestView_KeyF_TogglesFullScreen covers the fullscreen toggle. Unlike
// before this package's overlay-bar restructuring, F no longer touches
// topBar/progressBar visibility at all -- both bars are now governed
// solely by the shared Up-press/auto-hide timer (see
// TestView_KeyUp_ShowsBothBars, TestView_Bars_AutoHideAfterDelay), the
// same in fullscreen or windowed mode.
```

becomes:

```go
// TestView_KeyF_TogglesFullScreen covers the fullscreen toggle. F never
// touches topBar/progressBar visibility -- both bars are governed solely
// by the show/hide interaction (Enter/Return, a center-zone tap, Escape,
// or any tap while shown -- see TestView_KeyEnter_TogglesBars,
// TestView_TapCenterZone_WhileHidden_ShowsBars), the same in fullscreen
// or windowed mode.
```

**1c.** Fix `TestView_TopBar_OverlaysWithoutShrinkingPageImage`'s doc comment (test body
unchanged):

```go
// TestView_TopBar_OverlaysWithoutShrinkingPageImage is topBar's
// counterpart to TestView_ProgressBar_OverlaysWithoutShrinkingPageImage:
// before this package's overlay-bar restructuring, the title bar shared
// a container.NewBorder with the page image directly, so toggling its
// visibility (originally only via fullscreen) resized the image. Now
// that the top bar fades in/out on the same Up-press timer as the
// progress bar, that old bug would otherwise resurface on every
// KeyUp/auto-hide cycle instead of just on fullscreen toggle.
```

becomes:

```go
// TestView_TopBar_OverlaysWithoutShrinkingPageImage is topBar's
// counterpart to TestView_ProgressBar_OverlaysWithoutShrinkingPageImage:
// before this package's overlay-bar restructuring, the title bar shared
// a container.NewBorder with the page image directly, so toggling its
// visibility (originally only via fullscreen) resized the image. Now
// that the top bar shows/hides together with the progress bar on every
// Enter/tap/Escape cycle, not just on fullscreen toggle, that old bug
// would otherwise resurface far more often.
```

**1d.** Add the `autoHideBarsEnabled = true` save/restore to
`TestView_Bars_AutoHideAfterDelay` (test body otherwise unchanged):

```go
func TestView_Bars_AutoHideAfterDelay(t *testing.T) {
	original := progressBarHideDelay
	progressBarHideDelay = 10 * time.Millisecond
	defer func() { progressBarHideDelay = original }()

	_ = test.NewApp()
```

becomes:

```go
func TestView_Bars_AutoHideAfterDelay(t *testing.T) {
	original := progressBarHideDelay
	progressBarHideDelay = 10 * time.Millisecond
	defer func() { progressBarHideDelay = original }()

	originalAutoHide := autoHideBarsEnabled
	autoHideBarsEnabled = true
	defer func() { autoHideBarsEnabled = originalAutoHide }()

	_ = test.NewApp()
```

**1e.** Fix `TestView_BackButton_TracksBarVisibility_AcrossShowAndAutoHide`: add the same
flag save/restore, and change its first assertion from `color.Black` to `color.White`
(menus now start hidden, so the back button starts page-blended, not bar-visible-black).
Replace:

```go
func TestView_BackButton_TracksBarVisibility_AcrossShowAndAutoHide(t *testing.T) {
	original := progressBarHideDelay
	progressBarHideDelay = 10 * time.Millisecond
	defer func() { progressBarHideDelay = original }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithBackground(win, worker, engine, yacreader.Comic{}, testPage(), true, nil)
	win.SetContent(v.CanvasObject())

	if v.backButton.bg.FillColor != color.Black {
		t.Errorf("backButton.bg.FillColor = %v while bars visible, want black (page background is white, but the bars being visible takes priority)", v.backButton.bg.FillColor)
	}

	v.showBars()
	drainOne(t, pending) // the auto-hide timer fires and hides both bars
```

with:

```go
func TestView_BackButton_TracksBarVisibility_AcrossShowAndAutoHide(t *testing.T) {
	original := progressBarHideDelay
	progressBarHideDelay = 10 * time.Millisecond
	defer func() { progressBarHideDelay = original }()

	originalAutoHide := autoHideBarsEnabled
	autoHideBarsEnabled = true
	defer func() { autoHideBarsEnabled = originalAutoHide }()

	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithBackground(win, worker, engine, yacreader.Comic{}, testPage(), true, nil)
	win.SetContent(v.CanvasObject())

	if v.backButton.bg.FillColor != color.White {
		t.Errorf("backButton.bg.FillColor = %v immediately after construction, want white (menus start hidden, matching the white page background)", v.backButton.bg.FillColor)
	}

	v.showBars()
	drainOne(t, pending) // the auto-hide timer fires and hides both bars
```

(The rest of the function -- the two assertions after `drainOne` -- is unchanged; they
already expected `color.White`/`Visible()==true`.)

- [ ] **Step 2: Run the modified/deleted tests to confirm the expected failures**

Run: `.\test.ps1 ./internal/reader/... -run 'TestView_KeyF_TogglesFullScreen|TestView_TopBar_OverlaysWithoutShrinkingPageImage|TestView_Bars_AutoHideAfterDelay|TestView_BackButton_TracksBarVisibility' -v`
Expected: FAIL — `autoHideBarsEnabled` undefined (doesn't exist in `view.go` yet), plus
`TestView_BackButton_TracksBarVisibility_AcrossShowAndAutoHide`'s first assertion would
fail on the old code even if it compiled (still expects the old always-visible default).
This confirms the tests correctly target the not-yet-written Task 2 code — not a mistake
in Step 1's edits.

- [ ] **Step 3: Add the new tests to the end of `view_test.go`**

Append after `TestView_TwoPageMode_SeedsDropdownAndInvokesCallback` (the file's last
function):

```go

// TestView_MenusStartHidden confirms the reader opens with topBar,
// progressBar, and the page overlay all hidden -- Enter/Return or a
// center-zone tap is the only way to bring them up, from the very first
// frame (see newView's v.hideBars() call).
func TestView_MenusStartHidden(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	if v.topBar.Visible() {
		t.Error("topBar.Visible() = true immediately after newView, want false")
	}
	if v.progressBar.Visible() {
		t.Error("progressBar.Visible() = true immediately after newView, want false")
	}
	if v.pageArea.dismissOverlay.Visible() {
		t.Error("pageArea.dismissOverlay.Visible() = true immediately after newView, want false")
	}
}

// TestView_KeyEnter_TogglesBars covers the Enter/Return binding that
// replaces the old KeyUp show trigger: shows the menus (plus the
// dismiss overlay) if hidden, hides them again if already shown.
func TestView_KeyEnter_TogglesBars(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()

	handler(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if !v.topBar.Visible() || !v.progressBar.Visible() || !v.pageArea.dismissOverlay.Visible() {
		t.Fatal("bars/overlay not all shown after KeyReturn while hidden")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if v.topBar.Visible() || v.progressBar.Visible() || v.pageArea.dismissOverlay.Visible() {
		t.Error("bars/overlay not all hidden after a second KeyReturn (toggle)")
	}
}

// TestView_TapCenterZone_WhileHidden_ShowsBars mirrors
// TestView_KeyEnter_TogglesBars for the tap trigger.
func TestView_TapCenterZone_WhileHidden_ShowsBars(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageAreaTapped(tapZoneCenter)

	if !v.topBar.Visible() || !v.progressBar.Visible() {
		t.Error("bars not shown after a center-zone tap while hidden")
	}
	if engine.current != 0 {
		t.Errorf("engine.current = %d after a center-zone tap, want unchanged 0 (no page turn)", engine.current)
	}
}

// TestView_TapLeftAndRightZone_WhileHidden_TurnsPage confirms the
// left/right thirds still navigate pages when the menus are hidden --
// pageArea's click zones shrank from halves to thirds, but this
// behavior itself is unchanged.
func TestView_TapLeftAndRightZone_WhileHidden_TurnsPage(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.pageAreaTapped(tapZoneRight)
	drainOne(t, pending)
	if engine.current != 2 {
		t.Fatalf("engine.current = %d after right-zone tap, want 2 (next page)", engine.current)
	}

	v.pageAreaTapped(tapZoneLeft)
	drainOne(t, pending)
	if engine.current != 1 {
		t.Fatalf("engine.current = %d after left-zone tap, want 1 (prev page)", engine.current)
	}
}

// TestView_TapAnyZone_WhileShown_HidesBarsWithoutPageTurn confirms that
// once the menus are up, a tap anywhere on the page area just dismisses
// them -- no page turn on that same click, regardless of which zone was
// tapped.
func TestView_TapAnyZone_WhileShown_HidesBarsWithoutPageTurn(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() {})
	win.SetContent(v.CanvasObject())

	v.showBars()
	v.pageAreaTapped(tapZoneRight)

	if v.topBar.Visible() || v.progressBar.Visible() {
		t.Error("bars still shown after a tap while shown, want hidden")
	}
	if engine.current != 1 {
		t.Errorf("engine.current = %d after a right-zone tap while shown, want unchanged 1 (no page turn)", engine.current)
	}
}

// TestView_KeyEscape_MenusShownAndFullscreen_Precedence covers the
// resolved precedence: menus shown takes priority over fullscreen, which
// takes priority over back -- one Escape resolves one concern at a time.
func TestView_KeyEscape_MenusShownAndFullscreen_Precedence(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	backCalled := false
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, yacreader.Comic{}, testPage(), func() { backCalled = true })
	win.SetContent(v.CanvasObject())

	handler := win.Canvas().OnTypedKey()
	handler(&fyne.KeyEvent{Name: fyne.KeyF})
	if !win.FullScreen() {
		t.Fatal("setup: FullScreen() = false after F, want true")
	}
	v.showBars()

	handler(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if v.topBar.Visible() {
		t.Error("topBar.Visible() = true after first Escape, want false (hides menus first)")
	}
	if !win.FullScreen() {
		t.Error("FullScreen() = false after first Escape, want still true (menus took priority)")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if win.FullScreen() {
		t.Error("FullScreen() = true after second Escape, want false (exits fullscreen)")
	}
	if backCalled {
		t.Error("onBack called after second Escape, want not yet (fullscreen took priority over back)")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyEscape})
	// v.back() dispatches its onBack call asynchronously via the worker
	// (see View.back) -- drainOne runs that dispatched closure, same as
	// every other test here that exercises a path through the worker
	// (e.g. TestView_KeyBindings_NavigateAndBack's own KeyEscape case).
	// Without this, backCalled can never become true and the assertion
	// below fails every run.
	drainOne(t, pending)
	if !backCalled {
		t.Error("onBack not called after third Escape, want true (back to Library)")
	}
}
```

- [ ] **Step 4: Rewrite `view.go`**

Replace the package doc comment (lines 1-13):

```go
// Package reader implements the Fyne UI's comic-reading screen: a
// full-window page image with left/right click zones, arrow-key/spacebar
// navigation (plus Home/End to jump straight to the first/last page), a
// top overlay bar (comic title, settings cog) and a bottom overlay
// progress bar (current page, a draggable slider, total pages) that both
// fade in together when Up is pressed and auto-hide together after
// progressBarHideDelay, independent of fullscreen/windowed mode. An
// always-visible back button floats above both, in its own layer outside
// that fade cycle, so there's always a way back to the Library view (see
// backbutton.go). The settings cog opens the Reading Settings dialog
// (readingsettings.go) for the "Background color" (white/black)
// preference applied to the page area's letterbox background.
```

with:

```go
// Package reader implements the Fyne UI's comic-reading screen: a
// full-window page image with three tap zones (left/center/right --
// previous page, show the menus, next page -- while the menus are
// hidden; any zone just dismisses them while shown), arrow-key/spacebar
// navigation (plus Home/End to jump straight to the first/last page,
// unaffected by menu visibility), a top overlay bar (comic title,
// pages-per-screen dropdown, settings cog) and a bottom overlay progress
// bar (current page, a draggable slider, total pages) that show together
// on Enter/Return or a center-zone tap and hide together on Escape or
// any tap while shown, with a semi-transparent overlay over the page art
// while shown to make that clear. Auto-hide-after-a-delay exists but is
// currently paused (see autoHideBarsEnabled), independent of
// fullscreen/windowed mode either way. An always-visible back button
// floats above both, in its own layer outside that show/hide cycle, so
// there's always a way back to the Library view (see backbutton.go).
// The settings cog opens the Reading Settings dialog (readingsettings.go)
// for the "Background color" (white/black) preference applied to the
// page area's letterbox background.
```

Update `progressBarHideDelay`'s doc comment (stale "after Up was last pressed") and add
`autoHideBarsEnabled` right after it:

```go
// progressBarHideDelay is how long the top bar and progress bar stay
// visible after Up was last pressed before they auto-hide together. A
// var, not a const, so tests can shrink it instead of actually waiting 3
// real seconds. Applies regardless of fullscreen or windowed mode.
var progressBarHideDelay = 3 * time.Second
```

becomes:

```go
// progressBarHideDelay is how long the top bar and progress bar stay
// visible before they'd auto-hide together, when autoHideBarsEnabled is
// true (currently paused by default -- see autoHideBarsEnabled below). A
// var, not a const, so tests can shrink it instead of actually waiting 3
// real seconds. Applies regardless of fullscreen or windowed mode.
var progressBarHideDelay = 3 * time.Second

// autoHideBarsEnabled gates whether resetBarsHideTimer actually
// schedules the auto-hide countdown -- paused (not deleted) per explicit
// request, in favor of the show/hide-on-Enter/Escape/tap model. Flip
// back to true (a likely future Reading Settings toggle) to re-enable
// the old auto-hide-after-progressBarHideDelay behavior; no other code
// needs to change to do that.
var autoHideBarsEnabled = false
```

Change the `pageArea` construction call and its surrounding comment:

```go
	v.pageArea = newPageArea(v.pageImage, backgroundColor(backgroundWhite), v.prevPage, v.nextPage)

	// pageArea is the sole layer that determines the window's content
	// size: both fading bars float over it as a single Border with no
	// center object (top=topBar, bottom=progressBar) stacked on top, so
	// showing/hiding either bar -- via Up-press/auto-hide or fullscreen --
	// never resizes the image (last in a Stack renders/hit-tests on top --
```

becomes:

```go
	v.pageArea = newPageArea(v.pageImage, backgroundColor(backgroundWhite), v.pageAreaTapped)

	// pageArea is the sole layer that determines the window's content
	// size: both fading bars float over it as a single Border with no
	// center object (top=topBar, bottom=progressBar) stacked on top, so
	// showing/hiding either bar -- via the show/hide interaction or
	// fullscreen -- never resizes the image (last in a Stack renders/hit-tests on top --
```

Change `newView`'s final lines:

```go
	v.showPage(firstPage)
	v.resetBarsHideTimer()
	return v
```

becomes:

```go
	v.showPage(firstPage)
	v.hideBars()
	return v
```

Change `typedKey`:

```go
func (v *View) typedKey(e *fyne.KeyEvent) {
	switch e.Name {
	case fyne.KeyRight, fyne.KeySpace:
		v.nextPage()
	case fyne.KeyLeft:
		v.prevPage()
	case fyne.KeyHome:
		v.seekPage(0)
	case fyne.KeyEnd:
		v.seekPage(v.state.PageCount() - 1)
	case fyne.KeyUp:
		v.showBars()
	case fyne.KeyF:
		v.toggleFullScreen()
	case fyne.KeyEscape:
		if v.win.FullScreen() {
			v.exitFullScreen()
		} else {
			v.back()
		}
	}
}
```

becomes:

```go
func (v *View) typedKey(e *fyne.KeyEvent) {
	switch e.Name {
	case fyne.KeyRight, fyne.KeySpace:
		v.nextPage()
	case fyne.KeyLeft:
		v.prevPage()
	case fyne.KeyHome:
		v.seekPage(0)
	case fyne.KeyEnd:
		v.seekPage(v.state.PageCount() - 1)
	case fyne.KeyReturn, fyne.KeyEnter:
		v.toggleBars()
	case fyne.KeyF:
		v.toggleFullScreen()
	case fyne.KeyEscape:
		switch {
		case v.topBar.Visible():
			v.hideBars()
		case v.win.FullScreen():
			v.exitFullScreen()
		default:
			v.back()
		}
	}
}
```

Change `toggleFullScreen`'s doc comment:

```go
// toggleFullScreen/exitFullScreen are local window state only (no Engine
// call, no worker round trip needed). Neither touches topBar/progressBar
// visibility -- both bars are governed solely by the shared Up-press/
// auto-hide timer (see showBars/resetBarsHideTimer), the same in
// fullscreen or windowed mode.
```

becomes:

```go
// toggleFullScreen/exitFullScreen are local window state only (no Engine
// call, no worker round trip needed). Neither touches topBar/progressBar
// visibility -- both bars are governed solely by the show/hide
// interaction (Enter/Return, a center-zone tap, Escape, or any tap while
// shown -- see showBars/hideBars/toggleBars/pageAreaTapped), the same in
// fullscreen or windowed mode.
```

Replace `showBars` and `resetBarsHideTimer` (and everything between/after them up to
`openReadingSettings`) with the expanded set of five functions:

```go
// showBars shows both the top bar and the progress bar (plus the page
// area's semi-transparent dismiss overlay) and restarts the shared
// auto-hide countdown -- a
// no-op in practice while autoHideBarsEnabled is false (see
// resetBarsHideTimer). Called from typedKey's KeyReturn/KeyEnter case
// (via toggleBars) and pageAreaTapped's center-zone tap, both of which
// Fyne already dispatches on the UI goroutine, so no v.dispatch needed
// here -- only resetBarsHideTimer's own delayed callback (fired on its
// own goroutine by time.AfterFunc) needs that.
func (v *View) showBars() {
	v.topBar.Show()
	v.progressBar.Show()
	v.pageArea.SetOverlayVisible(true)
	// container.NewBorder's layout skips resizing top/bottom children
	// while they're Hidden, so if the window was resized (e.g. an F
	// fullscreen toggle) while topBar/progressBar were hidden, they're
	// still carrying whatever width they had before that resize.
	// Refresh forces barsLayer to recompute their size for the window's
	// current dimensions -- Resize() alone would no-op here since
	// barsLayer's own size didn't just change, only its children's
	// Hidden state did.
	v.barsLayer.Refresh()
	v.backButton.SetBarVisible(true)
	v.resetBarsHideTimer()
}

// hideBars hides both bars and the dismiss overlay together, and stops
// any pending auto-hide timer. Called by toggleBars, pageAreaTapped (any
// zone, while shown), typedKey's KeyEscape case (menus-shown branch),
// resetBarsHideTimer's own delayed callback (only reachable while
// autoHideBarsEnabled), and once from newView to establish the reader's
// initial hidden-menus state.
func (v *View) hideBars() {
	v.topBar.Hide()
	v.progressBar.Hide()
	v.pageArea.SetOverlayVisible(false)
	v.backButton.SetBarVisible(false)
	if v.barsHideTimer != nil {
		v.barsHideTimer.Stop()
	}
}

// toggleBars shows the menus if hidden, hides them if shown --
// typedKey's KeyReturn/KeyEnter binding.
func (v *View) toggleBars() {
	if v.topBar.Visible() {
		v.hideBars()
	} else {
		v.showBars()
	}
}

// resetBarsHideTimer is a no-op while autoHideBarsEnabled is false --
// auto-hide is paused (per explicit request) rather than deleted, so
// flipping that one flag back to true is all a future "auto-hide"
// Reading Settings option would need to re-enable the countdown below.
func (v *View) resetBarsHideTimer() {
	if v.barsHideTimer != nil {
		v.barsHideTimer.Stop()
	}
	if !autoHideBarsEnabled {
		return
	}
	v.barsHideTimer = time.AfterFunc(progressBarHideDelay, func() {
		v.dispatch(func() {
			v.hideBars()
		})
	})
}

// pageAreaTapped interprets a pageArea tap according to whether the
// menus are currently shown: any zone dismisses them if shown (no page
// turn on that click); otherwise left/right zones turn pages and the
// center zone shows them, mirroring typedKey's KeyReturn/KeyEnter
// binding. pageArea itself has no notion of menu visibility -- this is
// the one place that state-dependent decision is made (see pagearea.go).
func (v *View) pageAreaTapped(zone tapZone) {
	if v.topBar.Visible() {
		v.hideBars()
		return
	}
	switch zone {
	case tapZoneLeft:
		v.prevPage()
	case tapZoneCenter:
		v.showBars()
	case tapZoneRight:
		v.nextPage()
	}
}
```

- [ ] **Step 5: Update `topbar.go`'s doc comment**

Replace:

```go
// topBar is the Reader's top-of-screen overlay: a fixed black bar with
// the comic title, a pages-per-screen dropdown, and a settings cog on
// the right (opens the Reading Settings dialog -- see readingsettings.go).
// Like progressBar, it fades in when Up is pressed and auto-hides after
// progressBarHideDelay (see View.showBars), and floats over the page
// image rather than sharing layout space with it, so its own show/hide
// never resizes the image.
```

with:

```go
// topBar is the Reader's top-of-screen overlay: a fixed black bar with
// the comic title, a pages-per-screen dropdown, and a settings cog on
// the right (opens the Reading Settings dialog -- see readingsettings.go).
// Like progressBar, it shows together with a semi-transparent page
// overlay on Enter/Return or a center-zone tap, and hides on Escape or
// any tap while shown (see View.showBars/hideBars) -- auto-hide after a
// delay exists but is currently paused (see view.go's
// autoHideBarsEnabled) -- and floats over the page image rather than
// sharing layout space with it, so its own show/hide never resizes the
// image.
```

- [ ] **Step 6: Update `backbutton.go`'s two doc comments**

Replace:

```go
// backButton is the Reader's always-visible back-navigation control.
// Unlike topBar/progressBar it never fades on the Up-press auto-hide
// timer (see View.showBars/resetBarsHideTimer) -- it lives in its own
// overlay layer, always on top, so there's always a way back to the
// Library view. Its background is a raw canvas.Rectangle rather than
```

with:

```go
// backButton is the Reader's always-visible back-navigation control.
// Unlike topBar/progressBar it never hides along with the show/hide
// interaction (see View.showBars/hideBars) -- it lives in its own
// overlay layer, always on top, so there's always a way back to the
// Library view. Its background is a raw canvas.Rectangle rather than
```

Replace:

```go
// newBackButton builds a backButton starting in the "bar visible" color
// scheme (black background, white icon) -- matching topBar/progressBar,
// which also both start visible when a Reader view opens (see
// View.newView). pageWhite seeds the color scheme used once the bar
// auto-hides.
```

with:

```go
// newBackButton builds a backButton starting in the "bar visible" color
// scheme (black background, white icon) as its own hardcoded default --
// View.newView immediately corrects this to the page-blended scheme via
// SetBarVisible(false) as part of establishing the reader's initial
// hidden-menus state (see hideBars), since topBar/progressBar now both
// start hidden, not visible, when a Reader view opens. pageWhite seeds
// the color scheme used whenever the bars are hidden.
```

Three more spots in the same file still say "auto-hide" as if it's the only way the bars
ever change state. Replace:

```go
// Its color scheme adapts to whatever it's currently sitting on top of:
// while topBar's black bar is showing, the button matches it (black
// background, white icon) via SetBarVisible; once the bar auto-hides,
// the button instead blends into the page area's current letterbox
```

with:

```go
// Its color scheme adapts to whatever it's currently sitting on top of:
// while topBar's black bar is showing, the button matches it (black
// background, white icon) via SetBarVisible; once the bar hides,
// the button instead blends into the page area's current letterbox
```

Replace:

```go
// SetBarVisible updates the button's color scheme for whether topBar's
// black bar is currently showing -- called from View.showBars and its
// auto-hide timer callback, so it always tracks topBar's own visibility.
```

with:

```go
// SetBarVisible updates the button's color scheme for whether topBar's
// black bar is currently showing -- called from View.showBars/hideBars
// (hideBars covers every hide path, including the still-present but
// currently-paused auto-hide timer), so it always tracks topBar's own
// visibility.
```

Replace:

```go
// SetPageBackgroundWhite mirrors the Reading Settings "Background
// color" toggle (see View.setBackgroundWhite). Only affects the
// button's own color scheme once the bar has auto-hidden.
```

with:

```go
// SetPageBackgroundWhite mirrors the Reading Settings "Background
// color" toggle (see View.setBackgroundWhite). Only affects the
// button's own color scheme once the bars are hidden.
```

- [ ] **Step 7: Run the full reader package test suite**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS, every test -- including all of Task 1's, all of this task's new/modified
tests, and every untouched pre-existing test (`TestView_KeyBindings_NavigateAndBack`,
`TestView_Escape_WhileFullScreen_ExitsFullScreenNotBack`,
`TestView_ShowBars_ResizesToCurrentWindowSize_AfterHiddenDuringResize`, the
`TestView_TwoPageMode_*`/dropdown tests, etc. -- none of these need edits; verify they
still pass rather than assuming it).

- [ ] **Step 8: `go vet`, `gofmt`, and a full repo build**

```powershell
.\verify.ps1
```

Expected: `go build ./...`, `go vet ./...`, `gofmt -l .` (no output), and `go test ./...`
all succeed across the whole repo, not just `internal/reader`.

- [ ] **Step 9: Commit**

```bash
git add internal/reader/view.go internal/reader/view_test.go internal/reader/topbar.go internal/reader/backbutton.go
git commit -m "Replace Up/auto-hide reader menus with Enter/center-tap show, Escape/tap-to-dismiss"
```

---

### Task 3: Full verification and manual smoke test

**Files:** none (verification only)

- [ ] **Step 1: Confirm `verify.ps1` is clean** (already run at the end of Task 2, but
  re-run here as the final gate in case anything changed since):

```powershell
.\verify.ps1
```

- [ ] **Step 2: Build and run the GUI app for a manual smoke test**

```powershell
.\build-gui.ps1
.\bin\longbox-reader.exe
```

Open a comic and confirm, in order:
- The menus (top bar, progress bar) are **not visible** the instant the comic opens.
- Tapping the exact center third of the page shows them, along with a visibly darker
  (~40%) overlay across the whole page image.
- Tapping anywhere else on the page (left third, center third, or right third) while
  they're shown hides them again and clears the overlay -- confirm no page turn happened
  on that click (the page-count label, if you glimpse it before it hides, or the visible
  page art itself, shouldn't have changed).
- With menus hidden, tapping the left third turns to the previous page and the right
  third to the next page, same as before.
- Pressing Enter/Return shows the menus; pressing Enter/Return again hides them (toggle).
- Press `F` for fullscreen, then Enter to show the menus, then Escape: confirm the *first*
  Escape only hides the menus (fullscreen stays on) -- then a *second* Escape exits
  fullscreen -- then a *third* returns to the Library.
- Confirm the reader is **not** auto-hiding the menus after a few seconds of leaving them
  open (auto-hide is paused) -- they should stay up until you explicitly dismiss them.
- Confirm the pages-per-screen dropdown (from the earlier feature) still opens/works
  normally when the menus are shown, and that closing its option list doesn't leave
  keyboard shortcuts (arrow-key page turns, Escape) unresponsive afterward.

- [ ] **Step 3: Report results**

No commit for this task (verification only). If anything in Step 2 doesn't match, fix it
in the relevant file from Task 1/2 and re-run Steps 1-2 before considering the plan
complete.
