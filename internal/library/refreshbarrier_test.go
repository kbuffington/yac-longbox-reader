package library

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

type refreshCounter struct {
	widget.Label
	refreshes int
}

func (c *refreshCounter) Refresh() { c.refreshes++ }

func TestRefreshBarrier_AncestorRefreshDoesNotRefreshContent(t *testing.T) {
	_ = test.NewApp()
	inner := &refreshCounter{}
	inner.ExtendBaseWidget(inner)
	root := container.NewStack(newRefreshBarrier(inner))
	w := test.NewTempWindow(t, root)
	w.Resize(fyne.NewSize(100, 100))
	inner.refreshes = 0

	root.Refresh()

	if inner.refreshes != 0 {
		t.Errorf("content refreshed %d times by an ancestor Refresh, want 0", inner.refreshes)
	}
}
