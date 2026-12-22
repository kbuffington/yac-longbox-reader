package library

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// crumbButton is one breadcrumb level: bold text with a hover chip, sized
// like a LowImportance widget.Button. crumbSeparator is the ">" between
// levels, sized like a widget.Label.
//
// Both use explicit colors (see SetDark) rather than outerTheme: they're
// pooled (see View.refreshBreadcrumb), and once a pooled one sits off-screen
// past Fyne's 1-minute renderer expiry, Fyne drops its override scope too,
// so it came back in the ambient theme's dim colors.
type crumbButton struct {
	widget.BaseWidget
	Text     string
	onTapped func()
	dark     bool
	hovered  bool

	bg   *canvas.Rectangle
	text *canvas.Text
}

func newCrumbButton(dark bool, onTapped func()) *crumbButton {
	b := &crumbButton{
		onTapped: onTapped,
		dark:     dark,
		bg:       canvas.NewRectangle(color.Transparent),
		text:     canvas.NewText("", crumbForeground(dark)),
	}
	b.text.TextStyle = fyne.TextStyle{Bold: true}
	b.ExtendBaseWidget(b)
	return b
}

func (b *crumbButton) SetText(text string) {
	b.Text = text
	b.Refresh()
}

// SetDark switches between the black- and white-background colors.
func (b *crumbButton) SetDark(dark bool) {
	if dark == b.dark {
		return
	}
	b.dark = dark
	b.Refresh()
}

func (b *crumbButton) Tapped(_ *fyne.PointEvent) {
	if b.onTapped != nil {
		b.onTapped()
	}
}

func (b *crumbButton) MouseIn(_ *desktop.MouseEvent) {
	b.hovered = true
	b.Refresh()
}

func (b *crumbButton) MouseMoved(_ *desktop.MouseEvent) {}

func (b *crumbButton) MouseOut() {
	b.hovered = false
	b.Refresh()
}

func (b *crumbButton) CreateRenderer() fyne.WidgetRenderer {
	return &crumbButtonRenderer{b: b}
}

type crumbButtonRenderer struct{ b *crumbButton }

func (r *crumbButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.b.bg, r.b.text}
}
func (r *crumbButtonRenderer) Destroy() {}

// MinSize matches widget.Button's: text inset by InnerPadding, plus
// another InnerPadding*2 of button padding.
func (r *crumbButtonRenderer) MinSize() fyne.Size {
	pad := theme.InnerPadding() * 2
	return r.b.text.MinSize().AddWidthHeight(pad*2, pad*2)
}

func (r *crumbButtonRenderer) Layout(size fyne.Size) {
	r.b.bg.Resize(size)
	r.b.bg.Move(fyne.NewPos(0, 0))
	ts := r.b.text.MinSize()
	r.b.text.Resize(ts)
	r.b.text.Move(fyne.NewPos((size.Width-ts.Width)/2, (size.Height-ts.Height)/2))
}

func (r *crumbButtonRenderer) Refresh() {
	r.b.text.Text = r.b.Text
	r.b.text.Color = crumbForeground(r.b.dark)
	r.b.text.TextSize = theme.TextSize()
	r.b.text.Refresh()

	r.b.bg.CornerRadius = theme.Size(theme.SizeNameButtonRadius)
	if r.b.hovered {
		r.b.bg.FillColor = crumbHover(r.b.dark)
	} else {
		r.b.bg.FillColor = color.Transparent
	}
	r.b.bg.Refresh()

	r.Layout(r.b.Size())
	canvas.Refresh(r.b)
}

type crumbSeparator struct {
	widget.BaseWidget
	dark bool
	text *canvas.Text
}

func newCrumbSeparator(dark bool) *crumbSeparator {
	s := &crumbSeparator{dark: dark, text: canvas.NewText(">", crumbForeground(dark))}
	s.ExtendBaseWidget(s)
	return s
}

// SetDark switches between the black- and white-background colors.
func (s *crumbSeparator) SetDark(dark bool) {
	if dark == s.dark {
		return
	}
	s.dark = dark
	s.Refresh()
}

func (s *crumbSeparator) CreateRenderer() fyne.WidgetRenderer {
	return &crumbSeparatorRenderer{s: s}
}

type crumbSeparatorRenderer struct{ s *crumbSeparator }

func (r *crumbSeparatorRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.s.text}
}
func (r *crumbSeparatorRenderer) Destroy() {}

func (r *crumbSeparatorRenderer) MinSize() fyne.Size {
	pad := theme.InnerPadding()
	return r.s.text.MinSize().AddWidthHeight(pad*2, pad*2)
}

func (r *crumbSeparatorRenderer) Layout(size fyne.Size) {
	ts := r.s.text.MinSize()
	r.s.text.Resize(ts)
	r.s.text.Move(fyne.NewPos((size.Width-ts.Width)/2, (size.Height-ts.Height)/2))
}

func (r *crumbSeparatorRenderer) Refresh() {
	r.s.text.Color = crumbForeground(r.s.dark)
	r.s.text.TextSize = theme.TextSize()
	r.s.text.Refresh()
}

// crumbForeground/crumbHover are what outerTheme's baseTheme would resolve
// for ColorNameForeground/ColorNameHover.
func crumbForeground(dark bool) color.Color {
	if dark {
		return libraryDarkForegroundColor
	}
	return theme.DefaultTheme().Color(theme.ColorNameForeground, fyne.CurrentApp().Settings().ThemeVariant())
}

func crumbHover(dark bool) color.Color {
	if dark {
		return libraryDarkHoverColor
	}
	return theme.DefaultTheme().Color(theme.ColorNameHover, fyne.CurrentApp().Settings().ThemeVariant())
}
