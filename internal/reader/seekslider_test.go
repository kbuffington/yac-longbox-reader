package reader

import (
	"testing"

	"fyne.io/fyne/v2"
)

func TestSeekSlider_TappedAtLeftEdge_SetsValueToMin(t *testing.T) {
	var got int
	var called bool
	s := newSeekSlider(0, 22, func(v int) { got = v; called = true })
	s.Resize(fyne.NewSize(200, 40))

	s.Tapped(&fyne.PointEvent{Position: fyne.NewPos(0, 20)})

	if !called {
		t.Fatal("OnSeek was not called")
	}
	if got != 0 {
		t.Errorf("OnSeek called with %d, want 0 (min)", got)
	}
	if s.Value != 0 {
		t.Errorf("Value = %d, want 0", s.Value)
	}
}

func TestSeekSlider_TappedAtRightEdge_SetsValueToMax(t *testing.T) {
	var got int
	s := newSeekSlider(0, 22, func(v int) { got = v })
	s.Resize(fyne.NewSize(200, 40))

	s.Tapped(&fyne.PointEvent{Position: fyne.NewPos(200, 20)})

	if got != 22 {
		t.Errorf("OnSeek called with %d, want 22 (max)", got)
	}
	if s.Value != 22 {
		t.Errorf("Value = %d, want 22", s.Value)
	}
}

// TestSeekSlider_ValueRoundTripsThroughThumbPosition confirms Layout's
// value-to-position math and Tapped's position-to-value math agree with
// each other: setting Value programmatically, reading back where that
// puts the thumb, then tapping exactly there reproduces the same value.
func TestSeekSlider_ValueRoundTripsThroughThumbPosition(t *testing.T) {
	s := newSeekSlider(0, 22, func(int) {})
	s.Resize(fyne.NewSize(200, 40))

	for _, want := range []int{0, 5, 11, 17, 22} {
		s.Value = want
		s.Refresh()

		centerX := s.thumbOuter.Position().X + s.thumbOuter.Size().Width/2
		s.Tapped(&fyne.PointEvent{Position: fyne.NewPos(centerX, 20)})

		if s.Value != want {
			t.Errorf("round trip for %d: tapping the rendered thumb center landed on %d", want, s.Value)
		}
	}
}

// TestSeekSlider_SettingValueDirectly_DoesNotFireOnSeek confirms
// OnSeek only fires from a real Tapped/DragEnd interaction, never from a
// plain programmatic Value assignment + Refresh -- the mechanism
// progressBar.SetCurrentPage relies on to update the slider without
// looping back into a page seek.
func TestSeekSlider_SettingValueDirectly_DoesNotFireOnSeek(t *testing.T) {
	var called bool
	s := newSeekSlider(0, 22, func(int) { called = true })
	s.Resize(fyne.NewSize(200, 40))

	s.Value = 5
	s.Refresh()
	s.Value = 11
	s.Refresh()

	if called {
		t.Error("OnSeek was called after a direct Value assignment, want it to only fire from Tapped/DragEnd")
	}
}

// TestSeekSlider_Dragged_UpdatesValueLiveWithoutFiringOnSeek and
// TestSeekSlider_DragEnd_FiresOnSeekWithFinalValue together cover the
// "commit on release" behavior: the thumb (Value) tracks the drag live,
// but OnSeek -- which triggers the actual page decode -- only fires once
// when the drag completes.
func TestSeekSlider_Dragged_UpdatesValueLiveWithoutFiringOnSeek(t *testing.T) {
	var called bool
	s := newSeekSlider(0, 22, func(int) { called = true })
	s.Resize(fyne.NewSize(200, 40))

	s.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(200, 20)}})

	if s.Value != 22 {
		t.Errorf("Value = %d after Dragged to the right edge, want 22", s.Value)
	}
	if called {
		t.Error("OnSeek was called during Dragged, want it to wait for DragEnd")
	}
}

func TestSeekSlider_DragEnd_FiresOnSeekWithFinalValue(t *testing.T) {
	var got int
	s := newSeekSlider(0, 22, func(v int) { got = v })
	s.Resize(fyne.NewSize(200, 40))

	s.Dragged(&fyne.DragEvent{PointEvent: fyne.PointEvent{Position: fyne.NewPos(200, 20)}})
	s.DragEnd()

	if got != 22 {
		t.Errorf("OnSeek called with %d after DragEnd, want 22", got)
	}
}

// TestSeekSlider_MinSize_IsNotCollapsed is the regression pattern already
// established by tile.go's TestTile_ImageHasExplicitMinSize: a custom
// renderer that forgets to return a real MinSize collapses to ~{0,0} in
// any container that respects it.
func TestSeekSlider_MinSize_IsNotCollapsed(t *testing.T) {
	s := newSeekSlider(0, 22, func(int) {})
	min := s.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real, explicitly set size", min)
	}
}

// TestSeekSlider_TrackFill_SpansFromTrackStartToThumb confirms trackFill
// -- the opaque "already covered" portion of the track -- starts exactly
// where track itself starts and grows from empty (at Min) to the full
// track width (at Max), tracking the thumb's position.
func TestSeekSlider_TrackFill_SpansFromTrackStartToThumb(t *testing.T) {
	s := newSeekSlider(0, 22, func(int) {})
	s.Resize(fyne.NewSize(200, 40))

	s.Value = 0
	s.Refresh()
	if w := s.trackFill.Size().Width; w != 0 {
		t.Errorf("trackFill width at Value=Min = %v, want 0", w)
	}
	if x := s.trackFill.Position().X; x != s.track.Position().X {
		t.Errorf("trackFill left edge = %v, want it to match track's left edge (%v)", x, s.track.Position().X)
	}

	s.Value = 22
	s.Refresh()
	if w, want := s.trackFill.Size().Width, s.track.Size().Width; w != want {
		t.Errorf("trackFill width at Value=Max = %v, want %v (the full track width)", w, want)
	}
}

// TestSeekSlider_TrackFill_IsFullyOpaque confirms the fill is solid
// white regardless of track's own (now partly transparent, so the
// "remaining" portion reads as dimmer) color -- they're deliberately two
// different colors, not one rectangle resized.
func TestSeekSlider_TrackFill_IsFullyOpaque(t *testing.T) {
	s := newSeekSlider(0, 22, func(int) {})
	_, _, _, a := s.trackFill.FillColor.RGBA()
	if a != 0xffff {
		t.Errorf("trackFill.FillColor alpha = %#x, want fully opaque (0xffff)", a)
	}
	if s.trackFill.FillColor == s.track.FillColor {
		t.Error("trackFill.FillColor == track.FillColor, want the fill to be distinctly more opaque than the remaining track")
	}
}

// TestSeekSlider_TrackFill_RendersAboveTrack confirms trackFill comes
// after track in Objects() -- Fyne draws later objects on top (see
// layout.NewStackLayout's doc comment), so the opaque fill must be
// listed after the translucent track or it would be drawn first and
// then covered up again.
func TestSeekSlider_TrackFill_RendersAboveTrack(t *testing.T) {
	s := newSeekSlider(0, 22, func(int) {})
	r := s.CreateRenderer()
	objects := r.Objects()

	trackIdx, fillIdx := -1, -1
	for i, o := range objects {
		if o == fyne.CanvasObject(s.track) {
			trackIdx = i
		}
		if o == fyne.CanvasObject(s.trackFill) {
			fillIdx = i
		}
	}
	if trackIdx == -1 || fillIdx == -1 {
		t.Fatalf("Objects() = %v, want it to include both track and trackFill", objects)
	}
	if fillIdx < trackIdx {
		t.Errorf("trackFill is at index %d, track at %d -- trackFill must come after track to render on top", fillIdx, trackIdx)
	}
}

func TestSeekSlider_RightToLeft_TapRightEdgeIsMin(t *testing.T) {
	var got int
	s := newSeekSlider(0, 22, func(v int) { got = v })
	s.RightToLeft = true
	s.Resize(fyne.NewSize(200, 40))

	s.Tapped(&fyne.PointEvent{Position: fyne.NewPos(200, 20)})
	if got != 0 {
		t.Errorf("tap at right edge = %d, want 0", got)
	}
	s.Tapped(&fyne.PointEvent{Position: fyne.NewPos(0, 20)})
	if got != 22 {
		t.Errorf("tap at left edge = %d, want 22", got)
	}
}

func TestSeekSlider_RightToLeft_ValueRoundTripsThroughThumbPosition(t *testing.T) {
	s := newSeekSlider(0, 22, func(int) {})
	s.RightToLeft = true
	s.Resize(fyne.NewSize(200, 40))

	for _, want := range []int{0, 5, 11, 17, 22} {
		s.Value = want
		s.Refresh()
		centerX := s.thumbOuter.Position().X + s.thumbOuter.Size().Width/2
		s.Tapped(&fyne.PointEvent{Position: fyne.NewPos(centerX, 20)})
		if s.Value != want {
			t.Errorf("round trip for %d landed on %d", want, s.Value)
		}
	}
}

// Fill must run from the right edge to the thumb.
func TestSeekSlider_RightToLeft_FillAnchoredRight(t *testing.T) {
	s := newSeekSlider(0, 10, func(int) {})
	s.RightToLeft = true
	s.Resize(fyne.NewSize(200, 40))
	s.Value = 0
	s.Refresh()
	if w := s.trackFill.Size().Width; w != 0 {
		t.Errorf("fill width at value 0 = %v, want 0", w)
	}
	s.Value = 10
	s.Refresh()
	trackRight := float32(200 - thumbOuterDiameter/2)
	if got := s.trackFill.Position().X + s.trackFill.Size().Width; got != trackRight {
		t.Errorf("fill right edge = %v, want %v", got, trackRight)
	}
	if got := s.trackFill.Position().X; got != thumbOuterDiameter/2 {
		t.Errorf("fill left edge at max = %v, want %v", got, thumbOuterDiameter/2)
	}
}
