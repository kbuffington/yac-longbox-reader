package settings

import (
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

// TestTightRowTheme_Size_ZeroesInnerPadding is the regression test for
// user feedback that a row's title/path gap was "still too much" even
// with the name+path VBox's own spacing already at 0 -- each
// widget.Label independently reserves theme.SizeNameInnerPadding twice in
// its own MinSize (see libraryRow's doc comment), unrelated to the VBox's
// spacing.
func TestTightRowTheme_Size_ZeroesInnerPadding(t *testing.T) {
	base := theme.DefaultTheme()
	tt := tightRowTheme{mutedTheme{base}}

	if got := tt.Size(theme.SizeNameInnerPadding); got != 0 {
		t.Errorf("Size(SizeNameInnerPadding) = %v, want 0", got)
	}
}

// TestTightRowTheme_Size_PassesThroughOtherNames confirms every other
// size lookup (e.g. text size) resolves normally.
func TestTightRowTheme_Size_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	tt := tightRowTheme{mutedTheme{base}}

	got := tt.Size(theme.SizeNameText)
	want := base.Size(theme.SizeNameText)
	if got != want {
		t.Errorf("Size(SizeNameText) = %v, want unchanged %v", got, want)
	}
}

// TestTightRowTheme_Color_StillRedirectsDisabled confirms the combined
// theme keeps mutedTheme's color redirect (embedding, not reimplementing
// it) alongside its own Size override.
func TestTightRowTheme_Color_StillRedirectsDisabled(t *testing.T) {
	base := theme.DefaultTheme()
	tt := tightRowTheme{mutedTheme{base}}

	got := tt.Color(theme.ColorNameDisabled, theme.VariantLight)
	want := base.Color(theme.ColorNamePlaceHolder, theme.VariantLight)
	if got != want {
		t.Errorf("Color(ColorNameDisabled) = %v, want %v (PlaceHolder's color)", got, want)
	}
}

func TestNewLibraryRow_NotEditing_ShowsNameLabelAndPath(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, false, func() {}, func(string) {}, func() {})

	if r.nameEntry != nil {
		t.Error("nameEntry is non-nil, want nil when not editing")
	}
	if r.nameLabel == nil || r.nameLabel.Text != "Image" {
		t.Fatalf("nameLabel = %+v, want Text %q", r.nameLabel, "Image")
	}
	if want := `F:\Comics\Image`; r.pathLabel.Text != want {
		t.Errorf("pathLabel.Text = %q, want %q", r.pathLabel.Text, want)
	}
}

func TestNewLibraryRow_Editing_ShowsPrefilledEntryInsteadOfLabel(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, true, func() {}, func(string) {}, func() {})

	if r.nameLabel != nil {
		t.Error("nameLabel is non-nil, want nil when editing")
	}
	if r.nameEntry == nil || r.nameEntry.Text != "Image" {
		t.Fatalf("nameEntry = %+v, want Text %q", r.nameEntry, "Image")
	}
}

// TestNewLibraryRow_Editing_SubmittingEntryInvokesOnRenameSubmit confirms
// the entry's OnSubmitted (fired on Enter) is wired directly to the
// constructor's onRenameSubmit callback.
func TestNewLibraryRow_Editing_SubmittingEntryInvokesOnRenameSubmit(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	var got string
	r := newLibraryRow(lib, true, func() {}, func(newName string) { got = newName }, func() {})

	r.nameEntry.OnSubmitted("My Comics")

	if got != "My Comics" {
		t.Errorf("onRenameSubmit got %q, want %q", got, "My Comics")
	}
}

func TestLibraryRow_TapEdit_InvokesOnEditOnly(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	var edited, deleted bool
	r := newLibraryRow(lib, false,
		func() { edited = true },
		func(string) {},
		func() { deleted = true },
	)

	r.editBtn.Tapped(&fyne.PointEvent{})

	if !edited {
		t.Error("onEdit was not called")
	}
	if deleted {
		t.Error("tapping the edit icon also fired onDelete, want only onEdit")
	}
}

func TestLibraryRow_TapTrash_InvokesOnDeleteOnly(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	var edited, deleted bool
	r := newLibraryRow(lib, false,
		func() { edited = true },
		func(string) {},
		func() { deleted = true },
	)

	r.trashBtn.Tapped(&fyne.PointEvent{})

	if !deleted {
		t.Error("onDelete was not called")
	}
	if edited {
		t.Error("tapping the trash icon also fired onEdit, want only onDelete")
	}
}

func TestLibraryRow_MinSize_IsNotCollapsed(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, false, func() {}, func(string) {}, func() {})
	min := r.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real size", min)
	}
}
