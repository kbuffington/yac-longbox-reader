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

- `libraries []config.LibraryConfig` — a local staged copy of the list.
  Add/Delete mutate it directly; Cancel simply discards it, since nothing is
  persisted until Save (same staged-until-Save pattern the dialog already
  uses for a single folder pick today).
- `d.dir` (existing field) keeps doing the same job it does today — the
  `Dir` of whichever entry is currently selected/staged as active — now
  additionally used to look up which row in `d.libraries` is highlighted.
- `libraryList *fyne.Container` — holds one `libraryRow` widget per entry in
  `d.libraries`; rebuilt by `refreshLibraryList()` whenever the list or
  selection changes.

### `libraryRow` widget (new file, `internal/settings/libraryrow.go`)

A custom widget (same "own drawn widget instead of `widget.Button`" pattern
already established by `internal/library/settingsbutton.go` and
`internal/settings/toggle.go`), matching the chosen mockup layout: a radio
dot (filled red when active/selected, empty grey ring otherwise), the
library's name (bold) and path (smaller, muted) stacked in the middle, and a
trash icon on the right.

```go
func newLibraryRow(lib config.LibraryConfig, active bool, onSelect func(), onDelete func()) *libraryRow
```

Tapping anywhere in the row except the trash icon calls `onSelect`; tapping
the trash icon calls `onDelete` and does not also trigger `onSelect`.

### Interaction flows

- **Select a row** — before switching, **commits the in-progress name
  edit**: writes `d.nameEntry.Text` into `d.libraries[current d.dir].Name`.
  Then loads the newly-selected row's `Dir`/`Name` into `d.pathLabel`/
  `d.nameEntry` (exactly like today's post-pick behavior), sets `d.dir`,
  refreshes the list to move the highlight, and enables Save. Without the
  commit step, renaming library A then clicking to library B without saving
  would silently drop A's edit.
- **Add Library** (renamed from "Open Library" — see below) — calls
  `pickLibrary` exactly as today. If the picked `Dir` already exists in
  `d.libraries`, shows an error dialog ("This library is already added")
  and leaves everything else untouched. Otherwise appends a new entry
  (name defaulted via `filepath.Base(firstrun.DisplayPath(dir))`, same
  derivation as today), then runs the Select flow against it so it's
  immediately staged and ready to rename.
- **Rename** — unchanged mechanism (typing in `d.nameEntry`); captured by
  the commit step above and by Save itself.
- **Delete** (trash icon on a row) — removes that entry from `d.libraries`
  by `Dir` match.
  - If it was the selected row (`Dir == d.dir`): re-run the Select flow
    against `d.libraries[0]` if any remain; otherwise (list now empty)
    reset to the placeholder state — `d.dir = ""`, path label shows "No
    library selected", name field cleared, Save disabled.
  - If it wasn't selected: just remove it and refresh; selection untouched.
  - **No confirmation dialog.** The whole Settings dialog is already
    staged-until-Save, so Cancel is the existing undo path — consistent
    with how a wrong folder pick is undone today.
- **Save** — commits any in-progress name edit for the currently-selected
  row (same as the Select flow's commit step), then calls
  `onSave(d.libraries, d.dir, ...)`.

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
  - `libraryRow`: active vs. inactive rendering; tapping the row body fires
    `onSelect`; tapping the trash icon fires `onDelete` and not `onSelect`.
  - `Dialog` construction from a multi-entry `libraries`/`activeDir`: the
    list renders one row per entry, the active one highlighted, path/name
    fields seeded from the active entry, Save starts enabled.
  - Select: commits a pending name edit on the previously-selected row
    before switching; loads the newly-selected row; enables Save.
  - Add: rejects a duplicate `Dir` with an error dialog and no list change;
    a valid pick appends and auto-selects the new entry.
  - Delete: removing a non-selected row leaves selection untouched; removing
    the selected row falls back to the first remaining entry, or to the
    empty placeholder state (Save disabled) when it was the last one.
  - Save: calls `onSave` with the final list, including any in-progress
    edit on whichever row is currently selected.
- `cmd/longbox-reader`: still no test package (existing precedent — thin
  wiring, verified manually per this project's established practice).
  Manual pass: rename a library that isn't active (no reload/flicker of the
  active view); add a second library and switch to it (engine reopens,
  title bar/background follow); delete the active library (falls back to
  another entry and reopens); delete down to the last library (Save stays
  disabled until Add is used again).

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
