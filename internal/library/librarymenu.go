package library

import (
	"strings"

	"fyne.io/fyne/v2"
)

// LibraryEntry is one configured library, as shown in the breadcrumb
// row's library-switcher popup (see buildLibrarySwitcherMenu). Deliberately
// a plain local type rather than importing internal/config.LibraryConfig
// -- this package stays decoupled from internal/config, same boundary
// internal/reader already keeps; the caller (cmd/longbox-reader) converts.
type LibraryEntry struct {
	Name string
	Dir  string
}

// BookmarkEntry is one bookmarked folder, as shown in the switcher
// popup's bookmarks section below its own separator. Deliberately a
// plain local type rather than importing internal/config.Bookmark, same
// boundary LibraryEntry keeps. Path is the bookmarked folder's
// yacreader.Folder.Path (e.g. "/A/B"), not an OS filesystem path.
type BookmarkEntry struct {
	LibraryDir string
	Path       string
}

// buildLibrarySwitcherMenu builds the breadcrumb row's popup menu:
// libraries first (one item per entry in its configured order, labeled
// by Name, the entry whose Dir matches activeDir shown Checked), then --
// only if bookmarks is non-empty -- a separator followed by one item per
// bookmark, labeled "<library name> >> <last path segment>" (the
// library name resolved by matching Dir against libraries; an unresolved
// Dir, e.g. a deleted library, falls back to showing the Dir itself
// rather than a blank label).
//
// Selecting a library item calls onSwitchLibrary with that entry's Dir --
// selecting the already-active one still calls it (a no-op is the
// caller's responsibility, e.g. cmd/longbox-reader's switchActiveLibrary
// already short-circuits on a matching dir). Selecting a bookmark item
// calls onOpenBookmark with that entry.
func buildLibrarySwitcherMenu(libraries []LibraryEntry, activeDir string, bookmarks []BookmarkEntry, onSwitchLibrary func(dir string), onOpenBookmark func(BookmarkEntry)) *fyne.Menu {
	items := make([]*fyne.MenuItem, 0, len(libraries)+len(bookmarks)+1)
	nameByDir := make(map[string]string, len(libraries))
	for _, lib := range libraries {
		lib := lib
		nameByDir[lib.Dir] = lib.Name
		item := fyne.NewMenuItem(lib.Name, func() { onSwitchLibrary(lib.Dir) })
		item.Checked = lib.Dir == activeDir
		items = append(items, item)
	}
	if len(bookmarks) > 0 {
		items = append(items, fyne.NewMenuItemSeparator())
		for _, b := range bookmarks {
			b := b
			name := nameByDir[b.LibraryDir]
			if name == "" {
				name = b.LibraryDir
			}
			label := name + " >> " + lastPathSegment(b.Path)
			items = append(items, fyne.NewMenuItem(label, func() { onOpenBookmark(b) }))
		}
	}
	return fyne.NewMenu("", items...)
}

// lastPathSegment returns the final segment of a yacreader.Folder.Path
// (e.g. "/A/B" -> "B") -- the todo-specified label for a bookmark's own
// folder, distinct from the full path.
func lastPathSegment(path string) string {
	trimmed := strings.TrimRight(path, "/")
	if trimmed == "" {
		return "/"
	}
	if idx := strings.LastIndex(trimmed, "/"); idx >= 0 {
		return trimmed[idx+1:]
	}
	return trimmed
}
