package apptheme

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
)

func TestInstall_Idempotent(t *testing.T) {
	_ = test.NewApp()
	a := Install()
	if b := Install(); a != b {
		t.Error("second Install returned a different theme")
	}
}

func TestTheme_Colors(t *testing.T) {
	th := &Theme{Theme: theme.DefaultTheme()}
	def := theme.DefaultTheme()
	v := theme.VariantLight

	if got := th.Color(ColorNameOverlayForeground, v); got != color.White {
		t.Errorf("overlay foreground = %v, want white", got)
	}
	if got := th.Color(ColorNameTileTitle, v); got != def.Color(theme.ColorNameForeground, v) {
		t.Errorf("tile title = %v, want the normal foreground", got)
	}
	if got := th.Color(theme.ColorNameScrollBar, v); got != def.Color(theme.ColorNameScrollBar, v) {
		t.Errorf("scrollbar = %v outside black mode, want Fyne's default", got)
	}

	th.SetLibraryBlack(true)
	if got := th.Color(ColorNameTileTitle, v); got != LibraryDarkForeground {
		t.Errorf("tile title = %v in black mode, want %v", got, LibraryDarkForeground)
	}
	if got := th.Color(theme.ColorNameScrollBar, v); got != LibraryBlackScrollBar {
		t.Errorf("scrollbar = %v in black mode, want %v", got, LibraryBlackScrollBar)
	}
	if got := th.Size(SizeNameTileTitle); got != TileTitleSize {
		t.Errorf("tile title size = %v, want %v", got, TileTitleSize)
	}
}

func TestTheme_LightInputBorderOnly(t *testing.T) {
	th := &Theme{Theme: theme.DefaultTheme()}
	if got := th.Color(theme.ColorNameInputBorder, theme.VariantLight); got != LightInputBorder {
		t.Errorf("light input border = %v, want %v", got, LightInputBorder)
	}
	want := theme.DefaultTheme().Color(theme.ColorNameInputBorder, theme.VariantDark)
	if got := th.Color(theme.ColorNameInputBorder, theme.VariantDark); got != want {
		t.Errorf("dark input border = %v, want Fyne's default %v", got, want)
	}
}
