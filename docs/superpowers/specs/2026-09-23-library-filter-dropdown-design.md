# Library filter dropdown

Toolbar filter in the Library view: `[funnel filter ▾]  [Unread first] … [bookmark][settings]`, with the funnel inside the dropdown button (`Dropdown.SetLeadingIcon`) and not on the list rows. Options: Everything (default), Unread, Read, Currently Reading, Recently Added, Recently Read. The button shows the current choice. Session-only (like "Unread first"), not persisted, and kept across folder navigation. "Unread first" stays: it's a sort order, the filter is visibility, and they combine.

## Rules

"Recent" means the last 30 days (`recentWindow`).

| Filter | Comic kept if | Subfolder kept if |
|---|---|---|
| Everything | always | always |
| Unread | `!Read` | subtree has an unread comic (`complete < total`) |
| Read | `Read` | whole subtree read (`total > 0 && complete == total`) |
| Currently Reading | `HasBeenOpened && !Read` | always |
| Recently Added | `comic_info.added` ≥ cutoff | `folder.added` ≥ cutoff, or no date |
| Recently Read | `lastTimeOpened` ≥ cutoff | always |

Unindexed comics use their local read/progress state. They count as recently added and never as recently read. Unindexed folders are kept by every filter except Read.

## Implementation

- `engine/yacreader`: `Comic.Added`, `Comic.LastTimeOpened`, `Folder.Added` (Unix seconds; FolderTree only for folders). `added` is missing from older YACReaderLibrary schemas, so `DB.optionalColumns` checks `pragma_table_info` once and selects a literal `0` for any absent column. Read-only; no writes.
- `internal/dropdown`: the Reader's hand-rolled dropdown moved here so the Library can share it, with a `Palette` (FG/BG/PopupBG) instead of hard-coded white-on-black. `dropdown.Dark` keeps the Reader's look. `Choose(i)` is a test hook for callers in other packages. `Inset` is exported for the Reader's manga button height.
- `internal/library/filter.go`: pure `itemFilter` (`passes`/`apply`). The View keeps `allItems` (everything in the folder, in display order) and `cachedItems` (the filtered subset the grid shows). `CurrentFolderComics` (manga "entire folder") uses `allItems`. `NeighboringComic` locates the current comic in `allItems` and steps to the next comic that passes the filter, so skip next/previous still works when the open comic has itself been filtered out (e.g. it became read under Unread).
- The palette comes from `baseTheme()` colors. It uses Background, not OverlayBackground, because `libraryDarkTheme` doesn't override the latter, which gave a white list behind light text.
- The funnel icon is an inline SVG (Material Symbols "filter_alt", Apache 2.0), tinted with the dropdown palette's FG.
