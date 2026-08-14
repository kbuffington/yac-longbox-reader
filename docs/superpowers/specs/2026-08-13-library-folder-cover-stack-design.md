# Library Folder Cover Stack — Design

## Goal

Replace the Library grid's plain folder icon with the folder's first comic's cover, rendered as a
"stack of comics" (cover plus two receding layers behind it) so a folder tile reads as *a folder full
of issues*, not a single issue, at a glance — without needing separate iconography.

## Data source

`library.ydb`'s `folder` table has a `firstChildHash` column, confirmed against a real library
(`F:\Comics\Marvel\.yacreaderlibrary\library.ydb`): every folder except the library root has it
populated, **including folders that contain zero comics directly** (e.g. "Avengers", "Captain America"
— pure folders-of-folders with `firstChildHash` still pointing to a descendant comic). YACReaderLibrary
has already done the recursive "look deeper" resolution itself at scan time, so this Engine doesn't need
its own recursive descent — same precedent as trusting `folder.path` (see CLAUDE.md's `FolderPath` note).

`yacreader.Folder` (`engine/yacreader/query.go`) gains a `FirstChildHash string` field; `FolderTree()`'s
`SELECT` gains the column. `schema.go`'s trimmed `CREATE TABLE folder` gains the column too — this alone
covers `engine/yacreader/query_test.go`'s fixture, since it executes `schemaSQL` directly. Separately,
`internal/enginestate/state_test.go` has its **own** independently duplicated raw-SQL `CREATE TABLE
folder` (its `newTestLibrary` helper's own doc comment explains why: `schemaSQL` is unexported, so this
package can't reuse it) — that copy needs the column added by hand too, or `TestFolderTree_AndComicsInFolder`
breaks once `FolderTree()` starts selecting a column its fixture table doesn't have. `Node`
(`internal/library/tree.go`) gets `FirstChildHash` for free via its embedded `Folder` — no new field there.

**NULL handling:** confirmed empirically (queried `typeof(firstChildHash)` directly) across three real
libraries — the root folder's `firstChildHash` is genuinely SQL `NULL`, not an empty string, in every
case. `FolderTree()`'s row-scan must account for this the same way it already does for `Comic.Title`/
`Comic.Path` elsewhere in this file: scan into a local `sql.NullString`, then assign `.String` into
`Folder.FirstChildHash` (which stays a plain Go `string`, defaulting to `""` when the column is NULL) —
*not* a direct `Scan(&f.FirstChildHash)` against the plain string field, which errors on a NULL row
("converting NULL to string is unsupported") and would break `FolderTree()` for every real library, since
every library has exactly one such row (the root).

## Visual design (`internal/library/tile.go`)

The cover sits flush at the tile's bottom-right corner; two layers behind it recede and peek out toward
the top-left corner, each layer extending *further* toward the top-left — i.e. with a *smaller* top/left
inset — than the layer in front of it, all three sharing the same bottom/right edge (flush, no inset) —
so the "staircase" of two visible bands only appears along the top and left edges:

| Layer | top/left inset | right/bottom inset |
|---|---|---|
| cover (front) | `folderCoverInset` (10px) | 0 (flush) |
| middle layer | `folderStackMidInset` (5px) | 0 (flush) |
| back layer | 0 (flush) | 0 (flush) — fills the whole 160×230 image box |

(Named for which layer each constant applies to, not by a relative "outer/inner depth," to avoid the
inset values reading backwards from what's intuitive.)

The cover's own rendered image is therefore not the full 160×230 box on a folder tile — it's inset by
`folderCoverInset` (10px) on its top and left edges to make room for the two layers behind it, unlike a
comic tile's cover, which fills the whole box. This is a real, visible change to how a folder's art is
framed (slightly smaller and shifted toward the bottom-right), not just an additive decoration on top of
an unchanged full-size cover — whatever mechanism ends up toggling the stack layers' visibility (see
`setFolderStack` below) must also resize/reposition the cover image itself between these two states, not
just show/hide the two rectangles.

Both stack layers are a fixed neutral color (not theme-driven, not sampled from the cover) — a muted
warm fill with a slightly darker stroke for edge definition, e.g. `#cbbfa8` fill / `#9c8f78` stroke as a
starting point. Exact depth/color values are tunable constants, expected to get hand-adjusted once
visible on screen (same as `selectionOutlineWidth` was last session) — not treated as final here.

This refines the exact numbers from the approved mockup slightly: the mockup's middle layer used
asymmetric insets (an artifact of quick CSS experimentation) that, worked through precisely, would have
made the back layer invisible — fully hidden behind the cover rather than showing as a second peeking
band. The corrected geometry above (all three layers anchored to the same flush bottom-right corner,
varying only the top-left inset) keeps the confirmed direction and produces a real two-layer stack.

**Implementation note:** Fyne's stock padding layouts (`layout.NewCustomPaddedLayout`, used elsewhere in
this file for `tilePadding`) *grow* their container's `MinSize` by the padding amount — they don't inset
content within a fixed-size box. Since `widget.GridWrap` fixes every cell's size from the template tile's
measured `MinSize()` (see `tileImageWidth`'s doc comment), the three layers need positioning that doesn't
change the composite's reported `MinSize` from today's `tileImageWidth`×`tileImageHeight`. Likely needs a
small custom `fyne.Layout` (fixed `MinSize`, explicit `Layout` positioning per the table above) rather
than composed stock padding layouts — left as an implementation detail for the plan.

`tile` gains two new `*canvas.Rectangle` fields (`stackLayerMid`, `stackLayerBack`), built once in
`newTile` and hidden by default, following the exact pattern `selectionOutline` already uses (built once,
toggled per-tile since `GridWrap` recycles tile instances between folder and comic items as the grid
scrolls/recycles). A new `setFolderStack(show bool)` method toggles both layers together, no-op if the
tile's current state already matches (same guard shape as `setSelected`).

## Population (`internal/library/view.go`'s `updateItem`)

- Folder items with a non-empty `FirstChildHash`: call the existing `v.setTileCover(t, folder.FirstChildHash)`
  (same background-decode/cache/broken-image-fallback machinery comic tiles already use — no new cover
  loading path) and `t.setFolderStack(true)`.
- Folder items with an empty `FirstChildHash` (in practice, only the library root — see Data source
  above): keep today's plain `theme.FolderIcon()` path, `t.setFolderStack(false)`.
- Comic items: `t.setFolderStack(false)` (in case the recycled tile was previously showing a folder).
- If a folder's cover file is missing or not yet generated (rescan hasn't produced a thumbnail), the
  existing `setTileCover` → `setCoverBroken` fallback applies unchanged, stack layers still shown behind
  it — it's still a folder, still worth signaling as one.
- Every folder gets the stack treatment regardless of how many comics it actually (recursively)
  contains, including a folder wrapping a single comic — deliberate simplicity, confirmed during design:
  no `numChildren`-based scaling of stack depth.

## Testing

- **`engine/yacreader/query_test.go`**: `TestFolderTree` asserts `FirstChildHash` is scanned correctly,
  including a folder whose `firstChildHash` column is SQL `NULL` (root, confirmed against real
  libraries — see Data source above), which must scan to `Folder.FirstChildHash == ""` without error.
- **`internal/enginestate/state_test.go`**: its own independently duplicated raw-SQL `CREATE TABLE
  folder` fixture (see Data source above) needs the `firstChildHash` column added, or
  `TestFolderTree_AndComicsInFolder` breaks — `FolderTree()` will select a column the fixture table
  doesn't have.
- **`internal/library/view_test.go`**: `updateItem` shows the folder's cover (via `state.CoverPath`) and
  the stack layers when `FirstChildHash` is set; falls back to the plain folder icon with no stack layers
  when it's empty; a comic item hides the stack layers on a tile a previous grid position left showing
  them.
- **`internal/library/tile_test.go`**: `setFolderStack` toggles both rectangles' visibility together,
  mirroring `TestTile_SetSelected_TogglesOutlineVisibility`; no-ops (no `Refresh`) when state doesn't
  change.

## Non-goals

- `folder.customImage` (YACReaderLibrary's own manual per-folder cover override) stays unused — nothing
  currently sets it in practice (0 folders in the inspected real library), and it's a separate feature if
  wanted later.
- No caching/precomputation beyond what `setTileCover`'s existing `coverLoader` already does — a folder's
  cover is just another hash through the same path a comic's cover already takes.
- No `numChildren`-based visual scaling (e.g. a shallower stack for folders with fewer issues).
