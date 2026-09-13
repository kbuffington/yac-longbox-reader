# Folder-Aware "Select Next Unread" — Design

## Goal

"Select next unread in folder" (todo item, `docs/superpowers/plans/2026-08-02-comic-engine.md` era) currently
only considers a folder's *direct comics*: entering a folder selects the comic right after the last one
read, ignoring subfolders entirely (`nextUnreadComicIndex`, `internal/library/view.go`). This means reading
interleaved across nested folders — read a couple issues in folder A, detour into a subfolder B and read a
couple issues there, come back to A — loses track of B: re-entering A re-selects A's own next comic, never
B, even though B still has unread issues and was the most recently active branch.

This design makes folder entry recursively resume wherever reading activity was *most recently* active,
persisted across app restarts: read A-1 (selects A-2) → go to B (5 issues total), read B-1/B-2 → re-enter A
at any point → B is auto-selected (B-3 through B-5 are still unread, and B was the most recently touched
branch) → read A-2 → re-enter A → A-3 is now selected (A itself was more recently touched than B). Whether
"read" here means opened-and-closed or fully completed doesn't change the outcome — the resume pointer is
bumped by closing an opened comic either way (see the write-path touch trigger below); what matters for
whether B stays selectable is only that B still has *some* unread issue left in its subtree, which B-3
through B-5 guarantee regardless.

## Current behavior (unchanged parts)

`nextUnreadComicIndex` (direct comics only, position-based: next comic after the last `Read` one, with a
fallback to the first unread comic anywhere in the list if that position is invalid) stays exactly as-is
and continues to be used as one of the fallback tiers below. `folderChildMemory`/`restoreRememberedChild`
(in-memory, per-session, "last folder manually descended into") is also unchanged — it remains the final
fallback when nothing below produces a selection, exactly as it does today.

## Data model

A new table in `engine/progress`'s existing SQLite store (the app's own fast local write buffer — this is
thematically the same kind of reading-progress bookkeeping already living there):

```sql
CREATE TABLE IF NOT EXISTS folder_resume (
    library_dir TEXT NOT NULL,
    folder_path TEXT NOT NULL,
    child_kind  TEXT NOT NULL,   -- 'comic' or 'folder'
    child_key   TEXT NOT NULL,   -- comic hash, or child folder's path
    PRIMARY KEY (library_dir, folder_path)
);
```

Folders are keyed by `(library_dir, folder_path)`, not by YACReaderLibrary's internal folder ID.
`docs/superpowers/plans/2026-08-04-remember-last-folder.md` and the existing bookmarks feature
(`BookmarkEntry{LibraryDir, Path}`) both already treat folder *path* as the only durable cross-rescan
folder identity in this codebase — the same reason `engine/progress` itself keys comics by content hash,
not YACReader's internal comic ID. `library_dir` disambiguates identically-pathed folders across different
libraries, since `progress.db` is a single store shared by every configured library (see
`cmd/longbox-reader/main.go`'s `progressPath`), not one file per library.

No timestamp column: a folder's row is always overwritten on every touch, so the stored row already *is*
the most-recently-touched child — nothing ever needs to compare timestamps against it.

`Store` gains:

```go
func (s *Store) SetFolderResume(libraryDir, folderPath string, kind ResumeKind, key string) error
func (s *Store) GetFolderResume(libraryDir, folderPath string) (kind ResumeKind, key string, ok bool, err error)
```

`ResumeKind` is a small string-backed enum (`ResumeComic`, `ResumeFolder`).

## Write path

`engine/yacreader` gains one query:

```go
// FolderAncestors returns folderID's own (id, path) plus every ancestor's,
// walking up to the library root, in that order (leaf first).
func (db *DB) FolderAncestors(folderID int64) ([]Folder, error)
```

Implemented as a single `WITH RECURSIVE` CTE over the `folder` table (id, parentId, path), rather than N
round trips walking `ParentID` one level at a time. This library's root folder is **self-referential**
(`parentId == id`), an existing documented convention (`internal/library/tree.go`'s `BuildTree`), not a
dedicated "is root" column — a naive recursive step that keeps joining `folder.id = prev.parentId` would
loop forever once it reaches the root. The recursive step must gate on the *anchor* row instead of the
newly-joined one, so root gets included exactly once and recursion then stops:

```sql
WITH RECURSIVE ancestors(id, parentId, name, path, firstChildHash) AS (
    SELECT id, parentId, name, path, firstChildHash FROM folder WHERE id = ?
    UNION ALL
    SELECT f.id, f.parentId, f.name, f.path, f.firstChildHash
    FROM folder f JOIN ancestors a ON f.id = a.parentId
    WHERE a.id != a.parentId
)
SELECT id, parentId, name, path, firstChildHash FROM ancestors;
```

Selects the full column set (matching `FolderTree`'s own query) so each returned `Folder` is fully
populated, not just the `ID`/`Path` fields `bumpFolderResume` itself needs. Calling this with `folderID`
already equal to the root's own ID returns just that one row (root has no further ancestors) — the case
the Testing section below calls out.

`enginestate.State` gains two fields, both set alongside `s.session` in `OpenComic`: `sessionFolderID
int64` (the `yacreader.Comic` passed in already carries `FolderID`) and `sessionHash string` (the same
`Comic.Hash` — needed because `comic.Session`'s own `hash` field is unexported with no accessor, and
`State` doesn't otherwise retain it once `OpenComic` returns). `CloseComic`, after `s.session.Close()`
returns (matching the "any close of an opened comic" trigger, not grid-based `SetRead`/`ClearProgress`,
which stay exactly as they are today), calls a new internal helper:

```go
func (s *State) bumpFolderResume(folderID int64, hash string) error
```

which calls `FolderAncestors(folderID)` and walks the returned chain outward: the comic's own folder's row
becomes `{kind: comic, key: hash}`; each ancestor beyond that becomes `{kind: folder, key: <path of the
child folder just walked from>}`, all the way to the library root. A shallow walk in practice (typical
nesting is a handful of levels) — cheap regardless of library size, and done once per comic close, not per
page turn. Its error is swallowed at the `CloseComic` call site (`_ = s.bumpFolderResume(...)`), the same
way `Session.Close` already swallows `Checkpoint`'s own error (`engine/comic/session.go`) — resume tracking
is best-effort bookkeeping, not part of `CloseComic`'s success/failure contract.

## Read path

Replaces `selectNextUnreadComic`'s body. Run when entering folder F with "Select next unread in folder" on
(same call site as today, `refreshComicsAndGrid`, before `restoreRememberedChild`).

**Threading:** `State.FolderResumeChild` is a real SQLite read against `progress.db`, so it cannot be
called from `refreshComicsAndGrid`'s `v.dispatch(...)` closure — that closure runs on the Fyne UI goroutine
(`dispatch` is `fyne.Do`), and every other Engine/SQLite call in this package (`ComicsInFolder`,
`FolderComicCounts`, `SetRead`, etc.) is deliberately confined to the background `do` closure passed to
`worker.Submit`, never the dispatch callback (see `internal/engineworker/worker.go` and the prior
"synchronous work froze the whole window" bug this pattern exists to avoid). The resume-pointer fetch
therefore joins `comics`/`counts` as a third field on `refreshComicsAndGrid`'s existing `comicsAndCounts`
result struct — fetched in the same background `do` closure — and only the pure in-memory selection logic
below (steps 2-6, over already-fetched data) runs inside the dispatch callback.

1. **Look up F's resume pointer**, fetched via `State.FolderResumeChild(F.Path)` (wraps
   `Store.GetFolderResume`) inside `refreshComicsAndGrid`'s background closure — a new method on both
   `enginestate.State` and the `Engine` interface `internal/library/view.go` already defines
   (`FolderTree`/`ComicsInFolder`/`FolderComicCounts`/`CoverPath`/`SetRead`/`ClearProgress`/
   `SetFolderRead`), whose `fakeEngine` test double will need the new method too. Signature TBD at plan
   time (whether `ResumeKind` crosses into `internal/library` as-is or is translated into a shape more
   local to this package, similar to `view.go`'s own `selectedItemKey{isFolder, folderID, hash}`).
2. **Comic pointer** (`kind=comic`, hash `C`): locate `C` among F's *direct* comics in natural order. The
   pointer is bumped on every close regardless of whether `C` was actually finished (see the write-path
   touch trigger above), so if `C` itself is still unread, `C` *is* the target — select it directly,
   matching `nextUnreadComicIndex`'s own "in-progress comic still selected" rule (only the comic *before*
   the target needs to be fully `Read`). Only when `C` is already `Read` does the target become the next
   unread comic after that position, reusing `nextUnreadComicIndex`'s existing position-based fallback
   (skip to the first unread comic anywhere in F's direct comics if the immediate next slot doesn't exist
   or is already read). `nextUnreadComicIndex` itself needs a small signature change to take this anchor
   position as a parameter (falling back to its current from-scratch scan only when there's no anchor at
   all — the cold-start case in step 4/5 below), rather than always deriving the anchor by scanning for the
   last `Read` comic. Also falls to step 4 if `C` no longer appears among F's direct comics at all
   (moved/deleted since the pointer was recorded — the comic-pointer analogue of step 3's "folder path no
   longer exists" case). Found → select, done.
3. **Folder pointer** (`kind=folder`, path `B`): if `B` still exists among F's children (as a `Node` with
   its own `ID`) and `folderProgress[B.ID].complete < folderProgress[B.ID].total` (still has unread content
   anywhere in its subtree — the same aggregate already computed for progress bars, keyed by folder ID,
   see `folderprogress.go`) → select `B` itself, done. Entering `B` later re-runs this same algorithm one
   level down, so a deeper resume (B's own
   memory of *its* last-touched child) is honored automatically without F needing to know about it.
4. **Exhausted or stale target** (step 2 found nothing, or step 3's folder is gone or fully read): fall
   back to today's cold-start rule — first unread comic among F's direct comics, natural order, ignoring
   subfolders (`nextUnreadComicIndex` with no anchor, its existing zero-`Read`-comics behavior).
5. **Still nothing** (e.g. F has no direct comics at all, only subfolders): new final fallback — the first
   direct subfolder, natural order, with `folderProgress.complete < total`. Select it, done.
6. **Nothing found anywhere**: no selection, exactly as today — `restoreRememberedChild` still runs as the
   last resort, unchanged.

Steps 2-6 are pure logic over already-loaded data (`v.cachedItems`, `v.comics`, the in-memory folder tree,
and `folderProgress`) — the only SQLite access this feature adds to the View's folder-entry path is the
single `State.FolderResumeChild` call in step 1, and (per the Threading note above) that call is bundled
into the existing background fetch, not issued from the dispatch callback.

## Non-goals

- Grid-based "Mark as read"/"Mark as unread"/"Mark folder as read" context-menu actions do not update the
  resume pointer — only closing an opened comic does (per the touch-trigger decision above).
- No change to the cold-start case when nothing has ever been touched in F at all and F *does* have direct
  comics — that still ignores subfolders entirely (step 4/existing `nextUnreadComicIndex` zero-history
  behavior), matching the existing "enter A fresh, get A-1" behavior.
- No UI-visible indication of *why* a given item was auto-selected (no "resuming here" badge or similar).
- No pruning of `folder_resume` rows for deleted/renamed folders — a stale row is simply never matched at
  read time (the path lookup fails) and falls through the tiers above, same graceful-degradation spirit as
  `remember-last-folder`'s own fallback-to-root behavior.

## Testing

- `engine/progress`: `SetFolderResume`/`GetFolderResume` round-trip, overwrite-on-second-call, `ok=false`
  for an unset `(library_dir, folder_path)`, and no cross-`library_dir` collision for the same path.
- `engine/yacreader`: `FolderAncestors` against a real nested-folder fixture (leaf, one level, several
  levels, and the library root itself returning just itself).
- `enginestate`: open a comic several levels deep, close it, assert every ancestor's `folder_resume` row
  landed correctly; a second close elsewhere overwrites a shared ancestor's row instead of leaving stale
  data.
- `internal/library`: table-driven tests for the new read-path selection function (steps 2-6 above),
  covering: comic-pointer happy path, comic-pointer exhausted-falls-back-to-cold-start,
  comic-pointer-hash-no-longer-exists-falls-back (symmetric with the folder case below), folder-pointer
  happy path, folder-pointer-now-exhausted-falls-back, folder-pointer-path-no-longer-exists-falls-back, no
  direct comics at all (step 5), and nothing recorded anywhere (step 6, matches today's no-op) — no
  SQLite/Fyne involved, same style as the existing `nextUnreadComicIndex` tests.
- One end-to-end-ish test reproducing the exact scenario from this design's Goal section: A-1 read → A-2
  selected; open+close B-1, B-2; re-enter A → B selected; open+close A-2; re-enter A → A-3 selected.
