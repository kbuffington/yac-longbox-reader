# Library Keyboard Navigation — Design

## Goal

Add full keyboard navigation to the Library grid: Left/Right/Up/Down move a selection cursor across
folders and comics, Home/End jump to the first/last item, and Enter/Return activates the selected item
(opens a folder, or opens a comic in the Reader). Backspace already goes up one folder level; this
design adds that the folder just navigated out of gets re-selected when you land back on its parent's
grid — and the same restore applies however you got there (Backspace, or clicking an ancestor
breadcrumb several levels up at once). Returning from the Reader also re-selects the comic that was just
closed, using the same underlying mechanism as the folder case, not a separate one.

## Why `GridWrap`'s own keyboard handling isn't used

`widget.GridWrap` already implements Left/Right/Up/Down navigation, a `currentHighlight` cursor,
`Select`/`Unselect` (a persistent, theme-styled highlight independent of focus), and `ColumnCount()`. It
would be the obvious mechanism to reach for, but two things about this codebase's existing setup rule out
using its `TypedKey` and tap-driven selection directly:

- **Fyne key routing has no fallthrough** (see `docs/superpowers/specs/*` UI hardening notes / CLAUDE.md):
  if `GridWrap` ever holds actual keyboard focus, `Canvas.SetOnTypedKey` — what `View.typedKey` uses
  today for F and Backspace — stops firing entirely. Giving the grid real focus would silently break both
  of those. So this feature is implemented entirely inside the existing `View.typedKey` canvas-level
  handler, never via `Canvas.Focus(v.grid)`.
- **This app's `tile` widget (`internal/library/tile.go`) implements `Tapped` itself**, and it's nested
  *inside* `GridWrap`'s own item wrapper. Fyne's hit-testing dispatches a tap to the deepest tappable
  object under the cursor, so taps go straight to `tile.Tapped`, never to `GridWrap`'s own item-level
  `Tapped` — which means `GridWrap`'s built-in tap-triggered `Select()`/focus-stealing code never runs
  today, and mouse clicks don't currently touch its `selected`/`currentHighlight` state at all.

What *is* reused: `GridWrap.Select(id)` for the visual highlight (it paints the theme's selection color
behind the tapped tile regardless of focus state, and already calls `scrollTo` internally — no separate
scroll-into-view call needed) and `GridWrap.ColumnCount()` for Up/Down math.

## State added to `View`

```go
selected           int           // index into cachedItems; -1 = nothing selected
folderChildMemory  map[int64]int64  // parent folder ID -> last-descended-into child folder ID
```

`selected` starts at `-1` and `folderChildMemory` starts as `make(map[int64]int64)` (not nil — `openFolder`
writes into it) in `newView`. Nothing is selected the
first time any folder is shown (root on startup, or a folder never visited this session) — confirmed
default.

## Selecting and activating an item

Three small helpers `View` gains:

```go
func (v *View) selectIndex(idx int)   // clamps idx into [0, len(cachedItems)-1] (no-op if empty);
                                       // sets v.selected, calls v.grid.Select(idx)
func (v *View) clearSelection()       // sets v.selected = -1, calls v.grid.UnselectAll()
func (v *View) activateItem(idx int)  // returns immediately, without calling selectIndex or opening
                                       // anything, if idx < 0 or idx >= len(cachedItems) -- deliberately
                                       // its own bounds check, not a delegation to selectIndex's
                                       // clamping (selectIndex clamps an out-of-range idx *into* range,
                                       // which is the wrong behavior here: Enter with nothing selected
                                       // must no-op, not open whatever item clamping happens to land on).
                                       // Otherwise (idx in range): calls selectIndex(idx), then either
                                       // v.openFolder(item.folder) or v.onOpenComic(*item.comic)
```

`clearSelection` matters because `widget.GridWrap` tracks its own selected index internally (an
unexported `selected []GridWrapItemID` field, confirmed by reading `fyne.io/fyne/v2@v2.8.0/widget/gridwrap.go`)
independent of `v.selected`, and nothing about rebuilding `v.cachedItems` touches it. Whenever this
design decides "nothing is selected" (fresh `-1`, no identity to preserve, no remembered child to
restore), that decision must be applied by explicitly calling `clearSelection()` — not just by skipping
the `Select()` call — otherwise `GridWrap` keeps painting whatever tile now happens to occupy its
previous numeric index as selected. This is the ordinary case, not a rare edge case: it happens every
time you open a folder that hasn't been visited yet in the session and that folder's item count is large
enough to have something sitting at the old index.

`updateItem`'s two tap closures (currently `func() { v.openFolder(folder) }` and
`func() { v.onOpenComic(c) }`) both become `func() { v.activateItem(id) }`, where `id` is the
`GridWrapItemID` `updateItem` was called with (already the correct captured-per-call index, same pattern
the closures use today). This is also what makes mouse clicks and keyboard navigation share one cursor:
clicking a tile moves `selected` to it for free, with no separate sync step. `onTappedSecondary` (the
right-click context menu) is unchanged — it doesn't move selection.

## Keyboard handling

Added to the existing `typedKey` switch (alongside `KeyF` and `KeyBackspace`):

| Key | Behavior |
|---|---|
| Left / Right | `selectIndex(selected ± 1)` — a flat index step, so it naturally continues into the next/previous row at a row boundary, matching `GridWrap`'s own reference Left/Right behavior |
| Up / Down | `selectIndex(selected ∓/± v.grid.ColumnCount())` |
| Home / End | `selectIndex(0)` / `selectIndex(len(cachedItems)-1)` |
| Enter / Return (`fyne.KeyReturn, fyne.KeyEnter`, matching the Reader's existing convention) | `activateItem(selected)` |

If `selected` is `-1` when an arrow key is pressed, the first press selects index `0` regardless of
direction (establishes a starting point rather than moving relative to nothing).

## Restoring selection

Two mechanisms, both matching by *identity* — a `gridItem`'s `folder.ID` (via its embedded
`yacreader.Folder`) if it's a folder, or `comic.Hash` if it's a comic — rather than raw index —
deliberately, since `unreadFirst` can reorder comics between when one is opened and when the Reader
returns, and raw-index restore would silently point at the wrong tile after such a reorder.

**1. Same-folder identity preserve — always runs, in `refreshGrid`.** Before rebuilding `cachedItems`,
capture the currently-selected item's identity (if any). After rebuilding, look for that same identity in
the new list; if found, reselect it via `selectIndex`, otherwise call `clearSelection()` explicitly (see
above — this is not a no-op). This one mechanism handles two cases without knowing which one it's in:

- **Reader return**: closing a comic doesn't change `v.path`, and nothing touches `v.selected` while the
  Reader is showing, so it still points at the just-opened comic's old index when `Refresh()` (called by
  `main.go` when swapping content back) re-fetches and calls `refreshGrid`. The identity lookup finds that
  comic again (even if `unreadFirst` moved it) and reselects it.
- **Display-setting toggles** (`unreadFirst`, `hideDuplicateSeriesNames`, `hideFileExtensions`, which call
  `refreshGrid` directly): whatever was selected stays selected after the relabel/reorder, instead of the
  highlight silently landing on a different, unrelated tile.

**2. Cross-folder restore via `folderChildMemory` — only consulted when (1) finds nothing**, which in
practice means we've landed on a genuinely different folder (the old selected identity, from the folder we
left, can't match anything in a different folder's list). `openFolder` records
`folderChildMemory[current folder ID] = folder being opened's ID` before descending. This mechanism's
code lives in `refreshComicsAndGrid`'s callback, as a step *after* `refreshGrid` returns — not inside
`refreshGrid` itself, since `refreshGrid` is also called directly by handlers with no folder change to
restore into: `unreadCheck`, `SetHideDuplicateSeriesNames`, `SetHideFileExtensions`, and `setRead`
(the context-menu mark-read/unread callback). Concretely: after `refreshGrid` runs,
`refreshComicsAndGrid`'s callback checks `if v.selected < 0` (mechanism (1) found nothing) and, only then,
looks up `folderChildMemory[current folder ID]`; if a remembered child folder is present in the new
`cachedItems`, selects it via `selectIndex`. If no memory entry exists either, selection stays cleared
from mechanism (1)'s `clearSelection()` call — no further action needed.

This is keyed by folder ID, not by navigation path, so it needs no special-casing for how you got there:
Backspace (always exactly one level up) and clicking an ancestor breadcrumb (any number of levels at
once) both go through `openBreadcrumb` → `refreshComicsAndGrid`, and both land on whatever folder is now
current with the same lookup applied.

`folderChildMemory` is never pruned — at most one `int64`→`int64` entry per folder ever descended into
in the session, negligible even for a 10k+ comic library.

## Non-goals

- No wrap-around at the ends of a row for Left/Right (matches `GridWrap`'s own reference behavior: clamps
  at index `0`/`len-1`, doesn't wrap to the opposite end of the same row).
- No multi-select — `selected` is a single index, matching `GridWrap.Select`'s own single-item-selection
  model.
- No persistence of selection across app restarts — session-only state, not written to `config.json`.
- No change to `Backspace`'s existing "go up one level, no-op at root" behavior — this design only adds
  what gets selected on arrival.

## Testing

- `selectIndex`/`activateItem` bounds behavior: empty folder (no-op), single item, clamping at both ends.
- Left/Right/Up/Down/Home/End move `selected` as specified; Up/Down assert against `v.grid.ColumnCount()`
  read in the test itself rather than a hardcoded column count, so the test isn't coupled to a specific
  window/tile size.
- Down as the *first* navigation key press (starting from `-1`) in a grid with more than one column lands
  on index `0`, not `ColumnCount()-1` — the one case where skipping the "-1 → first press selects 0"
  special-case would silently produce a different result than clamping alone (Left/Right/Up all clamp to
  `0` regardless, so only Down actually exercises this branch).
- Enter on a folder item calls `openFolder`; Enter on a comic item calls `onOpenComic`; Enter with nothing
  selected is a no-op.
- Tapping a tile moves `selected` to it (mouse/keyboard cursor sync).
- Descend into a folder, then Backspace back up: the folder just left is selected on return.
- Descend two levels deep, then click the root breadcrumb: the first-level folder is selected on return
  (cross-folder restore applies regardless of how many levels were skipped).
- Toggling `unreadFirst` while a comic is selected preserves the selection on the same comic after
  reordering.
- Marking a comic read/unread via the context-menu (`setRead`) while `unreadFirst` is on and that comic is
  selected preserves the selection through the resulting reorder, same as the toggle case above.
- Simulated Reader-return (`Refresh()`) reselects the comic that was open, including when its position
  changed due to a read-state-driven reorder.
- Opening a folder that has never been visited this session, where the source folder's selected index
  would otherwise land on a real item in the destination folder (i.e., destination item count > source
  index): confirms `v.selected == -1` after the navigation. Note this specific case can only be verified
  through `v.selected` and observable behavior (e.g. a subsequent Home/arrow press starting fresh from
  index 0 rather than from a stale index) — `GridWrap`'s own internal `selected` slice is unexported and
  not directly inspectable from `internal/library`'s test package, so this test cannot assert on the
  widget's painted highlight directly, only on `View`'s own state and the `clearSelection()` call having
  been made (e.g. via a thin test seam, or by asserting `v.selected == -1` plus that the next relative
  move lands where a fresh `-1` implies, which is the observable proof the clear happened).
