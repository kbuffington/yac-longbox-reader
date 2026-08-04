# Library Settings Dialog — Design

## Goal

Today, the Library view's gear icon jumps straight to the OS folder picker
(`firstrun.PickLibrary`), and the configured library is a single unnamed path
(`config.Config.LibraryDir`). This doc designs a proper Settings dialog: shows
the active library's path (one level up from the `.yacreaderlibrary` folder,
which is what a user actually recognizes as "their" library) and a friendly
name, with an "Open Library" button to change it. It replaces the direct
picker on both the gear icon and first launch, and reshapes the config format
to be list-ready for a future multi-library switcher — without building that
switcher now.

## Config shape (`internal/config`)

```go
type LibraryConfig struct {
	Name string `json:"name"`
	Dir  string `json:"dir"` // the .yacreaderlibrary folder -- same meaning as today's LibraryDir
}

type Config struct {
	Libraries       []LibraryConfig `json:"libraries"`
	WindowWidth     int    `json:"windowWidth,omitempty"`
	WindowHeight    int    `json:"windowHeight,omitempty"`
	WindowMaximized bool   `json:"windowMaximized,omitempty"`
	LastFolderPath  string `json:"lastFolderPath,omitempty"`
}
```

`LibraryDir` is replaced by `Libraries`. There is no active-library index yet:
with no add/remove UI, `Libraries[0]` *is* the active library whenever the
list is non-empty. That index is a future addition, made when multi-library
support is actually built — not modeled speculatively now.

`Load()`'s validity check changes from "`LibraryDir` non-empty" to "`Libraries`
non-empty and `Libraries[0].Dir` non-empty". There is no migration from the
old flat `libraryDir` field: an existing config on disk simply reads as
unconfigured (`ok=false`), and the Settings dialog opens fresh, same as first
run. This is a one-time, low-cost re-pick+re-name for whoever already has a
library configured (currently just the developer).

## `internal/firstrun`: `DisplayPath`

One new function alongside the existing `PickLibrary`/`validate`:

```go
// DisplayPath returns dir's parent -- the actual library folder a user set
// up in YACReaderLibrary, as opposed to dir itself (the .yacreaderlibrary
// metadata folder inside it, which is what's actually persisted and passed
// to the Engine everywhere else). Used for display, and for deriving a
// library's default friendly name (filepath.Base of this).
func DisplayPath(dir string) string {
	return filepath.Dir(dir)
}
```

Nothing else in `firstrun` changes; `PickLibrary` still validates and returns
the `.yacreaderlibrary` directory itself, since that's what the rest of the
app (config, Engine) needs.

## `internal/settings` package

A new package, structured like `internal/library`'s `View`: an exported
constructor kicks things off, but returns a struct (`*Dialog`) so tests can
read its fields directly, the same shape `library.View`'s `New`/`newView`
split uses for testability. (Unlike `library.View`, this package has no
worker/`fyne.Do` dispatch to route around — everything here runs
synchronously on the UI goroutine in response to button taps — so there's no
need for `newView`'s second constructor-with-injectable-dispatch layer, just
the "return a handle" part.)

Save's "disabled until something is staged" requirement rules out
`dialog.NewCustomConfirm`: its returned `*ConfirmDialog` keeps its confirm
button unexported, with no enable/disable hook (confirmed against Fyne
v2.8.0's `dialog/custom.go` — only the unrelated `NewForm`/`FormDialog` has
that capability, driven by `widget.Form` validation). Instead, build the
dialog with `dialog.NewCustomWithoutButtons(title, content, win)` and
`(*CustomDialog).SetButtons([]fyne.CanvasObject{cancelBtn, saveBtn})`,
supplying our own `*widget.Button`s — `Dialog` keeps a reference to `saveBtn`
so it can call `Enable()`/`Disable()` directly.

```go
// Dialog is the handle Show returns for a shown Settings dialog. Its
// unexported fields let tests read staged state and drive button taps
// directly (test.Tap(d.saveBtn), inspect d.nameEntry.Text, etc.), the same
// way internal/library/view_test.go reads a *View's fields.
type Dialog struct {
	win         fyne.Window
	pickLibrary func(win fyne.Window, onChosen func(dir string), onCancelled func())
	onSave      func(name, dir string)
	onCancel    func()

	dialog     *dialog.CustomDialog
	pathLabel  *widget.Label
	nameEntry  *widget.Entry
	openLibBtn *widget.Button
	saveBtn    *widget.Button
	cancelBtn  *widget.Button

	dir string // staged; "" until current.Dir or a fresh pick populates it
}

// Show builds and displays a modal Settings dialog over win.
//
// current/hasExisting describe the presently-active library, if any (zero
// value/false on first run): the dialog prepopulates its path display and
// name field from current when hasExisting is true, or shows a placeholder
// otherwise.
//
// pickLibrary is firstrun.PickLibrary in production, injected so tests can
// fake the folder-picker without touching the real OS dialog.
//
// onSave is called with the staged (name, dir) when Save is pressed; the
// dialog does not persist or apply anything itself. onCancel is called when
// Cancel is pressed, unconditionally -- the caller decides what that means
// (see main.go wiring below).
func Show(
	win fyne.Window,
	current config.LibraryConfig,
	hasExisting bool,
	pickLibrary func(win fyne.Window, onChosen func(dir string), onCancelled func()),
	onSave func(name, dir string),
	onCancel func(),
) *Dialog
```

Behavior:

- **Construction**: `d.dir` seeds from `current.Dir` when `hasExisting` (so
  a rename-only Save — tapping Save without ever touching "Open Library" —
  has a valid staged `dir` to apply), else stays `""`.
- **Path display**: a read-only label. Prepopulated with
  `firstrun.DisplayPath(current.Dir)` if `hasExisting`, else a placeholder
  ("No library selected").
- **Name field**: an editable `*widget.Entry`, prepopulated with
  `current.Name` if `hasExisting`, else blank.
- **"Open Library" button** (`d.openLibBtn`): calls `pickLibrary`. On a valid pick, updates
  `d.dir`, updates the path display, **always** overwrites the name field
  with the newly-picked folder's derived name
  (`filepath.Base(firstrun.DisplayPath(newDir))`) — no tracking of whether
  the name was previously customized; a fresh pick always re-derives it —
  and calls `d.saveBtn.Enable()`. `PickLibrary`'s own error dialog +
  `onCancelled` already handle an invalid folder by leaving staged state
  (and `saveBtn`'s enabled state) untouched.
- **Save button**: starts disabled unless `hasExisting` (so a fresh first
  run can't Save before ever picking a folder); tapping it calls
  `d.dialog.Hide()` **then** `onSave(nameEntry.Text, d.dir)` — closing the
  dialog first, not after, so that if `onSave`'s underlying work fails (see
  Error Handling below) its error dialog shows over whatever's behind the
  Settings dialog, not stacked on top of it.
- **Cancel button**: tapping it calls `d.dialog.Hide()` then `onCancel()`
  unconditionally; the dialog itself has no opinion on what `onCancel`
  means.

Staged state is just `d.dir` plus whatever's currently typed in
`d.nameEntry` — no separate staged-name string, the entry widget already
holds it.

## `cmd/longbox-reader/main.go` wiring

- `application.pickLibrary` is replaced by `application.openSettings`, wired
  as `library.View`'s `onSettings` (same gear button, same position), and
  also called from `main()` in place of today's direct `a.pickLibrary()` call
  when no library is configured — first run and later changes now go through
  the same dialog. `library.View.New`'s doc comment currently says
  "`onSettings` ... the caller wires this to `firstrun.PickLibrary`" — update
  that line since the caller now wires it to `application.openSettings`
  instead.
- `application` gains a `quit func()` field, set in `main()` to
  `fyneApp.Quit`.
- `openSettings` branches on whether the staged `dir` actually changed:
  ```go
  func (a *application) openSettings() {
  	current := config.LibraryConfig{}
  	hasExisting := len(a.cfg.Libraries) > 0
  	if hasExisting {
  		current = a.cfg.Libraries[0]
  	}
  	settings.Show(a.win, current, hasExisting, firstrun.PickLibrary,
  		func(name, dir string) {
  			if hasExisting && dir == current.Dir {
  				a.renameLibrary(name)
  				return
  			}
  			a.openLibrary(dir, name)
  		},
  		func() {
  			if !hasExisting {
  				a.quit()
  			}
  		},
  	)
  }
  ```
  A rename-only Save (the common case — editing the friendly name of an
  already-configured library without re-picking a folder) goes through
  `renameLibrary`, not `openLibrary`. `openLibrary` opens a *new*
  `enginestate.State` (a new set of SQLite connections against
  `library.ydb`/`progress.db`) before closing the old one — calling it when
  `dir` hasn't changed would briefly hold two sets of connections open
  against the same files, the kind of thing CLAUDE.md's "Concurrency
  gotchas" section warns this codebase has been bitten by before. It would
  also rebuild `library.View` from scratch, silently discarding the
  `unreadFirst` checkbox state and scroll position for a change that never
  touched the actual library content.
- `renameLibrary` updates just the name, in config only:
  ```go
  func (a *application) renameLibrary(name string) {
  	a.cfg.Libraries[0].Name = name
  	if err := config.Save(a.configPath, a.cfg); err != nil {
  		dialog.ShowError(err, a.win)
  	}
  }
  ```
- `openLibrary` gains a `name string` parameter; its body is otherwise the
  same shape as today, adapted to the new config field:
  ```go
  func (a *application) openLibrary(dir, name string) {
  	progressPath := filepath.Join(filepath.Dir(a.configPath), "progress.db")
  	state, err := enginestate.Open(dir, progressPath)
  	if err != nil {
  		dialog.ShowError(err, a.win)
  		return
  	}
  	if a.state != nil {
  		a.state.Close()
  	}
  	a.state = state
  	var currentDir string
  	if len(a.cfg.Libraries) > 0 {
  		currentDir = a.cfg.Libraries[0].Dir
  	}
  	if dir != currentDir {
  		a.cfg.LastFolderPath = ""
  	}
  	a.cfg.Libraries = []config.LibraryConfig{{Name: name, Dir: dir}}
  	if err := config.Save(a.configPath, a.cfg); err != nil {
  		dialog.ShowError(err, a.win)
  	}
  	a.libraryView = library.New(a.win, a.worker, a.state, a.openSettings, a.onOpenComic, a.cfg.LastFolderPath, a.onFolderChanged)
  	a.win.SetContent(a.libraryView.CanvasObject())
  }
  ```
  Called only when `dir` is actually new (a fresh pick, or the very first
  library ever configured) — `openSettings`'s branch above is what keeps a
  rename-only Save from reaching this path.
- `main()`'s `if cfg.LibraryDir != "" { a.openLibrary(cfg.LibraryDir) } else
  { a.pickLibrary() }` becomes `if len(cfg.Libraries) > 0 { lib :=
  cfg.Libraries[0]; a.openLibrary(lib.Dir, lib.Name) } else {
  a.openSettings() }`.

## Error handling

- **Invalid folder picked**: unchanged — `firstrun.PickLibrary`'s existing
  validation shows an error dialog and calls `onCancelled`, which for the
  Settings dialog just means the staged dir/name are left as they were.
- **`enginestate.Open` fails on Save**: unchanged existing behavior in
  `openLibrary` — shows an error dialog. The Settings dialog has already
  closed by this point (its Save button hides the dialog before calling
  `onSave`, per the Behavior section above), so on first run this leaves an
  error dialog over a blank window; same class of edge case as today's
  direct-picker flow failing after a seemingly-valid pick, not made worse by
  this change.
- **Empty friendly name on Save**: allowed. `LibraryConfig.Name` is simply
  `""`; nothing currently displays it outside the Settings dialog (a future
  multi-library switcher would need its own empty-name fallback, out of scope
  here).

## Testing

- `internal/firstrun`: test `DisplayPath` (parent-of-`.yacreaderlibrary`
  computation).
- `internal/config`: update `Load`/`Save` tests for the `Libraries` shape;
  add a test confirming an old-shape or empty config reads as unconfigured.
  `Config` becomes non-comparable with `==`/`!=` once `LibraryDir string`
  becomes `Libraries []LibraryConfig` — existing round-trip tests that do
  `if got != want` need to switch to `reflect.DeepEqual(got, want)` (or a
  field-by-field check), not just have their literal field values updated.
- `internal/settings`: new tests, following `internal/library`'s Fyne
  headless `test`-package conventions — calling `Show` directly (tests live
  in package `settings`, same as `library`'s tests live in package
  `library`) and reading/driving the returned `*Dialog`'s unexported fields:
  - `hasExisting=true` prepopulates `d.pathLabel`/`d.nameEntry` from
    `current`, `d.dir` from `current.Dir`, and `d.saveBtn` starts enabled;
    `hasExisting=false` shows the placeholder and `d.saveBtn` starts
    disabled.
  - `hasExisting=true`, `test.Tap(d.saveBtn)` **without** first tapping
    `d.openLibBtn` — the rename-only path — invokes `onSave` with
    `current.Dir` still intact (confirms construction seeds `d.dir`, not
    just the display).
  - `test.Tap(d.openLibBtn)` calls the injected `pickLibrary` fake; a test
    fake captures the `onChosen` closure `Dialog` passes it and invokes it
    directly (same shape `view_test.go`'s `fakeEngine` uses to fake Engine
    calls), letting the test confirm `d.dir`/`d.pathLabel` update,
    `d.nameEntry.Text` always resets, and `d.saveBtn` becomes enabled.
  - `test.Tap(d.saveBtn)` invokes `onSave` with `d.nameEntry.Text` and
    `d.dir`.
  - `test.Tap(d.cancelBtn)` invokes `onCancel`.
- `cmd/longbox-reader`: no test package exists today; not adding one for this
  change. The wiring is thin enough to verify manually (build + launch),
  consistent with how the recent tile-spacing fix was verified. Manual
  verification should specifically include a rename-only Save (confirm no
  visible reload/flicker of the library grid, and that `unreadFirst`/scroll
  position survive it) alongside a folder-changing Save.
- Doc comments that go stale and need updating alongside this change, beyond
  `library.View.New`'s (noted in the wiring section above):
  `internal/config/config.go`'s `Config`/`Load` comments currently describe
  a singular configured directory (`LibraryDir`); `internal/firstrun`'s
  package comment currently describes `PickLibrary` as reached directly
  from "the Library view's settings gear," which is no longer true once the
  gear opens the Settings dialog instead.

## Future extensibility (not this change)

- **Multiple libraries / a switcher UI.** The list-shaped config is prepared
  for this, but adding it means: an `ActiveLibrary` index (or similar), an
  "Add Library" flow alongside "Open Library" (replace-in-place vs.
  append-new), and a way to switch between saved entries from the Settings
  dialog or elsewhere.
- **Config migration from the old flat `libraryDir` field.** Explicitly
  deferred per this doc's Config shape section; would only be worth adding
  if this app gains users with existing configs worth preserving
  automatically.

## Non-goals

No changes to how the Engine reads/writes library data, no changes to the
Library view's grid/breadcrumb behavior beyond what's already covered
(`onSettings` now opens this dialog instead of the picker directly), no
multi-library UI.
