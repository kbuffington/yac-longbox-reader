# Dialog Shell — Design

## Goal

Give this app's modal dialogs a larger, clearly-separated title and a bottom-right button row instead
of Fyne's built-in `dialog.CustomDialog` chrome, which bakes in a fixed-size title and always-centered
buttons with no supported way to override either through its public API (confirmed by reading
`fyne.io/fyne/v2/dialog`'s `base.go`/`custom.go`: the title is a hardcoded
`widget.NewLabelWithStyle(...)`, and `dialogLayout.Layout` centers the button row at
`size.Width/2 - btnMin.Width/2` unconditionally). A new `internal/dialogshell` package replaces that
chrome, built directly on `widget.NewModalPopUp` — the same primitive `dialog.CustomDialog` itself uses
internally — so no existing modal behavior (blocking interaction with the window behind it) is lost.

This design covers the shell itself. Only the Reading Settings dialog (`internal/reader/readingsettings.go`)
migrates to it as part of this work. Library Settings (`internal/settings.Show`) and the Bookmarks dialog
(`internal/settings.ShowBookmarks`) are candidates for a future migration once this shell has been
validated on one real dialog — not part of this task.

### Why a new shared package, not per-package duplication

This codebase has an established precedent of duplicating small widgets/helpers across package
boundaries rather than sharing them (`toggleSwitch` exists separately in `internal/reader` and
`internal/settings`; `stripKnownExtension` in `internal/library` and `cmd/longbox-reader`) — each
package stays decoupled from its siblings, at the cost of a few duplicated lines, per those types' own
doc comments. A dialog shell is more structural than those single-widget cases — it's the layout every
future settings-style dialog across at least two packages would otherwise reimplement by hand — so this
design makes a one-time exception: a new `internal/dialogshell` package, imported by both `internal/reader`
and (in a future migration) `internal/settings`.

## API

```go
package dialogshell

// TitleTextSize is the shell's title font size.
const TitleTextSize float32 = 18

// Shell is the handle New returns for a shown dialog.
type Shell struct { ... }

// New builds and returns a Shell with the given title and content, but
// does not show it -- mirrors dialog.NewCustomWithoutButtons(title,
// content, win)'s exact argument order so migrating a call site is a
// near-drop-in swap.
func New(title string, content fyne.CanvasObject, win fyne.Window) *Shell

// SetButtons sets the row of buttons shown right-aligned at the bottom.
func (s *Shell) SetButtons(buttons []fyne.CanvasObject)

// Show displays the dialog.
func (s *Shell) Show()

// Hide dismisses the dialog.
func (s *Shell) Hide()
```

No `SetIcon`/`SetOnClosed`/`Resize`/`MinSize`/`Dismiss`/`SetDismissText` — grepped every current dialog
call site in `internal/reader` and `internal/settings` and none of those `dialog.Dialog` interface
methods are actually used anywhere, so the shell doesn't carry them either.

Internally, `New` builds a `widget.PopUp` via `widget.NewModalPopUp`, whose content is a layout the shell
fully owns: a title row, the passed-in content, and (once `SetButtons` is called) a button row — see
Visual spec below. `SetButtons` swaps the button row's contents and refreshes. `Show`/`Hide` delegate to
the underlying `*widget.PopUp`.

## Visual spec

Since the shell owns the whole layout (not just the title), it also has to supply the outer chrome Fyne's
`dialogLayout` used to give every dialog for free — without it, content would sit flush against the
modal's edge.

- **Title**: a `widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})`
  wrapped in `container.NewThemeOverride` with a size-redirecting theme (same shape as
  `internal/settings/bookmarksdialog.go`'s `sizedTextTheme`, redirecting `theme.SizeNameText` to
  `dialogshell.TitleTextSize`), not a raw `canvas.Text`. `progressring.go`'s `pageText`/`dropdown.go`'s
  `label` also use a custom text size via `canvas.Text`, but both of those sit on this app's fixed
  black/white reader background and hand-manage their own color for that reason (see
  `progressRingRenderer.Refresh()`) — that precedent doesn't transfer here, since a dialog title sits on
  the theme's normal overlay background, which changes with light/dark mode, and `canvas.Text` (unlike
  `widget.Label`) does not recompute its color on a theme change. Going through `widget.Label` gets the
  larger/bold styling while still inheriting `Label`'s own theme-reactive color for free, with no
  hand-rolled refresh logic needed. Comfortable padding above and below it, so it reads as visually
  separated from both the modal's top edge and the content below — exact value left to pick a reasonable
  starting constant and adjust after a real screenshot (see Verification below), not pinned here.
- **Content**: the passed-in `fyne.CanvasObject`, unchanged, with consistent left/right/bottom outer
  padding around the whole dialog (replacing Fyne's old `padWidth`/`padHeight` constants, which go away
  along with `dialogLayout`).
- **Buttons**: a right-aligned row at the bottom, via `container.NewBorder` with the button row in the
  trailing (right) slot and no center object — Fyne's ordinary way to right-align content in a
  full-width row, rather than manual position math. Separated from the content above by its own padding.
  Button styling (text, importance) is untouched by this change — only position moves.

## Migration: Reading Settings

`internal/reader/readingsettings.go`:

- `readingSettingsDialog.dialog`'s field type changes from `*dialog.CustomDialog` to `*dialogshell.Shell`.
- `dialog.NewCustomWithoutButtons("Reading Settings", content, win)` becomes
  `dialogshell.New("Reading Settings", content, win)` — same argument order, same call-site shape.
- `d.dialog.SetButtons([]fyne.CanvasObject{d.closeBtn})` and `d.dialog.Show()` are unchanged calls against
  the new type.
- Nothing else in the file changes: the `widget.Form` content, every check/toggle, and their wiring are
  untouched.
- `readingsettings_test.go` needs no changes — every existing test drives `d.toggle`/`d.autoDetectCheck`/
  etc. or calls `test.Tap` on a control; none touch `d.dialog`'s concrete type.

## Testing

- New `internal/dialogshell/dialogshell_test.go`, following this codebase's established pattern of
  asserting on rendered widget geometry rather than just structural presence (e.g. `progressring_test.go`,
  `barslayout_test.go`): the title label renders at `TitleTextSize` in bold; the button row is actually
  right-aligned at a real size (not merely present in the object tree) — checked by asserting its
  rendered position/size against a known width. `Shell` has no exported `Resize` (see API above — no
  current call site needs one), so the test gets a real size by resizing the popup's own content
  directly (an exported field, `PopUp.Content`) rather than through a public method on `Shell`: an
  ordinary same-package (white-box) test in `package dialogshell` can reach the unexported `popup` field
  and resize `popup.Content`, and since every layer in between is a plain `fyne.Container`, that single
  resize cascades synchronously down through the whole nested layout (title row, content, button row) —
  no bespoke unexported layout type is needed for this, since the button row is built from a plain
  `container.NewBorder`, not a custom layout.
- No new tests needed in `readingsettings_test.go` (see Migration above) — its existing suite is the
  regression check that migrating the dialog didn't change any of Reading Settings' actual behavior.

## Verification

After implementation: build (`build-gui.ps1`), run (`run-gui.ps1`), open Reading Settings, and capture it
with `screenshot.ps1`/`crop-zoom.ps1` to actually look at the result rather than assume it from code —
this app's established manual-verification workflow for GUI changes (see CLAUDE.md). Padding values
picked above are starting points, adjusted from what the screenshot actually shows, per the request that
kicked this off ("let's see how that looks and adjust accordingly").

## Non-goals

- No migration of Library Settings or the Bookmarks dialog in this task — future work, once this shell is
  validated on Reading Settings.
- No new visual elements beyond what was asked for (no title/content divider line, no icon support, no
  button style changes) — scope is title size + padding, and button alignment, per the request.
- No change to Reading Settings' actual settings/behavior — this is a pure chrome/layout change.
