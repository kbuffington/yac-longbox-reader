package library

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func TestTile_Tapped_InvokesCallback(t *testing.T) {
	tapped := false
	tl := newTile()
	tl.onTapped = func() { tapped = true }
	w := test.NewTempWindow(t, tl)
	w.Resize(fyne.NewSize(100, 100))

	test.Tap(tl)

	if !tapped {
		t.Error("Tapped callback was not invoked")
	}
}

func TestTile_TappedSecondary_InvokesCallback(t *testing.T) {
	var gotEvent *fyne.PointEvent
	tl := newTile()
	tl.onTappedSecondary = func(e *fyne.PointEvent) { gotEvent = e }
	w := test.NewTempWindow(t, tl)
	w.Resize(fyne.NewSize(100, 100))

	test.TapSecondary(tl)

	if gotEvent == nil {
		t.Error("TappedSecondary callback was not invoked")
	}
}

// TestTile_ImageHasExplicitMinSize is the regression test for a real bug:
// widget.GridWrap sizes every cell in the whole grid from the MinSize of
// the very first tile CreateItem() returns, measured once and reused for
// every cell (see tileImageWidth/tileImageHeight's doc comment). Without
// an explicit MinSize on the image, canvas.Image defaults to {1, 1},
// collapsing every cell in the grid to nearly nothing.
func TestTile_ImageHasExplicitMinSize(t *testing.T) {
	tl := newTile()
	min := tl.image.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("tile image MinSize() = %v, want an explicitly set size (got canvas.Image's un-set default of ~{1,1}) -- every grid cell will be this size", min)
	}
}

// TestTile_LabelWrapsAndTruncates confirms the label is configured to
// wrap (rather than growing the tile arbitrarily wide) and to truncate
// with an ellipsis (rather than growing the tile arbitrarily tall) --
// the two settings that, combined with the fixed-size wrapper around the
// label in newTile, cap a long title at tileLabelLines lines.
func TestTile_LabelWrapsAndTruncates(t *testing.T) {
	tl := newTile()
	if tl.label.Wrapping != fyne.TextWrapWord {
		t.Errorf("label.Wrapping = %v, want fyne.TextWrapWord", tl.label.Wrapping)
	}
	if tl.label.Truncation != fyne.TextTruncateEllipsis {
		t.Errorf("label.Truncation = %v, want fyne.TextTruncateEllipsis", tl.label.Truncation)
	}
}

// TestTile_LongTitleActuallyWrapsToTwoLines is the regression test for a
// real bug: setting Wrapping/Truncation fields correctly (as the test
// above confirms) is not sufficient on its own -- widget.Label reserves
// its own top+bottom inset (theme.InnerPadding()) inside whatever size
// it's given, so a label box sized to exactly lineHeight*tileLabelLines
// leaves only about one line of usable room once that inset is
// subtracted.
func TestTile_LongTitleActuallyWrapsToTwoLines(t *testing.T) {
	tl := newTile()
	w := test.NewTempWindow(t, tl)
	w.Resize(fyne.NewSize(400, 400))

	longTitle := "This Is A Very Long Comic Book Title That Should Definitely Wrap"
	tl.label.SetText(longTitle)
	tl.Resize(tl.MinSize())
	tl.Refresh()

	markup := test.RenderObjectToMarkup(tl)
	textNodes := strings.Count(markup, "<text ")
	if textNodes < 2 {
		t.Errorf("rendered markup has %d <text> node(s) for a title that needs wrapping, want >= 2 (one per line):\n%s", textNodes, markup)
	}
}

// TestMutedTheme_Color_RedirectsDisabledToPlaceHolder is the regression
// test for a real complaint: theme.ColorNameDisabled (what
// widget.LowImportance uses) is deliberately very low contrast in both
// Fyne's built-in themes -- #e3e3e3 on light, #39393a on dark -- meant
// for inactive controls, not secondary-but-legible text. PlaceHolder's
// color (#888888 light / #b2b2b2 dark) is muted but still readable.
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

// TestMutedTheme_Color_PassesThroughOtherNames confirms the override is
// scoped to exactly ColorNameDisabled -- every other color/size/font/icon
// lookup on the status label must still resolve normally.
func TestMutedTheme_Color_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	mt := mutedTheme{base}

	got := mt.Color(theme.ColorNameForeground, theme.VariantLight)
	want := base.Color(theme.ColorNameForeground, theme.VariantLight)
	if got != want {
		t.Errorf("Color(ColorNameForeground) = %v, want unchanged %v", got, want)
	}
}

// TestTile_StatusLabelIsLowImportance confirms the status line ("Read" /
// "Not read" / "Page N of M") uses widget.Label's built-in LowImportance
// styling -- Fyne renders that as theme.ColorNameDisabled, a dimmer,
// theme-aware color, rather than a hand-picked one that wouldn't adapt
// to light/dark theme changes. mutedTheme (see above) then redirects
// that specific lookup to a more legible color.
func TestTile_StatusLabelIsLowImportance(t *testing.T) {
	tl := newTile()
	if tl.statusLabel.Importance != widget.LowImportance {
		t.Errorf("statusLabel.Importance = %v, want widget.LowImportance", tl.statusLabel.Importance)
	}
}

// TestTile_StatusLabelDoesNotWrap locks in that the status line never
// wraps (it's always short: "Read", "Not read", or "Page N of M"), so
// its box can be sized to exactly one line, unlike the title's.
func TestTile_StatusLabelDoesNotWrap(t *testing.T) {
	tl := newTile()
	if tl.statusLabel.Wrapping != fyne.TextWrapOff {
		t.Errorf("statusLabel.Wrapping = %v, want fyne.TextWrapOff", tl.statusLabel.Wrapping)
	}
}
