package reader

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/apptheme"
)

// overlayLabel is white text for the Reader's black/red overlays (bars,
// cover panel, indicators): a RichText colored by apptheme's overlay
// foreground name, laid out exactly like widget.Label (also a RichText).
//
// These used to be widget.Labels under a container.ThemeOverride making
// Foreground white -- but every new override (one per component, per
// comic opened) leaked a parsed font set and its whole subtree; see
// package apptheme.
type overlayLabel struct {
	widget.BaseWidget
	Text string
	rt   *widget.RichText
	seg  *widget.TextSegment
}

func newOverlayLabel(text string) *overlayLabel {
	apptheme.Install()
	l := &overlayLabel{Text: text, seg: &widget.TextSegment{Text: text, Style: widget.RichTextStyle{
		Inline:    true,
		ColorName: apptheme.ColorNameOverlayForeground,
	}}}
	l.rt = widget.NewRichText(l.seg)
	l.ExtendBaseWidget(l)
	return l
}

func (l *overlayLabel) SetText(text string) {
	l.Text = text
	l.seg.Text = text
	l.rt.Refresh()
}

func (l *overlayLabel) SetAlignment(a fyne.TextAlign) {
	l.seg.Style.Alignment = a
	l.rt.Refresh()
}

// SetWrapping sets wrapping without a refresh, for a layout that changes
// it mid-pass and re-measures (see coverPanelLayout).
func (l *overlayLabel) SetWrapping(w fyne.TextWrap) {
	l.rt.Wrapping = w
}

func (l *overlayLabel) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(l.rt)
}

// overlayIcon recolors a theme icon to the overlay foreground (white).
func overlayIcon(res fyne.Resource) fyne.Resource {
	apptheme.Install()
	return theme.NewColoredResource(res, apptheme.ColorNameOverlayForeground)
}
