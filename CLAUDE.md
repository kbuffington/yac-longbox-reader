# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

`longbox-reader` is a comics reader/organizer for very large (10k+) CBZ/CBR libraries. The current code is the **headless Engine only** — no UI yet. It is a *frontend* on top of an existing YACReaderLibrary installation: YACReaderLibrary continues to own scanning/indexing/cover-generation into its SQLite database (`library.ydb`); this Engine reads that database for the folder tree/metadata/covers and owns its own separate progress store for reading position/read-status. It also pushes progress back to `library.ydb` at defined checkpoints (comic closed, manual read/unread toggle, auto-marked-read), so YACReaderLibrary's own app and its mobile/server sync keep seeing accurate progress — see `docs/superpowers/specs/2026-08-03-progress-sync-design.md`. It only ever touches four `comic_info` columns (`currentPage`/`read`/`hasBeenOpened`/`lastTimeOpened`); scanning/indexing/cover-generation remain exclusively YACReaderLibrary's job.

Full design context lives in `docs/superpowers/specs/2026-08-02-longbox-reader-design.md` (the why) and `docs/superpowers/plans/2026-08-02-comic-engine.md` (the how, task-by-task, including several bugs found and fixed during implementation — read this before assuming something is a fresh problem).

## Commands

```bash
go build ./...          # build everything (pure Go except cmd/longbox-reader, which needs cgo -- see below)
go vet ./...
gofmt -l .               # should print nothing; CI-equivalent formatting check
go test ./...            # run all tests
go test ./engine/comic/... -run TestSession_NavigationAndAutoRead -v   # single test
```

**Race detector:** `go test ./... -race` requires cgo (Go's race detector is built on ThreadSanitizer, a C/C++ runtime, and needs a C compiler regardless of whether this project's own code uses cgo — it doesn't). A C toolchain (MinGW-w64) is installed at `C:\ProgramData\mingw64\mingw64\bin` for this purpose only:
```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go test ./... -race -count=1
# unset CGO_ENABLED and remove that PATH entry afterward -- the shipping build is CGO_ENABLED=0
```
This codebase has a history of concurrency bugs that only `-race` or targeted stress tests caught (see "Concurrency gotchas" below) — run it after touching anything in `engine/cache` or `engine/progress`, or anything that opens a `*sql.DB`.

**Building the GUI** (`cmd/longbox-reader`) also needs the same `CGO_ENABLED=1` + MinGW setup — Fyne's desktop driver (`fyne.io/fyne/v2/app`) needs a C compiler, unlike everything else in this repo. Because `go build ./...`, `go vet ./...`, and `go test ./...` all try to compile every package under `./...` (a package with no test files still has to build successfully to report `[no test files]` rather than fail), all three commands above need `CGO_ENABLED=1` now, not just `go build`. Every other package here still builds and tests fine under `CGO_ENABLED=0` — only `cmd/longbox-reader` itself needs cgo. `build-gui.ps1` wraps the day-to-day `go build -o bin\longbox-reader.exe ./cmd/longbox-reader` invocation; pass `-Release` to additionally set `-ldflags "-H=windowsgui"`, which drops the console window Windows otherwise attaches to every plain `go build` .exe — use the default (no `-Release`) during development, since that console is where this app's stdout/stderr actually shows up. `verify.ps1` wraps the full CI-equivalent check (`go build ./...`, `go vet ./...`, `gofmt -l .`, `go test ./...`) behind that same `CGO_ENABLED=1` + MinGW `PATH` setup, so it doesn't need to be typed inline every time; pass `-Race` to run `go test ./... -race -count=1` instead of the plain test run.

**CLI smoke-test harness** (`cmd/enginecli`) — exercises the whole engine against a real YACReaderLibrary without a GUI:
```bash
go build -o bin/enginecli.exe ./cmd/enginecli
./bin/enginecli.exe list "<path>\.yacreaderlibrary\library.ydb"
./bin/enginecli.exe page "<path-to-comic.cbz-or-cbr>" 0 out.png
./bin/enginecli.exe page --library "<path>\.yacreaderlibrary\library.ydb" "<library-relative-path-from-list>" 0 out.png
```
The `--library` form proves the YACReader-import wiring end-to-end (its printed hash/currentPage/read should match what `list` printed for the same comic) and also exercises the write-back direction — `list` again afterward should show the new page as read back into `library.ydb`.

## Architecture

Five packages under `engine/`, each independently unit-testable with no GUI dependency, plus `cmd/enginecli`:

- **`engine/archive`** — implements a shared `Archive` interface (`Pages() []Page`, `PageBytes(i int) ([]byte, error)`, `Close() error`) for both `.cbz` (`OpenZip`, stdlib `archive/zip`) and `.cbr` (`OpenRar`, pure-Go `nwaples/rardecode/v2` — no cgo, no dependency on the non-free UnRAR SDK). Pages are filtered by `isImageName` and ordered by `naturalLess` (a natural-sort comparator so "page2.png" sorts before "page10.png"). **Known limitation:** `rarArchive.PageBytes` re-opens and re-scans the whole archive from the start on every call, since RAR isn't randomly accessible — accepted as fine for non-solid archives (which comic tooling generally produces), revisit only if profiling shows otherwise.

- **`engine/yacreader`** — access to a third-party YACReaderLibrary `library.ydb` SQLite file: `DB` (via `Open`) for reads, `Writer` (via `OpenWriter`) for writing progress back. The single most important non-obvious fact in this codebase: **YACReaderLibrary's on-disk `currentPage` column is 1-based**, confirmed against YACReader's own C++ source (`viewer.cpp`: `currentPage = getIndex() + 1`; `comic.cpp`: `_firstPage = currentPage - 1`). `yacToZeroBasedPage` converts this to the 0-based index used everywhere else in the Engine — every query path that reads `currentPage` must go through it, or a fully-read comic (`currentPage == numPages`) looks out-of-bounds and silently resets to page 0; `Writer.WriteProgress` does the inverse (`+1`) when writing back. `Open()` sets `busy_timeout` via the DSN (`?_pragma=busy_timeout(...)`), not a one-off `Exec` — see "Concurrency gotchas" below for why that distinction matters. `ErrLibraryBusy` is a sentinel error wrapped around detected `SQLITE_BUSY`/`SQLITE_LOCKED` conditions (including extended result codes) so callers can `errors.Is` instead of string-matching. `DB` (from `Open`) is opened with `mode=ro` and is physically incapable of writing — SQLite enforces this at the driver level — which is exactly why `Writer` is a separate connection/type rather than a mode flag on `DB`. `Writer` touches only four `comic_info` columns (`currentPage`, `read`, `hasBeenOpened`, `lastTimeOpened`); a missing hash returns `ErrComicNotFound`, distinct from `ErrLibraryBusy`.

- **`engine/progress`** — the app-owned SQLite store for reading progress (current page, read/unread, last-opened, and a `pending` flag), keyed by each comic's content hash (not YACReader's internal IDs, which can shift on rescan). It's a fast local write buffer during an active session, not permanently authoritative: `SetCurrentPage`/`SetRead` mark a row `pending` (not yet pushed to `library.ydb`); `SetSynced` clears it, both when a checkpoint push succeeds and when `comic.Session.Open` adopts `library.ydb`'s fresher value because nothing local is pending — see `docs/superpowers/specs/2026-08-03-progress-sync-design.md`. `ImportIfMissing` (seeds a record from YACReader's state exactly once per hash, `ON CONFLICT DO NOTHING`) still exists but is no longer part of `Session.Open`'s path. Runs in WAL mode (verified by reading back the pragma result, not just assuming it took effect) and pins the connection pool to 1 (`SetMaxOpenConns(1)`) — see "Concurrency gotchas."

- **`engine/cache`** — `LRU` (a plain, mutex-protected page-byte cache) and `Prefetcher` (a bounded background worker pool that decodes upcoming pages into the LRU). The cache's capacity is deliberately sized by its caller as `lookahead + lookbehind + 1`; ordinary LRU touch-on-access semantics then keep recently-seen pages warm with no separate "retain last N" logic needed — this is how the spec's "forward + shallow backward" prefetch behavior is achieved.

- **`engine/comic`** — `Session`, the facade tying `archive` + `yacreader`-sourced values + `progress` + `cache` together. **This is the entire public API surface a future UI will call.** `Open` rejects archives with zero recognized pages, adopts `library.ydb`'s current progress unless a local change is still pending write-back (see the progress-sync design doc), restores the last-read page, and kicks off prefetch. `SetCurrentPage`/`NextPage`/`PrevPage` navigate, persist progress (in an order that guarantees in-memory state never advances ahead of what's durably persisted), and auto-mark-read on reaching the last page. `Close`, `MarkRead`/`MarkUnread`, and reaching the last page all trigger a checkpoint push of progress back to `library.ydb` via the exported `Checkpoint` helper (a no-op if the session has no `library.ydb` to sync with, i.e. `Open`'s `writer` argument was `nil`). `Session` methods are **not** safe for concurrent use — call from a single goroutine (e.g. a UI's event/main thread); the cache/prefetcher underneath are internally concurrency-safe, but `Session`'s own fields aren't synchronized.

## Library settings (`internal/config`, `internal/firstrun`, `internal/settings`)

The Library view's gear icon opens a Settings dialog (`internal/settings.Show`) rather than jumping straight to a folder picker. Design doc: `docs/superpowers/specs/2026-08-04-library-settings-dialog-design.md`.

- **`internal/config`** — `Config.Libraries []LibraryConfig{Name, Dir}` replaced the old flat `LibraryDir` field. It's list-shaped ahead of a future multi-library switcher, but there's no "which one is active" index yet — with no add/remove UI, `Libraries[0]` (when present) simply *is* the active library; add that index only when multi-library support is actually built. `Load` treats an empty list, or a `Libraries[0].Dir == ""`, as unconfigured. Deliberately no migration from an older build's flat `libraryDir` field — that shape just reads as unconfigured too, and the Settings dialog opens fresh (same as first run).
- **`internal/firstrun`** — `PickLibrary` opens the OS's *native* folder picker via `github.com/ncruces/zenity`'s `SelectFile(Directory())`, which uses the modern `IFileOpenDialog` + `FOS_PICKFOLDERS` on Windows (real "Select Folder" dialog, no cgo needed there) — not Fyne's own `dialog.NewFolderOpen`, which is a Fyne-rendered cross-platform re-implementation that turned out clunky to use and hard to drive from outside the app (no reliable parent-window/z-order behavior). An earlier pass used `github.com/sqweek/dialog` (the older `SHBrowseForFolder` tree-view dialog) before landing on zenity for the modern picker. `DisplayPath(dir)` returns `dir`'s parent — the actual library folder a user recognizes, since `dir` itself is always the `.yacreaderlibrary` metadata folder — used both for display and for deriving a library's default friendly name.
- **`internal/settings`** — `Show(...) *Dialog` builds the dialog with `dialog.NewCustomWithoutButtons` + hand-built buttons (not `dialog.NewCustomConfirm`, whose confirm button has no enable/disable hook in Fyne v2.8.0), so Save can start disabled until a directory is staged. Picks are staged (path/name fields, "Open Library" button) until Save or Cancel; Save always resets the name field to the newly-picked folder's derived name on a fresh pick, with no tracking of whether the name was user-customized. A rename-only Save (directory unchanged) goes through `application.renameLibrary` in `main.go`, not the full `application.openLibrary` reopen path — reopening `enginestate` for an unchanged directory would briefly hold two sets of SQLite connections open against the same `library.ydb`/`progress.db`, and would reset the Library view's `unreadFirst` checkbox and scroll position for a change that never touched the library's content.

### Concurrency gotchas (don't re-learn these the hard way)

- **`PRAGMA busy_timeout` is per-connection, not per-database-file.** `sql.DB` is a pool; a one-off `Exec("PRAGMA busy_timeout=...")` only configures whichever single connection happened to serve that call — every other connection the pool opens keeps SQLite's default (fail instantly on lock contention). Fix depends on the use case: pin the pool to one connection (`SetMaxOpenConns(1)`, used in `progress`) for an app-owned writer, or put the pragma in the DSN (`?_pragma=busy_timeout(...)`, used in `yacreader`) for a shared reader where serializing to one connection would hurt concurrency.
- **SQLite extended result codes need masking.** `modernc.org/sqlite` enables extended result codes, so a busy/locked error's `Code()` can come back as e.g. `SQLITE_BUSY_RECOVERY` rather than the primary `SQLITE_BUSY`. Mask with `& 0xff` before comparing against primary-code constants.
- **A background worker pool's semaphore must be a struct field created once, not created fresh inside the dispatching method** — otherwise "bounded concurrency" isn't actually bounded across repeated calls (this bit `Prefetcher.Ahead`, which is called on every page turn).
- **`PRAGMA locking_mode=EXCLUSIVE` + a plain `SELECT` does not take an exclusive lock** — only `SHARED`, until an actual write happens. Tests that need real lock contention need a real write to hold the lock.
