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
  is writing can hit `SQLITE_BUSY` and need retry handling.

Given this, **YACReaderLibrary keeps doing the scanning/indexing/cover-generation
job it already does well**. This app is a faster, custom reader/frontend that:

- Reads `library.ydb` **read-only** for the folder tree, comic metadata, and cover
  lookups. It never writes to this file, eliminating write-contention risk with
  YACReaderLibrary.
- Owns its own lightweight Progress Store, keyed by the same content `hash`, so
  reading progress survives YACReaderLibrary rescans regardless of what happens to
  internal folder/comic IDs. On first encounter of a comic, YACReader's existing
  `currentPage`/`read` values are imported as a starting point; after that, this
  app is the source of truth for that comic's progress.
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

- *Library Reader* — opens `library.ydb` read-only; queries folder tree, comic
  metadata, cover lookups by hash. Retries with backoff/timeout on `SQLITE_BUSY`.
- *Progress Store* — app-owned SQLite DB (WAL mode), keyed by comic `hash`:
  `currentPage`, read/unread, `lastOpened`. `read` is set automatically when the
  user reaches the last page, but the UI also exposes a manual read/unread toggle
  that overrides it. Bookmarks are explicitly out of scope for this phase (see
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

## Error handling

- **Corrupt/unreadable archive** — surfaced as a per-item error state in the UI;
  never takes down the whole session.
- **`library.ydb` locked** (YACReaderLibrary mid-rescan) — reads retry with a short
  backoff/timeout off the UI thread; if still locked, show a transient
  "library busy, retrying…" indicator rather than freezing the UI.
- **Missing file on disk** (comic listed in `library.ydb` but archive deleted/moved
  since the last scan) — detected at open time, shown as a "file not found" state
  on that item only.
- **Progress Store integrity** — WAL mode so a hard crash mid-write doesn't corrupt
  it; a corrupt/missing entry falls back to re-importing last-known state from
  `library.ydb`.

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
