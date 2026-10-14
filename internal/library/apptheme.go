package library

import (
	"image/color"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// The Library grid's own theme names, answered by appTheme. New names
// rather than Fyne's standard ones, so nothing outside the grid changes.
const (
	sizeNameTileTitle  fyne.ThemeSizeName  = "longbox-tile-title"
	colorNameTileTitle fyne.ThemeColorName = "longbox-tile-title"
)

// appTheme is the app-wide theme: whatever theme was current, plus the
// grid's own style names. The grid gets its styling here instead of from
// a container.ThemeOverride because, inside an override, Fyne records
// every tile GridWrap creates in a global map that's never cleaned --
// and GridWrap recreates tiles constantly (its item pool is a sync.Pool,
// emptied every GC), so every tile ever made stayed alive with its cover.
type appTheme struct {
	fyne.Theme
	black atomic.Bool // the Library's "Background color: black" setting
}

// installAppTheme makes appTheme the app's theme (wrapping the current
// one) if it isn't already, and returns it.
func installAppTheme() *appTheme {
	settings := fyne.CurrentApp().Settings()
	if th, ok := settings.Theme().(*appTheme); ok {
		return th
	}
	th := &appTheme{Theme: settings.Theme()}
	settings.SetTheme(th)
	return th
}

func (t *appTheme) Size(name fyne.ThemeSizeName) float32 {
	if name == sizeNameTileTitle {
		return titleTextSize()
	}
	return t.Theme.Size(name)
}

// blackScrollBarColor replaces Fyne's scrollbar color in black mode: the
// light variant's is translucent black, invisible on the black Library.
// Grey rather than white, since this is app-wide and dialog scrollbars sit
// on light backgrounds.
var blackScrollBarColor = color.NRGBA{R: 0xb0, G: 0xb0, B: 0xb0, A: 0xcc}

func (t *appTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	switch name {
	case colorNameTileTitle:
		if t.black.Load() {
			return libraryDarkForegroundColor
		}
		name = theme.ColorNameForeground
	case theme.ColorNameScrollBar:
		if t.black.Load() {
			return blackScrollBarColor
		}
	}
	return t.Theme.Color(name, variant)
}
