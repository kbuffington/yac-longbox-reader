package reader

import (
	"time"

	"fyne.io/fyne/v2"
)

// Fit-mode input routing: an overflowing spread (see pagearea_fit.go)
// pans before it turns. See
// docs/superpowers/specs/2026-09-24-reader-fit-mode-design.md.

// fitPan pans an overflowing spread by delta (+ = down/right). At an edge,
// turn runs only as a fresh gesture (see continuousInput); a spread that
// fits turns immediately.
func (v *View) fitPan(delta float32, animate bool, turn func()) {
	now := time.Now()
	fresh := now.Sub(v.lastFitInput) >= continuousEdgeGap
	v.lastFitInput = now
	if !v.pageArea.Overflows() {
		turn()
		return
	}
	v.flashScrollbar()
	if v.pageArea.ScrollBy(delta, animate) || !fresh {
		return
	}
	turn()
}

// fitKey handles fit width's vertical and fit height's horizontal pan
// keys; false = not one (or FitBoth). In fit width, Left/Right pan
// back/forward (up/down) before turning, like Up/Down.
func (v *View) fitKey(name fyne.KeyName) bool {
	horiz, vert := fitAxis(v.fitMode)
	size := v.pageArea.Size()
	switch {
	case vert:
		step := fitKeyStep * size.Height
		switch name {
		case fyne.KeyDown, fyne.KeyPageDown, fyne.KeySpace:
			v.fitPan(step, true, v.nextPage)
		case fyne.KeyUp, fyne.KeyPageUp:
			v.fitPan(-step, true, v.prevPage)
		case fyne.KeyRight:
			v.fitPan(v.forwardSign()*step, true, v.turnRight)
		case fyne.KeyLeft:
			v.fitPan(-v.forwardSign()*step, true, v.turnLeft)
		default:
			return false
		}
	case horiz:
		step := fitKeyStep * size.Width
		switch name {
		case fyne.KeyRight:
			v.fitPan(step, true, v.turnRight)
		case fyne.KeyLeft:
			v.fitPan(-step, true, v.turnLeft)
		case fyne.KeySpace:
			v.fitPan(v.forwardSign()*step, true, v.nextPage)
		default:
			return false
		}
	default:
		return false
	}
	return true
}

// fitScrolled pans an overflowing spread by wheel (down = reading
// forward). False = not overflowing; the caller turns pages as usual.
func (v *View) fitScrolled(deltaY float32) bool {
	horiz, vert := fitAxis(v.fitMode)
	if !(horiz || vert) || !v.pageArea.Overflows() {
		return false
	}
	turn := v.prevPage
	if deltaY < 0 {
		turn = v.nextPage
	}
	amount := -deltaY / continuousWheelNotchDY * continuousLineStep
	if vert {
		v.fitPan(amount*v.pageArea.Size().Height, false, turn)
	} else {
		v.fitPan(amount*v.pageArea.Size().Width*v.forwardSign(), false, turn)
	}
	return true
}

// scrollbarHideDelay is how long the fit-width scroll thumb stays after
// the last vertical scroll input. A var so tests can shrink it.
var scrollbarHideDelay = 500 * time.Millisecond

// flashScrollbar shows the scroll thumb (a no-op unless the spread
// overflows vertically) and restarts its hide countdown.
func (v *View) flashScrollbar() {
	if _, vert := fitAxis(v.fitMode); !vert {
		return
	}
	v.pageArea.ShowScrollbar()
	if v.scrollbarHideTimer != nil {
		v.scrollbarHideTimer.Stop()
	}
	v.scrollbarHideTimer = time.AfterFunc(scrollbarHideDelay, func() {
		v.dispatch(v.pageArea.HideScrollbar)
	})
}

// forwardSign is +1 when the Right key reads forward, -1 in manga mode.
func (v *View) forwardSign() float32 {
	if v.mangaMode {
		return -1
	}
	return 1
}
