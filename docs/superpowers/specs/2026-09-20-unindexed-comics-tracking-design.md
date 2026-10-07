# Unindexed Comics: Hash, Cover, and Progress Tracking — Design

## Goal

`docs/superpowers/specs/2026-09-20-unindexed-comics-design.md` made unindexed comics (files/folders on disk
that `library.ydb` hasn't scanned yet) visible and openable, but deliberately with zero progress tracking and
a generic file icon — there was no hash to key anything on. `engine/yacreader.ComputeHash` (added since) now
reproduces YACReaderLibrary's own hash algorithm, so this design uses it to close both gaps: a computed hash
lets an unindexed comic get a real cover thumbnail (decoded from its own first page, since YACReaderLibrary
hasn't generated `covers/<hash>.jpg` for it yet) and real, persisted reading progress — via the exact same
`engine/progress` store and pending/checkpoint machinery a real comic already uses, just with no
`library.ydb` writer to push to until the file is actually indexed.

**Read the prior design and plan first** (`2026-09-20-unindexed-comics-design.md`,
`docs/superpowers/plans/2026-09-20-unindexed-comics.md`) — this doesn't re-explain `Node`/`gridItem`/
`buildItems`/the Path-based folder identity switch/etc.

Decisions already settled (see the design conversation): hash + page count are computed eagerly, as part of
the same background scan that already runs each time a folder is browsed (not deferred to when a comic is
actually opened); a cover thumbnail is decoded from the archive's own first page, kept only in the existing
in-memory cover cache (never written to disk, never touching `library.ydb` — this is a display-time decode,
the same capability the Reader already has, not "cover generation" in the sense
`docs/superpowers/specs/2026-08-02-longbox-reader-design.md`'s "scanning/indexing/cover-generation remain
exclusively YACReaderLibrary's job" is about); once a comic has local progress, its grid tile shows real
status/progress exactly like an indexed comic, not a fixed placeholder.

## engine/comic: two small archive-metadata helpers, and OpenUntracked removed

Two new package-level functions, alongside the existing `openArchive`/`decodeArchivePage` they both reuse.
Neither opens a full `Session` (no cache, no prefetch workers) — both are "get one piece of cheap-ish
metadata and immediately close again."

```go
// PageCount opens path just long enough to report its total page count,
// then closes it again -- for a caller that needs a page count without
// paying for a full Session (its decode cache/prefetch workers) or for
// decoding any actual page pixels. Listing an archive's entries (what
// Pages() reports) never decodes page data itself, in either OpenZip or
// OpenRar. Errors on zero readable pages, matching Open's own "no
// readable pages in archive" check -- an empty archive is treated
// the same way here as it would be if actually opened for reading, so
// ScanFolder drops it from the scan the same way it drops a file whose
// hash it couldn't compute (see Non-goals), rather than reporting a
// misleading NumPages of 0.
func PageCount(path string) (int, error) {
	arc, err := openArchive(path)
	if err != nil {
		return 0, err
	}
	defer arc.Close()
	n := len(arc.Pages())
	if n == 0 {
		return 0, fmt.Errorf("no readable pages in archive: %s", path)
	}
	return n, nil
}

// DecodeCoverPage opens path just long enough to decode its first page's
// pixels as a cover thumbnail, then closes it again -- for a comic
// engine/localscan found that library.ydb hasn't indexed yet, and so has
// no covers/<hash>.jpg YACReaderLibrary would otherwise have generated.
// Reuses the same decodeArchivePage helper Session's own page decode
// path uses, so this is pixel-identical to what opening the comic for
// real and looking at page 0 would show.
func DecodeCoverPage(path string) (image.Image, error) {
	arc, err := openArchive(path)
	if err != nil {
		return nil, err
	}
	defer arc.Close()
	if len(arc.Pages()) == 0 {
		return nil, fmt.Errorf("no readable pages in archive: %s", path)
	}
	img, err := decodeArchivePage(arc, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	return img, nil
}
```

`OpenUntracked` is deleted (with its test): once `OpenUnindexedComic` has a hash in hand, it calls the
existing `Open` instead (see below) — there is no longer any caller that opens a comic with literally no
progress tracking at all, so the hash-less code path is dead.

`Open` itself has never guarded against a nil `store` (`AdoptIfNotPending`/`store.Get` would nil-pointer-panic
immediately) — the `if s.progress == nil { ... }` early-return guards in `SetCurrentPage`, and the identical
guards at the top of `MarkRead`/`MarkUnread`, exist solely to support a `Session` built by `OpenUntracked`
(the only constructor that ever left `progress` nil). With `OpenUntracked` gone, `Open` is the only
constructor, `s.progress` is therefore always non-nil for any `Session` that exists, and these guards become
permanently unreachable. They're removed along with `OpenUntracked`, restoring `SetCurrentPage`/`MarkRead`/
`MarkUnread` to their pre-`OpenUntracked` form (unconditional `s.progress`/`s.writer` use) rather than keeping
dead defensive code around.

## engine/localscan: `ScannedFile` replaces the bare file-name list

`Result.Files` changes from `[]string` to `[]ScannedFile`. `Scan` itself still only populates `Name` — it
stays the same cheap, pure `os.ReadDir` name-diff it always was, with no new dependency on
`engine/yacreader`/`engine/progress`. The rest of `ScannedFile`'s fields are populated by
`enginestate.State.ScanFolder` after `Scan` returns (see below); the type lives here because every
`ScanFolder` caller (`internal/library`) already depends on this package for `Result`, and every field is
fundamentally "more about the file `Scan` found."

```go
// ScannedFile is one comic file Scan found on disk that isn't in the
// caller's knownFiles. Scan itself only populates Name -- Hash/NumPages/
// HasProgress/CurrentPage/Read are filled in by enginestate.State.ScanFolder
// after calling Scan, using engine/yacreader.ComputeHash, comic.PageCount,
// and engine/progress.Store.GetMany. A caller that invokes Scan directly
// (as opposed to going through ScanFolder) sees only Name populated.
type ScannedFile struct {
	Name string

	Hash     string // "" if ScanFolder couldn't compute it this pass
	NumPages int    // meaningful only if Hash != ""

	// HasProgress is true if a local progress.Store row already exists
	// for Hash -- i.e. this comic has been opened via longbox-reader at
	// least once before, while still unindexed. CurrentPage/Read are
	// meaningful only if this is true.
	HasProgress bool
	CurrentPage int
	Read        bool
}
```

## internal/enginestate: ScanFolder enrichment, hash-aware OpenUnindexedComic

`ScanFolder` computes each found file's hash and page count, and batch-looks-up existing local progress,
sequentially (no new concurrency here — the same "accepted as fine, revisit only if profiling shows
otherwise" spirit as `engine/archive`'s RAR reopen-per-page note). A file whose hash or page-count lookup
fails (deleted/locked/corrupt since `Scan` listed it) is dropped from the result entirely, the same
graceful-degradation `Scan` itself already applies to an unreadable directory:

```go
func (s *State) ScanFolder(folderPath string, knownDirs, knownFiles map[string]bool) (localscan.Result, error) {
	libraryRoot := filepath.Dir(s.libraryDir)
	dirPath := filepath.Join(libraryRoot, folderPath)
	res, err := localscan.Scan(dirPath, knownDirs, knownFiles)
	if err != nil {
		return localscan.Result{}, err
	}

	files := make([]localscan.ScannedFile, 0, len(res.Files))
	hashes := make([]string, 0, len(res.Files))
	for _, f := range res.Files {
		path := filepath.Join(dirPath, f.Name)
		hash, err := yacreader.ComputeHash(path)
		if err != nil {
			continue
		}
		n, err := comic.PageCount(path)
		if err != nil {
			continue
		}
		f.Hash, f.NumPages = hash, n
		files = append(files, f)
		hashes = append(hashes, hash)
	}

	records, err := s.progress.GetMany(hashes)
	if err != nil {
		return localscan.Result{}, fmt.Errorf("look up progress for scanned files: %w", err)
	}
	for i := range files {
		if rec, ok := records[files[i].Hash]; ok {
			files[i].HasProgress, files[i].CurrentPage, files[i].Read = true, rec.CurrentPage, rec.Read
		}
	}
	res.Files = files
	return res, nil
}
```

`OpenUnindexedComic` gains a `hash` parameter (the caller already has it — see `internal/library` below —
computed once during the scan rather than a second time here) and now calls the existing `Open`, passing a
nil writer since there's no `comic_info` row yet to push to:

```go
// OpenUnindexedComic opens the comic file fileName directly inside
// folderPath for reading. hash is its already-computed content hash
// (see ScanFolder) -- progress is tracked exactly like a real comic
// (comic.Open, local progress.Store, pending/Checkpoint), just with a
// nil writer, since there's no library.ydb comic_info row to push to
// until YACReaderLibrary actually indexes this file. Once it is indexed
// and reopened normally (OpenComic, a real writer), the existing
// pending-preservation logic in Open/AdoptIfNotPending keeps this local
// progress instead of letting library.ydb's fresh scan defaults
// overwrite it, and the next checkpoint push succeeds since the row now
// exists -- no changes needed anywhere else for that transition to work.
func (s *State) OpenUnindexedComic(folderPath, fileName, hash string) (image.Image, error) {
	if s.session != nil {
		return nil, fmt.Errorf("a comic is already open (close it first)")
	}
	libraryRoot := filepath.Dir(s.libraryDir)
	path := filepath.Join(libraryRoot, folderPath, fileName)
	sess, err := comic.Open(path, hash, 0, false, s.progress, nil)
	if err != nil {
		return nil, err
	}
	img, err := sess.CurrentPageImage()
	if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
		sess.Close()
		return nil, err
	}
	s.session = sess
	s.sessionSkipFolderResume = true
	s.sessionFolderID, s.sessionHash = 0, "" // kept from today's OpenUnindexedComic: stale values from a prior OpenComic must never be read
	return img, err
}
```

That reset line is unchanged from the current implementation, kept deliberately even though
`sessionSkipFolderResume` already gates `CloseComic` from reading these fields at all when set — defensive
insurance against a future `CloseComic` change that reads them unconditionally.

`State`'s `sessionUntracked` field is renamed `sessionSkipFolderResume` and its doc comment corrected — it no
longer means "no progress tracking" (progress *is* tracked now), just that `CloseComic` shouldn't bump the
folder-resume pointer, since `OpenUnindexedComic` doesn't resolve a real `library.ydb` folder ID for its
containing folder (which may itself be an unindexed/synthetic folder with no ID at all). `CloseComic`'s logic
is otherwise unchanged, just reading the renamed field.

`UnindexedComicPath(folderPath, fileName string) string` is a new, trivial method (pure `filepath.Join`, no
I/O — mirrors `CoverPath(hash string) string` exactly) so `internal/library` can resolve the on-disk path to
hand to `comic.DecodeCoverPage` without needing to know the library root itself:

```go
func (s *State) UnindexedComicPath(folderPath, fileName string) string {
	libraryRoot := filepath.Dir(s.libraryDir)
	return filepath.Join(libraryRoot, folderPath, fileName)
}
```

## internal/library: real cover + real progress on unindexed tiles

**`UnindexedComic`** gains the fields threaded through from `localscan.ScannedFile`:

```go
type UnindexedComic struct {
	Name       string
	FolderPath string
	Hash       string
	NumPages   int
	HasProgress bool
	CurrentPage int
	Read        bool
}
```

`buildItems`' loop building these from `scan.Files` copies all of `ScannedFile`'s fields across (currently
just `Name`).

**`comicEntry.read()` now reflects real progress**, so "Unread first" sorting treats a read-and-tracked
unindexed comic the same as a read real one (today it unconditionally returns `false` for every unindexed
comic, which would otherwise leave a fully-read one sorted to the top under "Unread first" — the opposite of
every other read comic's placement):

```go
func (e comicEntry) read() bool {
	if e.real != nil {
		return e.real.Read
	}
	return e.unindexed.Read // zero value (false) when HasProgress is false, same effect as before
}
```

**Selection identity is unchanged** — `keyOf`'s `unindexedComic` case keeps building its synthetic
`childFolderPath(FolderPath, Name)` string, exactly as the prior design left it. It's tempting to switch this
to the item's real computed hash instead (the same value the comic keeps once actually indexed, so a
selection would survive that transition), but the prior design's own Non-goals already accepts that a file
renamed on disk after being indexed can appear as a new unindexed entry "alongside the now-stale indexed one,"
with no reconciliation — and `ComputeHash` is purely content-based (first 512KiB + size), so that renamed
file's freshly-computed hash is *identical* to the still-present stale real comic's hash. Keying selection
identity by hash would mean two distinct grid entries momentarily sharing one `selectedItemKey`, which
`findItemIndex` doesn't treat as an error (it just returns the first match) but could resolve a remembered
selection to the wrong of the two tiles. The synthetic path-string key has no such collision risk (see the
existing "a real comic hash and a path-like string can never collide" reasoning), so it stays. This is a
narrower, deliberately-not-fixed instance of the same already-accepted rename non-goal — see Non-goals below
for the parallel cover-cache consequence.

**`coverLoader`** (`coverloader.go`) gets a second decode path alongside the existing disk-file one, sharing
the same dedup/semaphore machinery via an extracted `loadWith`:

```go
type coverLoader struct {
	cache *coverCache
	sem   chan struct{}

	decode        func(path string) (image.Image, error)      // decodeCover: existing disk-file path
	decodeArchive func(path string) (image.Image, error)      // comic.DecodeCoverPage: new archive-page path

	mu      sync.Mutex
	pending map[string][]func(image.Image, bool)
}

func (l *coverLoader) load(hash, path string, done func(image.Image, bool)) {
	l.loadWith(hash, func() (image.Image, error) { return l.decode(path) }, done)
}

// loadArchiveCover decodes an unindexed comic's first page as its cover,
// applying the same crop/scale decodeCover applies to a disk-file cover.
func (l *coverLoader) loadArchiveCover(hash, path string, done func(image.Image, bool)) {
	l.loadWith(hash, func() (image.Image, error) {
		img, err := l.decodeArchive(path)
		if err != nil {
			return nil, err
		}
		img = cropToMinAspectRatio(img, minCoverHeightToWidthRatio)
		return scaleToFit(img, coverMaxWidth, coverMaxHeight), nil
	}, done)
}

// loadWith is load/loadArchiveCover's shared body -- decode replaces the
// path-based l.decode(path) call each previously made directly.
func (l *coverLoader) loadWith(hash string, decode func() (image.Image, error), done func(image.Image, bool)) {
	l.mu.Lock()
	if waiters, ok := l.pending[hash]; ok {
		l.pending[hash] = append(waiters, done)
		l.mu.Unlock()
		return
	}
	l.pending[hash] = []func(image.Image, bool){done}
	l.mu.Unlock()

	go func() {
		l.sem <- struct{}{}
		img, err := decode()
		<-l.sem

		l.mu.Lock()
		waiters := l.pending[hash]
		delete(l.pending, hash)
		l.mu.Unlock()

		ok := err == nil
		if ok {
			l.cache.put(hash, img)
		}
		for _, w := range waiters {
			w(img, ok)
		}
	}()
}
```

`newCoverLoader` additionally sets `decodeArchive: comic.DecodeCoverPage` (a new `internal/library` dependency
on `engine/comic`, alongside its existing `engine/archive`/`engine/localscan`/`engine/yacreader` ones — for
exactly this one pure, Fyne-free function). The cover cache itself is untouched (still one `coverCache`,
keyed by hash) — a cover decoded here today is found by `v.covers.get(hash)` unchanged once the same hash is
later looked up as a real comic's cover, and vice versa.

**`View.setTileCoverUnindexed`** mirrors `setTileCover` exactly, just resolving the path via
`UnindexedComicPath` and calling `loadArchiveCover` instead of `load`:

```go
func (v *View) setTileCoverUnindexed(t *tile, item *UnindexedComic) {
	t.coverHash = item.Hash
	if img, ok := v.covers.get(item.Hash); ok {
		t.setCoverImage(img)
		return
	}
	t.setCoverPlaceholder()
	path := v.state.UnindexedComicPath(item.FolderPath, item.Name)
	v.covers.loadArchiveCover(item.Hash, path, func(img image.Image, ok bool) {
		v.dispatch(func() {
			if t.coverHash != item.Hash {
				return
			}
			if ok {
				t.setCoverImage(img)
			} else {
				t.setCoverBroken()
			}
		})
	})
}
```

**`updateItem`'s unindexed-comic branch** swaps the fixed file icon for the real cover, and — since
`HasProgress`/`CurrentPage`/`Read`/`NumPages` are already known synchronously from the scan, with no async
step needed for this part — renders status/progress exactly like a real comic's `statusText`/`progressFraction`
whenever local progress exists:

```go
case item.unindexedComic != nil:
	uc := item.unindexedComic
	if t.coverHash != uc.Hash {
		v.setTileCoverUnindexed(t, uc)
	}
	t.setFolderStack(false)
	if t.label.Text != item.displayLabel {
		t.label.SetText(item.displayLabel)
	}
	status, fraction, visible := unindexedStatusText, 0.0, false
	if uc.HasProgress {
		switch {
		case uc.Read:
			status, fraction, visible = "Read", 1, true
		case uc.NumPages <= 0:
			// Shouldn't happen -- ScanFolder drops any file whose PageCount
			// failed (see engine/comic.PageCount) -- guarded the same way
			// progressFraction guards a real comic's NumPages<=0 to avoid
			// dividing by zero.
			status, visible = fmt.Sprintf("Page %d", uc.CurrentPage+1), true
		default:
			status = fmt.Sprintf("Page %d of %d", uc.CurrentPage+1, uc.NumPages)
			fraction, visible = float64(uc.CurrentPage+1)/float64(uc.NumPages), true
		}
	}
	if t.statusLabel.Text != status {
		t.statusLabel.SetText(status)
	}
	t.setProgress(fraction, visible)
	t.setUnindexed(true)
	t.onTapped = func() { v.activateItem(id) }
	t.onTappedSecondary = nil
```

Still no `onTappedSecondary` — no context-menu mark-read/clear-progress actions on unindexed tiles (unchanged
non-goal from the prior design: those operate on a full `yacreader.Comic`, which doesn't exist yet here).

> **Superseded (2026-10-06):** unindexed tiles now have a context menu: Mark as read / Mark as unread
> (`State.SetUnindexedRead` -- local read + last page, left pending; `State.ClearUnindexedProgress` -- deletes the
> local row) plus Open containing folder. `State.ComicsInFolder` now pushes any pending local progress to
> library.ydb on every folder load (overlaying local values even if the push fails), so progress made while
> unindexed shows up as soon as YACReaderLibrary indexes the file, not only after the comic is next opened.

**`activateItem`** passes the comic's hash through to the open callback:

```go
case item.unindexedComic != nil:
	v.onOpenUnindexedComic(item.unindexedComic.FolderPath, item.unindexedComic.Name, item.unindexedComic.Hash)
```

**`Engine` interface** and `View.Options.OnOpenUnindexedComic` both gain the `hash` parameter; `ScanFolder`'s
signature is unchanged (still `(folderPath string, knownDirs, knownFiles map[string]bool) (localscan.Result, error)`
— only what `localscan.Result.Files` contains has changed). Add `UnindexedComicPath(folderPath, fileName string) string`.

## cmd/longbox-reader

`main.go`'s `OnOpenUnindexedComic` wiring gains the `hash` parameter and passes it straight through to
`a.state.OpenUnindexedComic(folderPath, fileName, hash)`. No other change — still no `NeighboringComic`/skip-
next/previous wiring, still `reader.Options.Read: false` (an unindexed comic's `Read` is only ever true via
its own local progress row, which this simplified open path doesn't currently surface into the Reader's own
initial-Read display; matches today's behavior).

## Non-goals

- No "Mark read"/"Clear progress" grid actions on unindexed tiles.
- No concurrency in `ScanFolder`'s per-file hash+page-count loop — sequential, same "revisit only if profiling
  shows otherwise" spirit as other accepted-cost notes in this codebase.
- A corrupt/unreadable/zero-page unindexed archive (hash computation fails, or `PageCount` errors on it —
  including a genuinely empty archive, which `PageCount` now explicitly rejects the same way `Open` already
  does) simply doesn't appear in that scan pass, rather than appearing as a broken tile the way a real comic
  with a missing cover file does.
- No caching of computed hashes/page-counts across scans of the same folder — re-browsing a folder recomputes
  both for every unindexed file in it every time, same lazy-rescan cost model the prior design already
  accepted for the scan itself.
- Still no skip-to-next/previous-comic buttons in the Reader for an unindexed comic, no `HasBeenOpened`-style
  distinct "opened but on page 1" signal beyond what `HasProgress` already implies.
- No reconciliation for the (already-accepted, from the prior design) renamed-file edge case where an
  unindexed file's content hash happens to equal a still-present stale real comic's hash — `keyOf` avoids the
  selection-identity consequence of this (see above), but `coverLoader`'s `pending`/cache maps are still keyed
  purely by hash across both `load` and `loadArchiveCover`, so in this narrow, already-non-goaled scenario
  whichever of the two decode paths starts first "wins": its result is what gets stored in `coverCache` under
  the shared hash. This is not self-correcting — `coverCache` has no invalidation, so every later redraw for
  *either* tile calls `v.covers.get(hash)`, gets a hit, and renders that same (possibly wrong-source) cached
  image directly, with no re-decode. It persists until that cache entry is evicted (LRU-capacity-driven, not
  deterministic) or the app restarts — accepted as part of the same already-non-goaled rename scenario, not a
  new risk this design introduces on its own.

## Testing

- `engine/comic`: `PageCount`/`DecodeCoverPage` table-driven cases against the existing test fixtures (valid
  cbz/cbr, corrupt archive, zero-page archive); `OpenUntracked`'s existing test deleted along with the
  function.
- `engine/localscan`: `Scan`'s existing tests updated to check `.Name` on each `ScannedFile` (all other fields
  zero, since `Scan` itself never sets them).
- `enginestate`: `ScanFolder` against a temp-dir fixture with real comic archives — asserts `Hash`/`NumPages`
  populated correctly, a file that fails to hash/open is dropped, and `HasProgress`/`CurrentPage`/`Read` are
  correctly merged in for a hash that already has a local progress row and correctly absent for one that
  doesn't. `OpenUnindexedComic` with a real hash: progress persists across `SetCurrentPage`/`Close` (verified
  by reading the local `progress.Store` row back), `CloseComic` still doesn't bump folder-resume, and a
  second `OpenComic`/`OpenUnindexedComic` for the same hash after "indexing" (a fake real `Open` call) adopts
  the previously-local progress instead of a fresh library.ydb default. The prior design's existing
  `TestScanFolder_ReportsUnindexedDirsAndFiles` writes its fixture files as junk single-byte content (fine for
  the old name-only `Scan`, but `comic.PageCount` will fail to open them as archives under the new
  `ScanFolder`, silently dropping them per this design's own "drop on failure" rule) — its fixtures are
  updated to real minimal comic archive bytes (matching the fixtures `engine/archive`'s own tests already use)
  so the file still appears in `res.Files`, and its assertions updated for `[]ScannedFile` in place of
  `[]string`.
- `internal/library`: `buildItems` carries `Hash`/`NumPages`/`HasProgress`/etc. through from scan results, and
  a read-and-tracked unindexed comic sorts after unread ones under "Unread first" (`comicEntry.read()`);
  `keyOf` still returns the synthetic path-string key for an unindexed comic (unchanged from the prior
  design); `updateItem` table-driven cases for `HasProgress=false` (placeholder), `HasProgress=true,
  Read=false` ("Page N of M" + fraction), `HasProgress=true, Read=true` (full bar), and (defensively)
  `HasProgress=true, NumPages<=0`; `coverLoader`'s `loadArchiveCover`/`loadWith` refactor tested with an
  injected fake `decodeArchive`, including the in-flight-dedup case already covered for `load`. The existing
  `fakeEngine.OpenUnindexedComic` test double and `TestActivateItem_UnindexedComic_CallsOnOpenUnindexedComic`
  (currently asserting a 2-field `openUnindexedCall{folderPath, fileName}`) are updated for the new 3-arg/hash
  signature. Every existing `localscan.Result{Files: []string{...}}` test literal in `internal/library`
  (`view_test.go`) is a mechanical update to `[]localscan.ScannedFile{{Name: ...}, ...}` — no ambiguity, just
  the type change rippling through.
