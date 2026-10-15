package library

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"
)

// refreshBarrier wraps content so a Refresh cascading down from an
// ancestor only redraws it, rather than calling content.Refresh().
//
// Wraps outerTheme: fyne.Container.Refresh refreshes every child, and
// window.SetContent refreshes the whole new content tree -- so every
// return from the Reader called outerTheme.Refresh(), and every
// ThemeOverride.Refresh registers a new theme scope with its own
// never-freed parsed font set (~3MB per comic opened). Code that means to
// refresh outerTheme (SetBlackBackground, refreshBreadcrumb) calls it
// directly.
type refreshBarrier struct {
	widget.BaseWidget
	content fyne.CanvasObject
}

func newRefreshBarrier(content fyne.CanvasObject) *refreshBarrier {
	b := &refreshBarrier{content: content}
	b.ExtendBaseWidget(b)
	return b
}

func (b *refreshBarrier) CreateRenderer() fyne.WidgetRenderer {
	return &refreshBarrierRenderer{b: b}
}

type refreshBarrierRenderer struct{ b *refreshBarrier }

func (r *refreshBarrierRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.b.content}
}
func (r *refreshBarrierRenderer) Destroy()           {}
func (r *refreshBarrierRenderer) MinSize() fyne.Size { return r.b.content.MinSize() }

func (r *refreshBarrierRenderer) Layout(size fyne.Size) {
	r.b.content.Move(fyne.NewPos(0, 0))
	r.b.content.Resize(size)
}

// Refresh redraws without refreshing content -- see refreshBarrier.
func (r *refreshBarrierRenderer) Refresh() { canvas.Refresh(r.b.content) }
