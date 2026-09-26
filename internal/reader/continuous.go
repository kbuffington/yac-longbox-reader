package reader

import (
	"image"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// continuousSlot displays one page in continuousArea. Slots are pooled:
// only pages within a window of the viewport hold one.
type continuousSlot struct {
	img     *canvas.Image
	errCard *pageLoadError
}

// continuousArea is continuous-scrolling mode's page renderer (pageArea's
// counterpart): pages stacked vertically per pageStack, scrolled by a
// float offset. It's virtualized -- only pages within one window height
// of the viewport hold a slot and pixels; entering pages are requested
// via onFetch and delivered back through SetPageImage. Tap zones, wheel,
// hover, and the dismiss overlay mirror pageArea.
type continuousArea struct {
	widget.BaseWidget
	bg, dismissOverlay *canvas.Rectangle
	pages              *fyne.Container

	stack *pageStack
	// offset is the current scroll position; target is where an in-flight
	// animation is headed (== offset when idle), so repeated input
	// accumulates from the target.
	offset, target float32
	anim           *fyne.Animation
	slots          map[int]*continuousSlot
	free           []*continuousSlot
	// gen tags fetches so results from before an Open/Reload/Release are
	// dropped.
	gen int
	// pendingPage is Open's page, applied on the first non-zero Resize;
	// -1 once applied.
	pendingPage int
	// pinnedPage is the last jumped-to page (Open/JumpToPage): reported as
	// current until the user scrolls, even if clamping left the viewport
	// on a later page -- a resume near the end mustn't mark read. -1 none.
	pinnedPage int
	reported   int
	// width is the page width setting (share of viewport width).
	width ContinuousWidth

	onZoneTapped    func(zone tapZone)
	onScrolled      func(deltaY float32)
	onMouseActivity func()
	onFetch         func(gen, page int)
	onCurrentPage   func(page int)
}

func newContinuousArea(bgColor color.Color, onZoneTapped func(zone tapZone)) *continuousArea {
	c := &continuousArea{
		bg:             canvas.NewRectangle(bgColor),
		dismissOverlay: canvas.NewRectangle(pageAreaDismissOverlayColor),
		pages:          container.NewWithoutLayout(),
		slots:          map[int]*continuousSlot{},
		pendingPage:    -1,
		pinnedPage:     -1,
		reported:       -1,
		onZoneTapped:   onZoneTapped,
	}
	c.dismissOverlay.Hide()
	c.ExtendBaseWidget(c)
	return c
}

func (c *continuousArea) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(c.bg, c.pages, c.dismissOverlay))
}

// Open shows a comic of total pages with page's top at the viewport top.
func (c *continuousArea) Open(total, page int) {
	c.Release()
	c.stack = newPageStack(total)
	size := c.Size()
	c.stack.setWidth(continuousPageWidth(size.Width, c.width))
	c.reported = -1
	c.pendingPage = page
	c.pinnedPage = page
	c.offset, c.target = 0, 0
	c.reanchor(func() {})
}

// Release drops every page image and stops scrolling -- leaving
// continuous mode or closing the comic.
func (c *continuousArea) Release() {
	c.stopAnimation()
	c.releaseAll()
	c.gen++
	c.stack = nil
}

// Reload refetches every page in the window (e.g. border detection
// changed) without moving.
func (c *continuousArea) Reload() {
	c.releaseAll()
	c.gen++
	c.layoutPages()
}

// CurrentPage returns the page layoutPages last reported as current (see
// pageStack.currentPage), or Open's page before the first layout.
func (c *continuousArea) CurrentPage() int {
	if c.pendingPage >= 0 {
		return c.pendingPage
	}
	return max(c.reported, 0)
}

// ScrollBy animates the scroll target by dy. Returns false (no-op) when
// already at that edge.
func (c *continuousArea) ScrollBy(dy float32) bool {
	if c.stack == nil {
		return false
	}
	t := c.stack.clamp(c.target+dy, c.Size().Height)
	if t == c.target {
		return c.unpin()
	}
	c.pinnedPage = -1
	c.animateTo(t)
	return true
}

// unpin drops pinnedPage, reporting whether that changed the current
// page -- input at an edge first settles a clamped jump's pin (e.g. Down
// after resuming near the end reaches the last page) before counting as
// "at the edge".
func (c *continuousArea) unpin() bool {
	if c.pinnedPage < 0 {
		return false
	}
	before := c.reported
	c.pinnedPage = -1
	c.layoutPages()
	return c.reported != before
}

// NextPage/PrevPage animate to the next/previous page's top. Return
// false when there's nowhere further to go.
func (c *continuousArea) NextPage() bool {
	if c.stack == nil {
		return false
	}
	t, ok := c.stack.nextTop(c.target, c.Size().Height)
	if !ok {
		return c.unpin()
	}
	c.pinnedPage = -1
	c.animateTo(t)
	return true
}

func (c *continuousArea) PrevPage() bool {
	if c.stack == nil {
		return false
	}
	t, ok := c.stack.prevTop(c.target, c.Size().Height)
	if !ok {
		return c.unpin()
	}
	c.pinnedPage = -1
	c.animateTo(t)
	return true
}

// JumpToPage moves page i's top to the viewport top instantly.
func (c *continuousArea) JumpToPage(i int) {
	if c.stack == nil || i < 0 || i >= len(c.stack.tops) {
		return
	}
	c.stopAnimation()
	c.pinnedPage = i
	if c.Size().Height <= 0 {
		c.pendingPage = i
		return
	}
	c.setOffset(c.stack.tops[i])
}

// SetPageImage delivers onFetch's result for page. Stale gens and pages
// that have since left the window are ignored. A newly learned aspect
// ratio reflows the stack without moving visible content.
func (c *continuousArea) SetPageImage(gen, page int, img image.Image, failed bool) {
	if gen != c.gen || c.slots[page] == nil {
		return
	}
	if img == nil {
		failed = true
	}
	if !failed {
		if b := img.Bounds(); b.Dx() > 0 && b.Dy() > 0 {
			c.reanchor(func() { c.stack.setAspect(page, float32(b.Dx())/float32(b.Dy())) })
		}
	}
	s := c.slots[page]
	if s == nil {
		return
	}
	if failed {
		s.img.Image = nil
		s.img.Hide()
		s.errCard.Show()
	} else {
		s.img.Image = img
		s.img.Show()
		s.errCard.Hide()
		s.img.Refresh()
	}
	c.layoutPages()
}

func (c *continuousArea) SetBackgroundColor(col color.Color) {
	c.bg.FillColor = col
	c.bg.Refresh()
}

func (c *continuousArea) SetOverlayVisible(visible bool) {
	setVisible(c.dismissOverlay, visible)
}

// SetWidth changes the page width setting, keeping the same content at
// the top.
func (c *continuousArea) SetWidth(cw ContinuousWidth) {
	c.width = cw
	if c.stack == nil {
		return
	}
	c.reanchor(func() { c.stack.setWidth(continuousPageWidth(c.Size().Width, cw)) })
}

// Resize reflows for the new width, keeping the same content at the top.
func (c *continuousArea) Resize(size fyne.Size) {
	changed := size != c.Size()
	c.BaseWidget.Resize(size)
	if !changed || c.stack == nil {
		return
	}
	c.reanchor(func() { c.stack.setWidth(continuousPageWidth(size.Width, c.width)) })
}

func (c *continuousArea) Tapped(e *fyne.PointEvent) {
	if c.onZoneTapped != nil {
		c.onZoneTapped(zoneAt(e.Position.X, c.Size().Width))
	}
}

func (c *continuousArea) Scrolled(e *fyne.ScrollEvent) {
	if c.onScrolled != nil {
		c.onScrolled(e.Scrolled.DY)
	}
}

func (c *continuousArea) MouseIn(*desktop.MouseEvent) {
	if c.onMouseActivity != nil {
		c.onMouseActivity()
	}
}

func (c *continuousArea) MouseMoved(*desktop.MouseEvent) {
	if c.onMouseActivity != nil {
		c.onMouseActivity()
	}
}

func (c *continuousArea) MouseOut() {}

// reanchor applies a geometry change without moving visible content: the
// page at the viewport top (and at an in-flight animation's target)
// keeps its fractional position. Before the first sizing it instead
// places Open/JumpToPage's pending page at the top.
func (c *continuousArea) reanchor(mutate func()) {
	animating := c.anim != nil
	a, ta := c.stack.anchorAt(c.offset), c.stack.anchorAt(c.target)
	if c.pendingPage >= 0 {
		a = stackAnchor{page: c.pendingPage}
	}
	mutate()
	c.stopAnimation()
	if c.Size().Height <= 0 {
		return
	}
	c.pendingPage = -1
	c.setOffset(c.stack.offsetFor(a))
	if animating {
		c.animateTo(c.stack.offsetFor(ta))
	}
}

func (c *continuousArea) setOffset(y float32) {
	y = c.stack.clamp(y, c.Size().Height)
	c.offset, c.target = y, y
	c.layoutPages()
}

// animateTo eases offset to target over continuousScrollDuration,
// replacing any animation in flight.
func (c *continuousArea) animateTo(target float32) {
	target = c.stack.clamp(target, c.Size().Height)
	c.stopAnimation()
	c.target = target
	from := c.offset
	var anim *fyne.Animation
	anim = fyne.NewAnimation(continuousScrollDuration, func(t float32) {
		if c.anim != anim {
			return
		}
		c.offset = from + (target-from)*t
		if t >= 1 {
			c.offset = target
			c.anim = nil
		}
		c.layoutPages()
	})
	anim.Curve = fyne.AnimationEaseOut
	c.anim = anim
	anim.Start()
}

func (c *continuousArea) stopAnimation() {
	if c.anim != nil {
		c.anim.Stop()
		c.anim = nil
	}
}

// layoutPages syncs slots to the window around the viewport, positions
// them, and reports a current-page change.
func (c *continuousArea) layoutPages() {
	size := c.Size()
	if c.stack == nil || size.Height <= 0 || len(c.stack.tops) == 0 {
		return
	}
	first, last := c.stack.visibleRange(c.offset, size.Height, size.Height)
	for p, s := range c.slots {
		if p < first || p > last {
			c.releaseSlot(p, s)
		}
	}
	var entering []int
	x := (size.Width - c.stack.width) / 2
	for p := first; p <= last; p++ {
		s := c.slots[p]
		if s == nil {
			s = c.acquireSlot(p)
			entering = append(entering, p)
		}
		pos := fyne.NewPos(x, c.stack.tops[p]-c.offset)
		sz := fyne.NewSize(c.stack.width, c.stack.height(p))
		s.img.Move(pos)
		s.img.Resize(sz)
		if s.errCard.Visible() {
			centerIn(s.errCard, pos, sz, s.errCard.MinSize())
		}
	}
	// Refresh only bg: marks the canvas dirty so moved slots repaint.
	// Refreshing a canvas.Image frees its texture (common.Canvas.
	// FreeDirtyTextures), forcing a re-upload every frame.
	c.bg.Refresh()

	p := c.pinnedPage
	if p < 0 {
		p = c.stack.currentPage(c.offset, size.Height)
	}
	if p != c.reported {
		c.reported = p
		if c.onCurrentPage != nil {
			c.onCurrentPage(p)
		}
	}
	// Fetch last: onFetch may deliver synchronously (tests), re-entering
	// layoutPages.
	gen := c.gen
	for _, p := range entering {
		if c.onFetch != nil && gen == c.gen && c.slots[p] != nil {
			c.onFetch(gen, p)
		}
	}
}

func (c *continuousArea) acquireSlot(p int) *continuousSlot {
	var s *continuousSlot
	if n := len(c.free); n > 0 {
		s, c.free = c.free[n-1], c.free[:n-1]
	} else {
		s = &continuousSlot{img: newReaderPageImage(), errCard: newPageLoadError()}
		s.img.Hide()
		c.pages.Add(s.img)
		c.pages.Add(s.errCard)
	}
	c.slots[p] = s
	return s
}

func (c *continuousArea) releaseSlot(p int, s *continuousSlot) {
	delete(c.slots, p)
	s.img.Image = nil
	s.img.Hide()
	s.img.Refresh() // frees the page's texture
	s.errCard.Hide()
	c.free = append(c.free, s)
}

func (c *continuousArea) releaseAll() {
	for p, s := range c.slots {
		c.releaseSlot(p, s)
	}
}
