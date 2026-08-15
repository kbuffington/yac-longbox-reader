package reader

import "fyne.io/fyne/v2"

// barsSlideLayout positions topBar (objects[0]) and progressBar
// (objects[1]) sliding vertically off/on screen as progress moves
// between 0 (fully hidden, entirely past the top/bottom edge) and 1
// (fully shown, flush with the edge) -- see View.animateBars. coverPanel
// (objects[2]) always fills the space between the bars' fully-shown
// positions regardless of the current slide progress: it isn't part of
// the slide itself (see showBars/hideBars), it just shouldn't visually
// reflow while the bars animate past it.
//
// Layout always resizes/repositions all three objects unconditionally,
// unlike container.NewBorder (which skips resizing Hidden children) --
// this is what lets View defer Hide() until a hide animation actually
// finishes without the bars rendering at a stale size if a window resize
// happens while they're mid-animation or fully hidden.
type barsSlideLayout struct {
	progress func() float32
}

func (l barsSlideLayout) MinSize(objects []fyne.CanvasObject) fyne.Size {
	if len(objects) < 3 {
		return fyne.NewSize(0, 0)
	}
	top, bottom, center := objects[0], objects[1], objects[2]
	width := top.MinSize().Width
	if w := bottom.MinSize().Width; w > width {
		width = w
	}
	if w := center.MinSize().Width; w > width {
		width = w
	}
	height := top.MinSize().Height + bottom.MinSize().Height + center.MinSize().Height
	return fyne.NewSize(width, height)
}

func (l barsSlideLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) < 3 {
		return
	}
	top, bottom, center := objects[0], objects[1], objects[2]
	topHeight := top.MinSize().Height
	bottomHeight := bottom.MinSize().Height
	p := l.progress()

	top.Move(fyne.NewPos(0, -topHeight+topHeight*p))
	top.Resize(fyne.NewSize(size.Width, topHeight))

	bottom.Move(fyne.NewPos(0, size.Height-bottomHeight*p))
	bottom.Resize(fyne.NewSize(size.Width, bottomHeight))

	center.Move(fyne.NewPos(0, topHeight))
	center.Resize(fyne.NewSize(size.Width, size.Height-topHeight-bottomHeight))
}
