# Reader focus click shield

When the window is unfocused, the click that refocuses it on the Reader must not act (turn a page, tap a bar button, go back). The Library view is unaffected.

## Design

- `internal/reader/clickshield.go`: `clickShield`, a transparent full-window widget, last in `View.container`'s stack. Implements `desktop.Mouseable` and `fyne.Tappable` (both no-op except bookkeeping), so it wins Fyne's hit-test for clicks; not `Scrollable`/`Hoverable`, so wheel and hover pass through. `MouseDown` marks it pressed; `MouseUp` hides it.
- `View.WindowFocusLost()` shows the shield. `View.WindowFocusGained()` starts a `clickShieldGrace` (150ms) timer; on expiry, if no press has landed, the shield hides -- so focus regained without a click (alt-tab, taskbar) doesn't eat the next deliberate click. Focus gain is reported before the activating click's press, which is why the grace period is needed. Keyboard input is never blocked.
- `cmd/longbox-reader`: `app.Lifecycle().SetOnExitedForeground/SetOnEnteredForeground` (fired by Fyne's glfw driver on window focus change) forward to `application.readerView` when the Reader is the current screen; `readerView` is set on each Reader `SetContent` and cleared on every other.
- `closeComicThen` stops the grace timer.

## Testing

- Shield: press+release hides it; tap alone doesn't panic.
- View: focus lost shows shield; focus gained with no press hides after grace; press before expiry keeps it until release.
