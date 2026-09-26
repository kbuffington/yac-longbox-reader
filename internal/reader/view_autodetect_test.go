package reader

import (
	"image"
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/engineworker"
)

// TestView_AutoDetect_ResumeAfterWideSpread replays a reported bug in
// cover mode with page index 1 a wide spread: resuming at index 2 must
// pair 2-3 (not show 2 alone), and stepping back to the wide page must
// show it alone with no "next page is wide" indicator.
func TestView_AutoDetect_ResumeAfterWideSpread(t *testing.T) {
	_ = test.NewApp()
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	pages := []image.Image{testTallPage(), testWidePage(), testTallPage(), testTallPage(), testTallPage(), testTallPage(), testTallPage()}
	engine := &fakeEngine{pages: pages, current: 2}
	v, pending := newTestViewWithAutoDetect(win, worker, engine, pages[2], PageDisplayTwoPageCover, true)
	drainOne(t, pending)

	assertSpread := func(step string, left, right int, hasRight, showMore bool) {
		t.Helper()
		s := v.curSpread
		if s.left != left || s.hasRight != hasRight || s.showMore != showMore || (hasRight && s.right != right) {
			t.Fatalf("%s: curSpread = left %d right %d hasRight %v showMore %v, want %d/%d/%v/%v",
				step, s.left, s.right, s.hasRight, s.showMore, left, right, hasRight, showMore)
		}
		if v.pageArea.moreIcon.Visible() != showMore {
			t.Fatalf("%s: more indicator visible = %v, want %v", step, v.pageArea.moreIcon.Visible(), showMore)
		}
	}

	assertSpread("resume", 2, 3, true, false)
	v.nextPage()
	drainOne(t, pending)
	assertSpread("next", 4, 5, true, false)
	v.prevPage()
	drainOne(t, pending)
	assertSpread("back", 2, 3, true, false)
	v.prevPage()
	drainOne(t, pending)
	assertSpread("back to wide", 1, 0, false, false)
}
