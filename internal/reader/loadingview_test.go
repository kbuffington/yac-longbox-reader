package reader

import (
	"image/color"
	"math"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func newLoadingTestWindow(t *testing.T, size fyne.Size) fyne.Window {
	t.Helper()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	win.Resize(size)
	return win
}

func TestNewLoading_BackgroundMatchesReaderBackgroundSetting(t *testing.T) {
	tests := []struct {
		name            string
		backgroundBlack bool
		want            color.Color
	}{
		{"black background setting -> black bg", true, color.Black},
		{"white background setting -> white bg", false, color.White},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
			l := NewLoading("", "", win, tt.backgroundBlack, syncDispatch)
			if got := l.bg.FillColor; got != tt.want {
				t.Errorf("background FillColor = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNewLoading_CanvasObject_ReturnsContainer(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("", "", win, false, syncDispatch)

	if l.CanvasObject() == nil {
		t.Error("CanvasObject() = nil, want the loading screen's root container")
	}
}

// TestNewLoading_ShowsGivenTitle confirms the same "now reading" card the
// reader's overlay shows (coverPanel) is embedded here too, with the
// comic's actual title.
func TestNewLoading_ShowsGivenTitle(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("Saga Vol. 1", "", win, false, syncDispatch)

	if got := l.card.title.Text; got != "Saga Vol. 1" {
		t.Errorf("card title = %q, want %q", got, "Saga Vol. 1")
	}
}

// TestLoadingView_Stop_StopsSpinnerAnimation confirms Stop() actually
// stops the spinner's animation rather than being a no-op -- Fyne's
// ProgressBarInfinite loops forever until Stop() is called, even once
// no longer part of any visible canvas, so leaving this uncalled would
// leak one animation goroutine per comic opened. Attaches via a real
// window (win.SetContent), not a direct CreateRenderer() call: the
// latter bypasses Fyne's renderer cache, so Stop()'s own Refresh() call
// would trigger a second, uncached CreateRenderer() internally that
// re-sets running=true right back -- confirmed the hard way, this test
// failed against a correct Stop() until fixed to attach properly.
func TestLoadingView_Stop_StopsSpinnerAnimation(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("", "", win, false, syncDispatch)
	win.SetContent(l.CanvasObject())
	if !l.spinner.Running() {
		t.Fatal("spinner not Running() after being attached to a window -- test setup invalid")
	}

	l.Stop()

	if l.spinner.Running() {
		t.Error("spinner still Running() after Stop(), want false (the animation would otherwise leak)")
	}
}

// TestLoadingLayout_SpinnerWidth_AtLeastCoverWidth confirms the spinner
// widens to match the (placeholder, pre-decode) cover's real on-screen
// width once laid out, whenever that's wider than loadingSpinnerMinWidth.
func TestLoadingLayout_SpinnerWidth_AtLeastCoverWidth(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("", "", win, false, syncDispatch)

	l.container.Resize(fyne.NewSize(1200, 900))

	coverWidth := l.card.cover.Size().Width
	if coverWidth <= loadingSpinnerMinWidth {
		t.Fatalf("test setup invalid: cover width %v must exceed loadingSpinnerMinWidth (%v) to actually exercise the widening", coverWidth, loadingSpinnerMinWidth)
	}
	if got := l.spinner.Size().Width; got < coverWidth {
		t.Errorf("spinner width = %v, want >= cover width %v", got, coverWidth)
	}
}

// TestLoadingLayout_PositionsSpinnerBelowTitleChip confirms the spinner
// sits loadingSpinnerGap below the title chip's real bottom edge, not
// pinned to the container's own bottom edge.
func TestLoadingLayout_PositionsSpinnerBelowTitleChip(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("Some Issue", "", win, false, syncDispatch)

	l.container.Resize(fyne.NewSize(1200, 900))

	chipBottom := l.card.titleBg.Position().Y + l.card.titleBg.Size().Height
	want := chipBottom + loadingSpinnerGap
	if got := l.spinner.Position().Y; math.Abs(float64(got-want)) > 0.5 {
		t.Errorf("spinner.Position().Y = %v, want %v (%v below the title chip's bottom edge, %v)", got, want, loadingSpinnerGap, chipBottom)
	}
}

// TestLoadingLayout_CentersSpinnerHorizontally confirms the spinner's
// own center lands on the container's horizontal center, regardless of
// how wide it was widened to match the cover.
func TestLoadingLayout_CentersSpinnerHorizontally(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("", "", win, false, syncDispatch)

	l.container.Resize(fyne.NewSize(1200, 900))

	spinnerCenterX := l.spinner.Position().X + l.spinner.Size().Width/2
	want := float32(1200) / 2
	if math.Abs(float64(spinnerCenterX-want)) > 0.5 {
		t.Errorf("spinner center X = %v, want %v (container's horizontal center)", spinnerCenterX, want)
	}
}
