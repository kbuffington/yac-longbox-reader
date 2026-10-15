package library

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/apptheme"
)

// tileTitle is a tile's title: word-wrapped, ellipsis-truncated text sized
// and colored by apptheme's tile-title names. A RichText rather than a
// widget.Label, since a Label can't take a custom color name.
type tileTitle struct {
	widget.BaseWidget
	Text string
	rt   *widget.RichText
	seg  *widget.TextSegment
}

func newTileTitle() *tileTitle {
	t := &tileTitle{seg: &widget.TextSegment{Style: widget.RichTextStyle{
		Inline:    true,
		SizeName:  apptheme.SizeNameTileTitle,
		ColorName: apptheme.ColorNameTileTitle,
	}}}
	t.rt = widget.NewRichText(t.seg)
	t.rt.Wrapping = fyne.TextWrapWord
	t.rt.Truncation = fyne.TextTruncateEllipsis
	t.ExtendBaseWidget(t)
	return t
}

func (t *tileTitle) SetText(text string) {
	t.Text = text
	t.seg.Text = text
	t.rt.Refresh()
}

func (t *tileTitle) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(t.rt)
}
