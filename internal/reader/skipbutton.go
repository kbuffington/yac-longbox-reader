package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// skipButtonSize matches settingsButtonSize/backButtonSize so every icon
// button in the Reader reads as the same visual weight.
const skipButtonSize = settingsButtonSize

// skipButtonDisabledTranslucency is how faded a disabled skipButton's
// icon renders -- enough to read clearly as "not currently usable"
// without disappearing into progressBar's red background.
const skipButtonDisabledTranslucency = 0.6

// skipButtonHoverFill is the button's hover feedback: a literal, low-
// alpha white fill behind the icon (rather than settingsButton/
// backButton's border-outline approach) -- the only hover feedback this
// button gives, since a fully static button would otherwise give no
// indication it's interactive.
var skipButtonHoverFill = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x40} // white, 25% alpha

// skipButton is progressBar's skip-to-previous/skip-to-next-comic
// control (see progressbar.go) -- built the same way as settingsButton
// and for the same reason: widget.Button always paints its own theme-
// colored background chip regardless of surrounding theme overrides,
// which is illegible against progressBar's solid red background. Embeds
// widget.DisableableWidget, same as dropdown, so callers use the
// standard Enable()/Disable()/Disabled() rather than a bespoke setter --
// the enabled state is set once at construction and will be updated
// live once next/previous navigation exists (no click behavior is wired
// up yet).
type skipButton struct {
	widget.DisableableWidget
	onTapped func()
	hovered  bool

	bg   *canvas.Rectangle
	icon *canvas.Image
}

// newSkipButton builds a skipButton showing iconRes always white,
// regardless of theme. Starts Disabled() unless enabled.
func newSkipButton(iconRes fyne.Resource, enabled bool, onTapped func()) *skipButton {
	whiteBytes, _ := canvas.RecolorSVG(iconRes.Content(), color.White)
	b := &skipButton{
		onTapped: onTapped,
		bg:       canvas.NewRectangle(color.Transparent),
		icon:     canvas.NewImageFromResource(fyne.NewStaticResource(iconRes.Name()+"White", whiteBytes)),
	}
	b.bg.CornerRadius = 0
	b.icon.FillMode = canvas.ImageFillContain
	b.ExtendBaseWidget(b)
	if !enabled {
		b.Disable()
	}
	return b
}

func (b *skipButton) Tapped(_ *fyne.PointEvent) {
	if b.Disabled() {
		return
	}
	if b.onTapped != nil {
		b.onTapped()
	}
}

func (b *skipButton) MouseIn(_ *desktop.MouseEvent) {
	if b.Disabled() {
		return
	}
	b.hovered = true
	b.Refresh()
}

func (b *skipButton) MouseMoved(_ *desktop.MouseEvent) {}

func (b *skipButton) MouseOut() {
	b.hovered = false
	b.Refresh()
}

func (b *skipButton) CreateRenderer() fyne.WidgetRenderer {
	return &skipButtonRenderer{btn: b}
}

type skipButtonRenderer struct {
	btn *skipButton
}

func (r *skipButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.btn.bg, r.btn.icon}
}

func (r *skipButtonRenderer) MinSize() fyne.Size {
	return fyne.NewSize(skipButtonSize, skipButtonSize)
}

func (r *skipButtonRenderer) Layout(size fyne.Size) {
	b := r.btn
	b.bg.Resize(size)
	b.bg.Move(fyne.NewPos(0, 0))

	const iconInset float32 = 8
	b.icon.Resize(fyne.NewSize(size.Width-iconInset*2, size.Height-iconInset*2))
	b.icon.Move(fyne.NewPos(iconInset, iconInset))
}

func (r *skipButtonRenderer) Refresh() {
	if r.btn.hovered && !r.btn.Disabled() {
		r.btn.bg.FillColor = skipButtonHoverFill
	} else {
		r.btn.bg.FillColor = color.Transparent
	}
	// bg needs its own Refresh() call, same as settingsButton -- the later
	// canvas.Refresh(r.btn) alone doesn't reliably repick up a
	// canvas.Rectangle's changed Fill* fields.
	r.btn.bg.Refresh()

	if r.btn.Disabled() {
		r.btn.icon.Translucency = skipButtonDisabledTranslucency
	} else {
		r.btn.icon.Translucency = 0
	}
	r.btn.icon.Refresh()

	r.Layout(r.btn.Size())
	canvas.Refresh(r.btn)
}

func (r *skipButtonRenderer) Destroy() {}
