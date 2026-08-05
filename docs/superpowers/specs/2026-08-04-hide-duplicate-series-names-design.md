# Hide Duplicate Series Names on Issues — Design

## Goal

Comic filenames within a folder are usually `<series name> <issue #>[, suffix]`
— e.g. `Spider-Man 001 (digital)`, `Spider-Man 002 (digital)`. Repeating the
series name on every tile in a folder is redundant once the user is already
browsing that folder. This adds a Settings toggle, "Hide duplicate series
names on issues": when on, the Library view's per-folder issue tiles have
their common series-name prefix stripped from the *displayed* label (sort
order is untouched), leaving just the issue number and whatever comes after
it — `Spider-Man 001 (digital)` becomes `001 (digital)`. An issue whose name
doesn't share that folder's common prefix (e.g. a crossover one-shot filed in
the same folder) is left unchanged.

This is purely a display transform in `internal/library`; no engine, database,
or file-system changes.

## Algorithm (`internal/seriesname`)

A new, standalone, pure-logic package — no Fyne or engine dependency, so it's
unit-testable in isolation the same way `engine/archive`'s `naturalLess` is
(that comparator is unexported and page-sorting-specific, so it isn't reused
here; this is new, independent logic).

```go
package seriesname

// StripCommonPrefixes returns, for each name in names, the name with its
// folder's most common series-name prefix removed -- or the name unchanged
// if it doesn't share that prefix, or if no prefix in the set is strictly
// more common than every other. names is expected to be one folder's worth
// of comic display names (title, or file name when title is empty); order is
// irrelevant to the result, and the returned slice is the same length and
// order as names.
func StripCommonPrefixes(names []string) []string
```

For each name, independently:

1. Split into whitespace-delimited tokens, keeping each token's byte offset
   into the original string (`regexp.MustCompile(`\S+`).FindAllStringIndex`).
2. Find the **last** token matching `(?i)^#?\d+(\.\d+)?(\.(cbz|cbr))?$` —
   plain digits, optionally prefixed with `#`, optionally with a decimal
   component (for half/annual issues like `001.5`), optionally followed by a
   recognized comic-archive extension (`.cbz`/`.cbr`, case-insensitive). The
   extension-suffixed scenario matters: the Library view falls back to a comic's raw
   `FileName` (extension included) whenever it has no scraped `Title` — a
   filename with no other release-tag suffix, e.g. `"Saga 01.cbz"`, would
   otherwise tokenize to `"01.cbz"`, fail a plain-digits-only pattern, and
   never be recognized as containing an issue number at all. This is common
   enough (any comic without scraped metadata) that it can't be left
   unhandled; the extension stays part of the matched token and therefore
   part of the displayed suffix, consistent with how it's already shown
   today for Title-less comics.
3. If no token matches, the name has no identifiable issue-number boundary:
   it's left unchanged and takes no part in step 4 below.
4. Otherwise, `prefix` is `name` up to that token's start offset, trimmed of
   trailing whitespace; `suffix` is `name` from that offset onward (the
   numeric token through the end of the string, e.g. `"001 (digital)"`).

Across all names that produced a `prefix` in step 4:

5. Group by `strings.ToLower(prefix)` (case-insensitive — `"Spider-Man"` and
   `"spider-man"` count as the same series name).
6. The group with the strictly highest membership count wins. A tie for the
   top spot means no group wins — every name in the slice is returned
   unchanged. A winning group of size 1 (a folder with only one issue, or one
   issue with a prefix nothing else shares) still wins — no minimum-count
   floor.
7. Every name belonging to the winning group is replaced with its own
   `suffix` (computed per-name in step 4, so original casing/spacing of
   anything *after* the prefix is preserved exactly). Every other name is
   returned unchanged.

### Worked examples

**Example A — one folder, all five names passed to `StripCommonPrefixes` together:**

| Input | Output | Why |
|---|---|---|
| `Spider-Man 001 (digital)` | `001 (digital)` | `spider-man` is the winning group (count 2 vs. every other prefix's count 1) |
| `Spider-Man 002 (digital)` | `002 (digital)` | same winning group |
| `Spiderman One More Day 001` | `Spiderman One More Day 001` (unchanged) | `spiderman one more day` has count 1, loses to `spider-man`'s count 2 |
| `Batman (1942) 001` | `Batman (1942) 001` (unchanged) | `batman (1942)` has count 1, loses to `spider-man`'s count 2 |
| `Free Comic Book Day Special` | `Free Comic Book Day Special` (unchanged) | no numeric token found; takes no part in voting |

**Example B — each row is its own separate, independent folder (a single-name input to `StripCommonPrefixes`), showing prefix-boundary detection in isolation from the plurality vote:**

| Input | Output | Why |
|---|---|---|
| `Batman (1942) 001` | `001` | `(1942)` isn't a bare numeric token (parens fail the regex), so it stays part of the prefix and is stripped along with `Batman`; as the only name in the folder, its prefix trivially wins (count 1, no competing group) |
| `X-Men 2019 001` | `001` | the last numeric token is `001`, not the `2019` year token, so prefix is `X-Men 2019`; trivially wins as the sole entry |

**Example C — Title-less comics (raw `FileName`, extension included), each its own independent folder:**

| Input | Output | Why |
|---|---|---|
| `Saga 01.cbz` | `01.cbz` | `"01.cbz"` matches the issue-number pattern (digits + recognized extension), so it's the split token; prefix `"Saga"` is stripped, extension stays in the suffix |
| `Saga 01 (digital).cbz` | `01 (digital).cbz` | `"01 (digital).cbz"` tokenizes to `["Saga", "01", "(digital).cbz"]`; `"(digital).cbz"` doesn't match (parens), so the last matching token is plain `"01"` — prefix `"Saga"` is stripped, everything from `"01"` onward is kept as-is |

## Integration into `internal/library`

`view.go`'s `gridItem` gets a `displayLabel string` field. Folders continue
using `folder.Name` directly in `updateItem`; only comic items use
`displayLabel`.

```go
type gridItem struct {
	folder       *Node
	comic        *yacreader.Comic
	displayLabel string // comics only; folders use folder.Name directly
}
```

`buildItems` gains a `hideDuplicateSeriesNames bool` parameter. Sorting is
**unchanged** — still by full `comicSortKey`, regardless of the flag, so
toggling the setting never reorders tiles:

```go
func buildItems(path []*Node, comics []yacreader.Comic, unreadFirst bool, hideDuplicateSeriesNames bool) []gridItem {
	// ... existing children/sorted construction and sort.Slice, unchanged ...

	names := make([]string, len(sorted))
	for i, c := range sorted {
		names[i] = comicSortKey(c)
	}
	labels := names
	if hideDuplicateSeriesNames {
		labels = seriesname.StripCommonPrefixes(names)
	}

	items := make([]gridItem, 0, len(children)+len(sorted))
	for _, c := range children {
		items = append(items, gridItem{folder: c})
	}
	for i := range sorted {
		items = append(items, gridItem{comic: &sorted[i], displayLabel: labels[i]})
	}
	return items
}
```

`updateItem` uses `item.displayLabel` instead of calling `comicSortKey(c)`
directly:

```go
t.label.SetText(item.displayLabel)
```

`View` gets a `hideDuplicateSeriesNames bool` field, set at construction and
updatable afterward:

```go
type View struct {
	// ... existing fields ...
	hideDuplicateSeriesNames bool
}

// New's and newView's signatures each gain a trailing hideDuplicateSeriesNames
// bool parameter -- appended after the existing final parameter (onFolderChanged
// for New; dispatch for newView), threaded into the new field the same way
// unreadFirst's initial false is today (unreadFirst has no persisted initial
// value; this one does, sourced from config -- see main.go wiring below):
//
//   func New(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), onOpenComic func(yacreader.Comic), initialFolderPath string, onFolderChanged func(string), hideDuplicateSeriesNames bool) *View
//   func newView(win fyne.Window, worker *engineworker.Worker, state Engine, onSettings func(), onOpenComic func(yacreader.Comic), initialFolderPath string, onFolderChanged func(string), dispatch func(func()), hideDuplicateSeriesNames bool) *View

// SetHideDuplicateSeriesNames updates the flag and redraws the currently
// loaded folder's labels. Cheap: v.comics is already loaded, so this only
// recomputes buildItems and refreshes the grid -- no re-fetch from the
// Engine, unlike refreshComicsAndGrid.
func (v *View) SetHideDuplicateSeriesNames(hide bool) {
	v.hideDuplicateSeriesNames = hide
	v.refreshGrid()
}
```

`refreshGrid` passes `v.hideDuplicateSeriesNames` into `buildItems` alongside
the existing `v.unreadFirst`.

## Config (`internal/config`)

One new global field (not per-`LibraryConfig` — this setting applies the same
way regardless of which library is active):

```go
type Config struct {
	Libraries                []LibraryConfig `json:"libraries"`
	WindowWidth              int             `json:"windowWidth,omitempty"`
	WindowHeight             int             `json:"windowHeight,omitempty"`
	WindowMaximized          bool            `json:"windowMaximized,omitempty"`
	LastFolderPath           string          `json:"lastFolderPath,omitempty"`
	HideDuplicateSeriesNames bool            `json:"hideDuplicateSeriesNames,omitempty"`
}
```

Zero value (`false`) for any existing `config.json` on disk — no migration
needed, matches today's behavior (full names shown) until a user opts in.

## `internal/settings` dialog

A new checkbox added as another form row, and `Show`/`onSave` both gain a
bool:

```go
func Show(
	win fyne.Window,
	current config.LibraryConfig,
	hasExisting bool,
	currentHideDuplicateSeriesNames bool,
	pickLibrary func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()),
	onSave func(name, dir string, hideDuplicateSeriesNames bool),
	onCancel func(),
) *Dialog
```

`Dialog` gains a matching field alongside its other widget handles:

```go
type Dialog struct {
	// ... existing fields ...
	hideDuplicateCheck *widget.Check
}
```

```go
d.hideDuplicateCheck = widget.NewCheck("Hide duplicate series names on issues", nil)
d.hideDuplicateCheck.SetChecked(currentHideDuplicateSeriesNames)

content := widget.NewForm(
	widget.NewFormItem("Path", d.pathLabel),
	widget.NewFormItem("Name", d.nameEntry),
	widget.NewFormItem("", d.openLibBtn),
	widget.NewFormItem("", d.hideDuplicateCheck),
)
```

`saveBtn`'s handler reads `d.hideDuplicateCheck.Checked` alongside the
existing name/dir:

```go
d.saveBtn = widget.NewButton("Save", func() {
	d.dialog.Hide()
	d.onSave(d.nameEntry.Text, d.dir, d.hideDuplicateCheck.Checked)
})
```

This checkbox is independent of the "Open Library"/staged-`dir` flow — it has
its own current value from construction and its own live `Checked` state;
nothing about picking a new library folder touches it.

## `cmd/longbox-reader/main.go` wiring

`openSettings` passes the current config value in, and applies the new value
on save *before* delegating to `renameLibrary`/`openLibrary` (so it's
persisted as part of whichever `config.Save` call those already make), then
applies it live to whichever `*library.View` is now current:

```go
func (a *application) openSettings() {
	current := config.LibraryConfig{}
	hasExisting := len(a.cfg.Libraries) > 0
	if hasExisting {
		current = a.cfg.Libraries[0]
	}
	settings.Show(a.win, current, hasExisting, a.cfg.HideDuplicateSeriesNames, firstrun.PickLibrary,
		func(name, dir string, hideDuplicateSeriesNames bool) {
			a.cfg.HideDuplicateSeriesNames = hideDuplicateSeriesNames
			if hasExisting && dir == current.Dir {
				a.renameLibrary(name)
			} else {
				a.openLibrary(dir, name)
			}
			if a.libraryView != nil {
				a.libraryView.SetHideDuplicateSeriesNames(hideDuplicateSeriesNames)
			}
		},
		func() {
			if !hasExisting {
				a.quit()
			}
		},
	)
}
```

The `a.libraryView != nil` guard matters on first run: if the user's very
first "Open Library" pick fails inside `openLibrary` (e.g.
`enginestate.Open` errors on an invalid directory), `openLibrary` shows an
error dialog and returns *before* ever assigning `a.libraryView` (see its
existing body, unchanged by this design) — at that point `a.libraryView` is
still `nil`, and calling `SetHideDuplicateSeriesNames` on it unconditionally
would panic. On every other path — a rename-only Save (`a.libraryView`
already exists, `renameLibrary` doesn't touch it) or a successful
`openLibrary` call (assigns `a.libraryView` synchronously before this line
runs, no goroutine hop in between) — the guard is simply true and the call
applies the flag as intended.

`openLibrary`'s `library.New(...)` call gains the new argument, sourced from
config the same way `a.cfg.LastFolderPath` already is:

```go
a.libraryView = library.New(a.win, a.worker, a.state, a.openSettings, a.onOpenComic, a.cfg.LastFolderPath, a.onFolderChanged, a.cfg.HideDuplicateSeriesNames)
```

## Error handling

None needed beyond what already exists. `StripCommonPrefixes` has no failure
mode — every input string either matches the numeric-token pattern or
doesn't; there's no invalid input to reject. No new I/O, no new dialogs.

## Testing

- **`internal/seriesname/seriesname_test.go`** (new): table-driven, covering
  the algorithm section's worked examples (A, B, and C) plus: case-insensitive
  grouping (`"Spider-Man"` / `"spider-man"` grouped together), a tie between
  two equally-common prefixes (nothing strips), a winning prefix that occurs
  only once, `#001`-style and `001.5`-style numeric tokens, and
  `.cbz`/`.cbr`-suffixed tokens both with and without a release-tag suffix
  after the number (Example C's two cases) and with `.CBZ`/`.CBR` casing.
- **`internal/library/view_test.go`** (extend): add `buildItems` cases with
  `hideDuplicateSeriesNames` true/false, asserting `displayLabel` changes but
  item order (folders-then-comics, comic ordering within that) does not.
- **`internal/settings`** (extend existing dialog tests): `currentHideDuplicateSeriesNames`
  seeds the checkbox's initial `Checked` state; tapping Save invokes `onSave`
  with the checkbox's current `Checked` value.
- **`internal/config`** (extend existing round-trip test): `HideDuplicateSeriesNames`
  survives `Save`/`Load`.
- No `-race` concerns — this feature adds no new goroutines, channels, or
  shared mutable state; it's a pure function plus a UI-thread-only field.
- No GUI smoke-test is strictly required (verifiable by unit tests alone),
  but a manual check after implementation — toggle the setting against a
  folder with a real mixed-prefix set of issues — is cheap and worth doing.
- The new parameters on `buildItems`, `New`/`newView`, and
  `settings.Show`/`onSave` mean every existing call site of each needs a
  mechanical update, not just new test cases: `internal/library/view_test.go`'s
  existing `buildItems(...)` calls and its `newTestView` helper (and that
  helper's call sites), and `internal/settings/settings_test.go`'s existing
  `Show(...)` calls and `onSave func(name, dir string)` fakes. None of this
  changes behavior, but the implementation plan should account for it as
  part of the change's actual size.

## Non-goals

- No change to sort order, ever (see Algorithm/Integration sections above) —
  this is a display-only transform.
- No per-library override; the setting is global (see Config section).
- No editing of the underlying filename, title, or any `library.ydb` column
  — YACReaderLibrary's own data is untouched.
- No UI for reviewing/overriding which prefix "won" in a given folder; the
  algorithm's decision is final and silent (matches the plain "most common
  wins" behavior specified).
