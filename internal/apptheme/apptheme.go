// Package apptheme is the app-wide Fyne theme: whatever theme was current,
// plus this app's own style names.
//
// Widgets get these styles from the app theme rather than from a
// container.ThemeOverride because Fyne (v2.8) leaks through overrides:
// every ThemeOverride.Refresh registers a new theme scope with its own
// never-freed parsed font set, and every object under an override is kept
// in a global map forever (see CLAUDE.md's "Fyne ThemeOverride leaks").
// New names rather than Fyne's standard ones where possible, since a
// standard name here changes every widget in the app.
package apptheme

import (
	"image/color"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

const (
	// SizeNameTileTitle/ColorNameTileTitle style Library tile titles.
	SizeNameTileTitle  fyne.ThemeSizeName  = "longbox-tile-title"
	ColorNameTileTitle fyne.ThemeColorName = "longbox-tile-title"
	// ColorNameOverlayForeground is text/icons on the Reader's black bars.
	ColorNameOverlayForeground fyne.ThemeColorName = "longbox-overlay-foreground"
)

// TileTitleSize is the Library tile title's font size.
const TileTitleSize = 13

var (
	// LibraryDarkForeground is the Library's text color in black mode.
	LibraryDarkForeground = color.NRGBA{R: 0xf2, G: 0xf2, B: 0xf2, A: 0xff}
	// LibraryBlackScrollBar replaces Fyne's scrollbar color in Library
	// black mode: the light variant's is translucent black, invisible on
	// black. Grey rather than white, since this is app-wide and dialog
	// scrollbars sit on light backgrounds.
	LibraryBlackScrollBar = color.NRGBA{R: 0xb0, G: 0xb0, B: 0xb0, A: 0xcc}
	// LightInputBorder replaces Fyne's light-variant input border
	// (#e3e3e3), which left unchecked checkboxes in the settings dialogs
	// nearly invisible on their white backgrounds.
	LightInputBorder = color.NRGBA{R: 0x8c, G: 0x8c, B: 0x8c, A: 0xff}
)

// Theme is the installed app theme. Library black mode is app state, not a
// per-widget override, so it lives here too.
type Theme struct {
	fyne.Theme
	libraryBlack atomic.Bool
}

// Install makes Theme the app's theme (wrapping the current one) if it
// isn't already, and returns it. Cheap once installed.
func Install() *Theme {
	settings := fyne.CurrentApp().Settings()
	if th, ok := settings.Theme().(*Theme); ok {
		return th
	}
	th := &Theme{Theme: settings.Theme()}
	settings.SetTheme(th)
	return th
}

// SetLibraryBlack sets the Library's "Background color: black" setting.
func (t *Theme) SetLibraryBlack(black bool) { t.libraryBlack.Store(black) }

func (t *Theme) Size(name fyne.ThemeSizeName) float32 {
	if name == SizeNameTileTitle {
		return TileTitleSize
	}
	return t.Theme.Size(name)
}

func (t *Theme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	switch name {
	case ColorNameOverlayForeground:
		return color.White
	case ColorNameTileTitle:
		if t.libraryBlack.Load() {
			return LibraryDarkForeground
		}
		name = theme.ColorNameForeground
	case theme.ColorNameScrollBar:
		if t.libraryBlack.Load() {
			return LibraryBlackScrollBar
		}
	case theme.ColorNameInputBorder:
		if variant == theme.VariantLight {
			return LightInputBorder
		}
	}
	return t.Theme.Color(name, variant)
}
