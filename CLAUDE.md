# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

`longbox-reader` is a comics reader/organizer for very large (10k+) CBZ/CBR libraries. The current code is the **headless Engine only** — no UI yet. It is a *frontend* on top of an existing YACReaderLibrary installation: YACReaderLibrary continues to own scanning/indexing/cover-generation into its SQLite database (`library.ydb`); this Engine reads that database read-only and owns its own separate progress store for reading position/read-status, so it never writes to or conflicts with YACReaderLibrary.

Full design context lives in `docs/superpowers/specs/2026-08-02-longbox-reader-design.md` (the why) and `docs/superpowers/plans/2026-08-02-comic-engine.md` (the how, task-by-task, including several bugs found and fixed during implementation — read this before assuming something is a fresh problem).

## Commands

```bash
go build ./...          # build everything (pure Go, no cgo needed)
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

**CLI smoke-test harness** (`cmd/enginecli`) — exercises the whole engine against a real YACReaderLibrary without a GUI:
```bash
go build -o bin/enginecli.exe ./cmd/enginecli
./bin/enginecli.exe list "<path>\.yacreaderlibrary\library.ydb"
./bin/enginecli.exe page "<path-to-comic.cbz-or-cbr>" 0 out.png
./bin/enginecli.exe page --library "<path>\.yacreaderlibrary\library.ydb" "<library-relative-path-from-list>" 0 out.png
```
The `--library` form proves the YACReader-import wiring end-to-end (its printed hash/currentPage/read should match what `list` printed for the same comic).

## Architecture

Five packages under `engine/`, each independently unit-testable with no GUI dependency, plus `cmd/enginecli`:

- **`engine/archive`** — implements a shared `Archive` interface (`Pages() []Page`, `PageBytes(i int) ([]byte, error)`, `Close() error`) for both `.cbz` (`OpenZip`, stdlib `archive/zip`) and `.cbr` (`OpenRar`, pure-Go `nwaples/rardecode/v2` — no cgo, no dependency on the non-free UnRAR SDK). Pages are filtered by `isImageName` and ordered by `naturalLess` (a natural-sort comparator so "page2.png" sorts before "page10.png"). **Known limitation:** `rarArchive.PageBytes` re-opens and re-scans the whole archive from the start on every call, since RAR isn't randomly accessible — accepted as fine for non-solid archives (which comic tooling generally produces), revisit only if profiling shows otherwise.

- **`engine/yacreader`** — read-only access to a third-party YACReaderLibrary `library.ydb` SQLite file. The single most important non-obvious fact in this codebase: **YACReaderLibrary's on-disk `currentPage` column is 1-based**, confirmed against YACReader's own C++ source (`viewer.cpp`: `currentPage = getIndex() + 1`; `comic.cpp`: `_firstPage = currentPage - 1`). `yacToZeroBasedPage` converts this to the 0-based index used everywhere else in the Engine — every query path that reads `currentPage` must go through it, or a fully-read comic (`currentPage == numPages`) looks out-of-bounds and silently resets to page 0. `Open()` sets `busy_timeout` via the DSN (`?_pragma=busy_timeout(...)`), not a one-off `Exec` — see "Concurrency gotchas" below for why that distinction matters. `ErrLibraryBusy` is a sentinel error wrapped around detected `SQLITE_BUSY`/`SQLITE_LOCKED` conditions (including extended result codes) so callers can `errors.Is` instead of string-matching.

- **`engine/progress`** — the app-owned SQLite store for reading progress (current page, read/unread, last-opened), keyed by each comic's content hash (not YACReader's internal IDs, which can shift on rescan). `ImportIfMissing` seeds a record from YACReader's state exactly once per hash (`ON CONFLICT DO NOTHING`); after that this store is authoritative. Runs in WAL mode (verified by reading back the pragma result, not just assuming it took effect) and pins the connection pool to 1 (`SetMaxOpenConns(1)`) — see "Concurrency gotchas."

- **`engine/cache`** — `LRU` (a plain, mutex-protected page-byte cache) and `Prefetcher` (a bounded background worker pool that decodes upcoming pages into the LRU). The cache's capacity is deliberately sized by its caller as `lookahead + lookbehind + 1`; ordinary LRU touch-on-access semantics then keep recently-seen pages warm with no separate "retain last N" logic needed — this is how the spec's "forward + shallow backward" prefetch behavior is achieved.

- **`engine/comic`** — `Session`, the facade tying `archive` + `yacreader`-sourced values + `progress` + `cache` together. **This is the entire public API surface a future UI will call.** `Open` rejects archives with zero recognized pages, imports YACReader progress on first encounter, restores the last-read page, and kicks off prefetch. `SetCurrentPage`/`NextPage`/`PrevPage` navigate, persist progress (in an order that guarantees in-memory state never advances ahead of what's durably persisted), and auto-mark-read on reaching the last page. `Session` methods are **not** safe for concurrent use — call from a single goroutine (e.g. a UI's event/main thread); the cache/prefetcher underneath are internally concurrency-safe, but `Session`'s own fields aren't synchronized.

### Concurrency gotchas (don't re-learn these the hard way)

- **`PRAGMA busy_timeout` is per-connection, not per-database-file.** `sql.DB` is a pool; a one-off `Exec("PRAGMA busy_timeout=...")` only configures whichever single connection happened to serve that call — every other connection the pool opens keeps SQLite's default (fail instantly on lock contention). Fix depends on the use case: pin the pool to one connection (`SetMaxOpenConns(1)`, used in `progress`) for an app-owned writer, or put the pragma in the DSN (`?_pragma=busy_timeout(...)`, used in `yacreader`) for a shared reader where serializing to one connection would hurt concurrency.
- **SQLite extended result codes need masking.** `modernc.org/sqlite` enables extended result codes, so a busy/locked error's `Code()` can come back as e.g. `SQLITE_BUSY_RECOVERY` rather than the primary `SQLITE_BUSY`. Mask with `& 0xff` before comparing against primary-code constants.
- **A background worker pool's semaphore must be a struct field created once, not created fresh inside the dispatching method** — otherwise "bounded concurrency" isn't actually bounded across repeated calls (this bit `Prefetcher.Ahead`, which is called on every page turn).
- **`PRAGMA locking_mode=EXCLUSIVE` + a plain `SELECT` does not take an exclusive lock** — only `SHARED`, until an actual write happens. Tests that need real lock contention need a real write to hold the lock.
