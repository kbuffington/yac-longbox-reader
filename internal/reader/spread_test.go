package reader

import (
	"errors"
	"image"
	"testing"

	"longbox-reader/engine/comic"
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

// fetchTracker is a resolveArbitrary/resolveFrom fetchLeft/peekRight
// double: pages maps a page index to the image it should "fetch," and
// calls records every index actually requested, so tests can assert
// exactly which pages a resolution did/didn't touch (e.g. that a wide
// left page skips fetching its would-be right partner entirely). fails
// makes fetch return comic.ErrPageLoadFailed for that page index.
type fetchTracker struct {
	pages map[int]image.Image
	fails map[int]bool
	calls []int
}

func (f *fetchTracker) fetch(i int) (image.Image, error) {
	f.calls = append(f.calls, i)
	if f.fails[i] {
		return nil, comic.ErrPageLoadFailed
	}
	return f.pages[i], nil
}

func wideTestImage() image.Image { return image.NewGray(image.Rect(0, 0, 20, 10)) }
func tallTestImage() image.Image { return image.NewGray(image.Rect(0, 0, 10, 20)) }

func TestResolveArbitrary_NormalPair_NeitherWide(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{0: tallTestImage(), 1: tallTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=0 right=1 hasRight=true showMore=false", res)
	}
}

// TestResolveArbitrary_LeftWide_ShownAloneNoIndicator_RightNeverFetched:
// left is wide -- shown alone, full width, with no indicator (the
// indicator means the *next* page is wide, which page 1 isn't).
func TestResolveArbitrary_LeftWide_ShownAloneNoIndicator_RightNeverFetched(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{0: wideTestImage(), 1: tallTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 0 || res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=0 hasRight=false showMore=false", res)
	}
	for _, c := range f.calls {
		if c == 1 {
			t.Error("page 1 (right) was fetched, want it skipped since left (page 0) is already wide")
		}
	}
}

// TestResolveArbitrary_TargetIsRightAndWide_ShowsTargetDirectly is the
// regression test for the reported bug: opening a comic already on its
// last page (or hitting End), where that page is a wide two-page-width
// scan landing as a pair's right member (23 pages, target=22, pair
// (21,22)), must show target directly -- not page 21 with a "turn the
// page" indicator.
func TestResolveArbitrary_TargetIsRightAndWide_ShowsTargetDirectly(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{21: tallTestImage(), 22: wideTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPageCover, 23, 22, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 22 || res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=22 hasRight=false showMore=false", res)
	}
	for _, c := range f.calls {
		if c == 21 {
			t.Error("page 21 was fetched, want it skipped since target (page 22) is already wide")
		}
	}
}

// TestResolveArbitrary_TargetIsRightNotWideButLeftPartnerWide: target
// itself isn't wide, but its would-be pairing partner (left) is -- can't
// pair backward, so target starts its own spread, pairing forward exactly
// like stepping past the wide page would (resolveFrom(target)).
func TestResolveArbitrary_TargetIsRightNotWideButLeftPartnerWide(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{1: wideTestImage(), 2: tallTestImage(), 3: tallTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPageCover, 23, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 2 || res.right != 3 || !res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=2 right=3 hasRight=true showMore=false", res)
	}
}

// ...and if that forward partner is itself wide, target shows with the
// indicator, again matching resolveFrom(target).
func TestResolveArbitrary_TargetIsRightLeftPartnerWide_NextWide_ShowsIndicator(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{1: wideTestImage(), 2: tallTestImage(), 3: wideTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPageCover, 23, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 2 || res.right != 3 || res.hasRight || !res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=2 right=3 hasRight=false showMore=true", res)
	}
}

// ...and as the book's true last page, target shows alone.
func TestResolveArbitrary_TargetIsRightLeftPartnerWide_LastPage_Alone(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{21: wideTestImage(), 22: tallTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPageCover, 23, 22, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 22 || res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=22 hasRight=false showMore=false", res)
	}
}

// TestResolveArbitrary_TargetIsRightNormalPair_BothShown: neither page
// is wide -- the pair displays normally, target genuinely visible.
func TestResolveArbitrary_TargetIsRightNormalPair_BothShown(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{21: tallTestImage(), 22: tallTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPageCover, 23, 22, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 21 || res.right != 22 || !res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=21 right=22 hasRight=true showMore=false", res)
	}
}

func TestResolveArbitrary_RightWide_ShowsIndicator_RightDeferred(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{0: tallTestImage(), 1: wideTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 0 || res.right != 1 || res.hasRight || !res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=0 right=1 hasRight=false showMore=true", res)
	}
}

func TestResolveArbitrary_SingleDanglingPage_NoRightCandidate(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{4: tallTestImage()}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 5, 4, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v", err)
	}
	if res.left != 4 || res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=4 hasRight=false showMore=false", res)
	}
}

func TestResolveArbitrary_FetchLeftError_Propagates(t *testing.T) {
	wantErr := errors.New("boom")
	failFetch := func(int) (image.Image, error) { return nil, wantErr }
	_, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, failFetch, failFetch)
	if !errors.Is(err, wantErr) {
		t.Errorf("resolveArbitrary() error = %v, want %v", err, wantErr)
	}
}

func TestResolveArbitrary_LeftFails_ContinuesWithRightShown(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{1: tallTestImage()}, fails: map[int]bool{0: true}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v, want nil (load failure must not abort the resolution)", err)
	}
	if !res.leftFailed || res.rightFailed {
		t.Errorf("resolveArbitrary() leftFailed=%v rightFailed=%v, want true, false", res.leftFailed, res.rightFailed)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=0 right=1 hasRight=true showMore=false", res)
	}
	if res.rightImg == nil {
		t.Error("res.rightImg = nil, want the successfully-fetched right page")
	}
}

func TestResolveArbitrary_RightFails_ContinuesWithLeftShown(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{0: tallTestImage()}, fails: map[int]bool{1: true}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v, want nil", err)
	}
	if res.leftFailed || !res.rightFailed {
		t.Errorf("resolveArbitrary() leftFailed=%v rightFailed=%v, want false, true", res.leftFailed, res.rightFailed)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight || res.showMore {
		t.Errorf("resolveArbitrary() = %+v, want left=0 right=1 hasRight=true showMore=false (a failed decode is never treated as wide)", res)
	}
	if res.leftImg == nil {
		t.Error("res.leftImg = nil, want the successfully-fetched left page")
	}
}

func TestResolveArbitrary_BothFail_ResolutionStillCompletes(t *testing.T) {
	f := &fetchTracker{fails: map[int]bool{0: true, 1: true}}
	res, err := resolveArbitrary(PageDisplayTwoPage, 4, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v, want nil", err)
	}
	if !res.leftFailed || !res.rightFailed {
		t.Errorf("resolveArbitrary() leftFailed=%v rightFailed=%v, want true, true", res.leftFailed, res.rightFailed)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight {
		t.Errorf("resolveArbitrary() = %+v, want left=0 right=1 hasRight=true", res)
	}
}

// TestResolveArbitrary_TargetNotLeft_FetchLeftTargetFails: in this
// branch, target becomes rightImg, so its failure surfaces as
// rightFailed, not leftFailed.
func TestResolveArbitrary_TargetNotLeft_FetchLeftTargetFails(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{21: tallTestImage()}, fails: map[int]bool{22: true}}
	res, err := resolveArbitrary(PageDisplayTwoPageCover, 23, 22, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v, want nil", err)
	}
	if res.leftFailed || !res.rightFailed {
		t.Errorf("resolveArbitrary() leftFailed=%v rightFailed=%v, want false, true", res.leftFailed, res.rightFailed)
	}
	if res.left != 21 || res.right != 22 || !res.hasRight {
		t.Errorf("resolveArbitrary() = %+v, want left=21 right=22 hasRight=true", res)
	}
}

// TestResolveArbitrary_TargetNotLeft_PeekRightLeftFails: the mirror
// image -- left becomes leftImg here, so its failure is leftFailed.
func TestResolveArbitrary_TargetNotLeft_PeekRightLeftFails(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{22: tallTestImage()}, fails: map[int]bool{21: true}}
	res, err := resolveArbitrary(PageDisplayTwoPageCover, 23, 22, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary() error = %v, want nil", err)
	}
	if !res.leftFailed || res.rightFailed {
		t.Errorf("resolveArbitrary() leftFailed=%v rightFailed=%v, want true, false", res.leftFailed, res.rightFailed)
	}
	if res.left != 21 || res.right != 22 || !res.hasRight {
		t.Errorf("resolveArbitrary() = %+v, want left=21 right=22 hasRight=true", res)
	}
}

func TestResolveFrom_AnchorFails_ContinuesWithRightShown(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{3: tallTestImage()}, fails: map[int]bool{2: true}}
	res, err := resolveFrom(PageDisplayTwoPage, 6, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v, want nil", err)
	}
	if !res.leftFailed || res.rightFailed {
		t.Errorf("resolveFrom() leftFailed=%v rightFailed=%v, want true, false", res.leftFailed, res.rightFailed)
	}
	if res.left != 2 || res.right != 3 || !res.hasRight {
		t.Errorf("resolveFrom() = %+v, want left=2 right=3 hasRight=true", res)
	}
}

func TestResolveFrom_RightFails_ContinuesWithLeftShown(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{2: tallTestImage()}, fails: map[int]bool{3: true}}
	res, err := resolveFrom(PageDisplayTwoPage, 6, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v, want nil", err)
	}
	if res.leftFailed || !res.rightFailed {
		t.Errorf("resolveFrom() leftFailed=%v rightFailed=%v, want false, true", res.leftFailed, res.rightFailed)
	}
	if res.left != 2 || res.right != 3 || !res.hasRight {
		t.Errorf("resolveFrom() = %+v, want left=2 right=3 hasRight=true", res)
	}
}

func TestResolveFrom_TreatsAnchorAsFreshLeft_NoParityMath(t *testing.T) {
	// anchor=3 would naively pair with 2 under spreadFor's index-parity
	// math (floor(3/2)*2=2) -- resolveFrom must NOT do that; it treats 3
	// as a fresh left boundary and pairs it with 4 instead.
	f := &fetchTracker{pages: map[int]image.Image{3: tallTestImage(), 4: tallTestImage()}}
	res, err := resolveFrom(PageDisplayTwoPage, 6, 3, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v", err)
	}
	if res.left != 3 || res.right != 4 || !res.hasRight {
		t.Errorf("resolveFrom() = %+v, want left=3 right=4 hasRight=true", res)
	}
}

// TestResolveFrom_TwoPageCoverMode_AnchorZero_AlwaysAlone is the
// regression test for a real bug: navigating backward all the way to
// the book's start (prevPageAuto popping the anchor stack back down to
// anchor=0) calls resolveFrom directly, bypassing resolveArbitrary's own
// spreadFor pre-check -- which is where PageDisplayTwoPageCover's "page
// 0 is always the cover, shown alone" rule actually lives. Without this
// mode-awareness, resolveFrom paired page 0 with page 1 whenever
// backward navigation landed there, showing "1-2" instead of "1" alone.
// Page 1 must never even be fetched/peeked, matching spreadFor's own
// unconditional (0, 0, false) for index 0 in this mode.
func TestResolveFrom_TwoPageCoverMode_AnchorZero_AlwaysAlone(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{0: tallTestImage(), 1: tallTestImage()}}
	res, err := resolveFrom(PageDisplayTwoPageCover, 6, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v", err)
	}
	if res.left != 0 || res.hasRight || res.showMore {
		t.Errorf("resolveFrom() = %+v, want left=0 hasRight=false showMore=false (the cover, alone)", res)
	}
	for _, c := range f.calls {
		if c == 1 {
			t.Error("page 1 was fetched/peeked, want it never even considered -- page 0 is unconditionally alone in cover mode")
		}
	}
}

// TestResolveFrom_TwoPageMode_AnchorZero_PairsNormally confirms the new
// mode-awareness is narrowly scoped to PageDisplayTwoPageCover's
// specific rule -- plain PageDisplayTwoPage has no such restriction, so
// anchor=0 pairs with page 1 exactly as before.
func TestResolveFrom_TwoPageMode_AnchorZero_PairsNormally(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{0: tallTestImage(), 1: tallTestImage()}}
	res, err := resolveFrom(PageDisplayTwoPage, 6, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v", err)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight {
		t.Errorf("resolveFrom() = %+v, want left=0 right=1 hasRight=true", res)
	}
}

func TestResolveFrom_AnchorPlusOneOutOfBounds_DanglesAlone(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{5: tallTestImage()}}
	res, err := resolveFrom(PageDisplayTwoPage, 6, 5, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v", err)
	}
	if res.left != 5 || res.hasRight || res.showMore {
		t.Errorf("resolveFrom() = %+v, want left=5 hasRight=false showMore=false", res)
	}
}

func TestResolveFrom_AnchorWide_ShownAlone_RightNeverFetched(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{2: wideTestImage(), 3: tallTestImage()}}
	res, err := resolveFrom(PageDisplayTwoPage, 6, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom() error = %v", err)
	}
	if res.left != 2 || res.hasRight || res.showMore {
		t.Errorf("resolveFrom() = %+v, want left=2 hasRight=false showMore=false", res)
	}
	for _, c := range f.calls {
		if c == 3 {
			t.Error("page 3 (right) was fetched, want it skipped since anchor (page 2) is already wide")
		}
	}
}

// TestResolveArbitraryThenResolveFrom_WorkedExample reproduces the
// design doc's full worked example end-to-end (0-based, PageDisplayTwoPage,
// page index 3 wide, total 6): 0-1 normal pair; next lands on 2
// (left-alone+indicator, page 3 deferred); next lands on 3 (the
// double-page, alone); next lands on 4-5 (normal pair, pairing resumed
// fresh, NOT re-paired with page 3 -- the exact bug caught in spec
// review round 1).
func TestResolveArbitraryThenResolveFrom_WorkedExample(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{
		0: tallTestImage(), 1: tallTestImage(),
		2: tallTestImage(), 3: wideTestImage(),
		4: tallTestImage(), 5: tallTestImage(),
	}}
	const total = 6

	res, err := resolveArbitrary(PageDisplayTwoPage, total, 0, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveArbitrary(0) error = %v", err)
	}
	if res.left != 0 || res.right != 1 || !res.hasRight {
		t.Fatalf("resolveArbitrary(0) = %+v, want left=0 right=1 hasRight=true", res)
	}

	res, err = resolveFrom(PageDisplayTwoPage, total, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(2) error = %v", err)
	}
	if res.left != 2 || res.right != 3 || res.hasRight || !res.showMore {
		t.Fatalf("resolveFrom(2) = %+v, want left=2 right=3 hasRight=false showMore=true", res)
	}

	res, err = resolveFrom(PageDisplayTwoPage, total, 3, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(3) error = %v", err)
	}
	if res.left != 3 || res.hasRight || res.showMore {
		t.Fatalf("resolveFrom(3) = %+v, want left=3 hasRight=false showMore=false", res)
	}

	res, err = resolveFrom(PageDisplayTwoPage, total, 4, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(4) error = %v", err)
	}
	if res.left != 4 || res.right != 5 || !res.hasRight {
		t.Fatalf("resolveFrom(4) = %+v, want left=4 right=5 hasRight=true", res)
	}
}

// TestResolveFrom_ConsecutiveWidePages_EachShownAloneInTurn covers two
// adjacent double-page spreads (e.g. a multi-page foldout): stepping
// from the first wide page must land on the second one next, each shown
// alone on its own screen, with no attempt to pair them together (a wide
// left page is always shown alone regardless of what its neighbor is --
// resolveFrom/resolveArbitrary never even check a wide left's right
// candidate).
func TestResolveFrom_ConsecutiveWidePages_EachShownAloneInTurn(t *testing.T) {
	f := &fetchTracker{pages: map[int]image.Image{
		2: wideTestImage(), 3: wideTestImage(), 4: tallTestImage(),
	}}
	const total = 5

	res, err := resolveFrom(PageDisplayTwoPage, total, 2, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(2) error = %v", err)
	}
	if res.left != 2 || res.hasRight || res.showMore {
		t.Fatalf("resolveFrom(2) = %+v, want left=2 hasRight=false showMore=false (wide, shown alone)", res)
	}

	res, err = resolveFrom(PageDisplayTwoPage, total, 3, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(3) error = %v", err)
	}
	if res.left != 3 || res.hasRight || res.showMore {
		t.Fatalf("resolveFrom(3) = %+v, want left=3 hasRight=false showMore=false (also wide, also shown alone)", res)
	}

	res, err = resolveFrom(PageDisplayTwoPage, total, 4, f.fetch, f.fetch)
	if err != nil {
		t.Fatalf("resolveFrom(4) error = %v", err)
	}
	if res.left != 4 || res.hasRight || res.showMore {
		t.Fatalf("resolveFrom(4) = %+v, want left=4 hasRight=false showMore=false (dangling last page, not wide)", res)
	}
}

// TestDesiredCurrentPage_TargetEqualsLeft_OrdinaryForwardStep covers the
// common case (forward navigation always derives a target that equals
// the newly-resolved spread's own left): no correction needed, matching
// today's existing "persist left" behavior exactly.
func TestDesiredCurrentPage_TargetEqualsLeft_OrdinaryForwardStep(t *testing.T) {
	got := desiredCurrentPage(20, 20, 21, true, 24)
	if got != 20 {
		t.Errorf("desiredCurrentPage(target=20, left=20, right=21, hasRight=true, total=24) = %d, want 20", got)
	}
}

// TestDesiredCurrentPage_TargetEqualsRight_SeekSticks is the bug this
// function fixes: seeking directly to a pair's odd/right member (e.g.
// clicking the progress bar for page 5, 1-based, in two-page-cover mode
// -- 0-based target=4, pair (3,4)) must keep that page as current, not
// silently fall back to the pair's left member.
func TestDesiredCurrentPage_TargetEqualsRight_SeekSticks(t *testing.T) {
	got := desiredCurrentPage(4, 3, 4, true, 24)
	if got != 4 {
		t.Errorf("desiredCurrentPage(target=4, left=3, right=4, hasRight=true, total=24) = %d, want 4 (the seek target)", got)
	}
}

// TestDesiredCurrentPage_FinalPair_OverridesLeftTarget covers the other
// stated requirement: arriving at the spread containing the book's true
// last page via ordinary forward navigation (target==left, e.g. 21 for
// a 23-page book's final pair (21,22)) must still show the true last
// page (22) as current, not 21 -- this is also the moment the comic
// gets marked read, so both progress bars must reflect "fully read".
func TestDesiredCurrentPage_FinalPair_OverridesLeftTarget(t *testing.T) {
	got := desiredCurrentPage(21, 21, 22, true, 23)
	if got != 22 {
		t.Errorf("desiredCurrentPage(target=21, left=21, right=22, hasRight=true, total=23) = %d, want 22 (the true last page overrides target)", got)
	}
}

// TestDesiredCurrentPage_FinalPair_TargetAlreadyRight confirms the
// override and the seek-sticks rule agree when a seek already landed
// exactly on the last page (e.g. the End key, which targets total-1
// directly).
func TestDesiredCurrentPage_FinalPair_TargetAlreadyRight(t *testing.T) {
	got := desiredCurrentPage(22, 21, 22, true, 23)
	if got != 22 {
		t.Errorf("desiredCurrentPage(target=22, left=21, right=22, hasRight=true, total=23) = %d, want 22", got)
	}
}

// TestDesiredCurrentPage_DanglingSingle_NoOverride covers a dangling
// last page shown alone (hasRight=false, target==left): must return left
// unchanged.
func TestDesiredCurrentPage_DanglingSingle_NoOverride(t *testing.T) {
	got := desiredCurrentPage(23, 23, 0, false, 24)
	if got != 23 {
		t.Errorf("desiredCurrentPage(target=23, left=23, right=0, hasRight=false, total=24) = %d, want 23", got)
	}
}

// TestDesiredCurrentPage_DeferredWideTarget_SyncsToWhatsActuallyShown is
// the regression test for a reported bug: hitting End on a 23-page book
// whose last page (0-based 22) is a wide two-page-width scan. Under
// two-page-cover mode, target=22's naive pair is (21,22); page 22 being
// wide defers it (hasRight=false), so only page 21 actually displays --
// but the old code returned target (22) anyway, making the progress
// ring/page indicator show 23 while the screen showed 22.
func TestDesiredCurrentPage_DeferredWideTarget_SyncsToWhatsActuallyShown(t *testing.T) {
	got := desiredCurrentPage(22, 21, 22, false, 23)
	if got != 21 {
		t.Errorf("desiredCurrentPage(target=22, left=21, right=22, hasRight=false, total=23) = %d, want 21 (what's actually on screen)", got)
	}
}
