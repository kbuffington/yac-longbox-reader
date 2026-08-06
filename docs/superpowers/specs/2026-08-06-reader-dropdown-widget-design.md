# Reader Dropdown Widget — Design

## Goal

Add a hand-rolled dropdown control to `internal/reader`, matching the visual language of
the package's existing custom widgets (`toggleSwitch`, `backButton`, `settingsButton`):
literal colors, hover-outline-only feedback, no Fyne theme chrome. `widget.Select`
(Fyne's built-in) renders as a theme-colored bordered box and doesn't fit topBar's fixed
black background or this app's flat-button look, hence the custom build.

First (and for now only) use: a "1 page" / "2 pages" selector in the reader's top bar,
just to the left of the settings cog. **Selecting an option only updates the button label
and persists the preference to config — it does not yet change how pages are rendered.**
Two-page-spread layout is called out as explicit future work in
`docs/superpowers/specs/2026-08-03-fyne-ui-design.md` ("Future extensibility"); this task
is scoped to the control and its persisted preference only.

## Widget: `internal/reader/dropdown.go`

```go
type dropdown struct {
    widget.DisableableWidget
    Options   []string
    Selected  int
    OnChanged func(index int)
    // bg, showCaret set at construction, not exported for mutation
}

func newDropdown(options []string, selected int, bg color.Color, showCaret bool, onChanged func(index int)) *dropdown
```

- `bg` is a real constructor parameter (not hardcoded) since it's the one thing the
  caller explicitly asked to be able to specify. Text and caret color stay literal white
  regardless of `bg` — correct for the one real caller (topBar's black background); not
  parameterized further since there's no second caller to justify it (YAGNI).
- **No rounded corners** on the button or the open list's box — square corners
  throughout, per explicit feedback during design (overriding the general
  `CornerRadius: 6` pattern used by `backButton`/`settingsButton` elsewhere in this
  package).
- **Button**: `bg`-filled rect + literal-white label text showing `Options[Selected]` +
  optional caret (`showCaret`). Width is fixed at construction time to fit the *widest*
  string in `Options` (plus padding/caret), so the button's `MinSize` never changes as
  `Selected` changes — otherwise switching "1 page" → "2 pages" would visibly shove the
  settings cog sideways in topBar's `container.NewBorder` layout.
- **Caret**: `theme.MenuDropDownIcon()` (closed) / `theme.MenuDropUpIcon()` (open) — real
  Fyne glyphs, pre-recolored to literal white via `canvas.RecolorSVG` at construction
  (two static resources, like `backArrowIcons()`), swapped based on open state — not a
  rotation transform on a single icon.
- **Hover**: white 1px outline on the button when the mouse is over it, no fill tint —
  same feedback language as `settingsButton`.
- **Text rendering**: button label and option-row labels use `canvas.Text` with a literal
  `color.White`, not `widget.Label` — keeps the widget's colors independent of theme
  lookups/overrides (topBar's `overlayBarColors` theme override only needs to keep
  covering `titleLabel`, a real `widget.Label`).

### Open list

- A `widget.PopUp` positioned directly below the button, left-aligned, built via
  `widget.NewPopUp(content, canvas)` / `ShowAtPosition`. Used *only* for its overlay
  plumbing (z-order above the rest of the UI, tap-outside-to-dismiss via Fyne's built-in
  non-modal `PopUp` behavior) — not for its own default appearance.
- `content` is our own opaque box: literal-black background rect with a white 1px border,
  square corners, containing one row per option (small hand-rolled `dropdownRow` widgets:
  bg rect + `canvas.Text`, own `Tapped`/`MouseIn`/`MouseOut`). Because `content` fully
  covers `PopUp`'s own background rect at the same size, Fyne's default theme-colored
  panel never shows through — only a faint native drop-shadow shows around the edges,
  which reads as normal "floating panel" affordance and needs no suppression.
- **Row highlight**: "subtle fill" (per visual review) for the persistently-selected row.
  The row currently under the mouse cursor *or* keyboard highlight gets its own hover
  fill, visually distinct from the selected-row fill, so a user can tell "what's selected"
  apart from "what I'm about to pick." When a row is both selected and hovered/highlighted
  at once (true at open time, since `highlighted` starts equal to `Selected`), the hover
  fill takes precedence — it's the more immediate, transient signal — rather than
  stacking both fills.

### Keyboard focus contract

Fyne's key routing is **exclusive**: when any widget holds keyboard focus, *all* typed-key
events go to that widget's `TypedKey` only — confirmed directly in Fyne v2.8.0's glfw
driver (`internal/driver/glfw/window.go`):

```go
if focused != nil {
    focused.TypedKey(keyEvent)
} else if w.canvas.onTypedKey != nil {
    w.canvas.onTypedKey(keyEvent)
}
```

There is no fallthrough. `internal/reader/view.go`'s `typedKey` (arrow-key page turns, `F`
fullscreen, `Escape` back/exit-fullscreen, `Up` show bars) is wired via
`Canvas.SetOnTypedKey` — the `else` branch above. If the dropdown becomes focused and
stays focused, those global shortcuts silently stop working, with no visible symptom
beyond "the app stopped responding to arrow keys."

Also confirmed: focus-on-tap is **not** automatic in Fyne — a widget must explicitly call
`Canvas.Focus(self)` from its own `Tapped` (verified by reading `widget.Select.Tapped`,
which calls the unexported `focusIfNotMobile` helper itself). `toggleSwitch`'s existing
`FocusGained`/`FocusLost` hooks are today only reachable via Tab-key focus traversal, not
mouse tap, since `toggleSwitch.Tapped` never calls `Focus`.

**Invariant this widget must hold: it is only ever focused while its option list is open
on screen.**

- `Tapped` (mouse) and the keyboard-open path both explicitly call `Canvas.Focus(d)`
  before opening the list.
- Opening sets `highlighted = Selected` (the keyboard-navigated index, separate from
  `Selected` until committed) and shows the popup.
- While open: `Up`/`Down` move `highlighted` (clamped to `[0, len(Options))`); `Enter`/
  `Space` commits `highlighted` into `Selected` (firing `OnChanged` only if it actually
  changed) and closes; `Escape` closes without touching `Selected`.
- Closing (any path) always ends with the popup hidden **and** the widget explicitly
  unfocused (`Canvas.Unfocus()`), so global shortcuts resume the instant the list closes,
  not just whenever the next unrelated click happens to steal focus.
- `FocusLost` independently performs the same "hide popup if open, clear open state"
  cleanup. This covers every path that removes focus for a reason other than this
  widget's own code choosing to close — outside-tap-to-dismiss, or the user clicking the
  page area to turn a page while the list happens to be open — with no special-casing per
  path.
- Row `Tapped` (selecting an option) and `FocusLost`'s cleanup are written to be
  independently idempotent and order-safe: whichever fires first, the other's redundant
  `Hide()`/`Refresh()` calls are no-ops, and the final state (selection committed, popup
  hidden, widget unfocused) is the same either way. Neither path assumes it runs before
  or after the other.

Closed-state keyboard entry point (widget focused, list not open): `Space`/`Enter`/`Down`
opens the list.

## Integration

Mirrors the existing `ReaderBackgroundWhite` / Reading Settings background-color toggle
plumbing exactly — same shape, one more field/param at each layer:

- **`internal/config/config.go`**: add `ReaderTwoPageMode bool` (`json:"readerTwoPageMode,omitempty"`).
  Zero value `false` = 1 page, so "default to single-page" falls out of Go's zero value
  the same way `ReaderBackgroundWhite`'s doc comment describes for background color.
  Extend `Config`'s existing per-field doc comment (which currently narrates each field's
  zero-value reasoning individually, including `ReaderBackgroundWhite`'s) with the same
  treatment for this field, rather than leaving it undocumented there.
- **`internal/reader/topbar.go`**: `topBar` gains a `pagesDropdown *dropdown` field.
  `newTopBar` gains `twoPageMode bool, onPagesChanged func(twoPage bool)` params, builds
  `newDropdown([]string{"1 page", "2 pages"}, initialIndex, color.Black, true, func(i int) { onPagesChanged(i == 1) })`,
  and the bar's right side changes from `t.settingsBtn` alone to
  `container.NewHBox(t.pagesDropdown, t.settingsBtn)` — dropdown immediately left of the
  cog.
- **`internal/reader/view.go`**: `View` gains `twoPageMode bool` and
  `onPagesPerScreenChanged func(bool)` fields; `New`/`newView` gain matching params
  (appended after the existing `backgroundWhite`/`onBackgroundColorChanged` params). A new
  `setTwoPageMode(twoPage bool)` mirrors `setBackgroundWhite`'s shape but **only** updates
  `v.twoPageMode` and invokes the callback — it does not touch `pageArea` or any
  rendering path, since two-page layout isn't implemented. The dropdown already updates
  its own button label internally when tapped; `View` doesn't push anything back to it.
  `newView`'s `newTopBar(...)` call passes `v.setTwoPageMode` as the new `onPagesChanged`
  argument, the same way it already passes `v.openReadingSettings` as `onSettings`.
- **`cmd/longbox-reader/main.go`**: the `reader.New(...)` call gains
  `a.cfg.ReaderTwoPageMode` and a new `a.onReaderPagesPerScreenChanged` method — a direct
  copy of `onReaderBackgroundColorChanged`'s shape, persisting via `config.Save`.

## Testing

New `internal/reader/dropdown_test.go`, following this package's existing style
(`toggle_test.go`/`topbar_test.go`: `test.NewApp()`, `test.Tap`, direct field/state
assertions — no golden-image rendering tests exist anywhere in this codebase):

- Initial state: button label matches `Options[Selected]`.
- Tap opens the list; tapping an option row updates `Selected`, fires `OnChanged` exactly
  once with the new index, and closes the list.
- Selecting the already-selected option does not re-fire `OnChanged` (mirrors
  `toggleSwitch.SetToggled`'s same-value no-op).
- Keyboard: focused + `Enter` opens; `Down`/`Up` move the highlight without changing
  `Selected` yet; `Enter` commits the highlighted index (firing `OnChanged`); `Escape`
  closes without changing `Selected`.
- `FocusLost` while open closes the popup and resets caret/open state, without changing
  `Selected`.
- Button `MinSize` is identical whether `Selected` is index 0 or index 1 (fixed-width
  contract).

`topbar_test.go`'s two existing tests (`TestNewTopBar_SetsTitle`,
`TestTopBar_SettingsButton_InvokesOnSettings`) call `newTopBar(title, onSettings)` with
the current 2-arg signature — both need updating to the new 4-arg signature (adding
`twoPageMode`/`onPagesChanged`) alongside the new cases below, or the package won't
compile.

Plus:

- `topbar_test.go`: selecting a dropdown option invokes the wired `onPagesChanged`
  callback (mirrors the existing `TestTopBar_SettingsButton_InvokesOnSettings`).
- `view_test.go`: constructing a `View` with `twoPageMode: true` seeds the dropdown to
  index 1; selecting a different option invokes `onPagesPerScreenChanged`.
- `config_test.go`: round-trip save/load case for `ReaderTwoPageMode`, matching the
  existing `ReaderBackgroundWhite` case.

## Non-goals

- Actually laying out two pages side by side, or any prefetch/lookahead adjustment for
  it — tracked separately as the Fyne UI design doc's existing "Two-page spread reading
  mode" future-extensibility item.
- Making `dropdown` generic enough for a second caller with different text/caret colors —
  no second caller exists yet.
