# Progress Sync — Design

## Goal

Keep `library.ydb`'s `comic_info` progress columns
(`currentPage`/`read`/`hasBeenOpened`/`lastTimeOpened`) in sync with what this
app tracks, so YACReaderLibrary's own app and its mobile/server sync stay
useful — the user actively reads through both. This corrects the original
design's "read-only, import once" decision (see the amended "Scope decision"
and "Progress Store" sections of
`docs/superpowers/specs/2026-08-02-longbox-reader-design.md`), and is Engine
work only — independently testable without any UI, the same way the rest of
the Engine was built. Concretely fixes: read 10 pages in YACReader → open in
this app → see page 10. Read 10 more here, close → `library.ydb` shows 20.
Read further in YACReader → next time this app opens or browses to that
comic, it shows the newer value, not its own stale local copy.

## The model

`library.ydb` is the cross-app source of truth. This app's own Progress Store
is a fast local write buffer used *during* an active reading session (so page
navigation never waits on a write to a third-party, non-WAL database), pushed
back at defined checkpoints, and treated as authoritative only until that push
succeeds.

**Write direction (this app → `library.ydb`):** at a checkpoint — a comic is
closed, the user manually toggles read/unread, or the last page is reached
(auto-mark-read) — the Engine pushes the Progress Store's current
`currentPage`/`read` for that comic to its `comic_info` row, and sets
`hasBeenOpened = 1` and `lastTimeOpened = now`. Only these four columns are
ever touched; nothing about scanning, metadata, or any other table changes.

**Read direction (`library.ydb` → this app):** the library browser already
gets this for free — `ComicsInFolder`/`FindComicByPath` are live queries
against `library.ydb`, so browsing a folder always shows current data, no
caching involved. The gap is `comic.Session.Open`, which today calls
`progress.ImportIfMissing` — seed the local store once, then trust it
forever. That's exactly backwards for a comic someone kept reading in
YACReader after this app last touched it. The fix: at open time, take
`library.ydb`'s freshly-queried value as authoritative *unless* the local row
has a change that hasn't yet been successfully pushed — a per-comic flag
checked lazily at the moment a comic is opened, not a scheduled reconciliation
pass. This is the one piece of already-implemented, already-tested Engine
behavior this design changes, not just adds to.

## Data model change: `progress` table gains a pending flag

```sql
ALTER TABLE progress ADD COLUMN pending INTEGER NOT NULL DEFAULT 1;
```

- Applied idempotently: `Store.Open`'s existing `schemaSQL` uses `CREATE
  TABLE IF NOT EXISTS`, which doesn't retrofit a column onto an
  already-existing table, and naively re-running the `ALTER TABLE` above on
  an already-migrated database errors ("duplicate column"). `Open` checks
  first (e.g. `PRAGMA table_info(progress)`, or attempt-and-ignore the
  specific "duplicate column" error) so the migration is a no-op on a
  database that already has the column.
- Set to `1` (true) by `SetCurrentPage`/`SetRead` whenever they write a value
  that hasn't been pushed to `library.ydb` yet — i.e., both existing local
  write paths continue to work unchanged, they just also flip this flag as
  part of the same statement.
- Set to `0` (false) only by `SetSynced` (see below) — used both when a
  checkpoint push to `library.ydb` succeeds, and when `Session.Open` adopts
  `library.ydb`'s fresh value (which is, by definition, already in sync).
  `ImportIfMissing` is not part of this flow at all (see `comic.Session`
  changes below) and does not touch `pending`.
- A hash with no row at all is equivalent to "not pending" for the purposes of
  `Session.Open`'s decision (see below) — there's nothing local to protect.
- **One-time migration effect:** `DEFAULT 1` means every pre-existing local
  row becomes `pending` the moment this ships, so the first post-upgrade
  checkpoint for an already-tracked comic pushes local state to `library.ydb`
  even if `library.ydb` was updated more recently elsewhere (e.g. read
  further in YACReader before this app was ever upgraded). This is a
  deliberate, accepted one-time tradeoff — consistent with "local pending
  wins" (see Non-goals) — not an oversight; a `DEFAULT 0` would silently
  discard any progress this app already had locally but had never had reason
  to push before, which is worse.

## New `engine/progress` surface

- `IsPending(hash string) (bool, error)` — used by `Session.Open` to decide
  whether to trust the local row or refresh from `library.ydb`.
- `SetSynced(hash string, currentPage int, read bool) error` — unconditionally
  writes the given values and clears `pending`. Used both by `Session.Open`
  (to adopt `library.ydb`'s fresh value when nothing local is pending) and by
  the write-back path (to clear `pending` after a confirmed successful push —
  called with the same value just written, so the local row and `library.ydb`
  agree).
- Existing `SetCurrentPage`/`SetRead` are unchanged at the call site but now
  also set `pending = 1` internally.
- `ImportIfMissing` is removed from `Session.Open`'s path (see below) — it may
  still be useful as-is for other callers, so it doesn't need to be deleted,
  but nothing in the sync-aware path calls it anymore. It does not set
  `pending` (a row it inserts would get `pending = 1` from the column's
  default, same as any other insert) — harmless since it's unused by this
  design, but worth knowing if it's ever reused elsewhere.
- `cmd/enginecli` currently calls `comic.Open` with today's 5-argument
  signature (`main.go:132`) — adding a `*yacreader.Writer` parameter (see
  `comic.Session` changes below, including its `nil`-writer semantics) means
  every call site needs an extra argument, so updating it is part of this
  work, not a follow-up. Its bare-path mode (no `--library`) passes `nil`,
  matching that mode's existing "no YACReader-sourced progress" behavior;
  its `--library` mode opens a real `*yacreader.Writer` from the same path
  it already opens a `DB` from, and passes that.

## New `engine/yacreader` surface: writable connection

`Open` (in `engine/yacreader/db.go`) opens `library.ydb` with `mode=ro` in the
DSN — that connection is physically incapable of writing; SQLite enforces
this at the driver level. Write-back needs a second, separate connection:

- `OpenWriter(path string) (*Writer, error)` — opens the same file without
  `mode=ro`, with the same `busy_timeout` DSN pragma pattern `Open` already
  uses (`busyTimeoutMillis`, verified via the same eager pragma-readback
  check). A distinct type from `DB`, not a mode flag on it, so read and write
  access stay visibly separate at the type level. `(*Writer) Close() error`
  mirrors `(*DB) Close()` — caller-owned, closed the same way/at the same
  point in the caller's lifecycle as the paired `DB` (e.g. `enginecli`'s
  `--library` mode opens and closes both together).
- `(*Writer) WriteProgress(hash string, currentPage int, read bool) error` —
  `currentPage` is 0-based (same convention as everywhere else in the Engine);
  converts to YACReaderLibrary's 1-based on-disk convention with `+1` (the
  inverse of `yacToZeroBasedPage`) before writing. Runs a single targeted:

  ```sql
  UPDATE comic_info
  SET currentPage = ?, read = ?, hasBeenOpened = 1, lastTimeOpened = ?
  WHERE hash = ?
  ```

  Reuses the existing `isBusyOrLocked`/`wrapQueryErr`/`ErrLibraryBusy`
  machinery from `db.go` so callers detect lock contention the same way reads
  already do. If no row matches `hash` (e.g. the comic was removed from
  `library.ydb` by a rescan since this app last saw it), that's reported via a
  new sentinel, `ErrComicNotFound`, checkable with `errors.Is` the same way
  `ErrLibraryBusy` already is — see Error handling.
- `lastTimeOpened`'s on-disk type needs confirming against a real
  `library.ydb` before implementation — likely a Unix timestamp matching
  `currentPage`'s sibling columns, but verify rather than assume, the same
  way the 1-based `currentPage` convention was confirmed against YACReader's
  own source rather than guessed. `schema.go`'s trimmed `comic_info` fixture
  (used by `engine/yacreader`'s tests) doesn't currently have a
  `lastTimeOpened` column at all — it needs to be added there as part of this
  work, with whatever type is confirmed, or `WriteProgress`'s tests can't run
  against it.

## `comic.Session` changes

**Getting a `*yacreader.Writer` into `Session`.** `Session` currently has no
`yacreader`-related field, and `Open`'s signature
(`Open(path, hash string, yacCurrentPage int, yacRead bool, store
*progress.Store) (*Session, error)`) has no writer parameter. This adds one:
`Open(path, hash string, yacCurrentPage int, yacRead bool, store
*progress.Store, writer *yacreader.Writer) (*Session, error)`, stored as a new
`writer *yacreader.Writer` field alongside the existing `progress *progress.Store`
field, used by the checkpoint logic below. Since `Session`'s public API is,
per `CLAUDE.md`, "the entire public API surface a future UI will call," this
signature change is itself part of what the implementation plan needs to
land, before anything calling `comic.Open` can be updated to match.

**Shared checkpoint helper, and why it's exported.** `Close`, `MarkRead`,
`MarkUnread`, and the auto-mark-read branch inside `SetCurrentPage` (today,
`SetCurrentPage` calls `s.progress.SetRead` directly on reaching the last
page — a fourth, distinct call site, not routed through `MarkRead`) all need
the identical push-then-clear-pending sequence. Rather than repeat that logic
(and its nil-handling) four times, it lives in one function:

```go
// Checkpoint pushes hash's current local progress to library.ydb via writer,
// and on success marks it synced. writer may be nil, meaning this session
// has no library.ydb to sync with (e.g. comic.Open's caller has no library
// path, or an archive-only enginecli invocation) — Checkpoint is then a
// silent no-op, not an error.
func Checkpoint(store *progress.Store, writer *yacreader.Writer, hash string) error
```

It's exported (not a private method) specifically so a caller that already
wrote local progress *without* an open `Session` — e.g. the Fyne UI's grid
context-menu read/unread toggle, which deliberately calls
`progress.Store.SetRead` directly to avoid opening the archive — can invoke
the same push logic: `store.SetRead(hash, read)` followed by
`comic.Checkpoint(store, writer, hash)`. Internally, `Close`/`MarkRead`/
`MarkUnread`/the auto-mark-read branch all just call `Checkpoint(s.progress,
s.writer, s.hash)` after their existing local write.

**`writer` may be `nil` — one nil-check, one place.** Not every caller has a
`library.ydb` to write back to: `cmd/enginecli`'s bare-path `page` mode
("opens it directly, with no YACReader-sourced progress to import," per its
own doc comment in `main.go`) has no library path at all, and the existing
`engine/comic/session_test.go` suite's 7 call sites don't set up a backing
`library.ydb`. `Checkpoint` itself is where the nil-check lives (`if writer
== nil { return nil }`, before anything else), so all four internal call
sites and the exported grid-toggle use both get nil-safety for free, rather
than each needing to remember it separately. `MarkRead`/`MarkUnread`'s error
return continues to reflect a real (non-nil-writer) push failure — matching
the existing pattern where `SetCurrentPage` already reports a failed
`SetRead` on the last page as an error while still returning the
successfully-decoded page — but a nil writer never produces an error. This is
what lets all 7 existing tests, and `enginecli`'s bare-path mode, keep
working unmodified: passing `nil` for `writer` is a valid, supported way to
open a `Session`, not a gap to be retrofitted with synthetic `library.ydb`
fixtures. `enginecli`'s `--library` mode does have a real path, and passes a
real `*yacreader.Writer` opened from it, exercising the full checkpoint path
end-to-end (mirroring how it already exercises the YACReader-import path
today). This also means `engine/comic` now imports `engine/yacreader` (it
doesn't today) — a new, one-directional dependency edge, not a cycle,
since `yacreader` has no reason to import `comic`.

**`Open`:** the existing archive-open-and-validate steps
(`openArchive`, then the zero-recognized-pages check) run **first, unchanged**
— this order is locked in by `TestOpen_ZeroRecognizedPages` and
`TestOpen_FailedArchiveOpen_NoOrphanedProgressRow`
(`engine/comic/session_test.go`), which specifically guard against writing to
the progress store before the archive is confirmed valid. Only the step after
that — where `Open` currently calls `store.ImportIfMissing` — changes, to:

1. `pending, err := store.IsPending(hash)`
2. If `pending` (a local change hasn't been pushed yet) — behave as today:
   read the existing local row and use its `CurrentPage` as the starting
   point.
3. If not pending (no local row, or the local row is already synced) — call
   `store.SetSynced(hash, yacCurrentPage, yacRead)` to adopt `library.ydb`'s
   freshly-supplied value (the same `yacCurrentPage`/`yacRead` parameters
   `Open` already takes, sourced from the `yacreader.Comic` the caller just
   fetched) as the new local state, and use that as the starting point.

Everything after that (clamping to valid range, starting prefetch) is
unchanged.

**`Close`:** calls `Checkpoint(s.progress, s.writer, s.hash)` regardless of
whether `s.arc.Close()` itself succeeds or fails (the two are independent
operations). `Close`'s returned error remains solely `s.arc.Close()`'s
result, unchanged from today — `Checkpoint`'s error is discarded here (a
failed push is silent, never surfaces as `Close`'s error), leaving `pending =
1` to be retried at this comic's next checkpoint.

**`MarkRead`/`MarkUnread`:** after the existing local `SetRead` call, call
`Checkpoint(s.progress, s.writer, s.hash)` and, unlike `Close`, propagate a
non-nil result to the caller as an error — but the local state change is
never rolled back.

**`SetCurrentPage`/`NextPage`/`PrevPage`:** unchanged for ordinary page turns
— no checkpoint per page, only the local `SetCurrentPage` write (which now
also sets `pending = 1`, per the schema change above). When the last page is
reached, the existing auto-mark-read branch (`s.progress.SetRead(s.hash,
true)`) additionally calls `Checkpoint(s.progress, s.writer, s.hash)` right
after, the same way `MarkRead` does, so `currentPage` and `read` land in
`library.ydb` together at that moment; a push failure here is reported the
same way the existing `SetRead` failure already is (see `Session.SetCurrentPage`'s
current doc comment) — as a returned error alongside the still-valid,
already-decoded page.

This design is UI-agnostic on purpose: checkpoint logic lives inside
`Session` and the exported `Checkpoint` helper, not in a UI-side worker. Any
caller — the eventual Fyne engine worker, `enginecli`, a test, or a
Session-less grid toggle — gets correct sync behavior by calling
`Open`/`Close`/`MarkRead`/`MarkUnread`/`Checkpoint` as already documented.

## Retry semantics

`WriteProgress`'s connection carries the same `busy_timeout` (5000ms) the read
connection already uses, so brief contention resolves via SQLite's own
internal wait before returning an error at all. On top of that, a checkpoint
push gets a small number of additional application-level retries with short
backoff (exact count/backoff is an implementation detail, not a design
constraint). If it still fails, the row stays `pending`; the next time that
same comic hits a checkpoint (next close, next manual toggle), the push is
attempted again — because `Close`/`MarkRead`/`MarkUnread` always attempt a
push regardless of the current `pending` value, not only when transitioning
from `false`. There is deliberately no background sweep or startup
reconciliation pass (see Non-goals) — a comic that fails to sync and isn't
touched again for a while stays stale in `library.ydb` until it is.

## Error handling

- **Checkpoint push hits `SQLITE_BUSY`/`SQLITE_LOCKED` past retries** — row
  stays `pending`; no user-facing error from `Close`, a returned (but
  non-reverting) error from `MarkRead`/`MarkUnread`, per above.
- **`hash` not found in `comic_info`** (comic removed from `library.ydb` since
  this app last saw it, e.g. by a rescan after a file was deleted) —
  `WriteProgress` returns `ErrComicNotFound` (an `errors.Is`-checkable
  sentinel, distinct from lock/contention errors); the caller leaves the row
  `pending` (harmless — it will simply keep failing the same way on future
  checkpoints for a comic that's genuinely gone, which is an acceptable,
  low-cost outcome rather than one that needs active cleanup).
- **Local Progress Store row missing/corrupt at `Open` time** — already
  covered by the parent design doc's Error Handling section: treated as
  "nothing pending," so `library.ydb`'s value is trusted, same as any other
  not-pending case.

## Testing strategy

- `engine/progress` — unit tests for the `pending` flag's transitions:
  `SetCurrentPage`/`SetRead` set it, `SetSynced` clears it, `IsPending`
  reflects both a missing row and an explicitly-cleared one as "not pending."
- `engine/yacreader` — first extend `schema.go`'s trimmed `comic_info`
  fixture with a `lastTimeOpened` column (its confirmed real type), since
  `WriteProgress` can't be tested against a fixture missing a column it
  writes to. Then unit tests for `OpenWriter`/`WriteProgress`: confirms only
  the four target columns change, confirms the 0-based→1-based conversion is
  the exact inverse of `yacToZeroBasedPage`, confirms a missing hash returns
  `ErrComicNotFound` (distinct from a lock error), and reuses the project's
  established pattern (see `engine/yacreader/db_test.go`) of testing real
  `SQLITE_BUSY` contention with a genuine concurrent writer, not a mocked
  error.
- `engine/comic` — the 7 existing `session_test.go` call sites keep passing
  `nil` for the new `writer` parameter and are expected to pass unmodified
  (proves nil-writer sessions remain fully supported, not just a fallback).
  New tests cover: `Open`'s pending-vs-not-pending branch (verifying the
  existing archive-validation-before-progress-store-write order from
  `TestOpen_ZeroRecognizedPages`/`TestOpen_FailedArchiveOpen_NoOrphanedProgressRow`
  still holds); `Close`/`MarkRead`/`MarkUnread`'s checkpoint push against a
  real `*yacreader.Writer`, including the failure path (push fails, local
  state is still correct, `pending` stays set, and a later retry succeeds);
  and `Close`/`MarkRead`/`MarkUnread` against a `nil` writer, confirming the
  checkpoint is silently skipped and behavior otherwise matches today. Also
  covers calling the exported `Checkpoint` directly against a local row
  written via `store.SetRead` with no `Session` ever opened — the path the
  Fyne UI's grid context-menu toggle needs (see Non-goals).
- A `-race` run, per this codebase's established practice for anything
  touching `engine/cache` or `engine/progress` or opening a `*sql.DB`.

## Non-goals

- **No background reconciliation or startup sweep.** Sync happens lazily, at
  the existing checkpoints and at `Open` time — never a scheduled pass over
  the whole library. A comic that fails to push and isn't reopened stays
  stale until it is; revisit only if this proves painful in practice.
- **No conflict resolution beyond "local pending wins, otherwise remote
  wins."** No merge of concurrent edits from both apps at once — not expected
  to be a realistic scenario since in practice only one app is being actively
  read through at a time.
- **No changes to any `comic_info` columns other than the four listed**, and
  no changes to any other table.
- **Reconciling `docs/superpowers/specs/2026-08-03-fyne-ui-design.md` is out
  of scope for this doc.** That spec's grid context-menu read/unread flow
  currently calls `progress.Store.SetRead`/`ImportIfMissing` directly (predating
  this design) and needs a follow-up pass to call the exported `Checkpoint`
  helper afterward, plus pick up `Open`'s new `writer` parameter — tracked
  separately, not addressed here since no Fyne code exists yet to reconcile
  against.
