# File association + open-on-double-click

Let longbox-reader be Windows' handler for .cbz/.cbr (and, separately, .pdf) and open a file passed on its command line.

## Goals

- Double-clicking a comic in Explorer opens it in the Reader.
- A running instance receives the file instead of a second process starting.
- Registration from the Settings dialog, per-user (HKCU), no admin, no installer.
- .cbz/.cbr and .pdf opt in independently -- most users won't want PDFs going here.

Non-goals: installer, macOS/Linux registration (stubs only), silently forcing the default (Windows 10+ protects `UserChoice`; the user confirms once in Default Apps or "Open with -> Always").

## 1. Single instance (`internal/singleinstance`, new)

- `main` takes `os.Args[1]` as an optional file path, made absolute before anything else.
- **Ownership** via a named mutex (`CreateMutex("Local\\LongboxReader")`; `ERROR_ALREADY_EXISTS` = not owner). Non-Windows stub: always owner.
- **Transport**: AF_UNIX socket (pure Go; Windows 10 1803+) at `<os.UserCacheDir()>\longbox-reader\instance.sock`. Rejected: localhost TCP (port collisions, reachable by other local users), WM_COPYDATA (needs subclassing GLFW's wndproc).
- Owner: removes any stale socket file, listens. Non-owner: dials with bounded retries (owner may not be listening yet), calls `AllowSetForegroundWindow(ASFW_ANY)`, sends one line (absolute path, or empty = "just focus"), exits 0.
- Any IPC failure is non-fatal: non-owner that can't connect after retries runs as a normal second instance rather than refusing to start.
- API sketch: `Acquire(sockPath, arg string) (srv *Server, forwarded bool, err error)`; `Server.Serve(func(path string))`; `Server.Close()` (releases mutex, removes socket) -- called after `fyneApp.Run()` returns (`a.quit` -> `fyneApp.Quit` may skip `SetOnClosed`).
- Receiving side (`fyne.Do`): bring window to front -- `ShowWindow(SW_RESTORE)` if minimized, `SetForegroundWindow`, and `FlashWindowEx` if that fails (new helpers in `windowplacement_windows.go`, no-op elsewhere; fullscreen's topmost handling untouched) -- then `application.requestOpenFile(path)` if non-empty.

## 2. Opening a path (`cmd/longbox-reader`)

### Serialization

`requestOpenFile(path)` puts the path in a single pending slot (latest wins -- multi-select "Open" in Explorer sends N paths) and kicks `drainOpenFile` if it isn't already running. All steps below run as one chain on the UI goroutine, each async step continuing via callback; the chain re-reads the slot only at the start, so a newer request arriving mid-chain is picked up when the current one finishes.

Before starting:
- An open is in flight (LoadingView showing: `readerView == nil` but a session is being opened) -> wait for it to land, then continue.
- A comic is open -> close it via the Reader's real back path (`closeComicThen`, checkpoint runs) and continue in its callback.
- Settings or Bookmarks dialog open -> leave it; queue the path, drain when the dialog closes.
- Fullscreen -> stays fullscreen.

### Routing

1. `classifyPath(libraries, path)` -- pure, unit-tested -- returns the configured library whose root (parent of its `.yacreaderlibrary` dir) contains `path`, plus the library-relative folder path and file name. Both sides cleaned and `filepath.EvalSymlinks`'d (junctions/symlinks), compared case-insensitively on a separator boundary (`D:\Comics2` is not under `D:\Comics`; a root like `D:\` works). Folder path output in YACReader's format: `/`-separated with a leading `/`, root = `"/"`. Longest root wins if libraries nest. UNC vs. mapped-drive aliasing is not resolved (documented limitation).
2. In a non-active library -> switch to it (`switchActiveLibrary`). Only after the open comic is closed (above), so `openLibrary`'s `a.state.Close()` never races a session. Any worker jobs still queued against the old state (backdrop, grid loads) must already tolerate a closed state or be fenced -- the plan audits this. `openLibrary` returns `bool` (false when it bails into `promptMissingLibrary` or an error dialog -> drop the path).
3. In a library -> new `library.View.NavigateToPathThen(folderPath, then func(ok bool))`: waits for the tree (`v.root != nil`) and then the target folder's items to load, so `openComicInReader`'s `NeighboringComic`/`CurrentFolderComics` reads see the right `cachedItems`. On the worker: look up by folder path + file name (new `yacreader.DB.ComicByPath`, `enginestate.State.ComicByPath`) -- not by hash, since duplicate files share one.
   - Found -> `openComicInReader(c, false)`: full progress sync, skip buttons, Back lands in its folder.
   - Not found (not yet indexed) -> compute `yacreader.ComputeHash`, then existing `onOpenUnindexedComic(folderPath, fileName, hash)`.
4. Outside every library -> compute hash, new `enginestate.State.OpenExternalComic(absPath, hash)`: same as `OpenUnindexedComic` but with an absolute path (both refactored onto one helper). Progress in `progress.db` by hash, nil writer, no folder-resume bump, no skip buttons. Manga mode is comic-scope only (folder option hidden via a new `reader.Options` flag; `MangaMode(hash, "")`). Window title = file name minus extension. Back returns to the Library where it was.
5. No library configured (first run) -> stash the path; open it after Settings saves the first library. Cancel quits the app (existing behavior), dropping it.
6. Errors (missing file, unreadable archive, zero pages) -> existing error dialog, Library shown.

## 3. Registration (`internal/fileassoc`, Windows impl + no-op stub)

Two groups: `Comics` = .cbz, .cbr (ProgID `LongboxReader.Comic`); `PDF` = .pdf (ProgID `LongboxReader.PDF`). All under HKCU via `golang.org/x/sys/windows/registry` (already a dependency).

Enable(group):
- `Software\Classes\<ProgID>` -> default "Comic book archive" / "PDF document"; `DefaultIcon` = `"<exe>",0`; `shell\open` with `FriendlyAppName` = "Longbox Reader"; `shell\open\command` = `"<exe>" "%1"`.
- `Software\Classes\<ext>\OpenWithProgids\<ProgID>` (empty value) per extension.
- `Software\Classes\Applications\longbox-reader.exe\SupportedTypes` lists enabled extensions; `shell\open\command` as above.
- `Software\LongboxReader\Capabilities` -> `ApplicationName`, `ApplicationDescription`; `FileAssociations` has only enabled groups' extensions -> ProgID.
- `Software\RegisteredApplications\LongboxReader` = `Software\LongboxReader\Capabilities`.
- `SHChangeNotify(SHCNE_ASSOCCHANGED, SHCNF_IDLIST, nil, nil)`.

Disable(group): remove the group's OpenWithProgids values, `SupportedTypes` and Capabilities entries. The ProgID key itself is removed only if no extension's `...\FileExts\<ext>\UserChoice\ProgId` (read-only; reading is allowed) still points at it -- otherwise deleting it would break double-click; the UI tells the user to pick another default in Default Apps. When no group remains, also remove `Software\LongboxReader`, the RegisteredApplications value and the `Applications\longbox-reader.exe` key. `SHChangeNotify` again. Never writes `UserChoice` or an extension's own default value.

`Status(group) -> {Off, On, OnElsewhere}`: On if the ProgID's command points at the current exe (`os.Executable`, symlinks resolved, case-insensitive), OnElsewhere if another path. Dev builds (`bin\longbox-reader.exe`) and `go run` temp exes legitimately show OnElsewhere against a release install -- expected.

Base key injectable so tests run under `HKCU\Software\LongboxReaderTest`.

## 4. Settings UI (`internal/settings`)

New "File associations" section (Windows only; hidden elsewhere), two existing-style `toggleSwitch` rows:
- "Open .cbz / .cbr files with Longbox Reader"
- "Open .pdf files with Longbox Reader"

Toggle reflects `Status` when the dialog opens. OnElsewhere shows as on with a muted "registered to a different location -- toggle to update" note. Applied immediately on toggle (an OS action, not staged until Save). After an enable, a muted line plus "Choose default apps..." button opening `ms-settings:defaultapps`, since Windows requires the user to confirm the default. After a disable that left the ProgID in place (still the user's default), a muted note pointing at the same button. Errors -> `dialog.ShowError`, toggle reverts. Settings gets these via new `Options` callbacks so the package stays registry-free.

Nothing is stored in `config.json`: the registry is the source of truth.

## Testing

- `singleinstance`: owner/non-owner handoff, empty-arg focus message, stale-socket removal by owner, dial retry while owner is still starting, concurrent `Acquire` (exactly one owner) -- temp dirs and unique mutex names.
- `fileassoc`: enable/disable each group independently, shared-key cleanup only when both off, ProgID kept while a (test-root) UserChoice references it, `Status` incl. OnElsewhere -- against the injectable test root, cleaned up after.
- `classifyPath`: inside/outside, case differences, sibling prefix, drive-root library, nested libraries, YACReader folder-path format.
- `DB.ComicByPath`, `OpenExternalComic`: existing fixtures.
- `NavigateToPathThen`: tree-not-yet-loaded and folder-load-completes cases.
- Manual: `run-gui.ps1` with a path arg; second launch forwards and focuses (incl. minimized); multi-select Open in Explorer (last wins, no errors); open while a comic is open and while one is loading; register via Settings, double-click an indexed comic, an unindexed one, one outside every library, one in a non-active library; `verify.ps1 -Race`.
