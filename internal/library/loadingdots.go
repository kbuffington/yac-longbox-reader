package library

import (
	"image/color"
	"math"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// loadingDotCount/loadingDotDiameter/loadingDotGap size and space
// loadingDots' row of circles -- mirrors internal/reader's own loading
// indicator, duplicated since it's small and the packages shouldn't
// depend on each other.
const loadingDotCount = 3
const loadingDotDiameter float32 = 10
const loadingDotGap float32 = 10

// loadingDotsCycleDuration is one full pulse cycle's length.
// loadingDotMinAlpha/loadingDotMaxAlpha bound each dot's pulse -- never
// fully invisible, so the row still reads as three dots at its dimmest.
const loadingDotsCycleDuration = 1200 * time.Millisecond
const loadingDotMinAlpha = 0.25
const loadingDotMaxAlpha = 1.0

// loadingDots is a row of pulsing circles shown centered over the grid
// while a folder loads (see View.enterFolder), colored from the current
// theme's foreground so it works in light/dark/forced-black alike.
type loadingDots struct {
	widget.BaseWidget
	dots []*canvas.Circle
	anim fyne.Animation
}

func newLoadingDots() *loadingDots {
	d := &loadingDots{dots: make([]*canvas.Circle, loadingDotCount)}
	for i := range d.dots {
		d.dots[i] = canvas.NewCircle(dotColor(loadingDotMinAlpha))
	}
	d.ExtendBaseWidget(d)

	d.anim.Duration = loadingDotsCycleDuration
	d.anim.RepeatCount = fyne.AnimationRepeatForever
	d.anim.Curve = fyne.AnimationLinear
	d.anim.Tick = d.tick
	return d
}

// Show/Hide start and stop the pulse animation alongside the widget's
// own visibility -- a repeat-forever fyne.Animation otherwise keeps
// running (and ticking canvas objects) even while hidden.
func (d *loadingDots) Show() {
	d.BaseWidget.Show()
	d.anim.Start()
}

func (d *loadingDots) Hide() {
	d.anim.Stop()
	d.BaseWidget.Hide()
}

// tick offsets dot i's phase by i/loadingDotCount of a cycle from dot
// 0's, so brightness sweeps left to right across the row.
func (d *loadingDots) tick(progress float32) {
	for i, dot := range d.dots {
		phase := progress - float32(i)/float32(loadingDotCount)
		phase -= float32(math.Floor(float64(phase))) // wrap into [0, 1)
		dot.FillColor = dotColor(dotPulseAlpha(phase))
		dot.Refresh()
	}
}

// dotPulseAlpha is a raised cosine over phase [0, 1): loadingDotMaxAlpha
// at 0, loadingDotMinAlpha at 0.5, back up to max approaching 1.
func dotPulseAlpha(phase float32) float64 {
	cos := math.Cos(2 * math.Pi * float64(phase))
	return loadingDotMinAlpha + (loadingDotMaxAlpha-loadingDotMinAlpha)*(1+cos)/2
}

// dotColor returns the current theme's foreground color with alpha
// (0-1) applied.
func dotColor(alpha float64) color.Color {
	r, g, b, _ := theme.Color(theme.ColorNameForeground).RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(alpha * 0xff)}
}

func (d *loadingDots) CreateRenderer() fyne.WidgetRenderer {
	return &loadingDotsRenderer{dots: d}
}

type loadingDotsRenderer struct {
	dots *loadingDots
}

func (r *loadingDotsRenderer) Objects() []fyne.CanvasObject {
	objs := make([]fyne.CanvasObject, len(r.dots.dots))
	for i, c := range r.dots.dots {
		objs[i] = c
	}
	return objs
}

// MinSize is the row's fixed footprint: loadingDotCount dots of
// loadingDotDiameter each, loadingDotGap between adjacent ones.
func (r *loadingDotsRenderer) MinSize() fyne.Size {
	width := float32(loadingDotCount)*loadingDotDiameter + float32(loadingDotCount-1)*loadingDotGap
	return fyne.NewSize(width, loadingDotDiameter)
}

func (r *loadingDotsRenderer) Layout(_ fyne.Size) {
	x := float32(0)
	for _, c := range r.dots.dots {
		c.Resize(fyne.NewSize(loadingDotDiameter, loadingDotDiameter))
		c.Move(fyne.NewPos(x, 0))
		x += loadingDotDiameter + loadingDotGap
	}
}

func (r *loadingDotsRenderer) Refresh() {
	r.Layout(r.dots.Size())
	canvas.Refresh(r.dots)
}

func (r *loadingDotsRenderer) Destroy() {}
