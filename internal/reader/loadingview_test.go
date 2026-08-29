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
	_ = test.NewApp() // loadingDots.Start() at construction needs a current app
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
			defer l.Stop()
			if got := l.bg.FillColor; got != tt.want {
				t.Errorf("background FillColor = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNewLoading_CanvasObject_ReturnsContainer(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("", "", win, false, syncDispatch)
	defer l.Stop()

	if l.CanvasObject() == nil {
		t.Error("CanvasObject() = nil, want the loading screen's root container")
	}
}

// TestNewLoading_ShowsGivenTitle confirms coverPanel is embedded with
// the comic's actual title.
func TestNewLoading_ShowsGivenTitle(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("Saga Vol. 1", "", win, false, syncDispatch)
	defer l.Stop()

	if got := l.card.title.Text; got != "Saga Vol. 1" {
		t.Errorf("card title = %q, want %q", got, "Saga Vol. 1")
	}
}

func TestLoadingView_Stop_DoesNotPanic(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("", "", win, false, syncDispatch)

	l.Stop() // must not panic
}

// TestLoadingLayout_PositionsDotsBelowTitleChip confirms the dots row
// sits loadingSpinnerGap below the title chip, not pinned to the
// container's bottom edge.
func TestLoadingLayout_PositionsDotsBelowTitleChip(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("Some Issue", "", win, false, syncDispatch)
	defer l.Stop()

	l.container.Resize(fyne.NewSize(1200, 900))

	chipBottom := l.card.titleBg.Position().Y + l.card.titleBg.Size().Height
	want := chipBottom + loadingSpinnerGap
	if got := l.dots.Position().Y; math.Abs(float64(got-want)) > 0.5 {
		t.Errorf("dots.Position().Y = %v, want %v (%v below the title chip's bottom edge, %v)", got, want, loadingSpinnerGap, chipBottom)
	}
}

// TestLoadingLayout_CentersDotsHorizontally confirms the dots row's own
// center lands on the container's horizontal center.
func TestLoadingLayout_CentersDotsHorizontally(t *testing.T) {
	win := newLoadingTestWindow(t, fyne.NewSize(1200, 900))
	l := NewLoading("", "", win, false, syncDispatch)
	defer l.Stop()

	l.container.Resize(fyne.NewSize(1200, 900))

	dotsCenterX := l.dots.Position().X + l.dots.Size().Width/2
	want := float32(1200) / 2
	if math.Abs(float64(dotsCenterX-want)) > 0.5 {
		t.Errorf("dots center X = %v, want %v (container's horizontal center)", dotsCenterX, want)
	}
}

// TestDotPulseAlpha_PeaksAtZeroPhase confirms a dot is brightest exactly
// at its own phase 0 (see loadingDots.tick's staggered phase offsets).
func TestDotPulseAlpha_PeaksAtZeroPhase(t *testing.T) {
	if got := dotPulseAlpha(0); math.Abs(got-loadingDotMaxAlpha) > 0.001 {
		t.Errorf("dotPulseAlpha(0) = %v, want %v", got, loadingDotMaxAlpha)
	}
}

// TestDotPulseAlpha_DimmestAtHalfPhase confirms a dot is dimmest exactly
// halfway through its own cycle.
func TestDotPulseAlpha_DimmestAtHalfPhase(t *testing.T) {
	if got := dotPulseAlpha(0.5); math.Abs(got-loadingDotMinAlpha) > 0.001 {
		t.Errorf("dotPulseAlpha(0.5) = %v, want %v", got, loadingDotMinAlpha)
	}
}

// TestDotPulseAlpha_StaysWithinBounds confirms the pulse never leaves
// [loadingDotMinAlpha, loadingDotMaxAlpha] across a full cycle.
func TestDotPulseAlpha_StaysWithinBounds(t *testing.T) {
	for phase := float32(0); phase < 1; phase += 0.05 {
		got := dotPulseAlpha(phase)
		if got < loadingDotMinAlpha-0.001 || got > loadingDotMaxAlpha+0.001 {
			t.Errorf("dotPulseAlpha(%v) = %v, want in [%v, %v]", phase, got, loadingDotMinAlpha, loadingDotMaxAlpha)
		}
	}
}

// TestLoadingDots_Tick_StaggersDotsAcrossPhase confirms the dots don't
// pulse in lockstep: at tick(0), dot 0 (phase 0) must be strictly
// brighter than dot 1 (phase -1/3, wrapped).
func TestLoadingDots_Tick_StaggersDotsAcrossPhase(t *testing.T) {
	_ = test.NewApp()
	d := newLoadingDots(false)
	defer d.Stop()

	d.tick(0)

	_, _, _, a0 := d.dots[0].FillColor.RGBA()
	_, _, _, a1 := d.dots[1].FillColor.RGBA()
	if a0 <= a1 {
		t.Errorf("at tick(0): dot[0] alpha = %d, dot[1] alpha = %d, want dot[0] strictly brighter", a0, a1)
	}
}

// TestDotColor_AppliesAlphaToBaseRGB confirms dotColor preserves RGB and
// scales alpha -- checked via the NRGBA struct fields directly, since
// color.Color's RGBA() always premultiplies (white at 50% alpha
// legitimately reports as (127,127,127) there despite storing R/G/B=255).
func TestDotColor_AppliesAlphaToBaseRGB(t *testing.T) {
	got, ok := dotColor(color.White, 0.5).(color.NRGBA)
	if !ok {
		t.Fatalf("dotColor(...) = %T, want color.NRGBA", dotColor(color.White, 0.5))
	}
	if got.R != 0xff || got.G != 0xff || got.B != 0xff {
		t.Errorf("dotColor(white, 0.5) RGB = (%d,%d,%d), want (255,255,255)", got.R, got.G, got.B)
	}
	if want := uint8(127); got.A < want-2 || got.A > want+2 {
		t.Errorf("dotColor(white, 0.5) alpha = %d, want ~%d", got.A, want)
	}
}
