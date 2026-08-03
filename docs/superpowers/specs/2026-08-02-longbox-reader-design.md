# Longbox Reader — Design

## Goal

A comics reader/organizer that handles very large (10k+) CBR/CBZ libraries with a
strong emphasis on fast startup, fast archive parsing/page opening, and stability.
It tracks read history and current page per comic. Windows is the primary target
for v1; cross-platform (Mac/Linux) support is a goal for a later phase, not v1,
and factors into the tech stack choice below.

## Scope decision: reader/frontend on top of YACReaderLibrary

The user already runs YACReaderLibrary, which indexes CBR/CBZ libraries into a
SQLite database (`library.ydb`) and generates cover thumbnails. Inspecting a real
library file (`F:\Comics\Image\.yacreaderlibrary\library.ydb`, 408 comics) confirmed:

- `comic_info` already tracks `currentPage`, `read`, `hasBeenOpened`,
  `lastTimeOpened`, and a stable per-file content `hash` (survives renames/moves
  better than a path would).
- `folder`/`comic` model the library as a tree with per-folder `added`/`updated`
  timestamps — additions/deletions are already tracked.
- `covers/` holds pre-generated JPG thumbnails named by that same `hash`, so a
  library grid can be painted without touching any archive.
- `journal_mode` is `delete` (not WAL) — concurrent reads while YACReaderLibrary
  is writing can hit `SQLITE_BUSY` and need retry handling. This app's own
  writes (see below) are exposed to the same contention in the other
  direction, and must not hold the write lock any longer than a single small,
  targeted `UPDATE` needs.

Given this, **YACReaderLibrary keeps doing the scanning/indexing/cover-generation
job it already does well**. This app is a faster, custom reader/frontend that:

- Reads `library.ydb` for the folder tree, comic metadata, and cover lookups —
  and **also writes back** `currentPage`/`read`/`hasBeenOpened`/`lastTimeOpened`
  to `comic_info` at defined checkpoints (comic closed, manual read/unread
  toggle, auto-marked-read on last page), so YACReaderLibrary's own UI and its
  mobile/server sync keep seeing this app's reading progress. This was
  originally scoped as strictly read-only; revised because the user actively
  reads through both this app and YACReaderLibrary's own app/mobile sync, so
  `library.ydb` going stale defeats the point of sharing one library. It never
  touches scanning/indexing/cover-generation columns or tables — only the
  four progress-related `comic_info` columns above, and only via a dedicated
  writable connection, distinct from the read connection. See
  `docs/superpowers/specs/2026-08-03-progress-sync-design.md` for the full
  sync design (checkpoint triggers, conflict handling, retry semantics).
- Owns its own lightweight Progress Store, keyed by the same content `hash`,
  as a fast local buffer during an active reading session (so page-to-page
  navigation never waits on a write to `library.ydb`) and to survive
  YACReaderLibrary rescans regardless of what happens to internal
  folder/comic IDs. It is **not** authoritative forever the way it originally
  was: at the start of a new session (or whenever the library is browsed),
  `library.ydb`'s current value is treated as the source of truth *unless*
  this app has a local change that hasn't yet been successfully written back
  — otherwise a device that kept reading through YACReaderLibrary after this
  app last touched a comic would have its progress silently overwritten by
  this app's stale local copy.
- Renders comic pages itself directly from the archive files (this is the
  performance-critical path the design optimizes for).

Full reimplementation of scanning/indexing was explicitly ruled out as unnecessary
scope for this phase.

## Future extensibility: network access

No network/multi-device access is needed now, but may be wanted later. Rather than
build a server now (YAGNI), the Engine (see below) is designed as a standalone
component with a data-in/data-out interface — the way it would be designed if it
were going to be called over a network, even though v1 calls it in-process via
plain function calls. If remote/multi-device access is wanted later, the same
Engine can be wrapped in a thin local HTTP server as an **additive** step, not a
rewrite.

## Tech stack

**Go + Fyne**, chosen over Rust + iced/Slint and ruled out C++/Qt and any
web-UI/Electron approach. Rationale:

- Goroutines + channels are a strong fit for background page prefetching (decode
  the next 2-3 pages while the user reads the current one), directly serving the
  "fast to open issues" goal.
- Go's cross-compilation story is simple (mostly no per-target C toolchain needed),
  supporting the "cross-platform eventually" goal.
- `nwaples/rardecode` is a mature *pure-Go* RAR decoder, avoiding dependency on the
  non-free UnRAR SDK or shelling out to an external binary — a real advantage over
  the current Rust CBR/RAR ecosystem.
- `modernc.org/sqlite` (pure Go, no cgo) keeps the "single static binary, no native
  toolchain entanglement" property intact for both `library.ydb` reads and the
  Progress Store.
- Gentler learning curve than Rust while the user is new to both the language and
  the GUI framework simultaneously.

Fyne is the GUI toolkit: not OS-native widgets, but a consistent cross-platform
custom-rendered look, mature enough for real apps. `Gio` (leaner, immediate-mode,
GPU-rendered) is a fallback option later if Fyne ever feels too heavy, since the
Engine/UI split keeps the UI layer swappable.

## Architecture & components

Two layers:

**Engine (Go module, no UI dependencies)**

- *Library Reader* — opens `library.ydb` for querying the folder tree, comic
  metadata, and cover lookups by hash (retries with backoff/timeout on
  `SQLITE_BUSY`), plus a separate writable connection used only to push
  progress back to `comic_info` at checkpoints. See
  `docs/superpowers/specs/2026-08-03-progress-sync-design.md` for the sync
  design.
- *Progress Store* — app-owned SQLite DB (WAL mode), keyed by comic `hash`:
  `currentPage`, read/unread, `lastOpened`, and a pending-write-back flag.
  Acts as a fast local buffer during an active session and the source of
  truth only until its last local change has been successfully pushed to
  `library.ydb` — after that, `library.ydb`'s value is treated as current
  (see progress-sync spec). `read` is set automatically when the user reaches
  the last page, but the UI also exposes a manual read/unread toggle that
  overrides it. Bookmarks are explicitly out of scope for this phase (see
  Non-goals).
- *Archive Engine* — opens `.cbz`/`.cbr` files, lists page entries (natural-sorted),
  decodes a requested page's image bytes on demand. Background prefetch pool
  (goroutines) decodes the next 2-3 pages ahead into an in-memory LRU cache, and
  also keeps the last 1-2 pages already seen in that cache so a quick back-flip
  stays instant without full symmetric prefetching in both directions.

**UI (Fyne)**

- Library browser: folder/series tree + cover grid, virtualized so a 10k+ library
  never loads all thumbnails into memory at once.
- Reader view: displays pages from the prefetch cache (falling back to synchronous
  decode if the user flips faster than prefetch keeps up), writes current page to
  the Progress Store on a debounce, and exposes a manual read/unread toggle.

The UI only calls the Engine through plain function calls that take/return simple
data — no shared mutable state — keeping a future HTTP-server wrapper an additive
change.

## Data flow: opening an issue

1. User clicks a comic in the library grid (already painted from cached cover
   thumbnails — no archive access needed just to browse).
2. UI asks the Engine for the comic's metadata (from `library.ydb`) plus saved
   state from the Progress Store (`currentPage`, read/unread).
3. Engine opens the archive and reads just its index/central directory (page list,
   natural sort) — no image decoding yet.
4. Engine decodes the target page (`currentPage`) first and returns it immediately
   so the reader shows content right away.
5. Engine starts background prefetch of the next few pages into the LRU cache,
   and retains the last 1-2 pages already seen so a quick back-flip is also
   instant.
6. As the user navigates, the UI pulls from cache (instant) or decodes on demand,
   and writes the new `currentPage` to the Progress Store on a debounce. Reaching
   the last page automatically marks the comic read; the user can also toggle
   read/unread manually at any time.
7. At a checkpoint (comic closed, manual read/unread toggle, or auto-marked-read
   on the last page), the Engine pushes the Progress Store's current state for
   that comic back to `library.ydb`'s `comic_info` row, so YACReaderLibrary and
   its mobile/server sync see it too.

## Error handling

- **Corrupt/unreadable archive** — surfaced as a per-item error state in the UI;
  never takes down the whole session.
- **`library.ydb` locked** (YACReaderLibrary mid-rescan) — reads retry with a short
  backoff/timeout off the UI thread; if still locked, show a transient
  "library busy, retrying…" indicator rather than freezing the UI. A
  checkpoint write-back that hits the same condition retries a bounded number
  of times and, if still locked, leaves that comic's local row pending —
  retried automatically at its next checkpoint, not surfaced as a user-facing
  error.
- **Missing file on disk** (comic listed in `library.ydb` but archive deleted/moved
  since the last scan) — detected at open time, shown as a "file not found" state
  on that item only.
- **Progress Store integrity** — WAL mode so a hard crash mid-write doesn't corrupt
  it; a corrupt/missing entry is treated as "nothing pending," so the next
  session's read of `library.ydb` is trusted as current.

## Testing strategy

- **Engine** is the priority for automated tests — pure Go, no GUI dependency:
  fixture `.cbz`/`.cbr` files in `testdata/` verify page ordering (natural sort),
  page-extraction bytes, and metadata parsing. Fixtures also include a
  deliberately corrupt archive to verify the per-item error-state path.
- **`library.ydb` reader** — tested against a small synthetic SQLite fixture
  matching the real schema, independent of any real library.
- **Progress Store** — unit tests around hash-keyed upsert/import logic and
  concurrent-access behavior.
- **UI (Fyne)** — smoke tests via Fyne's test package for critical interactions
  (open comic, flip page, library grid scroll), plus manual exploratory testing
  for perceived performance/feel.

## Non-goals (this phase)

- Reimplementing library scanning/indexing/cover generation (YACReaderLibrary
  continues to own this).
- Any network/remote/multi-device access (designed for, not built).
- Web-UI/Electron-based UI, or a .NET-based UI.
- Bookmarks (marking specific pages within a comic, separate from `currentPage`)
  — not part of the original ask; can be added as its own feature later.
