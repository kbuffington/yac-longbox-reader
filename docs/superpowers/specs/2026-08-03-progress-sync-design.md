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

- Set to `1` (true) by `SetCurrentPage`/`SetRead`/`ImportIfMissing`'s
  replacement whenever they write a value that hasn't been pushed to
  `library.ydb` yet — i.e., every existing local write path continues to work
  unchanged, it just also flips this flag as part of the same statement.
- Set to `0` (false) only by the new call that marks a successful push back to
  `library.ydb`.
- A hash with no row at all is equivalent to "not pending" for the purposes of
  `Session.Open`'s decision (see below) — there's nothing local to protect.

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
  still be useful as-is for other callers (e.g. `enginecli`), so it doesn't
  need to be deleted, but nothing in the sync-aware path calls it anymore.

## New `engine/yacreader` surface: writable connection

`Open` (in `engine/yacreader/db.go`) opens `library.ydb` with `mode=ro` in the
DSN — that connection is physically incapable of writing; SQLite enforces
this at the driver level. Write-back needs a second, separate connection:

- `OpenWriter(path string) (*Writer, error)` — opens the same file without
  `mode=ro`, with the same `busy_timeout` DSN pragma pattern `Open` already
  uses (`busyTimeoutMillis`, verified via the same eager pragma-readback
  check). A distinct type from `DB`, not a mode flag on it, so read and write
  access stay visibly separate at the type level.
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
  `library.ydb` by a rescan since this app last saw it), that's reported as a
  distinct "not found" condition, not an error — see Error handling.
- `lastTimeOpened`'s on-disk type needs confirming against a real
  `library.ydb` before implementation (the trimmed schema in `schema.go`
  doesn't currently select it, since no read path has needed it) — likely a
  Unix timestamp matching `currentPage`'s sibling columns, but verify rather
  than assume, the same way the 1-based `currentPage` convention was
  confirmed against YACReader's own source rather than guessed.

## `comic.Session` changes

**`Open`:** replace the `ImportIfMissing` call with:

1. `pending, err := store.IsPending(hash)`
2. If `pending` (a local change hasn't been pushed yet) — behave as today:
   read the existing local row and use its `CurrentPage` as the starting
   point.
3. If not pending (no local row, or the local row is already synced) — call
   `store.SetSynced(hash, yacCurrentPage, yacRead)` to adopt `library.ydb`'s
   freshly-supplied value (the same `yacCurrentPage`/`yacRead` parameters
   `Open` already takes, sourced from the `yacreader.Comic` the caller just
   fetched) as the new local state, and use that as the starting point.
4. Continue as today: clamp to valid range, open the archive, start prefetch.

**`Close`:** after closing the archive, attempt a checkpoint push — read the
local row, call `WriteProgress`, and on success call `store.SetSynced` with
the same values to clear `pending`. A failed push is not returned as an error
from `Close` (closing must still succeed and release the archive handle); it
leaves `pending = 1`, to be retried at this comic's next checkpoint.

**`MarkRead`/`MarkUnread`:** after the existing local `SetRead` call, attempt
the same checkpoint push. Unlike `Close`, these *do* propagate a push failure
to the caller as an error (matching the existing pattern where
`SetCurrentPage` already reports a failed `SetRead` on the last page as an
error while still returning the successfully-decoded page) — but the local
state change is never rolled back.

**`SetCurrentPage`/`NextPage`/`PrevPage`:** unchanged for ordinary page turns
— no checkpoint push per page, only the local `SetCurrentPage` write (which
now also sets `pending = 1`, per the schema change above). When the last page
is reached, the existing auto-mark-read path now also triggers the same
checkpoint push described under `MarkRead` (both `currentPage` and `read`
land in `library.ydb` together at that moment).

This design is UI-agnostic on purpose: checkpoint logic lives inside
`Session`, not in a UI-side worker. Any caller — the eventual Fyne engine
worker, `enginecli`, or a test — gets correct sync behavior automatically by
calling `Open`/`Close`/`MarkRead`/`MarkUnread` as already documented.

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
  `WriteProgress` reports this distinctly from a lock/contention error; the
  caller leaves the row `pending` (harmless — it will simply keep failing the
  same way on future checkpoints for a comic that's genuinely gone, which is
  an acceptable, low-cost outcome rather than one that needs active cleanup).
- **Local Progress Store row missing/corrupt at `Open` time** — already
  covered by the parent design doc's Error Handling section: treated as
  "nothing pending," so `library.ydb`'s value is trusted, same as any other
  not-pending case.

## Testing strategy

- `engine/progress` — unit tests for the `pending` flag's transitions:
  `SetCurrentPage`/`SetRead` set it, `SetSynced` clears it, `IsPending`
  reflects both a missing row and an explicitly-cleared one as "not pending."
- `engine/yacreader` — unit tests for `OpenWriter`/`WriteProgress` against the
  existing synthetic schema fixture: confirms only the four target columns
  change, confirms the 0-based→1-based conversion is the exact inverse of
  `yacToZeroBasedPage`, confirms "hash not found" is reported distinctly from
  a lock error, and reuses the project's established pattern (see
  `engine/yacreader/db_test.go`) of testing real `SQLITE_BUSY` contention with
  a genuine concurrent writer, not a mocked error.
- `engine/comic` — unit tests for `Open`'s pending-vs-not-pending branch,
  and for `Close`/`MarkRead`/`MarkUnread`'s checkpoint push including the
  failure path (push fails, local state is still correct, `pending` stays
  set, and a later retry succeeds).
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
