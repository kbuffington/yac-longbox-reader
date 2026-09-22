package dialogshell

import (
	"math"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// TestSizedTextTheme_Size_RedirectsTextToTitleTextSize and
// TestSizedTextTheme_Size_PassesThroughOtherNames mirror the shape of
// internal/settings/bookmarksdialog_test.go's TestSizedTextTheme_Size_
// RedirectsTextToGivenSize/TestSizedTextTheme_Size_PassesThroughOtherNames
// for its own sizedTextTheme -- same redirect-one-lookup-through-the-embedded-
// Theme shape, this package's own duplicate per the design doc.
func TestSizedTextTheme_Size_RedirectsTextToTitleTextSize(t *testing.T) {
	base := theme.DefaultTheme()
	st := sizedTextTheme{base, TitleTextSize}

	if got := st.Size(theme.SizeNameText); got != TitleTextSize {
		t.Errorf("Size(SizeNameText) = %v, want %v", got, TitleTextSize)
	}
}

func TestSizedTextTheme_Size_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	st := sizedTextTheme{base, TitleTextSize}

	got := st.Size(theme.SizeNamePadding)
	want := base.Size(theme.SizeNamePadding)
	if got != want {
		t.Errorf("Size(SizeNamePadding) = %v, want unchanged %v", got, want)
	}
}

func TestNew_TitleLabel_TextAndBoldStyle(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	s := New("My Title", widget.NewLabel("body"), win)

	if s.titleLabel.Text != "My Title" {
		t.Errorf("titleLabel.Text = %q, want %q", s.titleLabel.Text, "My Title")
	}
	if !s.titleLabel.TextStyle.Bold {
		t.Error("titleLabel.TextStyle.Bold = false, want true")
	}
}

// TestShell_SetButtons_RightAlignsButtonRow confirms the button row sits
// flush against the dialog's right edge (within its own padded content
// width), not centered the way Fyne's built-in dialog.CustomDialog
// always positions its buttons -- this is the whole point of this
// package. Verified via real layout math (container.NewBorder's right
// slot is moved to size.Width-rightWidth with no extra padding on that
// edge -- confirmed against fyne's own layout/borderlayout.go), not
// just structural presence.
func TestShell_SetButtons_RightAlignsButtonRow(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	s := New("Title", widget.NewLabel("body"), win)
	btn := widget.NewButton("Close", func() {})
	s.SetButtons([]fyne.CanvasObject{btn})

	const dialogWidth = float32(400)
	s.popup.Content.Resize(fyne.NewSize(dialogWidth, 300))

	availableWidth := dialogWidth - 2*outerPadding
	rowWidth := s.buttonsRow.Size().Width
	wantX := availableWidth - rowWidth
	gotX := s.buttonsRow.Position().X
	if math.Abs(float64(gotX-wantX)) > 0.5 {
		t.Errorf("buttonsRow.Position().X = %v, want %v (right-aligned within available width %v)", gotX, wantX, availableWidth)
	}
}

// TestShell_SetButtons_ReplacesPreviousButtons guards against a second
// SetButtons call appending instead of replacing -- e.g. if a future
// dialog rebuilds its button row in response to some state change.
func TestShell_SetButtons_ReplacesPreviousButtons(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	s := New("Title", widget.NewLabel("body"), win)
	s.SetButtons([]fyne.CanvasObject{widget.NewButton("First", func() {})})

	second := widget.NewButton("Second", func() {})
	s.SetButtons([]fyne.CanvasObject{second})

	if got := len(s.buttonsRow.Objects); got != 1 {
		t.Fatalf("buttonsRow has %d objects, want 1", got)
	}
	if s.buttonsRow.Objects[0] != fyne.CanvasObject(second) {
		t.Error("buttonsRow.Objects[0] is not the second button -- SetButtons should replace, not append")
	}
}

func TestShell_SetButtons_GapBetweenButtons(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	s := New("Title", widget.NewLabel("body"), win)
	a := widget.NewButton("One", func() {})
	b := widget.NewButton("Two", func() {})
	s.SetButtons([]fyne.CanvasObject{a, b})
	s.popup.Content.Resize(fyne.NewSize(400, 300))

	gap := b.Position().X - (a.Position().X + a.Size().Width)
	if math.Abs(float64(gap-buttonGap)) > 0.5 {
		t.Errorf("gap between buttons = %v, want %v", gap, buttonGap)
	}
}
