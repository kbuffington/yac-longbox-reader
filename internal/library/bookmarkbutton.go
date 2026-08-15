package library

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// bookmarkButtonSize matches librarySettingsButton/libraryStorageButton's
// own size for visual consistency between this app's icon buttons.
const bookmarkButtonSize = 36

// bookmarkIconSVG is a standard Material Design "bookmark" ribbon glyph
// (24x24 viewBox) -- Fyne's built-in icon set has no bookmark/star/flag
// icon (checked directly against theme/icons.go), so this app draws its
// own rather than repurposing an unrelated one. %s is the fill color.
const bookmarkIconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="%s" d="M17 3H7c-1.1 0-2 .9-2 2v16l7-3 7 3V5c0-1.1-.9-2-2-2z"/></svg>`

// bookmarkButtonUnbookmarkedLightColor/bookmarkButtonUnbookmarkedDarkColor
// are the icon's "not bookmarked" fill -- unlike librarySettingsButton/
// libraryStorageButton, this icon has no Fyne theme.XIcon() to delegate
// auto-tinting to (there isn't one), so both states are fixed literal
// colors rather than one theme-adaptive and one hardcoded. Chosen to read
// clearly against this app's own two background modes; not an attempt at
// full arbitrary-OS-theme adaptiveness the way the settings/storage icons
// get for free.
var (
	bookmarkButtonUnbookmarkedLightColor = color.NRGBA{R: 0x5f, G: 0x5f, B: 0x5f, A: 0xff}
	bookmarkButtonUnbookmarkedDarkColor  = libraryDarkForegroundColor
)

// bookmarkButtonColor is the "bookmarked" fill -- the same fixed red used
// throughout this app for reading-progress/selection accents
// (internal/library/tile.go's progressBarFillColor,
// internal/settings/libraryrow.go's libraryRowActiveColor), reused
// deliberately so a filled bookmark reads as the same family of "marked/
// active" signal, not a coincidence. Duplicated here rather than
// exported across the package boundary tile.go's own copy already
// established the precedent for.
var bookmarkButtonColor = color.NRGBA{R: 0xbe, G: 0x0e, B: 0x14, A: 0xff}

// bookmarkButton is the toolbar's bookmark-toggle control, shown only
// while browsing inside a folder (not a library's root -- see
// View.refreshBookmarkButton). A custom widget for the same reason as
// librarySettingsButton/libraryStorageButton: widget.Button always paints
// its own theme-colored background chip regardless of surrounding theme
// overrides.
type bookmarkButton struct {
	widget.BaseWidget
	onTapped   func()
	dark       bool
	bookmarked bool
	hovered    bool

	bg   *canvas.Rectangle
	icon *canvas.Image

	lightIconRes      fyne.Resource
	darkIconRes       fyne.Resource
	bookmarkedIconRes fyne.Resource
}

// newBookmarkButton builds a bookmarkButton wired to onTapped, starting
// in dark's color scheme and unbookmarked -- View.newView seeds dark
// from blackBackground's initial value (SetDark keeps it in sync
// afterward); View.refreshBookmarkButton seeds/updates bookmarked.
func newBookmarkButton(dark bool, onTapped func()) *bookmarkButton {
	lightRes := fyne.NewStaticResource("bookmarkIconLight", []byte(fmt.Sprintf(bookmarkIconSVG, hexColor(bookmarkButtonUnbookmarkedLightColor))))
	darkRes := fyne.NewStaticResource("bookmarkIconDark", []byte(fmt.Sprintf(bookmarkIconSVG, hexColor(bookmarkButtonUnbookmarkedDarkColor))))
	bookmarkedRes := fyne.NewStaticResource("bookmarkIconBookmarked", []byte(fmt.Sprintf(bookmarkIconSVG, hexColor(bookmarkButtonColor))))

	b := &bookmarkButton{
		onTapped:          onTapped,
		dark:              dark,
		bg:                canvas.NewRectangle(color.Transparent),
		lightIconRes:      lightRes,
		darkIconRes:       darkRes,
		bookmarkedIconRes: bookmarkedRes,
	}
	b.icon = canvas.NewImageFromResource(b.currentIconRes())
	b.bg.CornerRadius = 6
	b.icon.FillMode = canvas.ImageFillContain
	b.ExtendBaseWidget(b)
	return b
}

// hexColor formats c as a "#rrggbb" string for embedding directly into
// bookmarkIconSVG -- alpha is ignored (every color this widget uses is
// fully opaque).
func hexColor(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

func (b *bookmarkButton) currentIconRes() fyne.Resource {
	if b.bookmarked {
		return b.bookmarkedIconRes
	}
	if b.dark {
		return b.darkIconRes
	}
	return b.lightIconRes
}

// SetDark updates the button's non-bookmarked color scheme -- called
// from View.SetBlackBackground, mirroring librarySettingsButton/
// libraryStorageButton's own SetDark. A no-op if dark already matches
// the current state.
func (b *bookmarkButton) SetDark(dark bool) {
	if dark == b.dark {
		return
	}
	b.dark = dark
	b.Refresh()
}

// SetBookmarked updates whether the icon shows filled (red) or its
// ordinary dark/light color -- called from View.refreshBookmarkButton. A
// no-op if bookmarked already matches the current state.
func (b *bookmarkButton) SetBookmarked(bookmarked bool) {
	if bookmarked == b.bookmarked {
		return
	}
	b.bookmarked = bookmarked
	b.Refresh()
}

func (b *bookmarkButton) Tapped(_ *fyne.PointEvent) {
	if b.onTapped != nil {
		b.onTapped()
	}
}

func (b *bookmarkButton) MouseIn(_ *desktop.MouseEvent) {
	b.hovered = true
	b.Refresh()
}

func (b *bookmarkButton) MouseMoved(_ *desktop.MouseEvent) {}

func (b *bookmarkButton) MouseOut() {
	b.hovered = false
	b.Refresh()
}

func (b *bookmarkButton) CreateRenderer() fyne.WidgetRenderer {
	return &bookmarkButtonRenderer{btn: b}
}

type bookmarkButtonRenderer struct {
	btn *bookmarkButton
}

func (r *bookmarkButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.btn.bg, r.btn.icon}
}

func (r *bookmarkButtonRenderer) MinSize() fyne.Size {
	return fyne.NewSize(bookmarkButtonSize, bookmarkButtonSize)
}

func (r *bookmarkButtonRenderer) Layout(size fyne.Size) {
	b := r.btn
	b.bg.Resize(size)
	b.bg.Move(fyne.NewPos(0, 0))

	const iconInset float32 = 6
	b.icon.Resize(fyne.NewSize(size.Width-iconInset*2, size.Height-iconInset*2))
	b.icon.Move(fyne.NewPos(iconInset, iconInset))
}

func (r *bookmarkButtonRenderer) Refresh() {
	if r.btn.hovered {
		if r.btn.dark {
			r.btn.bg.StrokeColor = libraryDarkForegroundColor
		} else {
			r.btn.bg.StrokeColor = bookmarkButtonUnbookmarkedLightColor
		}
		r.btn.bg.StrokeWidth = 1
	} else {
		r.btn.bg.StrokeColor = color.Transparent
		r.btn.bg.StrokeWidth = 0
	}
	r.btn.bg.Refresh()

	r.btn.icon.Resource = r.btn.currentIconRes()
	r.btn.icon.Refresh()

	r.Layout(r.btn.Size())
	canvas.Refresh(r.btn)
}

func (r *bookmarkButtonRenderer) Destroy() {}
