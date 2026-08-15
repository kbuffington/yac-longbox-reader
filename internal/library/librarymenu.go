package library

import "fyne.io/fyne/v2"

// LibraryEntry is one configured library, as shown in the breadcrumb
// row's library-switcher popup (see buildLibrarySwitcherMenu). Deliberately
// a plain local type rather than importing internal/config.LibraryConfig
// -- this package stays decoupled from internal/config, same boundary
// internal/reader already keeps; the caller (cmd/longbox-reader) converts.
type LibraryEntry struct {
	Name string
	Dir  string
}

// buildLibrarySwitcherMenu builds a popup menu listing libraries, one
// item per entry in its configured order, labeled by Name. The entry
// whose Dir matches activeDir is shown Checked. Selecting an item calls
// onSwitch with that entry's Dir -- selecting the already-active one
// still calls onSwitch (a no-op is the caller's responsibility, e.g.
// cmd/longbox-reader's switchActiveLibrary already short-circuits on a
// matching dir).
func buildLibrarySwitcherMenu(libraries []LibraryEntry, activeDir string, onSwitch func(dir string)) *fyne.Menu {
	items := make([]*fyne.MenuItem, len(libraries))
	for i, lib := range libraries {
		lib := lib
		item := fyne.NewMenuItem(lib.Name, func() { onSwitch(lib.Dir) })
		item.Checked = lib.Dir == activeDir
		items[i] = item
	}
	return fyne.NewMenu("", items...)
}
