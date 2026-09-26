package reader

import "testing"

// g is the page gap; expectations derive from it so retuning
// continuousPageGap doesn't break tests.
const g = continuousPageGap

// testStack: 3 pages, width 100, aspect 0.5 -> height 200 each.
// tops 0, 200+g, 400+2g; total 600+2g; max offset at viewH 300 is 300+2g.
func testStack() *pageStack {
	s := newPageStack(3)
	s.setWidth(100)
	for i := range 3 {
		s.setAspect(i, 0.5)
	}
	return s
}

func TestPageStack_Geometry(t *testing.T) {
	s := testStack()
	want := []float32{0, 200 + g, 400 + 2*g}
	for i, w := range want {
		if s.tops[i] != w {
			t.Errorf("tops[%d] = %v, want %v", i, s.tops[i], w)
		}
	}
	if s.total != 600+2*g {
		t.Errorf("total = %v, want %v", s.total, 600+2*g)
	}
}

func TestPageStack_UnknownAspectsUseLatestFallback(t *testing.T) {
	s := newPageStack(3)
	s.setWidth(100)
	if got := s.height(2); got != 150 {
		t.Errorf("default height = %v, want 150 (2:3 aspect)", got)
	}
	s.setAspect(0, 2)
	if got := s.height(2); got != 50 {
		t.Errorf("height after learning aspect 2 = %v, want 50", got)
	}
}

func TestPageStack_PageAt(t *testing.T) {
	s := testStack()
	cases := []struct {
		y    float32
		want int
	}{{-10, 0}, {0, 0}, {199, 0}, {200, 1}, {200 + g, 1}, {500, 2}, {9999, 2}}
	for _, c := range cases {
		if got := s.pageAt(c.y); got != c.want {
			t.Errorf("pageAt(%v) = %d, want %d", c.y, got, c.want)
		}
	}
}

func TestPageStack_CurrentPage(t *testing.T) {
	s := testStack()
	cases := []struct {
		offset float32
		want   int
	}{{0, 0}, {10, 0}, {100, 0}, {150, 1}, {200 + g, 1}, {250, 1}, {300 + 2*g, 2}}
	for _, c := range cases {
		if got := s.currentPage(c.offset, 300); got != c.want {
			t.Errorf("currentPage(%v) = %d, want %d", c.offset, got, c.want)
		}
	}
}

func TestPageStack_Clamp(t *testing.T) {
	s := testStack()
	if got := s.clamp(-5, 300); got != 0 {
		t.Errorf("clamp(-5) = %v, want 0", got)
	}
	if got := s.clamp(1000, 300); got != 300+2*g {
		t.Errorf("clamp(1000) = %v, want %v", got, 300+2*g)
	}
	if got := s.clamp(10, 1000); got != 0 {
		t.Errorf("clamp with viewport taller than content = %v, want 0", got)
	}
}

func TestPageStack_VisibleRange(t *testing.T) {
	s := testStack()
	if f, l := s.visibleRange(0, 100, 0); f != 0 || l != 0 {
		t.Errorf("visibleRange(0,100,0) = %d,%d want 0,0", f, l)
	}
	if f, l := s.visibleRange(150, 100, 0); f != 0 || l != 1 {
		t.Errorf("visibleRange(150,100,0) = %d,%d want 0,1", f, l)
	}
	if f, l := s.visibleRange(0, 100, 250); f != 0 || l != 1 {
		t.Errorf("visibleRange(0,100,250) = %d,%d want 0,1", f, l)
	}
}

func TestPageStack_NextPrevTop(t *testing.T) {
	s := testStack()
	top1, bottom := 200+g, 300+2*g
	if got, ok := s.nextTop(0, 300); !ok || got != top1 {
		t.Errorf("nextTop(0) = %v,%v want %v,true", got, ok, top1)
	}
	if got, ok := s.nextTop(top1, 300); !ok || got != bottom {
		t.Errorf("nextTop(page 1 top) = %v,%v want %v (clamped),true", got, ok, bottom)
	}
	if _, ok := s.nextTop(bottom, 300); ok {
		t.Error("nextTop at bottom ok = true, want false")
	}
	if got, ok := s.prevTop(250, 300); !ok || got != top1 {
		t.Errorf("prevTop(250) = %v,%v want %v,true", got, ok, top1)
	}
	if got, ok := s.prevTop(top1, 300); !ok || got != 0 {
		t.Errorf("prevTop(page 1 top) = %v,%v want 0,true", got, ok)
	}
	if _, ok := s.prevTop(0, 300); ok {
		t.Error("prevTop at top ok = true, want false")
	}
}

func TestPageStack_AnchorSurvivesHeightChangeAbove(t *testing.T) {
	s := testStack()
	a := s.anchorAt(300 + g) // 100 into page 1
	s.setAspect(0, 0.25)     // page 0: 200 -> 400
	if got := s.offsetFor(a); got != 500+g {
		t.Errorf("offsetFor after page 0 grew = %v, want %v", got, 500+g)
	}
}

func TestContinuousPageWidth(t *testing.T) {
	cases := []struct {
		cw   ContinuousWidth
		want float32
	}{{ContinuousWidthHalf, 1000}, {ContinuousWidthTwoThirds, 1320}, {ContinuousWidthFull, 2000}}
	for _, c := range cases {
		if got := continuousPageWidth(2000, c.cw); got != c.want {
			t.Errorf("continuousPageWidth(2000, %d) = %v, want %v", c.cw, got, c.want)
		}
	}
}
