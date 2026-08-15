package settings

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"

	"longbox-reader/internal/config"
)

// TestMutedTheme_Color_RedirectsDisabledToPlaceHolder is the regression
// test for a legibility bug caught in manual GUI verification: a row's
// path text (widget.LowImportance, i.e. theme.ColorNameDisabled) was
// nearly invisible -- #e3e3e3 on white. Same root cause and same fix as
// internal/library/tile.go's identically-named mutedTheme (duplicated
// here per this codebase's small-cross-package-duplication precedent,
// same as toggleSwitch): redirect ColorNameDisabled to
// ColorNamePlaceHolder (#888888 light / #b2b2b2 dark), still muted but
// actually readable.
func TestMutedTheme_Color_RedirectsDisabledToPlaceHolder(t *testing.T) {
	base := theme.DefaultTheme()
	mt := mutedTheme{base}

	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		got := mt.Color(theme.ColorNameDisabled, variant)
		want := base.Color(theme.ColorNamePlaceHolder, variant)
		if got != want {
			t.Errorf("variant %v: Color(ColorNameDisabled) = %v, want %v (PlaceHolder's color)", variant, got, want)
		}
	}
}

// TestMutedTheme_Color_PassesThroughOtherNames confirms every other color
// lookup on the row (e.g. the bold name label) resolves normally.
func TestMutedTheme_Color_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	mt := mutedTheme{base}

	got := mt.Color(theme.ColorNameForeground, theme.VariantLight)
	want := base.Color(theme.ColorNameForeground, theme.VariantLight)
	if got != want {
		t.Errorf("Color(ColorNameForeground) = %v, want unchanged %v", got, want)
	}
}

func TestNewLibraryRowDot_Active_FillsWithAccentColor(t *testing.T) {
	_ = test.NewApp()
	d := newLibraryRowDot(true, func() {})
	if d.circle.FillColor != libraryRowActiveColor {
		t.Errorf("circle.FillColor = %v, want %v (active)", d.circle.FillColor, libraryRowActiveColor)
	}
}

func TestNewLibraryRowDot_Inactive_TransparentFill(t *testing.T) {
	_ = test.NewApp()
	d := newLibraryRowDot(false, func() {})
	if d.circle.FillColor != color.Transparent {
		t.Errorf("circle.FillColor = %v, want transparent (inactive)", d.circle.FillColor)
	}
}

func TestLibraryRowDot_Tapped_InvokesOnTapped(t *testing.T) {
	_ = test.NewApp()
	var called bool
	d := newLibraryRowDot(false, func() { called = true })

	d.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onTapped was not called")
	}
}

func TestLibraryRowDot_MinSize_IsNotCollapsed(t *testing.T) {
	_ = test.NewApp()
	d := newLibraryRowDot(false, func() {})
	min := d.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real, explicitly set size", min)
	}
}

func TestNewLibraryRow_ShowsNameAndPath(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, false, false, func() {}, func() {}, func() {})

	if r.nameLabel.Text != "Image" {
		t.Errorf("nameLabel.Text = %q, want %q", r.nameLabel.Text, "Image")
	}
	if want := `F:\Comics\Image`; r.pathLabel.Text != want {
		t.Errorf("pathLabel.Text = %q, want %q", r.pathLabel.Text, want)
	}
}

func TestNewLibraryRow_Active_DotIsActive(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, true, false, func() {}, func() {}, func() {})

	if !r.dot.active {
		t.Error("dot.active = false, want true")
	}
}

func TestNewLibraryRow_Editing_HighlightsBackground(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, false, true, func() {}, func() {}, func() {})

	if r.bg.FillColor != libraryRowEditingBackgroundColor {
		t.Errorf("bg.FillColor = %v, want %v (editing)", r.bg.FillColor, libraryRowEditingBackgroundColor)
	}
}

func TestNewLibraryRow_NotEditing_TransparentBackground(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, false, false, func() {}, func() {}, func() {})

	if r.bg.FillColor != color.Transparent {
		t.Errorf("bg.FillColor = %v, want transparent", r.bg.FillColor)
	}
}

func TestLibraryRow_TapBody_InvokesOnSelectOnly(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	var selected, activated, deleted bool
	r := newLibraryRow(lib, false, false,
		func() { activated = true },
		func() { selected = true },
		func() { deleted = true },
	)

	r.Tapped(&fyne.PointEvent{})

	if !selected {
		t.Error("onSelect was not called")
	}
	if activated || deleted {
		t.Error("tapping the row body also fired onActivate/onDelete, want only onSelect")
	}
}

func TestLibraryRow_TapDot_InvokesOnActivateOnly(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	var selected, activated, deleted bool
	r := newLibraryRow(lib, false, false,
		func() { activated = true },
		func() { selected = true },
		func() { deleted = true },
	)

	r.dot.Tapped(&fyne.PointEvent{})

	if !activated {
		t.Error("onActivate was not called")
	}
	if selected || deleted {
		t.Error("tapping the dot also fired onSelect/onDelete, want only onActivate")
	}
}

func TestLibraryRow_TapTrash_InvokesOnDeleteOnly(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	var selected, activated, deleted bool
	r := newLibraryRow(lib, false, false,
		func() { activated = true },
		func() { selected = true },
		func() { deleted = true },
	)

	r.trashBtn.Tapped(&fyne.PointEvent{})

	if !deleted {
		t.Error("onDelete was not called")
	}
	if selected || activated {
		t.Error("tapping the trash icon also fired onSelect/onActivate, want only onDelete")
	}
}

func TestLibraryRow_MinSize_IsNotCollapsed(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, false, false, func() {}, func() {}, func() {})
	min := r.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real size", min)
	}
}
