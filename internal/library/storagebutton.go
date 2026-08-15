package library

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// libraryStorageButtonSize is the storage icon's fixed square footprint,
// matching librarySettingsButton's own size for visual consistency
// between the two icon buttons this view uses.
const libraryStorageButtonSize = 36

// libraryStorageButton is the breadcrumb row's leading library-switcher
// control (theme.StorageIcon()) -- opens a popup menu listing every
// configured library (see View.openLibrarySwitcher). Built the same way
// as librarySettingsButton and for the same reason: widget.Button always
// paints its own theme-colored background chip regardless of surrounding
// theme overrides, illegible against a black Library background once
// View.blackBackground is on -- see SetDark.
type libraryStorageButton struct {
	widget.BaseWidget
	onTapped func()
	dark     bool
	hovered  bool

	bg   *canvas.Rectangle
	icon *canvas.Image

	lightIconRes fyne.Resource
	darkIconRes  fyne.Resource
}

// newLibraryStorageButton builds a libraryStorageButton wired to
// onTapped, starting in dark's color scheme -- View.newView seeds this
// from blackBackground's initial value; View.SetBlackBackground calls
// SetDark to keep it in sync afterward.
func newLibraryStorageButton(dark bool, onTapped func()) *libraryStorageButton {
	lightRes := theme.StorageIcon()
	darkBytes, _ := canvas.RecolorSVG(lightRes.Content(), libraryDarkForegroundColor)
	darkRes := fyne.NewStaticResource("libraryStorageIconDark", darkBytes)

	b := &libraryStorageButton{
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
// View.SetBlackBackground, mirroring librarySettingsButton's SetDark. A
// no-op if dark already matches the current state.
func (b *libraryStorageButton) SetDark(dark bool) {
	if dark == b.dark {
		return
	}
	b.dark = dark
	b.Refresh()
}

func (b *libraryStorageButton) Tapped(_ *fyne.PointEvent) {
	if b.onTapped != nil {
		b.onTapped()
	}
}

func (b *libraryStorageButton) MouseIn(_ *desktop.MouseEvent) {
	b.hovered = true
	b.Refresh()
}

func (b *libraryStorageButton) MouseMoved(_ *desktop.MouseEvent) {}

func (b *libraryStorageButton) MouseOut() {
	b.hovered = false
	b.Refresh()
}

func (b *libraryStorageButton) CreateRenderer() fyne.WidgetRenderer {
	return &libraryStorageButtonRenderer{btn: b}
}

type libraryStorageButtonRenderer struct {
	btn *libraryStorageButton
}

func (r *libraryStorageButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.btn.bg, r.btn.icon}
}

func (r *libraryStorageButtonRenderer) MinSize() fyne.Size {
	return fyne.NewSize(libraryStorageButtonSize, libraryStorageButtonSize)
}

func (r *libraryStorageButtonRenderer) Layout(size fyne.Size) {
	b := r.btn
	b.bg.Resize(size)
	b.bg.Move(fyne.NewPos(0, 0))

	const iconInset float32 = 6
	b.icon.Resize(fyne.NewSize(size.Width-iconInset*2, size.Height-iconInset*2))
	b.icon.Move(fyne.NewPos(iconInset, iconInset))
}

func (r *libraryStorageButtonRenderer) Refresh() {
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

func (r *libraryStorageButtonRenderer) Destroy() {}
