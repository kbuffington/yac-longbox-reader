package reader

import (
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// clickShieldGrace is how long the shield waits after focus returns for
// the activating click's press before hiding: focus gain is reported
// before that press. A var so tests can shrink it.
var clickShieldGrace = 150 * time.Millisecond

// clickShield swallows the click that refocuses the window (see
// View.WindowFocusLost/WindowFocusGained). Transparent, covering the
// whole Reader while shown. Mouseable/Tappable so it wins click
// hit-testing; not Scrollable/Hoverable, so wheel and hover pass through.
type clickShield struct {
	widget.BaseWidget
	pressed bool
}

func newClickShield() *clickShield {
	s := &clickShield{}
	s.ExtendBaseWidget(s)
	s.Hide()
	return s
}

func (s *clickShield) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(canvas.NewRectangle(color.Transparent))
}

// Show resets the press state for a fresh unfocused period.
func (s *clickShield) Show() {
	s.pressed = false
	s.BaseWidget.Show()
}

func (s *clickShield) MouseDown(*desktop.MouseEvent) { s.pressed = true }

func (s *clickShield) MouseUp(*desktop.MouseEvent) {
	s.pressed = false
	s.Hide()
}

func (s *clickShield) Tapped(*fyne.PointEvent) {}
