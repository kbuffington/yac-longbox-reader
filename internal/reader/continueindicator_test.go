package reader

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

func TestNewContinueIndicator_StartsHidden(t *testing.T) {
	c := newContinueIndicator(continueIndicatorRight)

	if c.Visible() {
		t.Error("Visible() = true immediately after construction, want false")
	}
}

func TestNewContinueIndicator_LabelText_BreaksAfterTo(t *testing.T) {
	c := newContinueIndicator(continueIndicatorRight)

	want := "Continue to\nnext issue"
	if c.label.Text != want {
		t.Errorf("label.Text = %q, want %q", c.label.Text, want)
	}
}

func TestNewContinueIndicator_Left_LabelText_BreaksAfterTo(t *testing.T) {
	c := newContinueIndicator(continueIndicatorLeft)

	want := "Continue to\nprevious issue"
	if c.label.Text != want {
		t.Errorf("label.Text = %q, want %q", c.label.Text, want)
	}
}

func TestNewContinueIndicator_Right_UsesNavigateNextIcon(t *testing.T) {
	c := newContinueIndicator(continueIndicatorRight)

	want := overlayIcon(theme.NavigateNextIcon()).Name()
	if got := c.icon.Resource.Name(); got != want {
		t.Errorf("icon.Resource.Name() = %q, want %q (NavigateNextIcon)", got, want)
	}
}

func TestNewContinueIndicator_Left_UsesNavigateBackIcon(t *testing.T) {
	c := newContinueIndicator(continueIndicatorLeft)

	want := overlayIcon(theme.NavigateBackIcon()).Name()
	if got := c.icon.Resource.Name(); got != want {
		t.Errorf("icon.Resource.Name() = %q, want %q (NavigateBackIcon)", got, want)
	}
}

func TestNewContinueIndicator_Right_SquareOnRightRoundedOnLeft(t *testing.T) {
	c := newContinueIndicator(continueIndicatorRight)

	if c.bg.TopRightCornerRadius != 0 || c.bg.BottomRightCornerRadius != 0 {
		t.Errorf("right corners = %v/%v, want 0 (square against the edge)", c.bg.TopRightCornerRadius, c.bg.BottomRightCornerRadius)
	}
	if c.bg.TopLeftCornerRadius != continueIndicatorCornerRadius || c.bg.BottomLeftCornerRadius != continueIndicatorCornerRadius {
		t.Errorf("left corners = %v/%v, want %v (rounded, facing inward)", c.bg.TopLeftCornerRadius, c.bg.BottomLeftCornerRadius, continueIndicatorCornerRadius)
	}
}

func TestNewContinueIndicator_Left_SquareOnLeftRoundedOnRight(t *testing.T) {
	c := newContinueIndicator(continueIndicatorLeft)

	if c.bg.TopLeftCornerRadius != 0 || c.bg.BottomLeftCornerRadius != 0 {
		t.Errorf("left corners = %v/%v, want 0 (square against the edge)", c.bg.TopLeftCornerRadius, c.bg.BottomLeftCornerRadius)
	}
	if c.bg.TopRightCornerRadius != continueIndicatorCornerRadius || c.bg.BottomRightCornerRadius != continueIndicatorCornerRadius {
		t.Errorf("right corners = %v/%v, want %v (rounded, facing inward)", c.bg.TopRightCornerRadius, c.bg.BottomRightCornerRadius, continueIndicatorCornerRadius)
	}
}

func TestEdgeCenterLayout_Right_FlushAgainstRightEdgeInsetByMargin(t *testing.T) {
	c := newContinueIndicator(continueIndicatorRight)
	c.Show()
	l := edgeCenterLayout{side: continueIndicatorRight, margin: 16}

	size := fyne.NewSize(800, 600)
	l.Layout([]fyne.CanvasObject{c}, size)

	wantX := size.Width - 16 - c.MinSize().Width
	if got := c.Position().X; got != wantX {
		t.Errorf("Position().X = %v, want %v (flush against the right edge, inset by margin)", got, wantX)
	}
}

func TestEdgeCenterLayout_Left_FlushAgainstLeftEdgeInsetByMargin(t *testing.T) {
	c := newContinueIndicator(continueIndicatorLeft)
	c.Show()
	l := edgeCenterLayout{side: continueIndicatorLeft, margin: 16}

	size := fyne.NewSize(800, 600)
	l.Layout([]fyne.CanvasObject{c}, size)

	if got := c.Position().X; got != 16 {
		t.Errorf("Position().X = %v, want 16 (flush against the left edge, inset by margin)", got)
	}
}

func TestEdgeCenterLayout_VerticallyCentered(t *testing.T) {
	c := newContinueIndicator(continueIndicatorRight)
	c.Show()
	l := edgeCenterLayout{side: continueIndicatorRight, margin: 16}

	size := fyne.NewSize(800, 600)
	l.Layout([]fyne.CanvasObject{c}, size)

	wantY := (size.Height - c.MinSize().Height) / 2
	if got := c.Position().Y; got != wantY {
		t.Errorf("Position().Y = %v, want %v (vertically centered)", got, wantY)
	}
}

func TestEdgeCenterLayout_NoObjects_DoesNotPanic(t *testing.T) {
	l := edgeCenterLayout{side: continueIndicatorRight, margin: 16}

	l.Layout(nil, fyne.NewSize(800, 600))
	if got := l.MinSize(nil); got != fyne.NewSize(0, 0) {
		t.Errorf("MinSize(nil) = %v, want zero size", got)
	}
}

func TestContinueIndicator_SetNext_SwitchesLabel(t *testing.T) {
	c := newContinueIndicator(continueIndicatorLeft)
	c.SetNext(true)
	if c.label.Text != continueNextLabel {
		t.Errorf("label = %q after SetNext(true)", c.label.Text)
	}
	c.SetNext(false)
	if c.label.Text != continuePrevLabel {
		t.Errorf("label = %q after SetNext(false)", c.label.Text)
	}
	if got, want := c.icon.Resource.Name(), overlayIcon(theme.NavigateBackIcon()).Name(); got != want {
		t.Errorf("icon changed to %q, want %q (edge icon fixed)", got, want)
	}
}
