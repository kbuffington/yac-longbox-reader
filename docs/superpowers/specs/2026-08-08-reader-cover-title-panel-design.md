# Reader Cover/Title Panel — Design

## Goal

When the Reader's menus (top bar, progress bar, dismiss overlay) are shown, also show a centered
"now reading" card: the comic's cover thumbnail, with its issue title in a dark chip directly below
it. Purely informational chrome — no new interaction model.

## Behavior

- Shows/hides in lockstep with the existing top bar / progress bar / dismiss overlay: Enter or a
  center-zone tap shows it, Escape or any tap while shown hides it. No separate trigger, no
  independent timing.
- Centered in the window, layered above the existing semi-transparent dismiss overlay (`pageArea`'s
  `dismissOverlay`).
- Carries no tap handling of its own — a tap on the card falls through to the same
  tap-anywhere-dismisses behavior every other point on the dimmed page already has
  (`View.pageAreaTapped`). It's chrome, not a control.
- Title text is the issue name alone — same value the OS title bar shows (`c.Title`, or
  `c.FileName` with a trailing `.cbz`/`.cbr` stripped, if `Title` is empty) — but **without** the
  `" - Longbox Reader"` app-name suffix that's specific to the title bar.
- Stays constant across page turns while the menus remain visible; it reflects which comic is open,
  not which page.

## Layout & sizing

A vertical stack, centered as one unit within whatever space `coverPanel`'s layout is given.

Since `coverPanel` only shows in lockstep with `topBar`/`progressBar` (see Behavior), and it's the
center child of the same `container.NewBorder(v.topBar, v.progressBar, nil, nil, v.coverPanel)`
those bars live in, the size its custom `fyne.Layout` actually receives at `Layout(objects, size)`
is Border's center-slot size: full window width, and window height minus `topBar`'s and
`progressBar`'s current heights (confirmed against `layout/borderlayout.go`'s `BorderLayout.Layout`,
which sizes the center object to fill exactly that remaining space). "Window size" below means this
received `size`, not a separately-threaded canvas/window reference — nothing in `coverPanel` needs
to know about `fyne.Window` directly, matching every other layout in this package (`pagearea.go`'s
`pageSpreadLayout`, etc.), which likewise only ever work off the `size` their `Layout` call receives.

1. **Cover image** — contain-fit (aspect ratio preserved, never cropped) within a bounding box sized
   to 60% of the received width/height, capped at 480×738px. The 60%/480×738 figures are starting
   points to be tuned visually once this is running, not hard requirements.
2. A fixed gap.
3. **Title chip** — a dark background hugging the title text horizontally (padded, not full-width),
   capped at ~90% of the received width. The chip is normally exactly as wide as the text on one
   line; only if the title still doesn't fit at that 90% cap (a very long title, or a very narrow
   window) does it wrap to a second line. The chip's width is **not** tied to the cover image's
   width — most titles are wider than the cover, and that's fine.

Both the cover box and the chip's max width are recomputed against this received size on every
layout pass, so resizing the window (or toggling fullscreen) while the menus are shown reflows the
card immediately, consistent with how `pageArea`'s own layout already responds to resizes.

Like `pageSpreadLayout.MinSize` (`pagearea.go`), `coverPanel`'s layout's `MinSize` returns
`fyne.NewSize(0, 0)` regardless of the card's natural content size — otherwise, while the panel is
shown, the card's size would impose an unwanted floor on `barsLayer`'s own minimum size (a hidden
child's `MinSize` isn't consulted at all — `borderlayout.go`'s `MinSize` skips non-`Visible()`
children, same as its `Layout`), the same pitfall `pageSpreadLayout` already avoids.

## Cover loading

- `internal/enginestate.State.CoverPath(hash)` (already used by the Library grid) gives the cover
  thumbnail's file path — a plain string, no decode.
- The Reader gets this file path (see "Data plumbing" below) and decodes it off the UI goroutine on
  its own goroutine, dispatching the result back via `View`'s existing `dispatch` field — mirrors
  `internal/library`'s `coverLoader`, which exists for the identical reason (`canvas.Image.Refresh()`
  decodes synchronously wherever it's called). Unlike `coverLoader`, this doesn't need a shared
  worker pool, pending-request dedup, or an LRU cache — a Reader session only ever loads exactly one
  cover, once, for as long as it's open.
- Three visible states, mirroring `internal/library/tile.go`'s existing cover states:
  - **Placeholder** (solid grey box, sized to the cover box's current aspect) — shown from
    construction until the decode completes. In practice this is invisible in normal use: decoding
    starts the moment the comic opens, and the panel itself is hidden until the user first shows the
    menus.
  - **Loaded** — the decoded cover image.
  - **Broken** (Fyne's `theme.BrokenImageIcon()`) — shown if `coverPath` is empty, the file is
    missing, or it fails to decode. An empty `coverPath` skips the decode goroutine entirely rather
    than attempting and failing a known-pointless file read.

## Data plumbing

`internal/reader` stays decoupled from `engine/yacreader` (Phase 4 deliberately removed
`yacreader.Comic` from this package's API surface) — the Reader gets two plain strings instead of a
`Comic`:

- `cmd/longbox-reader/main.go`'s `onOpenComic` already computes the OS title bar text via
  `windowTitleForComic(c)`. That function's name-resolution logic (`c.Title`, else
  `stripKnownExtension(c.FileName)`) is factored out into its own helper:

  ```go
  func issueDisplayName(c yacreader.Comic) string {
      if c.Title != "" {
          return c.Title
      }
      return stripKnownExtension(c.FileName)
  }

  func windowTitleForComic(c yacreader.Comic) string {
      return issueDisplayName(c) + " - " + appTitle
  }
  ```

- `onOpenComic` passes `issueDisplayName(c)` and `a.state.CoverPath(c.Hash)` into `reader.New` as two
  new `string` parameters, `title` and `coverPath` — in that order, both placed immediately before
  `firstPage image.Image` (mirroring where the old `c yacreader.Comic` parameter used to sit, before
  Phase 4 removed it):

  ```go
  func New(win fyne.Window, worker *engineworker.Worker, state Engine, title string, coverPath string, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), pageMode PageDisplayMode, onPageDisplayModeChanged func(mode PageDisplayMode), autoDetectSpreads bool, onSpreadAutoDetectChanged func(auto bool), onToggleFullScreen func()) *View
  ```

  `newView` takes the same two params in the same position, plus its existing trailing `dispatch
  func(func())`. Both being `string`-typed means a caller could swap them without a compile error;
  callers must be written carefully (`title` first, `coverPath` second) since Go can't catch the
  swap for us.

## Component architecture

- New `internal/reader/coverpanel.go`, a `coverPanel` widget (`widget.BaseWidget`) owning the cover
  `canvas.Image`, the title chip's background `canvas.Rectangle` + `widget.Label`, and the custom
  layout described above.
- `View.barsLayer` (`view.go`) is already a `container.NewBorder(v.topBar, v.progressBar, nil, nil)`
  with an unused center slot. `v.coverPanel` becomes that Border's center object — Border already
  gives its center child the full remaining space between top/bottom, which is exactly the region
  `coverPanel`'s own layout needs to center the card within.
- `View.showBars`/`hideBars` gain one call each (`v.coverPanel.Show()`/`Hide()`), alongside the
  existing `topBar`/`progressBar` calls. In `showBars`, `v.coverPanel.Show()` must be added *before*
  the existing `v.barsLayer.Refresh()` call (in the same spot `topBar.Show()`/`progressBar.Show()`
  already occupy) — `Refresh()` is what makes `barsLayer` recompute layout for children whose
  `Visible()` state just changed (a child's own `Show()`/`Hide()` doesn't trigger its parent's
  `Layout` by itself; see `showSpread`'s doc comment for the identical reasoning already documented
  in this file), so `coverPanel` needs to be part of that same batch, not a call tacked on after.
  `hideBars` has no equivalent `Refresh()` call to order against — `v.coverPanel.Hide()` just joins
  `topBar.Hide()`/`progressBar.Hide()` there directly.
- `newView` constructs `v.coverPanel = newCoverPanel(title, coverPath, v.dispatch)` and starts
  hidden, same as `topBar`/`progressBar` (`hideBars()` is already called at the end of `newView`).

## Testing

- New `internal/reader/coverpanel_test.go`:
  - A valid cover file path decodes and displays; a fake/injectable decode function (same
    dependency-injection shape as `internal/library`'s `coverLoader.decode` field) avoids touching
    real files in most cases, with one test using a real temp file for end-to-end coverage.
  - Empty `coverPath` shows the broken-image state immediately, without spawning a decode goroutine.
  - A decode failure (missing file) shows the broken-image state.
  - Title text is set from the constructor's `title` param.
  - A short title renders on one line with the chip hugging its width; a title constructed to
    exceed the ~90%-of-window cap wraps to two lines instead of exceeding it.
- `internal/reader/view_test.go`: the four `newTestView*` helpers gain `title`/`coverPath string`
  params (existing call sites pass `""`/`""`, which is harmless — empty `coverPath` just means the
  broken-image state, and no test currently asserts on `coverPanel`'s cover content). New case(s)
  confirming `v.coverPanel` shows/hides together with `topBar`/`progressBar` on Enter/Escape.
- `cmd/longbox-reader`: no new test coverage needed — `onOpenComic`'s two new arguments are covered
  by existing manual smoke-testing practice for this package (it has no test file today).

## Non-goals

- Any animation/fade/transition for the panel — it shows/hides instantly, exactly like
  `topBar`/`progressBar` do today.
- Any special tap/click behavior on the card itself.
- Any difference in behavior between single-page and two-page display modes — the card doesn't care
  which `PageDisplayMode` is active.
- Caching the decoded cover across app sessions, or sharing a cache with `internal/library`'s own
  cover loading — a Reader session decodes its one cover exactly once; `internal/library`'s
  `coverLoader`/`coverCache` are untouched.
- Reintroducing `yacreader.Comic` (or any `engine/yacreader` type) into `internal/reader`'s API.
