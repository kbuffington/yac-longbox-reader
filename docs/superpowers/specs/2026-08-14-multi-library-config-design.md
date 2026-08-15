# Multi-Library Config Support — Design

## Goal

Today `config.Config.Libraries` is list-shaped but only ever holds zero or one
entry: `Libraries[0]` (when present) simply *is* the active library, with no
add/remove/switch UI. This doc designs the first real multi-library support
(todo item 3): the Settings dialog gains a library list, and the ability to
add, rename, delete (from this app's config only — never touching the actual
`.yacreaderlibrary` files on disk), and select which configured library is
active. Selecting a different active library from the breadcrumbs (todo item
4) is explicitly out of scope — this doc only adds the ability to switch
active library from the Settings dialog itself.

## Config shape (`internal/config`)

```go
type Config struct {
    Libraries       []LibraryConfig `json:"libraries"`
    ActiveLibraryDir string         `json:"activeLibraryDir,omitempty"`
    // ... existing fields unchanged
}
```

`ActiveLibraryDir` names the active entry by its `Dir` (not an index) —
stable across add/delete/reorder, and `Dir` is already the unique key used
everywhere else in this codebase (it's what the Engine and `library.Session`
key off of). An explicit field replaces the old "`Libraries[0]` is active"
convention flagged as the natural next step in
`docs/superpowers/specs/2026-08-04-library-settings-dialog-design.md`'s
Future Extensibility section: reordering the list to keep the active entry
at index 0 would mean the list's on-screen order silently changes every time
the user switches libraries, which would look odd now that there's an actual
list on screen.

New helper:

```go
// ActiveLibrary returns the entry whose Dir matches c.ActiveLibraryDir,
// falling back to Libraries[0] if ActiveLibraryDir is empty or doesn't
// match any entry (e.g. an old config from before this field existed, or
// hand-edited JSON). ok is false only when Libraries itself is empty.
func (c Config) ActiveLibrary() (lib LibraryConfig, ok bool)
```

This helper replaces every `a.cfg.Libraries[0]` call site in `main.go`.

`Load()`'s validity check becomes "`Libraries` non-empty and
`ActiveLibrary()` resolves to an entry with a non-empty `Dir`" — same spirit
as today's check, just routed through the helper. Old configs (written
before this field existed) simply have no `activeLibraryDir` key;
`ActiveLibrary()`'s fallback to `Libraries[0]` means they keep working with
zero migration, consistent with this package's existing "unmigrated/invalid
shapes just read as unconfigured" policy.

## `internal/settings` package

### `Show()` signature

The single `current config.LibraryConfig, hasExisting bool` pair is replaced
by the full list and the active dir:

```go
func Show(
    win fyne.Window,
    libraries []config.LibraryConfig,
    activeDir string,
    currentHideDuplicateSeriesNames bool,
    currentHideFileExtensions bool,
    currentBlackBackground bool,
    pickLibrary func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()),
    onSave func(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool),
    onCancel func(),
) *Dialog
```

`libraries`/`activeDir` describe the presently-configured state; an empty
`libraries` slice means first run (no library configured yet), same meaning
`hasExisting=false` had before.

### `Dialog` additions

Selecting a row to view/rename it and marking a row as the library that
becomes active on Save are **two independent actions**, not one — tapping a
row to look at or rename it must not, by itself, stage a library switch, or
renaming an inactive library would always trigger a reopen. So the dialog
tracks two separate pieces of staged state instead of the single `d.dir`
this section originally described:

- `libraries []config.LibraryConfig` — a local staged copy of the list.
  Add/Delete mutate it directly; Cancel simply discards it, since nothing is
  persisted until Save (same staged-until-Save pattern the dialog already
  uses for a single folder pick today).
- `d.editingDir` — the `Dir` of whichever entry's Path/Name are currently
  loaded into `d.pathLabel`/`d.nameEntry` for viewing/renaming. Changed only
  by tapping a row's body or by Add Library.
- `d.activeDir` (replaces the old `d.dir`) — the `Dir` of whichever entry is
  staged to become active on Save; this is what's passed to `onSave`.
  Changed only by tapping a row's radio dot, or by Add Library (a freshly
  added library is staged as both editing and active — see below).
- `libraryList *fyne.Container` — holds one `libraryRow` widget per entry in
  `d.libraries`; rebuilt by `refreshLibraryList()` whenever the list,
  `d.editingDir`, or `d.activeDir` changes. A row's radio dot fills when its
  `Dir == d.activeDir`; a row gets a subtle background highlight when its
  `Dir == d.editingDir` (independent of the dot — the two can point at
  different rows, e.g. you're renaming library B while library A stays the
  staged-active one).

### `libraryRow` widget (new file, `internal/settings/libraryrow.go`)

A custom widget (same "own drawn widget instead of `widget.Button`" pattern
already established by `internal/library/settingsbutton.go` and
`internal/settings/toggle.go`): a radio dot on the left (filled red when
`active`, empty grey ring otherwise — reusing `progressBarFillColor` from
`internal/library/tile.go`, this app's existing reading-progress accent
color, not a danger/destructive signal), the library's name (bold) and path
(smaller, muted) stacked in the middle (highlighted background when
`editing`), and a trash icon on the right. Chosen over a highlighted-row
alternative in an earlier visual mockup pass during brainstorming (not
committed to the repo).

```go
func newLibraryRow(lib config.LibraryConfig, active bool, editing bool, onActivate func(), onSelect func(), onDelete func()) *libraryRow
```

Three independent tap targets: the radio dot calls `onActivate`; the rest of
the row's body calls `onSelect`; the trash icon calls `onDelete`. None of the
three trigger either of the others.

### Interaction flows

- **Select a row** (tapping its body, not the radio dot) — before switching,
  **commits the in-progress name edit**: writes `d.nameEntry.Text` into
  `d.libraries[current d.editingDir].Name`. Then loads the newly-selected
  row's `Dir`/`Name` into `d.pathLabel`/`d.nameEntry` (exactly like today's
  post-pick behavior), sets `d.editingDir`, and refreshes the list to move
  the highlight. Does **not** touch `d.activeDir` or Save's enabled state.
  Without the commit step, renaming library A then clicking to view library
  B without saving would silently drop A's edit.
- **Activate a row** (tapping its radio dot) — sets `d.activeDir` to that
  row's `Dir`, refreshes the list to move the dot, and enables Save. Does
  **not** touch `d.editingDir`/`d.pathLabel`/`d.nameEntry` — you can activate
  a library without it being the one currently shown in the form.
- **Add Library** (renamed from "Open Library" — see below) — calls
  `pickLibrary` with `d.activeDir` as `startDir` (the picker opens browsing
  near the currently-active library, same reasoning as today's single-dir
  case, not near whatever's merely being viewed/renamed). If the picked `Dir` already exists in
  `d.libraries`, shows an error dialog ("This library is already added")
  and leaves everything else untouched. Otherwise appends a new entry
  (name defaulted via `filepath.Base(firstrun.DisplayPath(dir))`, same
  derivation as today), then runs **both** the Select and Activate flows
  against it — a freshly added library is immediately staged as active and
  ready to rename, matching the single-library dialog's existing "a fresh
  pick immediately stages and enables Save" behavior.
- **Rename** — unchanged mechanism (typing in `d.nameEntry`); captured by
  the commit step above and by Save itself. Always applies to
  `d.editingDir`'s entry, regardless of which row is active.
- **Delete** (trash icon on a row) — removes that entry from `d.libraries`
  by `Dir` match, then independently checks both pieces of state:
  - If the deleted row's `Dir == d.editingDir`: re-run the Select flow
    against `d.libraries[0]` if any remain (its own "commit the in-progress
    edit" step is moot here, since the row it would have committed to was
    the one just deleted); otherwise (list now empty) reset to the
    placeholder state — `d.editingDir = ""`, path label shows "No library
    selected", name field cleared.
  - If the deleted row's `Dir == d.activeDir`: re-run the Activate flow
    against `d.libraries[0]` if any remain; otherwise `d.activeDir = ""`
    and Save is disabled.
  - A row that's neither is simply removed and the list refreshed.
  - **No confirmation dialog.** The whole Settings dialog is already
    staged-until-Save, so Cancel is the existing undo path — consistent
    with how a wrong folder pick is undone today.
- **Save** — commits any in-progress name edit for `d.editingDir` (same as
  the Select flow's commit step), then calls
  `onSave(d.libraries, d.activeDir, ...)`.

There is no way to re-point an already-added entry's folder path — only
add/rename/delete, matching the todo's exact wording. If a folder was added
by mistake, delete that entry and add the correct one.

**Save stays disabled whenever `d.libraries` is empty** (covers both first
run and deleting down to zero), so `onSave` never fires with an empty list.

## `cmd/longbox-reader/main.go` wiring

- **`openLibrary(dir, name string)`** loses its
  `a.cfg.Libraries = []config.LibraryConfig{{Name: name, Dir: dir}}` stomp
  — callers now own staging `a.cfg.Libraries` themselves. It sets
  `a.cfg.ActiveLibraryDir = dir`, persists, opens a new `enginestate.State`
  (closing the old one only once the new one succeeds, as today), rebuilds
  `libraryView`, sets window content and title bar. It also loses its
  internal `LastFolderPath` reset — "did the active library actually
  change" is something only the caller can answer by comparing before/after
  values, so that decision moves to the caller.
- **`renameLibrary` is removed.** A Save that doesn't change the active
  library just persists `a.cfg.Libraries` directly and updates the open
  `libraryView` in place (name/checkboxes/background), without touching
  engine state — the same "avoid reopening SQLite connections for a
  no-op-to-engine change" reasoning `renameLibrary` existed for originally,
  now folded into `openSettings`'s `onSave` closure since it's the only
  caller.
- **`openSettings`**:
  ```go
  func (a *application) openSettings() {
      previousActiveDir := a.cfg.ActiveLibraryDir
      settings.Show(a.win, a.cfg.Libraries, previousActiveDir,
          a.cfg.HideDuplicateSeriesNames, a.cfg.HideFileExtensions, a.cfg.LibraryBlackBackground,
          firstrun.PickLibrary,
          func(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames, hideFileExtensions, blackBackground bool) {
              a.cfg.HideDuplicateSeriesNames = hideDuplicateSeriesNames
              a.cfg.HideFileExtensions = hideFileExtensions
              a.cfg.LibraryBlackBackground = blackBackground
              a.cfg.Libraries = libraries

              if activeDir != previousActiveDir {
                  a.cfg.ActiveLibraryDir = activeDir
                  a.cfg.LastFolderPath = ""
                  lib, _ := a.cfg.ActiveLibrary()
                  a.openLibrary(lib.Dir, lib.Name)
              } else {
                  a.cfg.ActiveLibraryDir = activeDir
                  if err := config.Save(a.configPath, a.cfg); err != nil {
                      dialog.ShowError(err, a.win)
                  }
                  if a.libraryView != nil {
                      lib, _ := a.cfg.ActiveLibrary()
                      a.libraryView.SetHideDuplicateSeriesNames(hideDuplicateSeriesNames)
                      a.libraryView.SetHideFileExtensions(hideFileExtensions)
                      a.libraryView.SetBlackBackground(blackBackground)
                      a.libraryView.SetLibraryName(lib.Name)
                  }
              }
              applyTitleBarDarkMode(a.cfg.LibraryBlackBackground)
          },
          func() {
              if len(a.cfg.Libraries) == 0 {
                  a.quit()
              }
          },
      )
  }
  ```
  `a.cfg.ActiveLibraryDir` must be set to the *new* `activeDir` **before**
  calling `a.cfg.ActiveLibrary()` in the switching branch above — that
  helper resolves purely from `a.cfg.ActiveLibraryDir`
  (`internal/config`'s `ActiveLibrary()`, above), so resolving it first
  would still return the outgoing library and reopen the wrong one.
- **Startup** (`main()`): `if len(cfg.Libraries) > 0 { lib :=
  cfg.Libraries[0]; a.openLibrary(lib.Dir, lib.Name) }` becomes
  `if lib, ok := cfg.ActiveLibrary(); ok { a.openLibrary(lib.Dir, lib.Name) }`.

## Error handling

- **Invalid folder picked** (Add Library): unchanged —
  `firstrun.PickLibrary`'s existing validation shows an error dialog and
  calls `onCancelled`.
- **Duplicate folder picked** (already in the list): new — error dialog,
  staged list left untouched.
- **Empty list**: Save stays disabled whenever `d.libraries` is empty, so
  `main.go`'s `onSave` closure never has to defensively handle an empty
  `libraries`/blank `activeDir`.
- **`enginestate.Open` fails on a library-switching Save**: unchanged
  existing behavior — shows an error dialog. `a.cfg` was already mutated
  in-memory (by the caller, before `openLibrary` was called) but never
  persisted since `openLibrary` returns before `config.Save` on this path —
  same pre-existing quirk this codebase's single-library flow already has,
  not made worse by this change.

## Testing

- `internal/config`: tests for `Config.ActiveLibrary()` — resolves the
  matching entry, falls back to `Libraries[0]` when `ActiveLibraryDir` is
  empty or stale, `ok=false` when `Libraries` is empty. Update `Load`/`Save`
  round-trip tests for the new field.
- `internal/settings`:
  - `libraryRow`: active vs. inactive dot rendering, editing vs.
    non-editing highlight; tapping the radio dot fires `onActivate` only;
    tapping the row body fires `onSelect` only; tapping the trash icon
    fires `onDelete` only — confirm no tap target triggers more than one
    callback.
  - `Dialog` construction from a multi-entry `libraries`/`activeDir`: the
    list renders one row per entry, the active one's dot filled, path/name
    fields seeded from the active entry (both `editingDir`/`activeDir`
    start equal to the passed-in `activeDir`), Save starts enabled.
  - Select (row body): commits a pending name edit on the previously-`editingDir`
    row before switching; loads the newly-selected row into the form;
    leaves `activeDir`/the radio dot/Save's enabled state untouched.
  - Activate (radio dot): moves the dot and enables Save; leaves
    `editingDir`/the form fields untouched. **Renaming a library that isn't
    active must not move the dot or change `activeDir`** — this is the
    scenario the interaction-flow split above exists to keep working.
  - Add: rejects a duplicate `Dir` with an error dialog and no list change;
    a valid pick appends and sets both `editingDir` and `activeDir` to the
    new entry.
  - Delete: removing a row that's neither `editingDir` nor `activeDir`
    leaves both untouched. Removing the `editingDir` row falls back the
    form to the first remaining entry (or the empty placeholder state).
    Removing the `activeDir` row independently falls back the dot to the
    first remaining entry (or clears it, disabling Save) — verify deleting
    a row that is *both* falls back both pieces of state correctly, and
    that deleting a row that's only one of the two leaves the other alone.
  - Save: calls `onSave` with the final list and `activeDir`, including any
    in-progress edit on whichever row is `editingDir`.
- `cmd/longbox-reader`: still no test package (existing precedent — thin
  wiring, verified manually per this project's established practice).
  Manual pass: rename a library that isn't active (no reload/flicker of the
  active view); add a second library and switch to it (engine reopens,
  title bar/background follow); delete the active library (falls back to
  another entry and reopens); delete down to the last library (Save stays
  disabled until Add is used again).
- Doc comments that go stale and need updating alongside this change
  (same category the 2026-08-04 spec called out for its own changes):
  `internal/settings/settings.go`'s package doc comment and `Show`'s doc
  comment both currently describe a single "Open Library" button and a lone
  active library; update for the list + "Add Library" button. `main.go`'s
  `library.View.New`/`openLibrary`/startup-block comments that reference
  `a.cfg.Libraries[0]` should reference `Config.ActiveLibrary()` instead.
  `internal/config/config.go`'s own `Config` doc comment currently narrates
  the exact "`Libraries[0]` is active... a future multi-library feature
  would add an explicit field" convention this spec replaces — update it to
  describe `ActiveLibraryDir`/`ActiveLibrary()` instead.

## Future extensibility (not this change)

- **Breadcrumb-based library switching** (todo item 4) — a new entry before
  the first breadcrumb, `theme.IconNameStorage`, opening some as-yet-
  undecided UI (dropdown vs. a dedicated grid view) to pick the active
  library without going through Settings. This doc's `ActiveLibraryDir`
  field and `Config.ActiveLibrary()` helper are exactly what that feature
  will read/write; no config shape changes anticipated for it.

## Non-goals

No changes to how the Engine reads/writes library data. No re-pointing an
already-added library's folder path (delete and re-add instead). No
breadcrumb/grid-view library switcher (todo item 4, separate design). No
confirmation dialog on delete (Cancel is the existing undo path).
