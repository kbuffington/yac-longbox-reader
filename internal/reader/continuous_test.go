package reader

import (
	"image"
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

// newTestContinuousArea returns a 100x300 full-width area (page width
// 100) whose fetches are recorded in *fetched.
func newTestContinuousArea(t *testing.T) (*continuousArea, *[]int) {
	t.Helper()
	_ = test.NewApp()
	c := newContinuousArea(color.Black, nil)
	c.SetWidth(ContinuousWidthFull)
	var fetched []int
	c.onFetch = func(_, page int) { fetched = append(fetched, page) }
	c.Resize(fyne.NewSize(100, 300))
	return c, &fetched
}

// tallImage is aspect 0.5 -- 200 tall at width 100.
func tallImage() image.Image { return image.NewRGBA(image.Rect(0, 0, 10, 20)) }

func TestContinuousArea_OpenFetchesOnlyWindowPages(t *testing.T) {
	c, fetched := newTestContinuousArea(t)
	c.Open(20, 0)
	// Default aspect 2:3 -> 150 tall. Window [-300, 600] ends at page 3 or 4, depending on gap.
	last := int(600 / (150 + continuousPageGap))
	if len(*fetched) != last+1 || (*fetched)[0] != 0 || (*fetched)[last] != last {
		t.Errorf("fetched = %v, want pages 0..%d", *fetched, last)
	}
}

func TestContinuousArea_OpenBeforeSized_HonorsPageOnFirstResize(t *testing.T) {
	_ = test.NewApp()
	c := newContinuousArea(color.Black, nil)
	c.Open(20, 5)
	if c.CurrentPage() != 5 {
		t.Fatalf("CurrentPage before sizing = %d, want 5", c.CurrentPage())
	}
	c.Resize(fyne.NewSize(100, 300))
	if c.offset != c.stack.tops[5] {
		t.Errorf("offset = %v, want page 5 top %v", c.offset, c.stack.tops[5])
	}
}

func TestContinuousArea_ScrollByStopsAtBottom(t *testing.T) {
	c, _ := newTestContinuousArea(t)
	c.Open(3, 0) // 3x150 + 2 gaps; max offset 150+2*gap
	if !c.ScrollBy(1e6) {
		t.Fatal("ScrollBy from top = false, want true")
	}
	if want := 150 + 2*continuousPageGap; c.offset != want {
		t.Errorf("offset = %v, want %v (clamped)", c.offset, want)
	}
	if c.ScrollBy(50) {
		t.Error("ScrollBy at bottom = true, want false")
	}
	if c.CurrentPage() != 2 {
		t.Errorf("CurrentPage at bottom = %d, want 2 (last)", c.CurrentPage())
	}
}

func TestContinuousArea_NextPrevPage(t *testing.T) {
	c, _ := newTestContinuousArea(t)
	c.Open(10, 0)
	if want := 150 + continuousPageGap; !c.NextPage() || c.offset != want {
		t.Errorf("after NextPage offset = %v, want %v", c.offset, want)
	}
	if !c.PrevPage() || c.offset != 0 {
		t.Errorf("after PrevPage offset = %v, want 0", c.offset)
	}
	if c.PrevPage() {
		t.Error("PrevPage at top = true, want false")
	}
}

func TestContinuousArea_AspectChangeAboveKeepsVisiblePage(t *testing.T) {
	c, _ := newTestContinuousArea(t)
	c.Open(10, 2)
	gen := c.gen
	top2 := c.stack.tops[2]
	if c.offset != top2 {
		t.Fatalf("offset = %v, want %v", c.offset, top2)
	}
	c.SetPageImage(gen, 1, tallImage(), false) // page 1: 150 -> 200
	if c.offset != c.stack.tops[2] || c.stack.tops[2] == top2 {
		t.Errorf("offset = %v, page 2 top = %v (was %v); want offset to follow page 2", c.offset, c.stack.tops[2], top2)
	}
}

func TestContinuousArea_StaleGenIgnored(t *testing.T) {
	c, _ := newTestContinuousArea(t)
	c.Open(10, 0)
	stale := c.gen
	c.Reload()
	c.SetPageImage(stale, 0, tallImage(), false)
	if c.slots[0].img.Image != nil {
		t.Error("stale-gen image was applied")
	}
	c.SetPageImage(c.gen, 0, tallImage(), false)
	if c.slots[0].img.Image == nil {
		t.Error("current-gen image not applied")
	}
}

func TestContinuousArea_FailedShowsErrorCard(t *testing.T) {
	c, _ := newTestContinuousArea(t)
	c.Open(10, 0)
	c.SetPageImage(c.gen, 0, nil, true)
	if !c.slots[0].errCard.Visible() || c.slots[0].img.Visible() {
		t.Error("failed page: want error card shown, image hidden")
	}
}

func TestContinuousArea_ReportsCurrentPage(t *testing.T) {
	c, _ := newTestContinuousArea(t)
	var got []int
	c.onCurrentPage = func(p int) { got = append(got, p) }
	c.Open(10, 0)
	c.ScrollBy(100) // 50 of page 0's 150 left: under half the page
	if len(got) != 2 || got[0] != 0 || got[1] != 1 {
		t.Errorf("reported pages = %v, want [0 1]", got)
	}
}

func TestContinuousArea_JumpPinsPageEvenWhenClamped(t *testing.T) {
	c, _ := newTestContinuousArea(t)
	c.Open(3, 1)
	// Short wide last page (25 tall): max offset drops to 41, below page 1's top.
	c.SetPageImage(c.gen, 2, image.NewRGBA(image.Rect(0, 0, 40, 10)), false)
	if c.CurrentPage() != 1 {
		t.Errorf("CurrentPage after Open(3,1) = %d, want 1 (pinned)", c.CurrentPage())
	}
	if !c.ScrollBy(1e6) {
		t.Error("ScrollBy at clamped bottom = false, want true (consumed by unpinning)")
	}
	if c.CurrentPage() != 2 {
		t.Errorf("CurrentPage after Down at bottom = %d, want 2", c.CurrentPage())
	}
	if c.ScrollBy(1e6) {
		t.Error("second ScrollBy at bottom = true, want false")
	}
}

func TestContinuousArea_SetWidth_ReflowsKeepingTopPage(t *testing.T) {
	c, _ := newTestContinuousArea(t)
	c.Open(20, 3)
	c.SetWidth(ContinuousWidthHalf)
	if c.stack.width != 50 {
		t.Errorf("page width = %v, want 50", c.stack.width)
	}
	if got := c.stack.pageAt(c.offset); got != 3 {
		t.Errorf("top page = %d, want 3", got)
	}
}
