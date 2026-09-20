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
// (exact name match). A dirPath that can't be read (removed since the
// caller last knew about it, permissions, a network share hiccup) reports
// a zero Result and no error: a stale/inaccessible local read is treated
// as "nothing extra found," not a fatal error for the whole folder view --
// same "reads degrade gracefully" spirit as engine/yacreader.DB ignoring
// maintenance/repair locks.
func Scan(dirPath string, knownDirs, knownFiles map[string]bool) (Result, error) {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return Result{}, nil
	}
	var res Result
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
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

`MarkRead`/`MarkUnread` each get the same one-line guard at the top (`if s.progress == nil { return nil }`)
— reachable today only via the Reader's internal "reached the true last page" fallback (`internal/reader`'s
`turnToSpread`), not any user-facing menu action, so this makes that fallback a harmless no-op for an
untracked session rather than needing to be suppressed by the caller.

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

`keyOf`/`selectedItemKey` get a matching case (identity by `FolderPath+Name` string, since there's no
stable ID/hash) so selection survives a grid rebuild the same way real items' does.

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
  (folder ID is 0, meaningless to the DB) — there are no real comics here (`v.comics = nil`) and no folder-
  progress entry. Call `ScanFolder(current.Path, nil, nil)`: with empty known-sets, everything found is
  reported, since nothing below an unindexed branch is in `library.ydb` either. This is what makes recursion
  into a brand-new subtree "just work" with no special-casing beyond this one branch.

The scan result (dirs/files) is threaded through the same `comicsAndCounts`-shaped worker result into
`buildItems`.

**`View.updateItem`** gets a third branch for `item.unindexedComic != nil` (name as the label, a fixed
status string, no cover/progress bar) and the existing folder branch checks `folder.Unindexed` to render the
same simplified treatment (no `FirstChildHash` cover, no progress bar, no per-folder mark-read menu). Both
get a visually distinguishing treatment — a dashed variant of `tile.go`'s existing `coverBorder` rectangle
(already a plain `canvas.Rectangle`, just needs a dash pattern and a distinct color when the tile is
unindexed) — and neither wires `onTappedSecondary` to a context menu: there's no comic_info row to act on
yet, so "Mark read", "Clear progress", etc. don't apply.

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
`reader.New` / `backToLibrary`-on-close shape already used for a real comic.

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
