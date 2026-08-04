package library

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// tile is one grid cell: an image (folder icon or cover) plus a label
// underneath, responding to primary taps (open) and secondary taps
// (context menu). image/label are named fields set directly rather than
// reached into via a generic content container's Objects slice, since
// container layouts don't guarantee a stable Objects ordering to index
// into blindly.
type tile struct {
	widget.BaseWidget
	image             *canvas.Image
	label             *widget.Label
	onTapped          func()
	onTappedSecondary func(*fyne.PointEvent)
}

func newTile() *tile {
	img := canvas.NewImageFromResource(theme.FolderIcon())
	img.FillMode = canvas.ImageFillContain
	t := &tile{image: img, label: widget.NewLabel("")}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tile) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewBorder(nil, t.label, nil, nil, t.image))
}

func (t *tile) Tapped(*fyne.PointEvent) {
	if t.onTapped != nil {
		t.onTapped()
	}
}

func (t *tile) TappedSecondary(e *fyne.PointEvent) {
	if t.onTappedSecondary != nil {
		t.onTappedSecondary(e)
	}
}
