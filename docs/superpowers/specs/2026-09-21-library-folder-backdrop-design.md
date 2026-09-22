# Library Folder Backdrop — Design

## Goal

Library view background is bland. Show a dimmed, full-size cover image behind the grid, one per
folder: the folder's first child comic (per `library.ydb`), top and bottom bands cropped off (titles/logos,
credits/ads) plus a thin side gutter (values below; tuned by eye). Images are extracted from the comic archive, re-encoded as small JPEGs, and cached
on disk so each is generated once.

## Decisions (confirmed during brainstorming)

- **Lazy, per-folder generation**, on folder entry. No bulk pre-generation (thousands of archive
  opens at 10k+ scale, on possibly slow drives, for folders most sessions never visit). Not
  YACReader's `covers/<hash>.jpg` thumbnails either — too small to look good at window size.
- **Dim is a runtime overlay, not baked into the JPEG**: must follow the Black/White "Background
  color" setting, and baking would force a cache rebuild every time the opacity is tuned.
- **White mode**: overlay is tinted with the *active background color* (black in Black mode, white in
  White mode) at high opacity — Black mode = darkened image, White mode = washed-out image. Text
  stays readable in both.
- Cache lives in `os.UserCacheDir()/longbox-reader/backdrops/`, **not** next to `config.json`/
  `progress.db` (those are in `os.UserConfigDir()` = roaming `%APPDATA%` on Windows; disposable
  hundreds-of-MB cache shouldn't sync with a roaming profile).
- No pruning, no on/off setting, no per-folder overrides in v1 (see Non-goals).

## Data source

`yacreader.Folder.FirstChildHash` (already scanned; see `2026-08-13-library-folder-cover-stack-design.md`)
is a descendant comic's hash, recursively resolved by YACReaderLibrary. Empty for the library root
and for synthetic (`Node.Unindexed`) folders → no backdrop for those.

A hash isn't a path. New query in `engine/yacreader`:

```go
// ComicArchivePath returns hash's folder path + file name (library-relative).
func (db *DB) ComicArchivePath(hash string) (folderPath, fileName string, ok bool, err error)
```

```sql
SELECT f.path, c.fileName
FROM comic c
JOIN comic_info ci ON c.comicInfoId = ci.id
JOIN folder f ON c.parentId = f.id
WHERE ci.hash = ? LIMIT 1
```

Deliberately `folder.path` + `fileName`, **not** `comic.path` — see `Comic.Path`'s doc comment (can
diverge from the real on-disk location). Duplicate hashes: first row wins (same content by
`ComputeHash`'s definition).

`enginestate.State.ComicArchivePath(hash) (string, bool, error)` joins that onto
`filepath.Dir(libraryDir)` (mirrors `UnindexedComicPath`). `library.Engine` interface gains it.

## `engine/backdrop` (new, Fyne-free)

```go
type Store struct { /* dir, decode func */ }
func NewStore(dir string) *Store
func (s *Store) Load(hash, archivePath string) (image.Image, error)
```

`Load`, safe for concurrent use:

1. `<dir>/<hash>.jpg` exists → decode it, return. (Hit.)
2. Otherwise `comic.DecodeCoverPage(archivePath)` (full-size page 0, no display cap) →
   render (below) → JPEG bytes.
3. Best-effort atomic write: `os.CreateTemp` in `dir` + `os.Rename` to `<hash>.jpg`. Any write error
   (disk full, read-only, dir uncreatable) is ignored — the image still displays this session.
4. Decode the JPEG bytes and return that. Miss and hit therefore always yield identical pixels
   (same principle as `decodeArchivePage`), and JPEG decode returns `*image.YCbCr` (4:2:0), keeping
   the held image ~3–4 MB instead of an RGBA ~10 MB.

A cache file that fails to decode (truncated, corrupt) is treated as a miss and regenerated.

**Render**, constants at top of file, all tunable:

| Constant | Value | Notes |
|---|---|---|
| `cropTopFraction` | 0.30 | Top fraction of the page height discarded (titles/logos). |
| `cropBottomFraction` | 0.30 | Bottom fraction discarded (credits/ads/barcodes). |
| `cropSidePx` | 2 | Pixels dropped from each of the left/right edges (scan/border gutters), before any scaling. |
| `maxWidth` | 1000 | Downscale to this width if wider; never upscale. |
| `jpegQuality` | 40 | Size over fidelity; image sits under a heavy tint. Tune on real covers. |

Crop is applied via the source rectangle of a single `draw.ApproxBiLinear.Scale` call (no
`SubImage`, works on any decoded type) into a fresh `*image.RGBA`, then `jpeg.Encode`. Crop happens
*before* scaling (less work). ApproxBiLinear, not bicubic: one-time background work, quality is
irrelevant under the tint.

Actual per-file size and generation time get measured against the real library during
implementation, not estimated here.

## Library view (`internal/library`)

**Layers** — `v.container`'s `windowResizeObserverLayout` stack becomes
`bgRect` → `backdropImage` → `backdropTint` → `outerTheme`:

- `backdropImage`: `canvas.Image`, `FillMode = canvas.ImageFillCover` (fills window, aspect kept,
  overflow cropped; exists in Fyne v2.8.0), `Image` set directly (never `File`/`Resource`, same reason
  as `reader.View.showPage`: avoids a redundant Fyne-side decode). Hidden while nothing is loaded.
- `backdropTint`: `canvas.Rectangle`, fill = `backgroundTintColor()` — the *opaque* active background
  color (`libraryDarkBackgroundColor`, or white in White mode) with alpha `backdropTintAlpha`
  (~0xD9, ≈85%; hand-tuned constant, checked via screenshot). `SetBlackBackground` updates its
  fill alongside `bgRect`.

**Populating** — new `View` fields: `backdrops *backdrop.Store` (nil ⇒ feature off: cache dir
unresolvable, tests), `backdropWanted string` (hash currently requested/shown), `backdropFailed
map[string]bool` (session-scoped; UI goroutine only).

`showBackdrop(n *Node)` called from `enterFolder` (after `mutatePath`, before the cache-hit/miss
branch) and from `refreshTree`'s success callback (initial folder), i.e. everywhere `v.path`'s tail
changes:

1. `hash := n.FirstChildHash` (empty for `n.Unindexed`). If `hash == v.backdropWanted` → return.
   Set `v.backdropWanted = hash`.
2. `hash == ""` or `backdropFailed[hash]` → hide/clear the backdrop. Return.
3. Else `worker.Submit` a lookup: `state.ComicArchivePath(hash)` (cheap, must stay on the engine
   worker like every other `state` call). The `Submit` callback runs **on the worker goroutine**
   (see `engineworker`'s doc), so it must not decode inline: it spawns a plain goroutine calling
   `backdrops.Load(hash, path)`, whose completion `v.dispatch`es back to the UI goroutine.
4. UI-goroutine completion: drop it if `v.backdropWanted != hash` (user already navigated on;
   latest request wins — same guard shape as `setTileCover`'s `coverHash` check). Success → set
   `backdropImage.Image`, show, `Refresh()`. Failure → `backdropFailed[hash] = true`, clear.

**While loading, the previous backdrop stays** (no blank flash on a cache hit, which is one small
JPEG decode). Only "no hash" and "failed" clear it.

`Refresh`/`RefreshThen` (returning from the Reader) don't touch the backdrop — same folder, nothing
changed. A library switch builds a whole new `View` (`openLibrary`), so backdrop state resets
naturally.

**Wiring** — `Options.BackdropCacheDir string`; `newView` builds `backdrop.NewStore` when non-empty.
`cmd/longbox-reader/main.go` computes it from `os.UserCacheDir()` (on error: empty, feature off, no
dialog). Chosen over threading a dir through `enginestate.Open` to avoid changing its signature
across ~30 test call sites; `enginestate` only gains the path lookup.

## Failure handling

Everything is silent — a missing drive, unreadable/corrupt archive, undecodable page, or failed
cache write just means no backdrop (or an uncached one). Never a dialog. Failed hashes are
remembered for the session so re-entering a folder doesn't re-open a known-bad archive.

## Testing

- **`engine/yacreader/query_test.go`**: `ComicArchivePath` returns `folder.path` + `fileName` (and
  is *not* fooled by a divergent `comic.path`); unknown hash → `ok=false`, no error.
- **`internal/enginestate/state_test.go`**: `ComicArchivePath` joins onto the library root's parent.
- **`engine/backdrop`** (fixtures generated in-test, decoder injected where useful):
  - miss generates, persists `<hash>.jpg`, returns an image;
  - hit reads the file without invoking the archive decoder;
  - crop removes exactly the top/bottom bands and side gutters (a fixture with loud cropped regions;
    expectations derived from the constants, so retuning doesn't break tests);
  - downscale caps width at `maxWidth`, aspect kept; narrower sources are not upscaled;
  - no `.tmp` files left after a successful `Load`;
  - corrupt cache file → regenerated;
  - unwritable cache dir → still returns the image, no error;
  - decode failure → error, nothing written.
- **`internal/library/view_test.go`**:
  - folder entry requests the backdrop for its `FirstChildHash`;
  - stale result dropped after fast navigation;
  - empty hash / unindexed folder clears it;
  - previous image kept while the next loads;
  - failed hash clears and isn't retried this session;
  - `SetBlackBackground` updates the tint color;
  - `backdrops == nil` ⇒ no requests, no panic.
  Uses the existing channel-based `dispatch` test seam.
- **Manual**: `build-gui.ps1`, `run-gui.ps1`, `screenshot.ps1` in both Background-color modes on
  real covers; tune `backdropTintAlpha`, `jpegQuality`. Also confirm `GridWrap` paints nothing
  opaque over the backdrop (the existing `bgRect` is transparent in White mode, which suggests it
  doesn't, but that's unverified for tiles' selection/hover fills over an image).

## Fade-in (added after initial implementation)

Every `View.setBackdrop(img)` call with a non-nil image (any backdrop change, not just the first
appearance) starts a `backdropFadeDuration` (2s) `fyne.Animation` driving `backdropImage.Translucency`
1→0 (default ease-in-out) -- only the image fades. `backdropTint` is set to its full resting alpha
(`backdropTintColor()`) immediately when the image is set and is never touched by the tick, so the
dimming itself doesn't ramp, only the artwork underneath it appearing. A fade already running (the
previous folder's, if navigation is faster than the animation) is `Stop()`-ped before the next one
starts. Clearing to no backdrop (`setBackdrop(nil)`) stays an instant hide -- only an appearing backdrop
fades, not a disappearing one.

Confirmed against Fyne's desktop driver source: its runloop ticks animations on the same goroutine that
already runs Fyne callbacks, so the tick closure mutates `backdropImage` and calls `Refresh()` directly,
no `v.dispatch` hop needed.

Testing: `backdropFadeTranslucency` is a pure function, unit-tested directly at progress 0/mid/1.
`TestSetBackdrop_FadesInOverTwoSeconds` confirms the image's end state via Fyne's test driver, which
ticks a started animation synchronously to completion rather than over real time (see its
`StartAnimation`), so the test doesn't wait out the real 2s. `TestSetBackdrop_TintDoesNotFade` covers
the tint specifically: since the test driver only exposes an animation's end state, it manually invokes
the stored `*fyne.Animation`'s own `Tick(0)` (an early frame) and asserts the tint's alpha is unaffected
while the image's translucency does change. `TestSetBackdrop_SecondCallStopsFirstFade` covers two fades
in a row not panicking or leaving stale state.

## Root folder fallback (added after initial implementation)

`library.ydb`'s `firstChildHash` column is genuinely SQL `NULL` for the root folder in every real
library (confirmed empirically, see `yacreader.Folder.FirstChildHash`'s doc comment) -- unlike every
other folder-of-folders, which YACReaderLibrary has already recursively resolved at scan time. Originally
this meant no backdrop at the root at all (see the removed "no backdrop for the library root" non-goal
below); now it borrows one instead.

`backdropHashFor(n *Node) string` returns `n.FirstChildHash` if set, or else the first non-empty
`FirstChildHash` found by a depth-first walk of `n.Children` -- purely client-side, over the tree
`BuildTree` already holds in memory, no extra query. `""` if nothing in the subtree has a hash at all
(a genuinely empty library, or an unindexed/synthetic folder, which never has `Children` populated).
`showBackdrop` calls this instead of reading `n.FirstChildHash` directly.

**Test-helper fix that came with this:** `internal/library/backdrop_test.go`'s `startBackdropTestView`
used to drain a fixed two dispatches at startup (folder tree load, then root's comics load). Since root
now triggers its own backdrop lookup/load too, a third dispatch races the second one in from an
independent goroutine, and a fixed count could leave it stranded in the channel to surface mid-test
later and corrupt an unrelated assertion -- reproduced concretely under repeated `-race` runs
(`TestShowBackdrop_FolderWithoutHash_ClearsBackdrop` and `TestShowBackdrop_KeepsPreviousWhileNextLoads`
both failed intermittently before the fix, never under a single run). The helper now drains in layers:
one required `drainOne` for the folder tree load, a `drainUntil` on the real invariant every caller needs
(`v.cachedItems != nil`, i.e. root's comics have landed), then a bounded `drainQuiet` to settle a
same-batch backdrop dispatch if one shows up -- without a blind wait when there isn't one (`loader ==
nil`). Confirmed clean over 15 repeated `-race` runs of the whole package after the fix (a 30-repeat run
hit Go's default 10-minute test timeout and produced a cascade of unrelated-looking failures as an
artifact of the kill, not a real regression -- distinguishable from the earlier real bug by the "panic:
test timed out" line and the failures' generic, incoherent shape).

Testing: `TestBackdropHashFor` is a pure-function table test (own hash; no hash and no children; one and
two hash-less levels above a leaf; first-child-empty-second-has-hash). `backdropTestEngine`'s shared
fixture gained a genuinely comic-less "Empty" folder so `TestShowBackdrop_FolderWithoutHash_ClearsBackdrop`
has a real no-backdrop case to test now that root itself resolves via fallback.
`TestShowBackdrop_RootFallsBackToDescendantHash` uses its own dedicated fixture (`root -> Empty (no hash)
-> Deep (hash d1)`), with hashes distinct from every other fixture, so it can't pass by coincidence.

## Non-goals

- Multiple images per folder, slideshow/crossfade, user-picked or per-folder images
  (`folder.customImage` stays unused, as in the cover-stack design).
- A setting to disable it, or to customize dim level.
- Cache pruning / size cap. Files orphan only when a folder's first comic changes (rare). If real
  usage shows growth is a problem, a size-capped oldest-first sweep is a separate follow-up.
- Backdrops for unindexed folders (no `Children`/hash to resolve from) or a genuinely empty library.
- Any change to the Reader view.
