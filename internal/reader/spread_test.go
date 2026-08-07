package reader

import (
	"image"
	"testing"
)

func TestIsWidePage_WiderThanTall_IsWide(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 20, 10))
	if !isWidePage(img) {
		t.Error("isWidePage(20x10) = false, want true")
	}
}

func TestIsWidePage_TallerThanWide_IsNotWide(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 10, 20))
	if isWidePage(img) {
		t.Error("isWidePage(10x20) = true, want false")
	}
}

func TestIsWidePage_Square_IsNotWide(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 15, 15))
	if isWidePage(img) {
		t.Error("isWidePage(15x15) = true, want false (strictly wider-than-tall only)")
	}
}

func TestIsWidePage_Nil_IsNotWide(t *testing.T) {
	if isWidePage(nil) {
		t.Error("isWidePage(nil) = true, want false")
	}
}

func TestSpreadFor_Single_EveryPageIsItsOwnSpread(t *testing.T) {
	cases := []int{0, 1, 4}
	for _, index := range cases {
		left, right, hasRight := spreadFor(PageDisplaySingle, 5, index)
		if left != index || right != 0 || hasRight {
			t.Errorf("spreadFor(Single, 5, %d) = (%d, %d, %v), want (%d, 0, false)", index, left, right, hasRight, index)
		}
	}
}

func TestSpreadFor_TwoPage_FixedPairsFromZero(t *testing.T) {
	cases := []struct {
		index               int
		wantLeft, wantRight int
		wantHasRight        bool
	}{
		{0, 0, 1, true},
		{1, 0, 1, true},
		{2, 2, 3, true},
		{3, 2, 3, true},
	}
	for _, c := range cases {
		left, right, hasRight := spreadFor(PageDisplayTwoPage, 6, c.index)
		if left != c.wantLeft || right != c.wantRight || hasRight != c.wantHasRight {
			t.Errorf("spreadFor(TwoPage, 6, %d) = (%d, %d, %v), want (%d, %d, %v)",
				c.index, left, right, hasRight, c.wantLeft, c.wantRight, c.wantHasRight)
		}
	}
}

func TestSpreadFor_TwoPage_OddTotal_LastPageDangles(t *testing.T) {
	// total=5 (indices 0-4): pairs (0,1),(2,3), then index 4 dangles alone.
	left, right, hasRight := spreadFor(PageDisplayTwoPage, 5, 4)
	if left != 4 || right != 0 || hasRight {
		t.Errorf("spreadFor(TwoPage, 5, 4) = (%d, %d, %v), want (4, 0, false)", left, right, hasRight)
	}
}

func TestSpreadFor_TwoPageCover_PageZeroAlwaysAlone(t *testing.T) {
	left, right, hasRight := spreadFor(PageDisplayTwoPageCover, 24, 0)
	if left != 0 || right != 0 || hasRight {
		t.Errorf("spreadFor(TwoPageCover, 24, 0) = (%d, %d, %v), want (0, 0, false)", left, right, hasRight)
	}
}

// TestSpreadFor_TwoPageCover_24PageExample matches the worked example from
// the design doc: cover mode, 24 total pages -- pairs run 2-3, 4-5 ... 22-23
// (1-based), and page 24 (0-based index 23) dangles alone since 24 is even.
func TestSpreadFor_TwoPageCover_24PageExample(t *testing.T) {
	const total = 24

	// 1-based pages 2-3 -> 0-based indices 1-2.
	left, right, hasRight := spreadFor(PageDisplayTwoPageCover, total, 1)
	if left != 1 || right != 2 || !hasRight {
		t.Errorf("spreadFor(TwoPageCover, 24, 1) = (%d, %d, %v), want (1, 2, true)", left, right, hasRight)
	}
	left, right, hasRight = spreadFor(PageDisplayTwoPageCover, total, 2)
	if left != 1 || right != 2 || !hasRight {
		t.Errorf("spreadFor(TwoPageCover, 24, 2) = (%d, %d, %v), want (1, 2, true)", left, right, hasRight)
	}

	// 1-based pages 22-23 -> 0-based indices 21-22.
	left, right, hasRight = spreadFor(PageDisplayTwoPageCover, total, 21)
	if left != 21 || right != 22 || !hasRight {
		t.Errorf("spreadFor(TwoPageCover, 24, 21) = (%d, %d, %v), want (21, 22, true)", left, right, hasRight)
	}
	left, right, hasRight = spreadFor(PageDisplayTwoPageCover, total, 22)
	if left != 21 || right != 22 || !hasRight {
		t.Errorf("spreadFor(TwoPageCover, 24, 22) = (%d, %d, %v), want (21, 22, true)", left, right, hasRight)
	}

	// 1-based page 24 -> 0-based index 23, dangles alone.
	left, right, hasRight = spreadFor(PageDisplayTwoPageCover, total, 23)
	if left != 23 || right != 0 || hasRight {
		t.Errorf("spreadFor(TwoPageCover, 24, 23) = (%d, %d, %v), want (23, 0, false)", left, right, hasRight)
	}
}

// TestSpreadFor_TwoPageCover_OddTotal_LastSpreadIsFullPair covers the
// counterpart to the 24-page example: an odd total page count means the
// post-cover pages pair up perfectly, so the final spread is a normal pair
// (not a dangling single) -- this is the case the auto-mark-read fallback
// (see view.go's turnToSpread) exists for.
func TestSpreadFor_TwoPageCover_OddTotal_LastSpreadIsFullPair(t *testing.T) {
	const total = 25 // indices 0-24: cover(0), then (1,2)...(23,24).
	left, right, hasRight := spreadFor(PageDisplayTwoPageCover, total, 23)
	if left != 23 || right != 24 || !hasRight {
		t.Errorf("spreadFor(TwoPageCover, 25, 23) = (%d, %d, %v), want (23, 24, true)", left, right, hasRight)
	}
	left, right, hasRight = spreadFor(PageDisplayTwoPageCover, total, 24)
	if left != 23 || right != 24 || !hasRight {
		t.Errorf("spreadFor(TwoPageCover, 25, 24) = (%d, %d, %v), want (23, 24, true)", left, right, hasRight)
	}
}
