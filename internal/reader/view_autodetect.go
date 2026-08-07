// Auto-detect-path navigation: turnToSpreadAuto (arbitrary jumps),
// nextPageAuto/prevPageAuto (sequential stepping via the anchor stack),
// and the shared MarkRead fallback -- see view.go's turnToSpread/
// nextPage/prevPage for the gate that routes here only once mode is
// known to be two-page and autoDetectSpreads is on, and spread.go for
// the pure resolveArbitrary/resolveFrom functions this all builds on.
// See docs/superpowers/specs/2026-08-07-reader-auto-detect-double-page-spreads-design.md
// for the full design, including why nextPage/prevPage can't just
// recompute from v.state.CurrentPage() via spreadFor the way the plain
// path does once a wide page can force a spread to split.
package reader

import "fyne.io/fyne/v2/dialog"

// turnToSpreadAuto is turnToSpread's auto-detect-on branch (two-page
// mode only -- see turnToSpread's gate). Resolves target via
// resolveArbitrary and always resets spreadAnchors to the resolved
// spread, since an arbitrary jump has no reliable relationship to
// whatever spread was on screen before it -- nextPage/prevPage instead
// advance from spreadAnchors/curSpread directly (see below) rather than
// calling this.
func (v *View) turnToSpreadAuto(target int) {
	if v.busy {
		return
	}
	total := v.state.PageCount()
	if target < 0 || target >= total {
		return
	}

	v.busy = true
	v.worker.Submit(func() (any, error) {
		res, err := resolveArbitrary(v.pageMode, total, target, v.state.SetCurrentPage, v.state.PeekPage)
		if err != nil {
			return nil, err
		}
		if err := v.markReadFallback(res, total); err != nil {
			return nil, err
		}
		return res, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			v.busy = false
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			res := result.(spreadResolution)
			v.spreadAnchors = []int{res.left}
			v.curSpread = res
			v.showSpread(res.leftImg, res.rightImg, res.hasRight, res.showMore)
		})
	})
}

// nextPageAuto computes the anchor to advance to from curSpread directly
// (not spreadFor) -- branching on whether the current spread's right was
// actually shown or merely deferred. Using "rightmost + 1" uniformly
// (the design's first draft, caught in spec review) would skip straight
// over a deferred wide page instead of landing on it, and could push the
// anchor out of bounds if that page is the book's true last page.
func (v *View) nextPageAuto() {
	if v.busy {
		return
	}
	total := v.state.PageCount()
	var newAnchor int
	switch {
	case v.curSpread.showMore:
		newAnchor = v.curSpread.right // the deferred page itself, not its successor
	case v.curSpread.hasRight:
		newAnchor = v.curSpread.right + 1
	default:
		newAnchor = v.curSpread.left + 1
	}
	if newAnchor >= total {
		return
	}
	v.resolveFromAndShow(newAnchor, true)
}

// prevPageAuto pops spreadAnchors back to the previous spread actually
// shown, re-resolving it via resolveFrom (cheap: the relevant pages'
// wide-ness was already established when they were first shown, so the
// Engine's own cache serves the fetch) -- exactly correct for any
// sequence of forward-then-backward navigation, since every entry on the
// stack is a spread this session genuinely displayed. If there's no
// history to pop (a fresh jump landed here with nothing before it, or
// repeated Prev has already walked all the way back), falls back to
// turnToSpreadAuto on curSpread.left-1, which resolves via
// resolveArbitrary and resets the stack -- can't always perfectly
// reconstruct spreads before territory this session never visited
// forward through first (see the design doc).
func (v *View) prevPageAuto() {
	if v.busy {
		return
	}
	if len(v.spreadAnchors) > 1 {
		v.spreadAnchors = v.spreadAnchors[:len(v.spreadAnchors)-1]
		anchor := v.spreadAnchors[len(v.spreadAnchors)-1]
		v.resolveFromAndShow(anchor, false)
		return
	}
	if v.curSpread.left <= 0 {
		return
	}
	v.turnToSpreadAuto(v.curSpread.left - 1)
}

// resolveFromAndShow resolves the spread starting at anchor via
// resolveFrom and displays it, updating curSpread; if push is true, also
// pushes the resolved left onto spreadAnchors (nextPageAuto, extending
// the stack forward) -- prevPageAuto instead manages spreadAnchors
// itself (popping) before calling this, so it passes push=false.
func (v *View) resolveFromAndShow(anchor int, push bool) {
	v.busy = true
	total := v.state.PageCount()
	v.worker.Submit(func() (any, error) {
		res, err := resolveFrom(total, anchor, v.state.SetCurrentPage, v.state.PeekPage)
		if err != nil {
			return nil, err
		}
		if err := v.markReadFallback(res, total); err != nil {
			return nil, err
		}
		return res, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			v.busy = false
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			res := result.(spreadResolution)
			if push {
				v.spreadAnchors = append(v.spreadAnchors, res.left)
			}
			v.curSpread = res
			v.showSpread(res.leftImg, res.rightImg, res.hasRight, res.showMore)
		})
	})
}

// markReadFallback is the auto-mark-read fallback the auto-detect path
// needs, mirroring turnToSpreadPlain's own inline version (view.go):
// SetCurrentPage only auto-marks read when the page it's given IS the
// comic's last page, so a full pair's lower index (always < total-1)
// can't trigger it on its own. Applies whenever the wide-check concludes
// "neither page is wide, normal pair" and that pair happens to be the
// book's final one -- not just an "overridden spread" concern, since
// those are already covered by each deferred page's own future
// SetCurrentPage call. Deliberately a separate copy of
// turnToSpreadPlain's check rather than a shared helper across both
// paths -- keeping the plain path's existing code completely untouched
// was a deliberate call-site-gating decision (see the design doc).
func (v *View) markReadFallback(res spreadResolution, total int) error {
	if res.hasRight && res.right == total-1 {
		return v.state.MarkRead()
	}
	return nil
}
