package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// backButtonSize is the always-visible back button's fixed square
// footprint -- also used by topBar to reserve matching space in its own
// layout so its title label never renders underneath the button (see
// topbar.go).
const backButtonSize = 40

// backButton is the Reader's always-visible back-navigation control.
// Unlike topBar/progressBar it never hides along with the show/hide
// interaction (see View.showBars/hideBars) -- it lives in its own
// overlay layer, always on top, so there's always a way back to the
// Library view. Its background is a raw canvas.Rectangle rather than
// widget.Button: Button always paints its own theme-colored background
// chip regardless of surrounding theme overrides (that chip is what made
// the old back button hard to read -- light grey behind a white icon),
// which this widget avoids entirely by drawing exactly the color it
// needs and nothing else. The icon itself is Fyne's built-in
// NavigateBack glyph (theme.NavigateBackIcon()), pre-recolored into
// literal white/black variants via canvas.RecolorSVG -- not run through
// Fyne's normal theme-coloring machinery, which resolves colors from the
// global app theme rather than any local override and so can't produce
// the specific literal colors this widget needs (see colors).
//
// Its color scheme adapts to whatever it's currently sitting on top of:
// while topBar's black bar is showing, the button matches it (black
// background, white icon) via SetBarVisible; once the bar hides,
// the button instead blends into the page area's current letterbox
// color (white or black, see SetPageBackgroundWhite) with an opposite-
// color icon for contrast. A hover border shows in both schemes -- it's
// the button's only hover feedback (there's no separate fill tint), so
// a fill that happens to match its surroundings would otherwise look
// completely inert on mouse-over.
type backButton struct {
	widget.BaseWidget
	onBack func()

	barVisible bool
	pageWhite  bool
	hovered    bool

	bg   *canvas.Rectangle
	icon *canvas.Image

	whiteIconRes fyne.Resource
	blackIconRes fyne.Resource
}

// newBackButton builds a backButton starting in the "bar visible" color
// scheme (black background, white icon) as its own hardcoded default --
// View.newView immediately corrects this to the page-blended scheme via
// SetBarVisible(false) as part of establishing the reader's initial
// hidden-menus state (see hideBars), since topBar/progressBar now both
// start hidden, not visible, when a Reader view opens. pageWhite seeds
// the color scheme used whenever the bars are hidden.
func newBackButton(pageWhite bool, onBack func()) *backButton {
	whiteRes, blackRes := backArrowIcons()
	b := &backButton{
		onBack:       onBack,
		barVisible:   true,
		pageWhite:    pageWhite,
		bg:           canvas.NewRectangle(color.Black),
		icon:         canvas.NewImageFromResource(whiteRes),
		whiteIconRes: whiteRes,
		blackIconRes: blackRes,
	}
	b.bg.CornerRadius = 6
	b.icon.FillMode = canvas.ImageFillContain
	b.ExtendBaseWidget(b)
	return b
}

// backArrowIcons recolors Fyne's built-in NavigateBack glyph into
// explicit white and black variants. RecolorSVG returns the original
// (theme-tinted, not literal) content unchanged on error -- per its own
// doc comment -- so there's nothing useful to do with a non-nil error
// here beyond that already-safe fallback.
func backArrowIcons() (white, black fyne.Resource) {
	src := theme.NavigateBackIcon().Content()
	whiteBytes, _ := canvas.RecolorSVG(src, color.White)
	blackBytes, _ := canvas.RecolorSVG(src, color.Black)
	return fyne.NewStaticResource("navigateBackWhite", whiteBytes), fyne.NewStaticResource("navigateBackBlack", blackBytes)
}

// SetBarVisible updates the button's color scheme for whether topBar's
// black bar is currently showing -- called from View.showBars/hideBars
// (hideBars covers every hide path, including the still-present but
// currently-paused auto-hide timer), so it always tracks topBar's own
// visibility.
func (b *backButton) SetBarVisible(visible bool) {
	if visible == b.barVisible {
		return
	}
	b.barVisible = visible
	b.Refresh()
}

// SetPageBackgroundWhite mirrors the Reading Settings "Background
// color" toggle (see View.setBackgroundBlack). Only affects the
// button's own color scheme once the bars are hidden.
func (b *backButton) SetPageBackgroundWhite(white bool) {
	if white == b.pageWhite {
		return
	}
	b.pageWhite = white
	b.Refresh()
}

// colors computes the button's current (background, icon, showBorder)
// triple from its barVisible/pageWhite/hovered state. icon is always
// literally color.White or color.Black, matching whiteIconRes/
// blackIconRes. showBorder tracks hovered in both color schemes -- it's
// the only hover feedback this button gives (no separate fill tint), so
// it has to appear regardless of whether the bar is currently shown.
func (b *backButton) colors() (bg, icon color.Color, showBorder bool) {
	if b.barVisible {
		return color.Black, color.White, b.hovered
	}
	pageBg := backgroundColor(b.pageWhite)
	iconColor := backgroundColor(!b.pageWhite)
	return pageBg, iconColor, b.hovered
}

func (b *backButton) Tapped(_ *fyne.PointEvent) {
	if b.onBack != nil {
		b.onBack()
	}
}

func (b *backButton) MouseIn(_ *desktop.MouseEvent) {
	b.hovered = true
	b.Refresh()
}

func (b *backButton) MouseMoved(_ *desktop.MouseEvent) {}

func (b *backButton) MouseOut() {
	b.hovered = false
	b.Refresh()
}

func (b *backButton) CreateRenderer() fyne.WidgetRenderer {
	return &backButtonRenderer{btn: b}
}

type backButtonRenderer struct {
	btn *backButton
}

func (r *backButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.btn.bg, r.btn.icon}
}

func (r *backButtonRenderer) MinSize() fyne.Size {
	return fyne.NewSize(backButtonSize, backButtonSize)
}

func (r *backButtonRenderer) Layout(size fyne.Size) {
	b := r.btn
	b.bg.Resize(size)
	b.bg.Move(fyne.NewPos(0, 0))

	const iconInset float32 = 8
	b.icon.Resize(fyne.NewSize(size.Width-iconInset*2, size.Height-iconInset*2))
	b.icon.Move(fyne.NewPos(iconInset, iconInset))
}

func (r *backButtonRenderer) Refresh() {
	bg, iconColor, showBorder := r.btn.colors()
	r.btn.bg.FillColor = bg
	if showBorder {
		r.btn.bg.StrokeColor = iconColor
		r.btn.bg.StrokeWidth = 1
	} else {
		r.btn.bg.StrokeColor = color.Transparent
		r.btn.bg.StrokeWidth = 0
	}
	// bg needs its own Refresh() call, same as pageArea.SetBackgroundColor
	// -- the later canvas.Refresh(r.btn) alone doesn't reliably repick up
	// a canvas.Rectangle's changed Stroke*/Fill* fields.
	r.btn.bg.Refresh()

	if iconColor == color.White {
		r.btn.icon.Resource = r.btn.whiteIconRes
	} else {
		r.btn.icon.Resource = r.btn.blackIconRes
	}
	r.btn.icon.Refresh()

	r.Layout(r.btn.Size())
	canvas.Refresh(r.btn)
}

func (r *backButtonRenderer) Destroy() {}
