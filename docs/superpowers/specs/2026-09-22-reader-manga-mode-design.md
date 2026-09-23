# Reader Manga Mode — Design

## Goal

Right-to-left reading for manga. A toolbar button toggles it per comic or per folder; when on,
navigation, spread order, and the progress bar all run right-to-left.

## Decisions (confirmed during brainstorming)

- **Folder default + per-comic override.** "The entire folder" stores a folder-level flag;
  a comic's own flag wins if set, else its folder's, else off. Choosing the folder option clears
  per-comic overrides for comics in that folder. Comics added later inherit the folder flag.
  Direct folder only — no inheritance from ancestor folders.
- **Explicit enabled value, not presence-only rows**, so "Disable → Just this comic" inside a
  manga folder works.
- **Spreads swap order**: in 2-page modes the earlier page goes on the right.
- **Tap zones and continue indicators flip** along with arrow keys. Space, scroll wheel,
  Home/End stay semantic (forward = forward).
- Stored in `progress.db` (app-owned), never `library.ydb`.

## Storage (`engine/progress`)

New tables, created in `Open` alongside `folder_resume`:

```sql
CREATE TABLE IF NOT EXISTS manga_comic (
	hash    TEXT PRIMARY KEY,
	enabled INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS manga_folder (
	library_dir TEXT NOT NULL,
	folder_path TEXT NOT NULL,
	enabled     INTEGER NOT NULL,
	PRIMARY KEY (library_dir, folder_path)
);
```

`manga_folder` is keyed like `folder_resume` (library-relative folder path), so it works for
unindexed comics too — `OpenUnindexedComic` already takes the same library-relative path.

Store methods:

```go
// MangaMode resolves hash's effective setting: comic row, else folder row, else false.
func (s *Store) MangaMode(hash, libraryDir, folderPath string) (bool, error)
// SetComicMangaMode upserts hash's override.
func (s *Store) SetComicMangaMode(hash string, enabled bool) error
// SetFolderMangaMode upserts the folder row and deletes manga_comic rows for hashes, in one tx.
func (s *Store) SetFolderMangaMode(libraryDir, folderPath string, enabled bool, hashes []string) error
```

`hashes` is supplied by the caller (the folder's comics), since `manga_comic` has no folder
column — a hash can move folders on rescan, so folder isn't stored per comic.

## enginestate

Thin wrappers passing `s.libraryDir`:

```go
func (s *State) MangaMode(hash, folderPath string) (bool, error)
func (s *State) SetComicMangaMode(hash string, enabled bool) error
func (s *State) SetFolderMangaMode(folderPath string, enabled bool, hashes []string) error
```

## Wiring (`cmd/longbox-reader`)

`openComicInReader` / the unindexed-open path resolve the comic's library-relative folder path
and look up `MangaMode` on the worker before building the view (lookup error → open with it off, then show an error dialog).
The folder's comic hashes for `SetFolderMangaMode` come from the Library view's cached items for
that folder (indexed + unindexed). Save errors show an error dialog — same as other Reader settings.

## Reader (`internal/reader`)

Same pattern as other settings:

```go
type MangaScope int
const (
	MangaScopeComic MangaScope = iota
	MangaScopeFolder
)

// Options
MangaMode          bool
OnMangaModeChanged func(enabled bool, scope MangaScope)
```

`View.mangaMode` is the single flag every behavior below reads. `setMangaMode(on, scope)`
updates the flag, button, progress bar, spread, and continue indicators immediately, then
calls `OnMangaModeChanged`.

### Toolbar button

`mangaButton` in `topBar`, left of the pages dropdown: "Manga" text styled like the dropdown
(black bg, white text, hover border, same height). Active → filled `progressBarRed` background.

### Modal

Click opens a `dialogshell` modal centered on the window, title "Enable Manga Mode" or
"Disable Manga Mode" per current state, body "Which comics do you want to present for
right-to-left reading?" ("left-to-right" when disabling). Buttons: **Just this comic**,
**The entire folder**, **Cancel**. Both action buttons set the opposite of the current
state at that scope. Cancel/Escape closes without change. While the modal is open, the
Reader's own key handling must not fire (arrow keys etc.).

### Navigation

- `typedKey`: Left → `nextPage`, Right → `prevPage` when on. Space/Home/End unchanged.
- `pageAreaTapped`: `tapZoneLeft`/`tapZoneRight` swap meaning, including the bars-visible
  continue-to-next/previous-issue branch.
- `pageAreaScrolled`: unchanged.

### Spreads

`showSpread` (single choke point for plain + auto-detect paths): when on and `hasRight`,
swap which slot receives the earlier page — image, failed flag, and anim bytes together.
Page indices/current-page bookkeeping unchanged; display only.

### Progress bar

- `seekSlider` gets a `rightToLeft bool`: `valueAt` and `thumbCenterX` mirror, and the filled
  portion draws from the right edge. Tap/drag still report the correct 0-based page.
- `progressBar.SetRightToLeft(on)`: swaps neighbor covers and current/total labels to the
  opposite sides (next cover on the left, previous on the right). The prev/next skip buttons
  never move -- previous always left, next always right.

### Continue indicators

"Continue to next issue" indicator moves to the left edge, "previous" to the right, matching
the direction a press would travel.

## Non-goals

- Ancestor-folder inheritance.
- Manga mode in the Library view (grid order, etc.).
- Auto-detecting manga from metadata.
- Syncing the setting to `library.ydb`.

## Testing

- `engine/progress`: precedence (comic > folder > default), explicit disable overrides an
  enabled folder, folder set clears listed comic overrides, idempotent schema on reopen.
- `seekSlider`: mirrored `valueAt`/`thumbCenterX` round-trip.
- `progressBar`: side swap of covers/labels; skip buttons stay put.
- `View`: key and tap flipping, spread slot swap (plain + auto-detect), button highlight,
  modal title by state, callback scope values, Cancel = no change.
- Manual: `build-gui.ps1` → `run-gui.ps1` → `screenshot.ps1` in both modes, single and
  2-page, bars shown.
