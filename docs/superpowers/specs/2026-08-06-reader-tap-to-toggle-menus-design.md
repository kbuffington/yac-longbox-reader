# Reader Tap-to-Toggle Menus — Design

## Goal

Replace the reader's current "menus appear on Up, auto-hide after 3s" model with an
explicit show/hide interaction: Enter/Return or tapping the center third of the page
shows the top bar + progress bar; Escape or tapping anywhere on the page while they're
shown hides them again. Auto-hide is paused (not removed) behind a flag. A semi-transparent
overlay appears over the page art while the menus are shown, so it's visually obvious that
a tap will now dismiss rather than turn a page.

This changes `internal/reader/view.go`'s interaction model and `internal/reader/pagearea.go`'s
click-zone geometry; it does not touch the Engine, `engine/comic.Session`, or anything
outside the Fyne UI layer.

## Interaction model

- **Show:** `KeyReturn`/`KeyEnter` (global key handler, `View.typedKey`), or tapping the
  center third of the page area (`pageArea`'s new middle zone).
- **Hide:** `KeyEscape` (when the menus are currently shown — see precedence below), or
  tapping *anywhere* on the page area while the menus are shown. Once shown, zone no
  longer matters for a tap's meaning — a tap on any of the three zones just dismisses,
  with no page turn on that same click. (Left/right taps only turn pages while the menus
  are hidden.)
- **Initial state:** the menus start **hidden** the instant `newView` builds a Reader
  screen for a newly-opened comic — not shown-then-auto-hidden, as today. This is the
  only way "Enter/center-tap is how you bring the menus up" stays true from the very
  first frame, now that auto-hide (which used to be what eventually got you to "hidden"
  in the first place) is paused.
- **Escape precedence** (menus shown takes priority over fullscreen, which takes priority
  over back — one concern resolved per keypress, never two at once):
  1. Menus shown → hide them, stop.
  2. Else, fullscreen → exit fullscreen, stop.
  3. Else → back to Library.
- **`KeyUp` is removed entirely** from `typedKey` — Enter/Return replaces it as the only
  keyboard show trigger.
- **Keyboard page-turn keys (`Right`/`Left`/`Space`/`Home`/`End`) are unchanged** and keep
  navigating normally regardless of whether the menus are currently shown — no
  suppression, unlike taps. A keypress is never ambiguous about intent the way a tap
  location is (there's no "keyboard equivalent" of tapping where a menu happens to be),
  so there's nothing for these keys to disambiguate.
- **Enter vs. the pages-per-screen dropdown:** no conflict. `View.typedKey` is wired via
  `Canvas.SetOnTypedKey`, which Fyne only invokes when **no** widget currently holds
  keyboard focus (confirmed in Fyne v2.8.0's glfw driver: `if focused != nil {
  focused.TypedKey(...) } else if onTypedKey != nil { onTypedKey(...) }` — no fallthrough).
  `dropdown` (see `docs/superpowers/specs/2026-08-06-reader-dropdown-widget-design.md`)
  only ever holds focus while its own option list is open, and releases it the instant
  the list closes (`closeAndUnfocus`). So Enter either goes to the dropdown (list open —
  commits the highlighted option) or to the global handler (list closed — toggles menus),
  never both, never ambiguously.

## Auto-hide: paused, not deleted

A new package-level `var autoHideBarsEnabled = false` in `view.go` gates the one place
`resetBarsHideTimer` actually schedules the countdown:

```go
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
```

`progressBarHideDelay`, `barsHideTimer`, and every other piece of the existing timer
machinery stay exactly as they are — flipping `autoHideBarsEnabled` back to `true` (a
likely future Reading Settings toggle) re-enables the old behavior with no other code
changes. `showBars` still unconditionally calls `resetBarsHideTimer()` at the end (now a
no-op in practice), preserving that call site so re-enabling doesn't require touching
`showBars` either.

The existing tests that exercise the timer actually *firing* (traced via their use of
`drainOne`, which blocks on a dispatched callback the timer's `AfterFunc` produces) —
`TestView_Bars_AutoHideAfterDelay` and `TestView_BackButton_TracksBarVisibility_AcrossShowAndAutoHide`
— explicitly flip `autoHideBarsEnabled = true` for their duration (save/restore, same
pattern already used for `progressBarHideDelay`), so the dormant mechanism stays under
test rather than silently bit-rotting while disabled by default everywhere else.
`TestView_ShowBars_ResizesToCurrentWindowSize_AfterHiddenDuringResize` does *not* need
the flag despite its name/topic overlap — it drives `topBar`/`progressBar`'s
Hidden state directly (`v.topBar.Hide()`/`v.progressBar.Hide()`) and asserts sizes
immediately after `v.showBars()`, with no `drainOne` or other wait on the timer at all.

## Click-zone architecture

`pageArea`'s constructor changes from two callbacks (`onLeft, onRight func()`) to one:
`onZoneTapped func(zone tapZone)`, where `tapZone` is a new small enum:

```go
type tapZone int

const (
	tapZoneLeft tapZone = iota
	tapZoneCenter
	tapZoneRight
)
```

`pageArea.Tapped` becomes a pure geometry sensor — three equal-width, full-height
columns, purely horizontal (same "full height, no vertical constraint" model the
existing left/right halves already use) — with **no awareness of whether the menus are
currently shown**:

```go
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

All state-dependent interpretation (does this tap turn a page or dismiss the menus?)
lives in a new `View.pageAreaTapped(zone tapZone)`, since `View` already owns the bars'
visible/hidden state via `v.topBar.Visible()` — no new bool field needed, and existing
tests already read that same field directly as the source of truth:

```go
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

Why not push the "hide on any tap" check down into `pageArea` itself? It would need to
duplicate `View`'s own visibility bookkeeping to know when to skip zone dispatch —
keeping the check in `View` (which already tracks this for the keyboard path) avoids a
second source of truth that could drift out of sync with the first.

`topBar`/`progressBar`/`backButton` already sit in their own overlay layers stacked
*above* `pageArea` in `View`'s `container.NewStack`, so Fyne's hit-testing already routes
a tap on an actual menu control to that control first — `pageArea.Tapped` firing at all
already means "this tap wasn't on a menu," with no extra filtering needed.

## Dismiss overlay

`pageArea` gains a third stacked layer, `dismissOverlay *canvas.Rectangle`, filled with
`color.NRGBA{A: 0x66}` (≈40% black — literal, not theme-derived, matching how
`progressBarRed`/`backgroundColor` are already literal fixed colors elsewhere in this
package) sitting on top of the page image. It starts hidden (`.Hide()`) and toggles via a
new `SetOverlayVisible(bool)` method:

```go
func (p *pageArea) SetOverlayVisible(visible bool) {
	if visible {
		p.dismissOverlay.Show()
	} else {
		p.dismissOverlay.Hide()
	}
}
```

Called from the same two places that show/hide the bars themselves:

```go
func (v *View) showBars() {
	v.topBar.Show()
	v.progressBar.Show()
	v.pageArea.SetOverlayVisible(true)
	v.barsLayer.Refresh()
	v.backButton.SetBarVisible(true)
	v.resetBarsHideTimer() // no-op while autoHideBarsEnabled is false
}

func (v *View) hideBars() {
	v.topBar.Hide()
	v.progressBar.Hide()
	v.pageArea.SetOverlayVisible(false)
	v.backButton.SetBarVisible(false)
	if v.barsHideTimer != nil {
		v.barsHideTimer.Stop()
	}
}
```

`typedKey`'s `KeyReturn`/`KeyEnter` case calls a new `toggleBars()` (shows if hidden,
hides if shown via the same `v.topBar.Visible()` check).

## Initial hidden state and `backButton`'s stale assumption

`newView` currently ends its setup with `v.resetBarsHideTimer()` (which used to just
start the auto-hide countdown, since the bars were already visible by Fyne's own
default). That call is replaced with `v.hideBars()` instead — a single call that puts
`topBar`, `progressBar`, `pageArea`'s overlay, and `backButton` all into their correct
hidden/page-blended states at once, reusing the exact same method the tap/Escape/toggle
paths already call, rather than duplicating pieces of it inline. (`hideBars`'s guarded
`if v.barsHideTimer != nil { v.barsHideTimer.Stop() }` is a harmless no-op at this point,
since the timer field is still its nil zero value.)

This also resolves `newBackButton`'s now-stale doc comment, which currently says it
"starts in the 'bar visible' color scheme... matching topBar/progressBar, which also
both start visible when a Reader view opens" — no longer true now that everything starts
hidden. Rather than changing `newBackButton`'s own hardcoded `barVisible: true`
constructor default (which would touch its existing tests/contract for no real benefit),
relying on `newView`'s `hideBars()` call to immediately correct it via
`SetBarVisible(false)` — one of the four things `hideBars` already does — means
`backbutton.go`'s *code* (the hardcoded `barVisible: true` constructor default and its
own tests) doesn't need to change at all. Its doc comment does still need a one-line
correction, since it currently states "topBar/progressBar... also both start visible
when a Reader view opens" as fact — now wrong.

## Files touched

- `internal/reader/pagearea.go` — `tapZone` type, constructor signature change,
  `Tapped`'s three-way split, `dismissOverlay`/`SetOverlayVisible`.
- `internal/reader/pagearea_test.go` — rewritten for the new zone-based callback and the
  new overlay visibility state.
- `internal/reader/view.go` — `autoHideBarsEnabled`, `resetBarsHideTimer`'s new guard,
  `showBars`/new `hideBars`/new `toggleBars`, new `pageAreaTapped`, `typedKey`'s
  `KeyReturn`/`KeyEnter`/`KeyEscape`/removed-`KeyUp` changes, `newView`'s `pageArea`
  construction call and its `v.resetBarsHideTimer()` → `v.hideBars()` swap at the end of
  setup, and doc-comment updates everywhere the old Up/auto-hide model is stated as
  unconditional fact: the package doc comment, `showBars`'s own doc comment, and
  `toggleFullScreen`'s doc comment (currently: "both bars are governed solely by the
  shared Up-press/auto-hide timer").
- `internal/reader/view_test.go` — new/updated tests (see Testing below);
  `TestView_Bars_AutoHideAfterDelay` and
  `TestView_BackButton_TracksBarVisibility_AcrossShowAndAutoHide` gain the
  `autoHideBarsEnabled = true` save/restore (both use `drainOne` to wait on the timer
  actually firing); `TestView_KeyUp_ShowsBothBars` is removed, superseded by the new
  `KeyReturn`/`KeyEnter` test below (there is no `KeyUp` binding left to test).
- `internal/reader/topbar.go`, `internal/reader/progressbar.go`,
  `internal/reader/backbutton.go` — doc-comment-only updates where they describe the old
  Up/auto-hide trigger or "starts visible" assumption (no code changes to any of the
  three).
- `TestView_KeyF_TogglesFullScreen`'s and
  `TestView_TopBar_OverlaysWithoutShrinkingPageImage`'s doc comments in `view_test.go`
  also go stale (the former names `TestView_KeyUp_ShowsBothBars`, which is deleted; both
  describe bars as governed by "the Up-press/auto-hide timer") — doc-comment-only,
  neither test's actual assertions change, since both drive `Hide()`/`Show()` directly
  rather than via `KeyUp`.

## Testing

Following this package's existing style (`test.NewApp()`/`test.NewTempWindow`, direct
field assertions, no golden-image tests):

- `pagearea_test.go`: tapping each of the three zones while "hidden" (zone dispatch)
  invokes the right callback with the right `tapZone`; `SetOverlayVisible` toggles the
  overlay rectangle's `Visible()` state.
- `view_test.go`:
  - Menus start hidden immediately after `newView` (both `topBar.Visible()` and
    `progressBar.Visible()` are false, no need to wait for any timer).
  - `KeyReturn`/`KeyEnter` while hidden shows the menus and the page overlay; pressing
    again hides them (toggle).
  - Tapping the center zone while hidden shows the menus; tapping any zone (left/center/
    right) while shown hides them without triggering a page turn — a fake-engine call
    count assertion (`engine.current` unchanged) after a left/right-zone tap while shown
    is the concrete regression check for "no page turn on that click."
  - Tapping left/right zones while hidden still turns pages (regression coverage for the
    existing left/right nav, now zone-based instead of half-based).
  - `KeyEscape` precedence: menus shown + fullscreen → first Escape hides menus only
    (fullscreen stays on, `onBack` not called); second Escape then exits fullscreen;
    third goes back — three sequential assertions in one test, mirroring the existing
    `TestView_Escape_WhileFullScreen_ExitsFullScreenNotBack`'s structure.
  - With `autoHideBarsEnabled = true` (save/restore) added, `TestView_Bars_AutoHideAfterDelay`
    still confirms the dormant timer mechanism auto-hides after `progressBarHideDelay`
    when explicitly re-enabled — one added save/restore line, otherwise unchanged.
  - `TestView_BackButton_TracksBarVisibility_AcrossShowAndAutoHide` needs the same
    `autoHideBarsEnabled = true` save/restore *and* a second fix: its first assertion
    (`v.backButton.bg.FillColor != color.Black`, checked immediately after construction,
    before `v.showBars()` is ever called) currently asserts the *old* "bars start
    visible" default. Under the new design, `newView` ends with `v.hideBars()`, which
    calls `v.backButton.SetBarVisible(false)` before construction even returns — with
    this test's `backgroundWhite=true`, that assertion must change from expecting
    `color.Black` to expecting `color.White` (page-blended, matching the now-hidden
    initial state). The rest of the test (`v.showBars()` → `drainOne` → asserting
    `color.White` once the auto-hide timer fires and hides the bars again) is unchanged —
    that assertion already expected `White` under the old code too.
  - `backButton` starts in the page-blended (not bar-visible) color scheme immediately
    after `newView`, given menus now start hidden — this is the same fact the previous
    bullet's fixed assertion now checks; called out here as its own general behavior,
    not just as a fix to that one pre-existing test.

## Non-goals

- Exposing `autoHideBarsEnabled` as a user-facing Reading Settings toggle — flagged by
  the requester as a likely future addition, not part of this change. The flag exists
  purely so the mechanism isn't deleted, not so it's reachable from the UI yet.
- Any change to the pages-per-screen dropdown itself (`dropdown.go`) — only referenced
  here to establish that its focus contract doesn't conflict with the new Enter binding.
