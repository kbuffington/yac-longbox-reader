# Longbox Reader — Fyne UI Design

## Goal

The original design doc (`2026-08-02-longbox-reader-design.md`) sketched the UI at
a high level: "library browser: folder/series tree + cover grid" and "reader
view: displays pages, writes progress on a debounce." The Engine's public API
(`comic.Session`, `engine/yacreader`, `engine/progress`) is now implemented and
stable. This doc fixes the concrete screens, navigation model, and UI-to-Engine
threading needed to write an implementation plan against that settled API.

**Updated since first written:** the Engine gained two-way progress sync with
`library.ydb` (`docs/superpowers/specs/2026-08-03-progress-sync-design.md`,
implemented). `comic.Open` now takes an extra `*yacreader.Writer` parameter,
and `Session` pushes progress back to `library.ydb` at checkpoints. The
sections below have been revised to match; see the "Opening a comic" and
"Read/unread from the grid context menu" bullets under Data flow.

## Navigation model

Single window. Opening a comic replaces the library view entirely with the
reader view; a Back control (or Escape) returns to exactly the folder you were
browsing, at the same breadcrumb depth. No separate reader windows, no tabs —
simplest mental model, and a 10k+ library and a focused reading view both want
the full window rather than splitting it.

## Architecture

**Two goroutines, one boundary.** The Fyne UI goroutine never imports Engine
packages directly:

- An **engine worker** goroutine owns the active `comic.Session`, the
  `yacreader.DB` handle, the `yacreader.Writer` handle, and the
  `progress.Store` handle for the app's lifetime. It drains a request channel
  one item at a time — each request is a closure plus a result callback.
- The UI posts a request (open comic, next page, mark read, list folder) and
  returns immediately; when the worker finishes, it marshals the result back
  onto the UI thread via `fyne.Do`.
- Because only the worker goroutine ever touches `Session`, `Session`'s
  documented "not safe for concurrent use" constraint is satisfied
  structurally — there is no code path where two calls can race into it.
- A request still in flight (e.g. retrying past `library.ydb`'s
  `busy_timeout`) simply means the UI hasn't received its callback yet; that
  pending state is what drives the "library busy, retrying…" indicator. There
  is no separate application-level polling/retry loop — `busy_timeout` (set
  via the DSN, per `engine/yacreader`) already provides the wait, on the
  worker goroutine, off the UI thread.

**App controller.** A top-level `App` struct holds the `fyne.Window`, the
engine worker's request channel, the current view (`LibraryView` or
`ReaderView`), and navigation history (which folder was open, so Back from the
reader restores the same breadcrumb depth rather than resetting to the root).
It swaps `window.SetContent()` between the two views.

**Local app config.** A small third store — separate from `library.ydb` and
the progress store — holding the configured **`.yacreaderlibrary` directory
path** (the same directory the first-run picker returns — not the
`library.ydb` file path, and not its parent) and window size/position, as
JSON in the OS user-config directory (`os.UserConfigDir()`). Read at startup
before anything else: if missing or invalid, the first-run picker runs before
the Library view loads. The progress store's SQLite file lives alongside it in
the same directory. Window size/position is written on close (not
continuously on every resize/move event), since it's a best-effort restore,
not durable progress data.

## Screens

**First-run / Settings.** If no valid library path is configured, a folder
picker (`dialog.NewFolderOpen`) opens before anything else, expecting a
`.yacreaderlibrary` directory (validated by checking `library.ydb` exists
inside it). Once set, it's saved to the app config. A gear icon in the Library
view's top bar reopens the same picker to switch libraries later. Only one
library is active at a time in v1 (see Future Extensibility).

**Library view.** A breadcrumb at the top (`Library > Image > Saga`) shows the
current folder depth; clicking a crumb jumps back up. The main area is a
virtualized cover grid (Fyne's `widget.GridWrap`, built for large grids
without loading every thumbnail up front) showing the current folder's
subfolders and comics together — folders first, then comics, both
alphabetical by default. Folder tiles show a generic folder icon and name (no
cover); comic tiles show the cover thumbnail (from
`yacreader.CoverPath(configuredDir, hash)` — the same persisted
`.yacreaderlibrary` directory used elsewhere, since that's where `covers/`
lives — checking the file exists before use, since a rescan may not have
generated one yet) and title, with a small read-status badge in the corner.
A toolbar above the grid has an unread-first toggle — a client-side re-sort
of the folder contents `ComicsInFolder` already returned, no new Engine query
needed. Clicking a folder tile drills in;
clicking a comic tile opens the Reader. Right-clicking a comic tile opens a
context menu with Mark read / Mark unread.

**Reader view.** Full-window page image, fit-to-window, single page at a time
(see Future Extensibility for two-page spreads). A title bar (back arrow +
comic title) stays visible except in fullscreen. A progress overlay ("page 12
of 44") fades in on mouse movement and auto-hides shortly after. Fullscreen
(toggled with F11, hiding the title bar too) is in scope for v1 since it's a
natural extension of "immersive" with no new Engine or state-management
surface — just another window mode. Left/right click zones, plus arrow
keys/spacebar, turn pages. Escape's behavior depends on state: while
fullscreen, it exits fullscreen first (leaving you in the windowed Reader);
pressed again (or the back arrow, at any time) it returns to the Library view
at the same breadcrumb spot. There is no read
toggle in the reader — that's the grid's context menu (see above); the
existing automatic "mark read on last page" behavior in `comic.Session` still
applies underneath.

## Data flow

- **Startup:** worker computes `dbPath := filepath.Join(configuredDir,
  "library.ydb")` (`configuredDir` is the persisted `.yacreaderlibrary`
  directory) and opens it with `yacreader.Open(dbPath)`, also opens a
  `yacreader.Writer` with `yacreader.OpenWriter(dbPath)` (same path, second
  connection — `Open`'s connection is read-only at the driver level and
  can't write), plus opens `progress.Store` → Library view requests
  `FolderTree()`, which returns
  every folder in the library as a flat list (each row's `ParentID`); the
  worker builds the folder hierarchy client-side from that, and identifies
  the root by the self-referential `parentId == id` convention (the Engine
  doesn't return a tree structure or an exported root-ID directly — this
  convention is visible in, though not currently documented beyond, the
  `engine/yacreader` package's own test fixtures). It then calls
  `ComicsInFolder(rootID)` to render the initial breadcrumb + grid.
- **Opening a comic:** click → worker resolves the comic's absolute path by
  computing `libraryRoot := filepath.Dir(configuredDir)` (the directory
  *containing* `.yacreaderlibrary` — a single `Dir()` call on the persisted
  directory, not the file path used at startup) and joining it with
  `yacreader.Comic.Path`, which is library-relative (e.g. `/Saga/Saga
  01.cbz`), not directly openable:
  `filepath.Join(libraryRoot, c.Path)`. This mirrors what `cmd/enginecli`
  does, but starting from the directory the picker already stores rather than
  re-deriving it from a `library.ydb` file path. It then calls
  `comic.Open(resolvedPath, hash, yacCurrentPage, yacRead, store, writer)`
  using the hash/currentPage/read fields already present on the
  `yacreader.Comic` the grid fetched, and the worker's own `yacreader.Writer`
  from startup (so `Close`/`MarkRead`/`MarkUnread`/auto-mark-read all push
  checkpoints for this session automatically) → immediately follows with
  `CurrentPageImage()` → bytes go to the UI, which switches to the Reader
  view.
- **Page turns:** `NextPage()`/`PrevPage()` run on the worker goroutine. Cache
  hits return near-instantly; a cache-miss decode blocks only the worker,
  never the UI thread, so input stays responsive even on a slow page. The UI
  mirrors the current page number locally, updated only from worker
  responses — never computed client-side — and disables next/prev input while
  a request is in flight, so a double-click before the first turn lands can't
  compute "next" from stale state.
- **Read/unread from the grid context menu:** this needs the same
  pending-aware logic `Session.Open` uses, not the old "seed once" behavior —
  and it needs it without an open `Session`, since the whole point of this
  action is toggling read status without opening the archive.
  `progress.Store.SetRead(hash, bool)` is already public and doesn't require
  a `Session`, but calling it alone would stomp `current_page`: a never-
  before-seen hash gets a fresh row with `current_page` hardcoded to `0`,
  and even an existing row's `current_page` would go stale if `library.ydb`
  has since moved ahead (the same problem `Session.Open`'s `IsPending`/
  `SetSynced` check solves for the open-a-comic path).
  **This needs one small addition to the Engine:** export the
  adopt-if-not-pending logic already inline in `Session.Open` (see
  `docs/superpowers/specs/2026-08-03-progress-sync-design.md`) as its own
  function — `comic.AdoptIfNotPending(store *progress.Store, hash string,
  yacCurrentPage int, yacRead bool) error` — so `Session.Open` and this
  Session-less caller share one implementation instead of two copies that
  can drift. The grid toggle flow (`c` here is the `yacreader.Comic` the
  grid already holds for this tile, matching the "Opening a comic" bullet's
  naming above): `comic.AdoptIfNotPending(store, hash, c.CurrentPage,
  c.Read)` (adopts `library.ydb`'s fresh value if
  nothing local is pending, otherwise leaves an already-pending local
  `current_page` untouched) → `store.SetRead(hash, newValue)` (applies the
  toggle, marks the row pending) → `comic.Checkpoint(store, writer, hash)`
  (pushes to `library.ydb`; a failure here is best-effort, same as any other
  checkpoint — reported as a toast per Error Handling, local toggle never
  rolled back).
- **Back navigation:** worker calls `Session.Close()` and drops its reference.
- **Sort/unread-first:** both are client-side re-orderings of what
  `ComicsInFolder` already returns — no Engine change needed.

## Error handling

- **Corrupt/unreadable archive** — `comic.Open` fails → the grid tile shows a
  warning badge instead of opening the Reader; hovering/clicking shows the
  error text. Tracked client-side per hash, not persisted, so a fixed file
  just works again on the next click.
- **Missing file on disk** — same badge mechanism, different message ("file
  not found"), discovered only at open time (the Engine doesn't proactively
  stat every comic in a 10k+ library).
- **`library.ydb` locked** — `busy_timeout` (DSN-level, per `engine/yacreader`)
  already absorbs short contention inside the query call itself, on the
  worker goroutine. If a request is still pending after ~150ms, the Library
  view shows a transient "Library busy, retrying…" banner; it clears
  automatically when the callback lands.
- **Progress-store write failure** (e.g. on a page turn) — `SetCurrentPage`/
  `SetRead` errors surface as a brief toast, but per `Session`'s existing
  contract the already-decoded page is still shown regardless — reading is
  never blocked by a progress-write hiccup.
- **Checkpoint push to `library.ydb` fails** (e.g. still busy past
  `Checkpoint`'s own bounded retries, or the comic was removed from
  `library.ydb` since — `ErrComicNotFound`) — surfaces as the same brief
  toast, never blocks reading or reverts the local toggle/page state; the
  row stays pending and is retried at that comic's next checkpoint,
  per the progress-sync design's retry semantics.
- **A queued closure panics** — the engine worker runs each request under
  `recover()`, converting a panic into a normal error result for that
  request's callback. Without this, a single unexpected edge case (e.g. a
  malformed archive triggering a bug deeper in a decoder) would kill the
  worker goroutine and silently hang every request queued after it, with no
  visible symptom beyond the UI never responding again.

## Testing strategy

- **Engine worker** (the request-queue/serialization logic) is pure Go, no GUI
  dependency — unit-testable like the rest of the Engine. Given this
  codebase's history of concurrency bugs slipping past casual review, it gets
  a dedicated test that fires concurrent requests at the worker and asserts
  they're processed strictly one at a time, plus a `-race` run.
- **Fyne UI** — smoke tests via Fyne's `test` package for the critical
  interactions: open comic → flip page → back to library (breadcrumb
  restored) → grid renders the expected tile count → context-menu mark
  read/unread.
- **Manual exploratory testing** for perceived performance/feel (page-turn
  responsiveness, grid scroll smoothness on a large library) — not
  automatable, called out explicitly rather than skipped silently.

## Future extensibility (not v1)

Called out explicitly, same as the parent design doc's network-access note, so
these aren't forgotten and aren't accidentally designed against:

- **Text search across the library.** Deferred because it needs a new Engine
  query (`yacreader.SearchComics(query string) ([]Comic, error)`, a SQL `LIKE`
  match against `comic_info.title`/`comic.fileName`) — out of scope for a UI
  plan built on the currently-settled API. When added, results would replace
  the grid's folder-scoped contents while a search is active.
- **Multiple concurrent libraries.** V1 is single-library (switchable via
  Settings, not simultaneous). A future multi-library switcher would touch
  the app config format, the engine worker's held handles, and possibly the
  progress store's keying.
- **Two-page spread reading mode.** V1 reader is single-page,
  fit-to-window. A future toggle would need the reader view to lay out two
  page widgets side by side and adjust prefetch/lookahead accordingly.

## Non-goals

Unchanged from the parent design doc: no reimplementation of library
scanning/indexing, no bookmarks, no web-UI/Electron/.NET UI.
