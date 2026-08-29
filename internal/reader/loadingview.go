package reader

import (
	"image/color"
	"math"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// loadingSpinnerGap is the vertical gap between the title chip's bottom
// edge and the loading dots below it.
const loadingSpinnerGap float32 = 30

// LoadingView is a brief interstitial shown immediately on opening a
// comic, while archive-open + first-page decode runs in the background
// (can take several seconds for a large issue) -- so a grid tap
// registers right away instead of the Library looking frozen. Replaced
// by the real reader.View once that finishes; see main.go's
// openComicInReader. Reuses the reader's own "now reading" card
// (coverPanel), plus a pulsing-dots indicator below it.
type LoadingView struct {
	container *fyne.Container
	bg        *canvas.Rectangle
	card      *coverPanel
	dots      *loadingDots
}

// NewLoading builds a LoadingView using the reader's own background
// color (backgroundColor) so it doesn't jar against what comes next.
// title/coverPath/win/dispatch pass straight through to newCoverPanel.
func NewLoading(title, coverPath string, win fyne.Window, backgroundBlack bool, dispatch func(func())) *LoadingView {
	bg := canvas.NewRectangle(backgroundColor(!backgroundBlack))
	card := newCoverPanel(title, coverPath, win, dispatch)
	dots := newLoadingDots(!backgroundBlack)

	return &LoadingView{
		container: container.New(loadingLayout{}, bg, card, dots),
		bg:        bg,
		card:      card,
		dots:      dots,
	}
}

// CanvasObject returns the view's root canvas object, ready to set as a
// window's content.
func (l *LoadingView) CanvasObject() fyne.CanvasObject {
	return l.container
}

// Stop stops the dots' animation. Must be called before discarding a
// LoadingView -- a repeat-forever fyne.Animation otherwise keeps
// running forever, even off-screen.
func (l *LoadingView) Stop() {
	l.dots.Stop()
}

// loadingLayout fills bg, gives card the full size (coverPanel's own
// MinSize is always zero, so it needs this explicitly -- see
// coverPanelLayout), then centers dots loadingSpinnerGap below the
// title chip's bottom edge. Resize runs a widget/container's layout
// synchronously in Fyne, so card.titleBg already holds its real,
// current position/size by the time this reads it back.
type loadingLayout struct{}

func (loadingLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(0, 0)
}

func (loadingLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if size.Width <= 0 || size.Height <= 0 {
		return
	}
	bg, card, dots := objects[0], objects[1].(*coverPanel), objects[2].(*loadingDots)

	bg.Move(fyne.NewPos(0, 0))
	bg.Resize(size)

	card.Move(fyne.NewPos(0, 0))
	card.Resize(size)

	dotsSize := dots.MinSize()
	dotsY := card.titleBg.Position().Y + card.titleBg.Size().Height + loadingSpinnerGap
	dots.Resize(dotsSize)
	dots.Move(fyne.NewPos((size.Width-dotsSize.Width)/2, dotsY))
}

// loadingDotCount/loadingDotDiameter/loadingDotGap size and space
// loadingDots' row of circles.
const loadingDotCount = 3
const loadingDotDiameter float32 = 10
const loadingDotGap float32 = 10

// loadingDotsCycleDuration is one full pulse cycle's length.
// loadingDotMinAlpha/loadingDotMaxAlpha bound each dot's pulse -- never
// fully invisible, so the row still reads as three dots at its dimmest.
const loadingDotsCycleDuration = 1200 * time.Millisecond
const loadingDotMinAlpha = 0.25
const loadingDotMaxAlpha = 1.0

// loadingDots is a row of pulsing circles -- a classic "loading..."
// indicator, plain canvas.Circle shapes rather than SVG (unlike
// progressRing), so a tick is just a FillColor change. pageWhite mirrors
// progressRing's convention: drawn in whichever of black/white
// contrasts with the page background.
type loadingDots struct {
	widget.BaseWidget
	dots      []*canvas.Circle
	baseColor color.Color
	anim      fyne.Animation
}

func newLoadingDots(pageWhite bool) *loadingDots {
	base := color.Color(color.White)
	if pageWhite {
		base = color.Black
	}
	d := &loadingDots{
		dots:      make([]*canvas.Circle, loadingDotCount),
		baseColor: base,
	}
	for i := range d.dots {
		d.dots[i] = canvas.NewCircle(dotColor(base, loadingDotMinAlpha))
	}
	d.ExtendBaseWidget(d)

	d.anim.Duration = loadingDotsCycleDuration
	d.anim.RepeatCount = fyne.AnimationRepeatForever
	d.anim.Curve = fyne.AnimationLinear
	d.anim.Tick = d.tick
	d.anim.Start()
	return d
}

// tick offsets dot i's phase by i/loadingDotCount of a cycle from dot
// 0's, so brightness sweeps left to right across the row.
func (d *loadingDots) tick(progress float32) {
	for i, dot := range d.dots {
		phase := progress - float32(i)/float32(loadingDotCount)
		phase -= float32(math.Floor(float64(phase))) // wrap into [0, 1)
		dot.FillColor = dotColor(d.baseColor, dotPulseAlpha(phase))
		dot.Refresh()
	}
}

// dotPulseAlpha is a raised cosine over phase [0, 1): loadingDotMaxAlpha
// at 0, loadingDotMinAlpha at 0.5, back up to max approaching 1.
func dotPulseAlpha(phase float32) float64 {
	cos := math.Cos(2 * math.Pi * float64(phase))
	return loadingDotMinAlpha + (loadingDotMaxAlpha-loadingDotMinAlpha)*(1+cos)/2
}

// dotColor returns base's RGB channels with alpha (0-1) applied.
func dotColor(base color.Color, alpha float64) color.Color {
	r, g, b, _ := base.RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(alpha * 0xff)}
}

// Stop stops the pulse animation -- see LoadingView.Stop.
func (d *loadingDots) Stop() {
	d.anim.Stop()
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
