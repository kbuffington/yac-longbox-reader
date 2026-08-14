package library

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// librarySettingsButtonSize is the settings cog's fixed square footprint.
const librarySettingsButtonSize = 36

// librarySettingsButton is the Library toolbar's settings-cog control.
// Built the same way as internal/reader's settingsButton/backButton and
// for the same reason: widget.Button always paints its own theme-colored
// background chip regardless of surrounding theme overrides, which is
// illegible against a black Library background (light grey chip behind a
// dark icon) once View.blackBackground is on -- see SetDark. Unlike that
// always-black topBar context, this button also needs to look right in
// the ordinary (non-black) case, where lightIconRes -- Fyne's own
// SettingsIcon(), left un-recolored -- keeps auto-tinting correctly for
// whatever light/dark OS theme is active, exactly as the widget.Button
// this replaces already did; only the black-mode case needs an explicit
// literal-color override, via darkIconRes.
type librarySettingsButton struct {
	widget.BaseWidget
	onTapped func()
	dark     bool
	hovered  bool

	bg   *canvas.Rectangle
	icon *canvas.Image

	lightIconRes fyne.Resource
	darkIconRes  fyne.Resource
}

// newLibrarySettingsButton builds a librarySettingsButton wired to
// onTapped, starting in dark's color scheme -- View.newView seeds this
// from blackBackground's initial value; View.SetBlackBackground calls
// SetDark to keep it in sync afterward.
func newLibrarySettingsButton(dark bool, onTapped func()) *librarySettingsButton {
	lightRes := theme.SettingsIcon()
	darkBytes, _ := canvas.RecolorSVG(lightRes.Content(), libraryDarkForegroundColor)
	darkRes := fyne.NewStaticResource("librarySettingsIconDark", darkBytes)

	b := &librarySettingsButton{
		onTapped:     onTapped,
		dark:         dark,
		bg:           canvas.NewRectangle(color.Transparent),
		lightIconRes: lightRes,
		darkIconRes:  darkRes,
	}
	if dark {
		b.icon = canvas.NewImageFromResource(darkRes)
	} else {
		b.icon = canvas.NewImageFromResource(lightRes)
	}
	b.bg.CornerRadius = 6
	b.icon.FillMode = canvas.ImageFillContain
	b.ExtendBaseWidget(b)
	return b
}

// SetDark updates the button's color scheme -- called from
// View.SetBlackBackground, mirroring backButton's SetPageBackgroundWhite.
// A no-op if dark already matches the current state.
func (b *librarySettingsButton) SetDark(dark bool) {
	if dark == b.dark {
		return
	}
	b.dark = dark
	b.Refresh()
}

func (b *librarySettingsButton) Tapped(_ *fyne.PointEvent) {
	if b.onTapped != nil {
		b.onTapped()
	}
}

func (b *librarySettingsButton) MouseIn(_ *desktop.MouseEvent) {
	b.hovered = true
	b.Refresh()
}

func (b *librarySettingsButton) MouseMoved(_ *desktop.MouseEvent) {}

func (b *librarySettingsButton) MouseOut() {
	b.hovered = false
	b.Refresh()
}

func (b *librarySettingsButton) CreateRenderer() fyne.WidgetRenderer {
	return &librarySettingsButtonRenderer{btn: b}
}

type librarySettingsButtonRenderer struct {
	btn *librarySettingsButton
}

func (r *librarySettingsButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.btn.bg, r.btn.icon}
}

func (r *librarySettingsButtonRenderer) MinSize() fyne.Size {
	return fyne.NewSize(librarySettingsButtonSize, librarySettingsButtonSize)
}

func (r *librarySettingsButtonRenderer) Layout(size fyne.Size) {
	b := r.btn
	b.bg.Resize(size)
	b.bg.Move(fyne.NewPos(0, 0))

	const iconInset float32 = 6
	b.icon.Resize(fyne.NewSize(size.Width-iconInset*2, size.Height-iconInset*2))
	b.icon.Move(fyne.NewPos(iconInset, iconInset))
}

func (r *librarySettingsButtonRenderer) Refresh() {
	if r.btn.hovered {
		if r.btn.dark {
			r.btn.bg.StrokeColor = libraryDarkForegroundColor
		} else {
			r.btn.bg.StrokeColor = theme.Color(theme.ColorNameForeground)
		}
		r.btn.bg.StrokeWidth = 1
	} else {
		r.btn.bg.StrokeColor = color.Transparent
		r.btn.bg.StrokeWidth = 0
	}
	// bg needs its own Refresh() call, same as backButton/settingsButton
	// in internal/reader -- the later canvas.Refresh(r.btn) alone doesn't
	// reliably repick up a canvas.Rectangle's changed Stroke* fields.
	r.btn.bg.Refresh()

	if r.btn.dark {
		r.btn.icon.Resource = r.btn.darkIconRes
	} else {
		r.btn.icon.Resource = r.btn.lightIconRes
	}
	r.btn.icon.Refresh()

	r.Layout(r.btn.Size())
	canvas.Refresh(r.btn)
}

func (r *librarySettingsButtonRenderer) Destroy() {}
