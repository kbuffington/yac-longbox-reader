# Unindexed Comics Detection — Design

## Goal

`library.ydb`'s folder tree and comic list only reflect whatever YACReaderLibrary last scanned. A comic
dropped into the library folder on disk — or a whole new subfolder of comics — is invisible in
longbox-reader until the user switches to YACReaderLibrary and runs a rescan there. This design adds
detection of that gap: as the Library view is browsed, it also checks the filesystem directly and surfaces
anything found that `library.ydb` doesn't know about yet — both new files inside an already-known folder,
and entire folders YACReaderLibrary has no row for at all.

Decisions already settled (see the design conversation): detection covers brand-new folders, not just new
files in known ones; it runs lazily, scanning a folder's on-disk contents only when that folder is actually
browsed (matching the existing lazy `ComicsInFolder`-per-navigation pattern), rather than one eager walk at
library-open; unindexed items are shown inline in the grid/tree, natural-sorted alongside real ones, marked
with a visual badge rather than segregated into a separate section; and an unindexed comic is openable and
readable in the Reader, but with no progress tracking at all (no page/read persistence, since there's no
`library.ydb` hash to key it on) until YACReaderLibrary actually indexes it.

## engine/archive: exported extension check

`engine/comic/session.go`'s `openArchive` already dispatches on `.cbz`/`.cbr`; the new disk scan needs the
same list to decide which files even count as comics, so the check moves into `engine/archive` as the single
source of truth (mirroring `isImageName`'s existing role for page entries inside an archive):

```go
// IsComicArchive reports whether name's extension is a recognized comic
// archive type (.cbz/.cbr) -- the same set Open (via OpenZip/OpenRar)
// supports. Exported so callers outside this package (engine/localscan's
// disk scan) can filter to the same set without duplicating it.
func IsComicArchive(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".cbz", ".cbr":
		return true
	default:
		return false
	}
}
```

`engine/comic/session.go`'s `openArchive` is rewritten to use it instead of repeating the list:

```go
func openArchive(path string) (archive.Archive, error) {
	if !archive.IsComicArchive(path) {
		return nil, fmt.Errorf("unsupported comic archive type: %s", path)
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cbz":
		return archive.OpenZip(path)
	default: // ".cbr", guaranteed by IsComicArchive above
		return archive.OpenRar(path)
	}
}
```

## engine/localscan (new package)

A small, Fyne-free package doing exactly one thing: list what's on disk at a folder path that isn't in the
caller's already-known set.

```go
package localscan

// Result is what Scan found at a folder that the caller's knownDirs/
// knownFiles didn't already account for.
type Result struct {
	Dirs  []string // subdirectory names
	Files []string // comic archive file names (archive.IsComicArchive)
}

// Scan reads dirPath's immediate contents (no recursion) and reports every
// subdirectory and comic archive file not present in knownDirs/knownFiles
// (exact name match), skipping dot-prefixed directory names entirely --
// most importantly library.ydb's own ".yacreaderlibrary" metadata folder,
// which sits as a direct sibling of the library root's real comic folders
// (confirmed against internal/enginestate's own test fixture) and would
// otherwise show up as a spurious "unindexed folder" every time the root
// is scanned. A general dot-prefix rule, not a name specifically pinned to
// ".yacreaderlibrary", so it also incidentally guards against other hidden-
// directory noise a library root could contain. A dirPath that can't be
// read (removed since the caller last knew about it, permissions, a
// network share hiccup) reports a zero Result and no error: a stale/
// inaccessible local read is treated as "nothing extra found," not a fatal
// error for the whole folder view -- same "reads degrade gracefully"
// spirit as engine/yacreader.DB ignoring maintenance/repair locks.
func Scan(dirPath string, knownDirs, knownFiles map[string]bool) (Result, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return Result{}, nil
	}
	var res Result
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			if strings.HasPrefix(name, ".") {
				continue
			}
			if !knownDirs[name] {
				res.Dirs = append(res.Dirs, name)
			}
			continue
		}
		if archive.IsComicArchive(name) && !knownFiles[name] {
			res.Files = append(res.Files, name)
		}
	}
	return res, nil
}
```

No recursion: the caller (Library view) drives depth by scanning again each time it descends into a folder
— real or synthetic — matching the existing lazy per-folder browsing model instead of one big upfront walk.

`knownDirs`/`knownFiles` matching is an exact, case-sensitive string comparison. On Windows (NTFS is
case-insensitive but case-preserving) a `library.ydb` `fileName` that differs from the on-disk name only in
case would false-positive as "unindexed" — accepted as a non-issue in practice, since both names originate
from the same filesystem and YACReaderLibrary's own scan already recorded whatever casing was actually on
disk at scan time.

## engine/comic: OpenUntracked

`Session.Open` requires a hash to key progress/write-back on; an unindexed comic has neither, so it needs a
separate, lighter constructor rather than threading a "skip progress" flag through `Open` itself:

```go
// OpenUntracked opens path for reading with no progress tracking -- no
// local Progress Store row, no library.ydb write-back, since neither
// exists for a comic library.ydb hasn't indexed yet (there's no content
// hash to key either one on). Navigation, the decoded-page cache, and
// prefetch all work exactly as with Open; SetCurrentPage/MarkRead/
// MarkUnread silently skip their progress/checkpoint side effects instead
// of persisting anything (see their own s.progress == nil checks below).
func OpenUntracked(path string) (*Session, error) {
	arc, err := openArchive(path)
	if err != nil {
		return nil, err
	}
	if len(arc.Pages()) == 0 {
		arc.Close()
		return nil, fmt.Errorf("no readable pages in archive: %s", path)
	}

	c := cache.NewLRU(lookahead + lookbehind + 1)
	dc := &displayCap{}
	pf := cache.NewPrefetcher(pageDecoder{arc: arc, cap: dc}, c, 2)
	s := &Session{arc: arc, cache: c, prefetch: pf, displayCap: dc}
	s.prefetchForward(0)
	return s, nil
}
```

`progress`/`writer`/`hash` are left at their zero values (`nil`, `nil`, `""`). `Checkpoint` already no-ops on
`writer == nil`, so `Close`/`MarkRead`/`MarkUnread`'s existing `Checkpoint(...)` calls are safe unchanged.
`SetCurrentPage` is the one place that touches `s.progress` directly (three separate call sites: the page-
position write itself, plus the auto-mark-read/-unread branches) — rather than guard each separately, it
gets one early return right after the decode, before any of those:

```go
func (s *Session) SetCurrentPage(i int) (image.Image, error) {
	if i < 0 || i >= s.PageCount() {
		return nil, fmt.Errorf("page index %d out of range (0-%d)", i, s.PageCount()-1)
	}
	data, loadErr := s.pageImage(i)
	if s.progress == nil {
		s.current = i
		s.prefetchForward(i)
		return data, loadErr
	}
	// ... existing body unchanged from here
```

`MarkRead`/`MarkUnread` each get the same one-line guard at the top (`if s.progress == nil { return nil }`).
Neither has a live production call site today (auto-mark-read on reaching the last page goes through
`SetCurrentPage`'s own internal branch, not a separate `MarkRead()` call — see `internal/reader`'s
`syncCurrentPageForSpread`) — the interface method exists for `internal/reader`'s `fakeEngine` test double and
as a general Engine capability, and the guard is cheap insurance against a nil-pointer panic if anything ever
does call it on an untracked session, not a fix for a currently-reachable bug.

## internal/enginestate: ScanFolder, OpenUnindexedComic

```go
// ScanFolder reports subdirectories/comic files on disk directly inside
// folderPath that aren't in knownDirs/knownFiles -- see
// engine/localscan.Scan. folderPath is library-relative (e.g. "/Saga"),
// resolved the same way OpenComic resolves a comic's path.
func (s *State) ScanFolder(folderPath string, knownDirs, knownFiles map[string]bool) (localscan.Result, error) {
	libraryRoot := filepath.Dir(s.libraryDir)
	return localscan.Scan(filepath.Join(libraryRoot, folderPath), knownDirs, knownFiles)
}

// OpenUnindexedComic opens the comic file fileName directly inside
// folderPath for reading, with no progress tracking (see
// comic.OpenUntracked) -- for a comic engine/localscan found that
// library.ydb hasn't indexed yet.
func (s *State) OpenUnindexedComic(folderPath, fileName string) (image.Image, error) {
	if s.session != nil {
		return nil, fmt.Errorf("a comic is already open (close it first)")
	}
	libraryRoot := filepath.Dir(s.libraryDir)
	path := filepath.Join(libraryRoot, folderPath, fileName)
	sess, err := comic.OpenUntracked(path)
	if err != nil {
		return nil, err
	}
	img, err := sess.CurrentPageImage()
	if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
		sess.Close()
		return nil, err
	}
	s.session = sess
	s.sessionUntracked = true
	return img, err
}
```

`State` gains a `sessionUntracked bool` field, set by `OpenUnindexedComic` (and left `false` by the normal
`OpenComic`). `CloseComic` checks it before bumping folder-resume, since an untracked session has no hash to
key a resume pointer on:

```go
func (s *State) CloseComic() error {
	if s.session == nil {
		return nil
	}
	err := s.session.Close()
	untracked := s.sessionUntracked
	folderID, hash := s.sessionFolderID, s.sessionHash
	s.session, s.sessionUntracked = nil, false
	if !untracked {
		_ = s.bumpFolderResume(folderID, hash)
	}
	return err
}
```

## internal/library: tree, grid items, and the scan/browse wiring

**`Node` (tree.go)** gains a flag for a synthetic, disk-only folder:

```go
type Node struct {
	yacreader.Folder
	Children  []*Node
	// Unindexed marks a folder engine/localscan found on disk with no
	// matching row in library.ydb's folder table -- Folder.ID/ParentID
	// are always zero here and must never be used for a DB lookup
	// (FolderComicCounts, ComicsInFolder, FolderResumeChild, etc.).
	Unindexed bool
}
```

A small helper alongside it builds a synthetic child's path, matching the "/" root-normalization
`subtreePathPrefix` (query.go) already does for the same reason:

```go
func childFolderPath(parentPath, name string) string {
	if parentPath == "/" {
		return "/" + name
	}
	return parentPath + "/" + name
}
```

**A parallel comic type (view.go, next to `gridItem`)** for a file with no `comic_info` row:

```go
// UnindexedComic identifies a comic archive found on disk that library.ydb
// hasn't indexed yet -- no hash, no cover, no read/progress state.
type UnindexedComic struct {
	Name       string // file name, e.g. "Saga 05.cbz"
	FolderPath string // library-relative path of the folder it's directly inside
}
```

`gridItem` gets a third variant:

```go
type gridItem struct {
	folder         *Node
	comic          *yacreader.Comic
	unindexedComic *UnindexedComic
	displayLabel   string // comics only (both kinds)
}
```

**Folder identity switches from ID to Path.** Every synthetic `Node` has `ID == 0` (there's no row to draw a
real ID from), so *two or more* unindexed folders in the same listing — a scenario this design explicitly
targets — would collide under today's ID-based identity: `selectedItemKey{isFolder: true, folderID:
item.folder.ID}` (view.go's `keyOf`) and `folderChildMemory map[int64]int64` (`v.folderChildMemory[current.ID]
= n.ID`, consulted by `restoreRememberedChild`) both assume a folder's ID uniquely identifies it. `Path` is
already this codebase's durable folder identity where ID isn't reliable enough — the exact reasoning
`docs/superpowers/specs/2026-08-30-folder-aware-next-unread-design.md`'s `folder_resume` table gives for
keying folders by `(library_dir, folder_path)` instead of YACReaderLibrary's internal ID — and unlike ID,
`Path` is always unique per folder, real or synthetic. So folder identity switches to `Path` everywhere it's
used for identity (not for DB access, which real folders still use `ID` for as today):

- `selectedItemKey`'s `folderID int64` field becomes `folderPath string`; `keyOf`'s folder branch becomes
  `selectedItemKey{isFolder: true, folderPath: item.folder.Path}`.
- `folderChildMemory` becomes `map[string]string` (parent path → child path); `openFolder`'s
  `v.folderChildMemory[current.ID] = n.ID` becomes `v.folderChildMemory[current.Path] = n.Path`;
  `restoreRememberedChild(parentID int64)` becomes `restoreRememberedChild(parentPath string)`, looking up
  `v.folderChildMemory[parentPath]` and building `selectedItemKey{isFolder: true, folderPath: childPath}`;
  its call site in `refreshComicsAndGrid` passes `current.Path` instead of `current.ID`.
- `New`'s `folderChildMemory: make(map[int64]int64)` becomes `make(map[string]string)`.

`keyOf`'s comic branch also gets the `unindexedComic` case, keyed by `FolderPath+"/"+Name` (unique for the
same reason a real comic's hash is: no two files share a path).

`v.folderProgress` (keyed by real folder ID, from `FolderComicCounts`) is untouched by this — it's a plain
map lookup for aggregate stats, not an identity comparison, and a synthetic folder simply has no entry
(zero-value `folderProgress`, rendering no progress bar, which is the intended behavior anyway).

**`buildItems`** takes the current folder's scan results (see below) alongside its existing `comics`
parameter, builds synthetic `*Node`/`UnindexedComic` entries from the raw names, and natural-sorts them into
the same list as real folders/comics — no separate section, per the "inline, badged" decision. Real and
unindexed comics share one sort pass (both reduce to a name string for `archive.NaturalLess`); real and
synthetic folders share the existing `Children` sort pass, `Node.Name` already being set on synthetic ones.

**`View.refreshComicsAndGrid`** is where a folder's contents get (re-)fetched every time it's entered or
returned to — this is the natural hook for the scan, run in the same background `worker.Submit` closure as
the existing `ComicsInFolder`/`FolderComicCounts`/`FolderResumeChild` calls. It branches on `current.Unindexed`:

- **Real folder:** fetch comics/counts/resume as today, then call `ScanFolder(current.Path, knownDirs,
  knownFiles)` where `knownDirs` is `current.Children`'s names and `knownFiles` is the fetched comics'
  `FileName`s — the scan reports only what's genuinely extra.
- **Synthetic (`Unindexed`) folder:** skip `ComicsInFolder`/`FolderComicCounts`/`FolderResumeChild` entirely
  (folder ID is 0, meaningless to the DB) — there are no real comics here (`v.comics = nil`). `v.folderProgress`
  itself is left as whatever it already was (`FolderComicCounts` is a whole-library query, not scoped to the
  current folder, so it's simply not re-fetched on this branch) — irrelevant either way, since a synthetic
  folder's tile looks itself up in that map by its own `ID` (always `0`), gets the zero-value `folderProgress{}`,
  and `folderProgress{}.visible()` is already `false` (no comics counted), so it renders no progress bar with
  no extra guard needed. Call `ScanFolder(current.Path, nil, nil)`: with empty known-sets, everything found is
  reported, since nothing below an unindexed branch is in `library.ydb` either. This is what makes recursion
  into a brand-new subtree "just work" with no special-casing beyond this one branch.

The scan result (dirs/files) is threaded through the same `comicsAndCounts`-shaped worker result into
`buildItems` — concretely, `buildItems` gains a `scan localscan.Result` parameter (or equivalent) alongside
its existing `comics []yacreader.Comic`, from which it derives the synthetic `*Node`/`UnindexedComic`
entries using the current folder's own `Path` (already available as `path[len(path)-1].Path`).

**`View.updateItem`** gets a third branch for `item.unindexedComic != nil` (name as the label, a fixed
status string, no cover/progress bar). The existing folder branch needs only one new check,
`folder.Unindexed`, to suppress `showFolderMenu`'s per-folder mark-read menu — the no-cover and no-progress-
bar look already falls out for free from a synthetic folder's zero-value fields (empty `FirstChildHash`,
and `folderProgress{}.visible() == false` for the always-absent `ID == 0` map entry), with no additional
guard needed for those two. Both
get a visually distinguishing treatment: a **solid**, distinctly-colored variant of `tile.go`'s existing
`coverBorder` rectangle — widened `StrokeWidth` plus a dedicated `unindexedBorderColor`, both fields
`canvas.Rectangle` already exposes. (A dashed outline was considered — it would read more clearly as
"provisional" than a solid one — but Fyne's `canvas.Rectangle` (confirmed against v2.8.0) has no stroke-style/
dash-pattern property at all; the only precedent for that kind of shape in this codebase,
`docs/superpowers/specs/2026-08-14-reader-circular-progress-ring-design.md`'s progress ring, had to render an
SVG string and load it as an image resource to get a non-solid stroke. That's disproportionate machinery for
what a solid, distinctly-colored border plus the "Not indexed" status label already communicates clearly
enough — left as a possible follow-up polish pass, not part of this design.) Neither variant wires
`onTappedSecondary` to a context menu: there's no comic_info row to act on yet, so "Mark read", "Clear
progress", etc. don't apply.

**`View.activateItem`** gets a third case: tapping an unindexed comic calls a new `v.onOpenUnindexedComic
(folderPath, fileName string)` callback (mirroring the existing `onOpenComic`); tapping a synthetic folder
still just calls the existing `openFolder(item.folder)` — pushing it onto `v.path` and letting
`refreshComicsAndGrid`'s branch above take over.

**`Engine` interface** (view.go) gains `ScanFolder` and `OpenUnindexedComic`, matching `*enginestate.State`'s
new methods; the test double(s) implementing `Engine` gain fakes for both.

## cmd/longbox-reader: opening an unindexed comic

`library.View`'s options gain `OnOpenUnindexedComic func(folderPath, fileName string)`, wired in `main.go`
to a new, deliberately simpler sibling of `openComicInReader`: no `c.Read`/`landOnLastPageIfRead` handling
(nothing to read from), no `NeighboringComic`-based skip-to-next/previous-comic wiring
(`HasPreviousComic`/`HasNextComic` both `false`, `OnSkipPrevious`/`OnSkipNext` unset) — it calls
`a.state.OpenUnindexedComic(folderPath, fileName)` and otherwise follows the same worker-submit /
`reader.New` / `backToLibrary`-on-close shape already used for a real comic, with `reader.Options.Read: false`
and no cover path (there's no `comic_info.read` flag or generated cover thumbnail for a file `library.ydb`
hasn't indexed).

## Non-goals

- No hash computation for an unindexed comic, and no local progress persistence for one, even in-session —
  reading position while it's open lives only in `comic.Session.current` and is discarded on close, per the
  "openable, no progress tracking" decision. Once YACReaderLibrary indexes the file for real, it opens fresh
  at page 0 like any newly-indexed comic.
- No "Mark read"/"Clear progress"/folder-level "Mark folder read" actions on unindexed items — there's
  nothing in `library.ydb` yet to act on.
- No skip-to-next/previous-comic buttons in the Reader when an unindexed comic is open.
- No eager/upfront full-library scan, and no manual "check for local changes" trigger — purely the lazy
  per-folder-browsed scan described above. (Both were considered and set aside in favor of this approach;
  see the design conversation.)
- No handling of a file/folder name that only *differs* from an indexed one (renamed on disk after
  YACReaderLibrary indexed the old name) beyond it simply appearing as a new unindexed entry alongside the
  now-stale indexed one — no attempt to detect or reconcile a rename.

## Testing

- `engine/archive`: `IsComicArchive` table-driven cases (`.cbz`, `.cbr`, mixed case, no extension, wrong
  extension).
- `engine/localscan`: `Scan` against a real temp-dir fixture — mixed known/unknown dirs and files, non-comic
  files ignored, an unreadable/missing `dirPath` returning a zero `Result` with no error.
- `engine/comic`: a new test alongside the existing `Session` tests — `OpenUntracked` navigates
  (Next/Prev/SetCurrentPage) correctly, `MarkRead`/`MarkUnread` are no-ops that return `nil`, and none of it
  touches a nil `progress`/`writer` (no panic).
- `enginestate`: `ScanFolder` delegates correctly (a thin wrapper, mostly covered by `engine/localscan`'s own
  tests plus one path-resolution case); `OpenUnindexedComic` opens successfully, rejects a second call while
  one's already open (matching `OpenComic`'s own guard), and `CloseComic` afterward does *not* write a
  `folder_resume` row (verified against a fake/real progress store) where an equivalent `OpenComic` +
  `CloseComic` would have.
- `internal/library`: `buildItems` table-driven cases mixing real and synthetic folders/comics in one list,
  asserting natural sort order is unaffected by which kind an item is; `refreshComicsAndGrid`'s branch for a
  synthetic current folder (via a fake `Engine`) never calls `ComicsInFolder`/`FolderComicCounts`/
  `FolderResumeChild`; `activateItem` routes an unindexed comic tap to `onOpenUnindexedComic` and an
  unindexed folder tap to `openFolder`.
