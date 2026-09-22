package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// mangaButton is topBar's manga-mode toggle: white "Manga" text styled
// like the pages dropdown, filled progressBarRed while active. Hand-rolled
// for the same reason as settingsButton (widget.Button's own chip is
// illegible on topBar's black), and never Focusable, so it can't steal the
// Reader's key handling.
type mangaButton struct {
	widget.BaseWidget
	onTapped func()
	active   bool
	hovered  bool

	bg    *canvas.Rectangle
	label *canvas.Text
}

func newMangaButton(active bool, onTapped func()) *mangaButton {
	b := &mangaButton{
		onTapped: onTapped,
		active:   active,
		bg:       canvas.NewRectangle(color.Black),
		label:    canvas.NewText("Manga", color.White),
	}
	b.bg.CornerRadius = 6
	b.ExtendBaseWidget(b)
	return b
}

// SetActive sets the highlighted state.
func (b *mangaButton) SetActive(active bool) {
	b.active = active
	b.Refresh()
}

func (b *mangaButton) Tapped(_ *fyne.PointEvent) {
	if b.onTapped != nil {
		b.onTapped()
	}
}

func (b *mangaButton) MouseIn(_ *desktop.MouseEvent) {
	b.hovered = true
	b.Refresh()
}

func (b *mangaButton) MouseMoved(_ *desktop.MouseEvent) {}

func (b *mangaButton) MouseOut() {
	b.hovered = false
	b.Refresh()
}

func (b *mangaButton) CreateRenderer() fyne.WidgetRenderer {
	r := &mangaButtonRenderer{b: b}
	r.Refresh()
	return r
}

type mangaButtonRenderer struct{ b *mangaButton }

func (r *mangaButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.b.bg, r.b.label}
}

// MinSize matches dropdown's height so the two sit flush in topBar.
func (r *mangaButtonRenderer) MinSize() fyne.Size {
	icon := r.b.Theme().Size(theme.SizeNameInlineIcon)
	return fyne.NewSize(r.b.label.MinSize().Width+dropdownInset*2, icon+dropdownInset)
}

func (r *mangaButtonRenderer) Layout(size fyne.Size) {
	r.b.bg.Resize(size)
	r.b.bg.Move(fyne.NewPos(0, 0))
	ls := r.b.label.MinSize()
	r.b.label.Resize(ls)
	r.b.label.Move(fyne.NewPos((size.Width-ls.Width)/2, (size.Height-ls.Height)/2))
}

func (r *mangaButtonRenderer) Refresh() {
	b := r.b
	if b.active {
		b.bg.FillColor = progressBarRed
	} else {
		b.bg.FillColor = color.Black
	}
	if b.hovered {
		b.bg.StrokeColor = color.White
		b.bg.StrokeWidth = 1
	} else {
		b.bg.StrokeColor = color.Transparent
		b.bg.StrokeWidth = 0
	}
	b.bg.Refresh() // see settingsButton: canvas.Refresh(b) alone misses Stroke changes
	b.label.Refresh()
	r.Layout(b.Size())
	canvas.Refresh(b)
}

func (r *mangaButtonRenderer) Destroy() {}
