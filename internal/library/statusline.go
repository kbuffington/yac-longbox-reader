package library

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// statusTextSize is the tile status line's font size, smaller than the title.
const statusTextSize = 11.5

// statusLine is a tile's muted one-line status ("Read", "Page 3 of 22"):
// a plain canvas.Text placed like widget.Label places its text (inset by
// InnerPadding), so titleStatusLayout treats it the same as a label.
//
// Deliberately not a widget.Label under its own container.ThemeOverride
// (how it used to get its color/size): tile.Refresh cascades into the
// override, every ThemeOverride.Refresh registers a new theme scope, and
// Fyne keeps a full parsed font set per scope forever -- a steady leak
// while browsing (see View.refreshBreadcrumb).
type statusLine struct {
	widget.BaseWidget
	Text string
	text *canvas.Text
}

func newStatusLine() *statusLine {
	s := &statusLine{text: canvas.NewText("", statusLineColor())}
	s.text.TextSize = statusTextSize
	s.ExtendBaseWidget(s)
	return s
}

func (s *statusLine) SetText(text string) {
	s.Text = text
	s.Refresh()
}

// statusLineColor is the default theme's PlaceHolder color: visibly muted
// but legible, unlike ColorNameDisabled (meant for inactive controls).
func statusLineColor() color.Color {
	return theme.DefaultTheme().Color(theme.ColorNamePlaceHolder, fyne.CurrentApp().Settings().ThemeVariant())
}

func (s *statusLine) CreateRenderer() fyne.WidgetRenderer {
	return &statusLineRenderer{s: s}
}

type statusLineRenderer struct{ s *statusLine }

func (r *statusLineRenderer) Objects() []fyne.CanvasObject { return []fyne.CanvasObject{r.s.text} }
func (r *statusLineRenderer) Destroy()                     {}

func (r *statusLineRenderer) MinSize() fyne.Size {
	pad := theme.InnerPadding()
	return r.s.text.MinSize().AddWidthHeight(pad*2, pad*2)
}

func (r *statusLineRenderer) Layout(size fyne.Size) {
	pad := theme.InnerPadding()
	r.s.text.Move(fyne.NewPos(pad, pad))
	r.s.text.Resize(fyne.NewSize(size.Width-pad*2, r.s.text.MinSize().Height))
}

func (r *statusLineRenderer) Refresh() {
	r.s.text.Text = r.s.Text
	r.s.text.Color = statusLineColor()
	r.s.text.Refresh()
}
