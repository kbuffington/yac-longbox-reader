package reader

import (
	"bytes"
	"errors"
	"image"
	"image/gif"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"

	"longbox-reader/engine/comic"
)

// Continuous-scrolling View glue: engine fetches, current-page sync, and
// input routing for continuousArea (see continuous.go).

// enterContinuous swaps pageArea for continuousArea, opened at page.
func (v *View) enterContinuous(page int) {
	v.pageGIFLeft.Stop()
	v.pageGIFRight.Stop()
	v.pageArea.Hide()
	v.continuous.Show()
	v.continuous.Open(v.state.PageCount(), page)
}

// exitContinuous swaps back to pageArea; the caller renders a spread.
func (v *View) exitContinuous() {
	v.contPendingPage = -1 // an in-flight sync must not re-submit
	v.continuous.Release()
	v.continuous.Hide()
	v.pageArea.Show()
}

// fetchContinuousPage is continuousArea's onFetch: decodes page on the
// worker and hands it back. Border settings are captured here, since the
// closure runs off the UI goroutine. An animated page shows its first
// frame -- never PeekPage's bounds-only placeholder, which panics if
// drawn. Any error shows the inline card, not a dialog.
func (v *View) fetchContinuousPage(gen, page int) {
	detect, sensitive := v.detectBorders, v.borderSensitive
	v.worker.Submit(func() (any, error) {
		var img image.Image
		if v.state.IsAnimatedPage(page) {
			b, err := v.state.AnimatedPageBytes(page)
			if err != nil {
				return nil, err
			}
			if img, err = gif.Decode(bytes.NewReader(b)); err != nil {
				return nil, err
			}
		} else {
			var err error
			if img, err = v.state.PeekPage(page); err != nil {
				return nil, err
			}
		}
		if detect {
			img = cropToContent(img, sensitive)
		}
		return img, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			img, _ := result.(image.Image)
			v.continuous.SetPageImage(gen, page, img, err != nil)
		})
	})
}

// syncContinuousCurrentPage is continuousArea's onCurrentPage: persists
// page via SetCurrentPage (progress, prefetch, auto-read) on the worker.
// Coalesced -- one request in flight, only the latest pending page sent
// next -- so scrolling never waits on it.
func (v *View) syncContinuousCurrentPage(page int) {
	v.contPendingPage = page
	if v.contSyncInFlight {
		return
	}
	if page == v.state.CurrentPage() {
		v.contPendingPage = -1
		v.syncPageIndicators(page)
		return
	}
	v.contPendingPage = -1
	v.contSyncInFlight = true
	v.worker.Submit(func() (any, error) {
		_, err := v.state.SetCurrentPage(page)
		if errors.Is(err, comic.ErrPageLoadFailed) {
			err = nil
		}
		return nil, err
	}, func(_ any, err error) {
		v.dispatch(func() {
			v.contSyncInFlight = false
			if err != nil {
				dialog.ShowError(err, v.win)
			}
			v.syncPageIndicators(v.state.CurrentPage())
			if next := v.contPendingPage; next >= 0 {
				v.syncContinuousCurrentPage(next)
			}
		})
	})
}

// continuousKey handles continuous mode's scroll keys; false = not one.
func (v *View) continuousKey(name fyne.KeyName) bool {
	switch name {
	case fyne.KeyDown:
		v.continuousScroll(continuousLineStep)
	case fyne.KeyUp:
		v.continuousScroll(-continuousLineStep)
	case fyne.KeyPageDown, fyne.KeySpace:
		v.continuousScroll(continuousPageStep)
	case fyne.KeyPageUp:
		v.continuousScroll(-continuousPageStep)
	default:
		return false
	}
	return true
}

// continuousScroll scrolls by frac window heights (positive = down).
func (v *View) continuousScroll(frac float32) {
	v.continuousInput(v.continuous.ScrollBy(frac*v.continuous.Size().Height), frac > 0)
}

// continuousScrolled is continuousArea's wheel handler.
func (v *View) continuousScrolled(deltaY float32) {
	if deltaY == 0 {
		return
	}
	dy := -deltaY / continuousWheelNotchDY * continuousLineStep * v.continuous.Size().Height
	v.continuousInput(v.continuous.ScrollBy(dy), dy > 0)
}

// continuousInput follows every continuous navigation input. Input that
// didn't move (at an edge) shows the bars / continues to the neighboring
// issue, like paging past either end -- but only as a fresh gesture: input
// within continuousEdgeGap of the previous one (wheel momentum, key
// repeat) is swallowed, so a spin or held key that reaches the edge
// doesn't run on into the next comic.
func (v *View) continuousInput(moved, forward bool) {
	now := time.Now()
	fresh := now.Sub(v.lastContinuousInput) >= continuousEdgeGap
	v.lastContinuousInput = now
	if moved || !fresh {
		return
	}
	if forward {
		v.showBarsOrContinueToNextIssue()
	} else {
		v.showBarsOrContinueToPreviousIssue()
	}
}

// displayCapFor is the engine decode cap for a size-sized reader.
func (v *View) displayCapFor(size fyne.Size) (w, h int) {
	return DisplayCapFor(size, v.pageMode, v.fitMode, v.continuousWidth)
}

// DisplayCapFor is the engine decode cap for a size-sized reader in the
// given modes: continuous mode is bounded by page width only. Exported so
// the app can push it before a comic opens, ahead of the View's own
// resize-driven push.
func DisplayCapFor(size fyne.Size, mode PageDisplayMode, fit FitMode, width ContinuousWidth) (w, h int) {
	if mode != PageDisplayContinuous {
		// Fit width/height scale past window-contain along one axis.
		switch fit {
		case FitWidth:
			return int(size.Width), int(size.Width) * continuousCapHeightFactor
		case FitHeight:
			return int(size.Height) * continuousCapHeightFactor, int(size.Height)
		}
		return int(size.Width), int(size.Height)
	}
	pw := continuousPageWidth(size.Width, width)
	return int(pw), int(pw) * continuousCapHeightFactor
}
