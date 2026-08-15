package reader

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

func TestOverlayBarColors_RedirectsForegroundToWhite(t *testing.T) {
	base := theme.DefaultTheme()
	pc := overlayBarColors{base}

	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		got := pc.Color(theme.ColorNameForeground, variant)
		if got != color.White {
			t.Errorf("variant %v: Color(ColorNameForeground) = %v, want color.White", variant, got)
		}
	}
}

func TestOverlayBarColors_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	pc := overlayBarColors{base}

	got := pc.Color(theme.ColorNamePrimary, theme.VariantLight)
	want := base.Color(theme.ColorNamePrimary, theme.VariantLight)
	if got != want {
		t.Errorf("Color(ColorNamePrimary) = %v, want unchanged %v", got, want)
	}
}

func TestProgressBar_SetCurrentPage_UpdatesLabelsAndSliderValue(t *testing.T) {
	p := newProgressBar(23, true, true, func() {}, func() {}, func(int) {})

	p.SetCurrentPage(11)

	if p.currentLabel.Text != "12" {
		t.Errorf("currentLabel.Text = %q, want %q (1-based)", p.currentLabel.Text, "12")
	}
	if p.totalLabel.Text != "23" {
		t.Errorf("totalLabel.Text = %q, want %q", p.totalLabel.Text, "23")
	}
	if p.slider.Value != 11 {
		t.Errorf("slider.Value = %v, want 11", p.slider.Value)
	}
}

// TestProgressBar_SetCurrentPage_DoesNotFireOnSeek guards against
// reintroducing the trap widget.Slider.SetValue used to set: it fired
// OnChanged/OnChangeEnded even for programmatic updates, not just user
// drags. seekSlider's design rules that out structurally (OnSeek only
// ever fires from Tapped/DragEnd -- see seekslider.go), but this locks
// the observable behavior in at the progressBar level too.
func TestProgressBar_SetCurrentPage_DoesNotFireOnSeek(t *testing.T) {
	var seekCalls []int
	p := newProgressBar(23, true, true, func() {}, func() {}, func(page int) { seekCalls = append(seekCalls, page) })

	p.SetCurrentPage(5)
	p.SetCurrentPage(6)
	p.SetCurrentPage(0)

	if len(seekCalls) != 0 {
		t.Errorf("onSeek called %d times during SetCurrentPage(), want 0: %v", len(seekCalls), seekCalls)
	}
}

// TestProgressBar_SliderOnSeek_InvokesProgressBarOnSeek confirms
// newProgressBar wires seekSlider's OnSeek callback through to
// progressBar's own onSeek. seekSlider's own tests (seekslider_test.go)
// cover the tap/drag geometry that leads to OnSeek firing in the first
// place; this test only needs to check the wiring between the two.
func TestProgressBar_SliderOnSeek_InvokesProgressBarOnSeek(t *testing.T) {
	var gotPage int
	var called bool
	p := newProgressBar(23, true, true, func() {}, func() {}, func(page int) { gotPage = page; called = true })

	p.slider.OnSeek(7)

	if !called {
		t.Fatal("progressBar's onSeek was not called after p.slider.OnSeek(7)")
	}
	if gotPage != 7 {
		t.Errorf("onSeek called with %d, want 7", gotPage)
	}
}

func TestProgressBar_HasPreviousTrue_PrevButtonEnabled(t *testing.T) {
	p := newProgressBar(23, true, false, func() {}, func() {}, func(int) {})

	if p.prevBtn.Disabled() {
		t.Error("prevBtn.Disabled() = true, want false (hasPrevious was true)")
	}
}

func TestProgressBar_HasPreviousFalse_PrevButtonDisabled(t *testing.T) {
	p := newProgressBar(23, false, true, func() {}, func() {}, func(int) {})

	if !p.prevBtn.Disabled() {
		t.Error("prevBtn.Disabled() = false, want true (hasPrevious was false)")
	}
}

func TestProgressBar_HasNextTrue_NextButtonEnabled(t *testing.T) {
	p := newProgressBar(23, false, true, func() {}, func() {}, func(int) {})

	if p.nextBtn.Disabled() {
		t.Error("nextBtn.Disabled() = true, want false (hasNext was true)")
	}
}

func TestProgressBar_HasNextFalse_NextButtonDisabled(t *testing.T) {
	p := newProgressBar(23, true, false, func() {}, func() {}, func(int) {})

	if !p.nextBtn.Disabled() {
		t.Error("nextBtn.Disabled() = false, want true (hasNext was false)")
	}
}

func TestProgressBar_PrevButtonTapped_InvokesOnSkipPrevious(t *testing.T) {
	var called bool
	p := newProgressBar(23, true, true, func() { called = true }, func() {}, func(int) {})

	p.prevBtn.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onSkipPrevious was not called")
	}
}

func TestProgressBar_NextButtonTapped_InvokesOnSkipNext(t *testing.T) {
	var called bool
	p := newProgressBar(23, true, true, func() {}, func() { called = true }, func(int) {})

	p.nextBtn.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onSkipNext was not called")
	}
}
