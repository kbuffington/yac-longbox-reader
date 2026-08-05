package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// settingsButtonSize is the settings cog's fixed square footprint,
// matching backButtonSize so the two icon buttons flanking topBar's
// title read as the same visual weight.
const settingsButtonSize = backButtonSize

// settingsButton is topBar's settings-cog control, opening the Reading
// Settings dialog (see readingsettings.go). Built the same way as
// backButton and for the same reason: widget.Button always paints its
// own theme-colored background chip regardless of surrounding theme
// overrides, which was illegible against topBar's solid black background
// (light grey chip behind a white icon). Unlike backButton, this button
// only ever appears while topBar's own black background is already
// showing behind it, so it needs no background fill of its own -- just a
// literal white icon (Fyne's built-in Settings glyph, recolored via
// canvas.RecolorSVG for the same reason backButton's icon is) and a
// hover border for feedback, since a fully transparent button would
// otherwise give no indication it's interactive.
type settingsButton struct {
	widget.BaseWidget
	onTapped func()
	hovered  bool

	bg   *canvas.Rectangle
	icon *canvas.Image
}

// newSettingsButton builds a settingsButton wired to onTapped.
func newSettingsButton(onTapped func()) *settingsButton {
	b := &settingsButton{
		onTapped: onTapped,
		bg:       canvas.NewRectangle(color.Transparent),
		icon:     canvas.NewImageFromResource(settingsIconWhite()),
	}
	b.bg.CornerRadius = 6
	b.icon.FillMode = canvas.ImageFillContain
	b.ExtendBaseWidget(b)
	return b
}

// settingsIconWhite recolors Fyne's built-in Settings glyph into a
// literal white resource -- not run through Fyne's normal theme-coloring
// machinery, which resolves colors from the global app theme rather than
// this button's local (always-black) surroundings. RecolorSVG returns
// the original (theme-tinted, not literal) content unchanged on error --
// per its own doc comment -- so there's nothing useful to do with a
// non-nil error here beyond that already-safe fallback.
func settingsIconWhite() fyne.Resource {
	whiteBytes, _ := canvas.RecolorSVG(theme.SettingsIcon().Content(), color.White)
	return fyne.NewStaticResource("settingsIconWhite", whiteBytes)
}

func (b *settingsButton) Tapped(_ *fyne.PointEvent) {
	if b.onTapped != nil {
		b.onTapped()
	}
}

func (b *settingsButton) MouseIn(_ *desktop.MouseEvent) {
	b.hovered = true
	b.Refresh()
}

func (b *settingsButton) MouseMoved(_ *desktop.MouseEvent) {}

func (b *settingsButton) MouseOut() {
	b.hovered = false
	b.Refresh()
}

func (b *settingsButton) CreateRenderer() fyne.WidgetRenderer {
	return &settingsButtonRenderer{btn: b}
}

type settingsButtonRenderer struct {
	btn *settingsButton
}

func (r *settingsButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.btn.bg, r.btn.icon}
}

func (r *settingsButtonRenderer) MinSize() fyne.Size {
	return fyne.NewSize(settingsButtonSize, settingsButtonSize)
}

func (r *settingsButtonRenderer) Layout(size fyne.Size) {
	b := r.btn
	b.bg.Resize(size)
	b.bg.Move(fyne.NewPos(0, 0))

	const iconInset float32 = 8
	b.icon.Resize(fyne.NewSize(size.Width-iconInset*2, size.Height-iconInset*2))
	b.icon.Move(fyne.NewPos(iconInset, iconInset))
}

func (r *settingsButtonRenderer) Refresh() {
	if r.btn.hovered {
		r.btn.bg.StrokeColor = color.White
		r.btn.bg.StrokeWidth = 1
	} else {
		r.btn.bg.StrokeColor = color.Transparent
		r.btn.bg.StrokeWidth = 0
	}
	// bg needs its own Refresh() call, same as backButton -- the later
	// canvas.Refresh(r.btn) alone doesn't reliably repick up a
	// canvas.Rectangle's changed Stroke* fields.
	r.btn.bg.Refresh()

	r.Layout(r.btn.Size())
	canvas.Refresh(r.btn)
}

func (r *settingsButtonRenderer) Destroy() {}
