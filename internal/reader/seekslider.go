package reader

import (
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"
)

// seekSlider geometry constants. thumbOuterDiameter/thumbInnerDiameter
// give the thumb its "red circle inside a white circle" look --
// widget.Slider's own thumb is a single-color canvas.Circle with no
// public hook to add a second nested shape, so this widget draws its own
// instead of trying to theme-override the built-in one.
const (
	seekSliderMinWidth = 80
	thumbOuterDiameter = 20
	thumbInnerDiameter = 16
	trackHeight        = 2
)

// seekSlider is a minimal horizontal drag-to-seek control, purpose-built
// for the Reader's progress bar rather than reusing widget.Slider: it
// needs a two-tone thumb, and it must not take keyboard focus on tap the
// way widget.Slider does (via its internal focusIfNotMobile call) --
// doing so would silently steal Left/Right/Space/Escape/F from the
// Reader's own canvas-level key handler (Fyne routes TypedKey to
// whatever's focused ahead of the canvas's OnTypedKey), breaking
// keyboard navigation after the first time the user touched the slider.
// seekSlider implements only Tappable and Draggable, never Focusable, so
// that failure mode doesn't exist here.
//
// Value only ever changes two ways: live during a Tapped/Dragged
// interaction (which also updates the rendered thumb position), or a
// direct field assignment by a caller (progressBar.SetCurrentPage)
// followed by Refresh. OnSeek fires from the former path only -- never
// from a plain assignment -- which is what lets a caller reposition the
// thumb programmatically without looping back into a page seek.
type seekSlider struct {
	widget.BaseWidget
	Min, Max, Value int
	OnSeek          func(value int)
	// RightToLeft mirrors the slider: Min at the right edge, fill grows leftward.
	RightToLeft bool

	track      *canvas.Rectangle // the full-width "remaining" portion, dim/translucent
	trackFill  *canvas.Rectangle // the "already covered" portion, opaque, from the start up to the thumb
	thumbOuter *canvas.Circle
	thumbInner *canvas.Circle
}

// newSeekSlider builds a seekSlider ranging over [min, max]. onSeek is
// called with the target value once a tap or a drag completes -- not on
// every intermediate position during a drag (see Dragged/DragEnd).
func newSeekSlider(min, max int, onSeek func(value int)) *seekSlider {
	s := &seekSlider{Min: min, Max: max, OnSeek: onSeek}
	s.track = canvas.NewRectangle(color.RGBA{R: 255, G: 255, B: 255, A: 128})
	s.trackFill = canvas.NewRectangle(color.White)
	s.thumbOuter = canvas.NewCircle(color.White)
	s.thumbInner = canvas.NewCircle(progressBarRed)
	s.ExtendBaseWidget(s)
	return s
}

func (s *seekSlider) CreateRenderer() fyne.WidgetRenderer {
	return &seekSliderRenderer{slider: s}
}

// Tapped jumps directly to the tapped position and fires OnSeek
// immediately -- a tap is a single, complete action, unlike a drag.
func (s *seekSlider) Tapped(e *fyne.PointEvent) {
	s.Value = s.valueAt(e.Position.X)
	s.Refresh()
	if s.OnSeek != nil {
		s.OnSeek(s.Value)
	}
}

// Dragged moves the thumb live as the pointer moves, without firing
// OnSeek -- committing (and triggering the resulting page decode) on
// every intermediate position of a drag would spam a decode request per
// pixel of mouse movement. See DragEnd for the commit.
func (s *seekSlider) Dragged(e *fyne.DragEvent) {
	s.Value = s.valueAt(e.Position.X)
	s.Refresh()
}

// DragEnd fires OnSeek with wherever Dragged last left Value, once the
// drag completes.
func (s *seekSlider) DragEnd() {
	if s.OnSeek != nil {
		s.OnSeek(s.Value)
	}
}

// valueAt converts an x position (relative to this widget, as delivered
// in PointEvent/DragEvent) into a value in [Min, Max], accounting for
// the thumb's own radius at each end (the thumb's center can't reach
// past size.Width-thumbOuterDiameter/2 without the thumb visually
// clipping off the edge).
func (s *seekSlider) valueAt(x float32) int {
	if s.Max <= s.Min {
		return s.Min
	}
	usable := s.Size().Width - thumbOuterDiameter
	if usable <= 0 {
		return s.Min
	}
	ratio := float64(x-thumbOuterDiameter/2) / float64(usable)
	if ratio < 0 {
		ratio = 0
	} else if ratio > 1 {
		ratio = 1
	}
	if s.RightToLeft {
		ratio = 1 - ratio
	}
	return s.Min + int(math.Round(ratio*float64(s.Max-s.Min)))
}

// thumbCenterX is valueAt's inverse: where Layout places the thumb's
// center for the current Value.
func (s *seekSlider) thumbCenterX(size fyne.Size) float32 {
	usable := size.Width - thumbOuterDiameter
	if usable <= 0 || s.Max <= s.Min {
		return thumbOuterDiameter / 2
	}
	ratio := float64(s.Value-s.Min) / float64(s.Max-s.Min)
	if s.RightToLeft {
		ratio = 1 - ratio
	}
	return thumbOuterDiameter/2 + float32(ratio)*usable
}

type seekSliderRenderer struct {
	slider *seekSlider
}

func (r *seekSliderRenderer) Layout(size fyne.Size) {
	s := r.slider

	centerX := s.thumbCenterX(size)
	centerY := size.Height / 2
	trackLeft := float32(thumbOuterDiameter / 2)
	trackY := centerY - trackHeight/2

	s.track.Resize(fyne.NewSize(size.Width-thumbOuterDiameter, trackHeight))
	s.track.Move(fyne.NewPos(trackLeft, trackY))

	fillLeft := trackLeft
	fillWidth := centerX - trackLeft
	if s.RightToLeft {
		fillLeft = centerX
		fillWidth = size.Width - thumbOuterDiameter/2 - centerX
	}
	if fillWidth < 0 {
		fillWidth = 0
	}
	s.trackFill.Resize(fyne.NewSize(fillWidth, trackHeight))
	s.trackFill.Move(fyne.NewPos(fillLeft, trackY))

	s.thumbOuter.Resize(fyne.NewSize(thumbOuterDiameter, thumbOuterDiameter))
	s.thumbOuter.Move(fyne.NewPos(centerX-thumbOuterDiameter/2, centerY-thumbOuterDiameter/2))

	s.thumbInner.Resize(fyne.NewSize(thumbInnerDiameter, thumbInnerDiameter))
	s.thumbInner.Move(fyne.NewPos(centerX-thumbInnerDiameter/2, centerY-thumbInnerDiameter/2))
}

func (r *seekSliderRenderer) MinSize() fyne.Size {
	return fyne.NewSize(seekSliderMinWidth, thumbOuterDiameter)
}

func (r *seekSliderRenderer) Refresh() {
	r.Layout(r.slider.Size())
	canvas.Refresh(r.slider)
}

func (r *seekSliderRenderer) Objects() []fyne.CanvasObject {
	// Later objects draw on top (see layout.NewStackLayout's doc comment)
	// -- trackFill (opaque) must come after track (translucent) or it
	// would be drawn first and immediately covered up again.
	return []fyne.CanvasObject{r.slider.track, r.slider.trackFill, r.slider.thumbOuter, r.slider.thumbInner}
}

func (r *seekSliderRenderer) Destroy() {}
