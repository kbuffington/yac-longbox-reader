package reader

import (
	"image/color"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"
)

// pageArea's fit viewport: FitHeight/FitWidth lay a spread out via
// fitSpread (content coordinates) and translate it by a one-axis scroll
// offset. See docs/superpowers/specs/2026-09-24-reader-fit-mode-design.md.

// scrollThumb geometry/timing: a thin pill inset from the right edge,
// its length the visible share of the page (at least scrollThumbMinLength).
const (
	scrollThumbWidth        float32 = 6
	scrollThumbInset        float32 = 4
	scrollThumbMinLength    float32 = 24
	scrollThumbFadeDuration         = 200 * time.Millisecond
)

var scrollThumbColor = color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0xff}

// fitObjects is the subset of pageSpreadLayout's objects layoutFit places.
type fitObjects struct {
	leftObj, rightObj     fyne.CanvasObject
	left, right           *canvas.Image
	seam                  *canvas.Rectangle
	moreIcon              *widget.Icon
	leftError, rightError *pageLoadError
}

// SetFitMode switches fit mode; the next layout lands on the start edge.
func (p *pageArea) SetFitMode(f FitMode) {
	p.stopScrollAnim()
	p.fit = f
	p.offset, p.target, p.maxOffset, p.frac = 0, 0, 0, 0
	p.pendingEdge = edgeStart
	if p.spread != nil {
		p.spread.Refresh()
	}
}

// JumpToEdge lands the next laid-out spread on its reading-order start
// (end=false) or end edge.
func (p *pageArea) JumpToEdge(end bool) {
	p.stopScrollAnim()
	p.pendingEdge = edgeStart
	if end {
		p.pendingEdge = edgeEnd
	}
}

// Overflows reports whether the current spread is larger than the
// viewport along the fit's overflow axis.
func (p *pageArea) Overflows() bool {
	return p.fit != FitBoth && p.maxOffset > 0
}

// ScrollBy moves the viewport by delta (positive = down/right), clamped.
// Returns false when already at that edge.
func (p *pageArea) ScrollBy(delta float32, animate bool) bool {
	if !p.Overflows() {
		return false
	}
	t := min(max(p.target+delta, 0), p.maxOffset)
	if t == p.target {
		return false
	}
	if animate {
		p.animateScroll(t)
	} else {
		p.stopScrollAnim()
		p.offset, p.target = t, t
		p.relayout()
	}
	return true
}

// animateScroll eases offset to target over fitScrollDuration.
func (p *pageArea) animateScroll(target float32) {
	p.stopScrollAnim()
	p.target = target
	from := p.offset
	var anim *fyne.Animation
	anim = fyne.NewAnimation(fitScrollDuration, func(t float32) {
		if p.scrollAnim != anim {
			return
		}
		p.offset = from + (target-from)*t
		if t >= 1 {
			p.offset = target
			p.scrollAnim = nil
		}
		p.relayout()
	})
	anim.Curve = fyne.AnimationEaseInOut
	p.scrollAnim = anim
	anim.Start()
}

func (p *pageArea) stopScrollAnim() {
	if p.scrollAnim != nil {
		p.scrollAnim.Stop()
		p.scrollAnim = nil
	}
	p.target = p.offset
}

// relayout re-positions slots for a new offset. Refreshes only bg (marks
// the canvas dirty): refreshing a canvas.Image frees its texture, forcing
// a full re-upload every frame.
func (p *pageArea) relayout() {
	if p.spread == nil {
		return
	}
	p.spread.Layout.Layout(p.spread.Objects, p.spread.Size())
	p.bg.Refresh()
}

// resolveViewport updates the scroll range for new content, resolving a
// pending edge or keeping the fractional position, and returns the
// translation from content to viewport coordinates.
func (p *pageArea) resolveViewport(content, view fyne.Size) fyne.Position {
	if view.Width <= 0 || view.Height <= 0 {
		return fyne.Position{}
	}
	horiz, vert := fitAxis(p.fit)
	var m float32
	switch {
	case horiz:
		m = content.Width - view.Width
	case vert:
		m = content.Height - view.Height
	}
	m = max(m, 0)

	if p.pendingEdge != edgeNone {
		atMax := p.pendingEdge == edgeEnd
		if horiz && p.rightToLeft {
			atMax = !atMax
		}
		p.stopScrollAnim()
		p.pendingEdge = edgeNone
		p.maxOffset = m
		p.offset, p.frac = 0, 0
		if atMax {
			p.offset, p.frac = m, 1
		}
		p.target = p.offset
	} else if m != p.maxOffset {
		p.stopScrollAnim()
		p.maxOffset = m
		p.offset = p.frac * m
		p.target = p.offset
	}
	p.offset = min(max(p.offset, 0), m)
	p.target = min(max(p.target, 0), m)
	if m > 0 {
		p.frac = p.offset / m
	}
	if horiz {
		return fyne.NewPos(-p.offset, 0)
	}
	return fyne.NewPos(0, -p.offset)
}

// layoutFit is pageSpreadLayout's FitHeight/FitWidth branch. The
// more-indicator spread lays out as two equal slots (page + icon),
// mirrored in manga mode.
func (p *pageArea) layoutFit(o fitObjects, rightVisible bool, size fyne.Size) {
	more := o.moreIcon.Visible()
	var r fitResult
	switch {
	case more:
		r = fitSpread(p.fit, size, o.left.Image, o.left.Image, true)
	case rightVisible:
		r = fitSpread(p.fit, size, o.left.Image, o.right.Image, true)
	default:
		r = fitSpread(p.fit, size, o.left.Image, nil, false)
	}
	d := p.resolveViewport(r.content, size)

	leftRect, rightRect := r.left, r.right
	if more && p.rightToLeft {
		leftRect, rightRect = r.right, r.left
	}
	o.leftObj.Move(leftRect.pos.Add(d))
	o.leftObj.Resize(leftRect.size)
	if rightVisible && !more {
		o.rightObj.Move(rightRect.pos.Add(d))
		o.rightObj.Resize(rightRect.size)
	}

	if more || rightVisible {
		o.seam.Show()
		o.seam.Move(fyne.NewPos(r.seamX+d.X, 0))
		o.seam.Resize(fyne.NewSize(pageSpreadSeamLineWidth, size.Height))
	} else {
		o.seam.Hide()
	}
	if more {
		pos, sz := visibleBox(rightRect, d, size)
		centerIn(o.moreIcon, pos, sz, fyne.NewSize(moreIndicatorIconSize, moreIndicatorIconSize))
	}
	if o.leftError.Visible() {
		pos, sz := visibleBox(leftRect, d, size)
		centerIn(o.leftError, pos, sz, o.leftError.MinSize())
	}
	if o.rightError.Visible() {
		pos, sz := visibleBox(rightRect, d, size)
		centerIn(o.rightError, pos, sz, o.rightError.MinSize())
	}
	p.layoutThumb(r.content.Height, size)
}

// ShowScrollbar shows the scroll thumb at full opacity, cancelling any
// fade -- only while a fit-width spread overflows vertically.
func (p *pageArea) ShowScrollbar() {
	if _, vert := fitAxis(p.fit); !vert || !p.Overflows() {
		return
	}
	p.stopThumbFade()
	p.scrollThumb.FillColor = scrollThumbColor
	p.scrollThumb.Show()
	p.relayout()
	p.scrollThumb.Refresh()
}

// HideScrollbar fades the scroll thumb out over scrollThumbFadeDuration.
func (p *pageArea) HideScrollbar() {
	if !p.scrollThumb.Visible() {
		return
	}
	p.stopThumbFade()
	var anim *fyne.Animation
	anim = fyne.NewAnimation(scrollThumbFadeDuration, func(t float32) {
		if p.thumbFade != anim {
			return
		}
		c := scrollThumbColor
		c.A = uint8(float32(c.A) * (1 - t))
		p.scrollThumb.FillColor = c
		if t >= 1 {
			p.thumbFade = nil
			p.scrollThumb.Hide()
		}
		p.scrollThumb.Refresh()
	})
	p.thumbFade = anim
	anim.Start()
}

func (p *pageArea) stopThumbFade() {
	if p.thumbFade != nil {
		p.thumbFade.Stop()
		p.thumbFade = nil
	}
}

// layoutThumb positions the scroll thumb for the current offset, hiding
// it if the spread no longer overflows vertically.
func (p *pageArea) layoutThumb(contentHeight float32, view fyne.Size) {
	if !p.scrollThumb.Visible() {
		return
	}
	if _, vert := fitAxis(p.fit); !vert || p.maxOffset <= 0 || contentHeight <= 0 {
		p.stopThumbFade()
		p.scrollThumb.Hide()
		return
	}
	track := view.Height - 2*scrollThumbInset
	length := min(max(track*view.Height/contentHeight, scrollThumbMinLength), track)
	y := scrollThumbInset + (track-length)*p.offset/p.maxOffset
	p.scrollThumb.Move(fyne.NewPos(view.Width-scrollThumbInset-scrollThumbWidth, y))
	p.scrollThumb.Resize(fyne.NewSize(scrollThumbWidth, length))
}

// visibleBox is rect (translated by d) clipped to the viewport, or the
// unclipped rect if it's entirely off-screen.
func visibleBox(rect fitRect, d fyne.Position, view fyne.Size) (fyne.Position, fyne.Size) {
	pos := rect.pos.Add(d)
	x0, y0 := max(pos.X, 0), max(pos.Y, 0)
	x1, y1 := min(pos.X+rect.size.Width, view.Width), min(pos.Y+rect.size.Height, view.Height)
	if x1 <= x0 || y1 <= y0 {
		return pos, rect.size
	}
	return fyne.NewPos(x0, y0), fyne.NewSize(x1-x0, y1-y0)
}
