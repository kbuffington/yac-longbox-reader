package settings

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// toggleSwitch is a two-state on/off switch -- Fyne has no built-in
// equivalent (widget.Check only renders as a checkbox). Deliberately
// duplicated from internal/reader's identically-named, unexported widget
// rather than shared across the package boundary -- same precedent as
// main.go's stripKnownExtension. Adapted from
// https://github.com/fyne-io/fyne/issues/4359#issuecomment-2387251176,
// trimmed of that version's data/binding support (this codebase doesn't
// use fyne's data/binding package anywhere else) and its minSize-based
// hover/tap bounds check (unneeded: Fyne only ever calls Tapped/MouseIn
// for a point actually inside this widget's own bounds).
type toggleSwitch struct {
	widget.DisableableWidget
	Toggled   bool
	OnChanged func(bool)

	focused bool
	hovered bool
}

// newToggleSwitch builds a toggleSwitch starting in state toggled.
// changed is called with the new state after every flip, whether from a
// tap, Space while focused, or SetToggled -- may be nil.
func newToggleSwitch(toggled bool, changed func(bool)) *toggleSwitch {
	t := &toggleSwitch{Toggled: toggled, OnChanged: changed}
	t.ExtendBaseWidget(t)
	return t
}

// SetToggled sets the switch's state programmatically. A no-op --
// including no OnChanged call -- if toggled already matches the current
// state.
func (t *toggleSwitch) SetToggled(toggled bool) {
	if toggled == t.Toggled {
		return
	}
	t.Toggled = toggled
	if t.OnChanged != nil {
		t.OnChanged(toggled)
	}
	t.Refresh()
}

func (t *toggleSwitch) Tapped(_ *fyne.PointEvent) {
	if t.Disabled() {
		return
	}
	t.SetToggled(!t.Toggled)
}

func (t *toggleSwitch) TypedRune(r rune) {
	if t.Disabled() {
		return
	}
	if r == ' ' {
		t.SetToggled(!t.Toggled)
	}
}

func (t *toggleSwitch) TypedKey(_ *fyne.KeyEvent) {}

func (t *toggleSwitch) FocusGained() {
	if t.Disabled() {
		return
	}
	t.focused = true
	t.Refresh()
}

func (t *toggleSwitch) FocusLost() {
	t.focused = false
	t.Refresh()
}

func (t *toggleSwitch) MouseIn(_ *desktop.MouseEvent) {
	if t.Disabled() {
		return
	}
	t.hovered = true
	t.Refresh()
}

func (t *toggleSwitch) MouseMoved(_ *desktop.MouseEvent) {}

func (t *toggleSwitch) MouseOut() {
	t.hovered = false
	t.Refresh()
}

func (t *toggleSwitch) CreateRenderer() fyne.WidgetRenderer {
	r := &toggleSwitchRenderer{
		toggle:    t,
		bg:        canvas.NewRectangle(nil),
		indicator: canvas.NewCircle(nil),
	}
	r.applyColors()
	return r
}

type toggleSwitchRenderer struct {
	toggle    *toggleSwitch
	bg        *canvas.Rectangle
	indicator *canvas.Circle
}

func (r *toggleSwitchRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.indicator}
}

func (r *toggleSwitchRenderer) MinSize() fyne.Size {
	th := r.toggle.Theme()
	icon := th.Size(theme.SizeNameInlineIcon)
	pad := th.Size(theme.SizeNameInnerPadding)
	return fyne.NewSize(icon*2+pad, icon+pad/2)
}

func (r *toggleSwitchRenderer) Layout(size fyne.Size) {
	th := r.toggle.Theme()
	icon := th.Size(theme.SizeNameInlineIcon)

	r.bg.Resize(size)
	r.bg.Move(fyne.NewPos(0, 0))
	r.bg.CornerRadius = size.Height / 2

	indicatorSize := fyne.NewSquareSize(icon)
	y := (size.Height - icon) / 2
	x := size.Height / 4 // off position: near the left edge
	if r.toggle.Toggled {
		x = size.Width - icon - size.Height/4 // on position: near the right edge
	}
	r.indicator.Resize(indicatorSize)
	r.indicator.Move(fyne.NewPos(x, y))
}

func (r *toggleSwitchRenderer) Refresh() {
	r.applyColors()
	r.Layout(r.toggle.Size())
	canvas.Refresh(r.toggle)
}

func (r *toggleSwitchRenderer) applyColors() {
	th := r.toggle.Theme()
	v := fyne.CurrentApp().Settings().ThemeVariant()

	if r.toggle.Disabled() {
		r.bg.FillColor = th.Color(theme.ColorNameDisabledButton, v)
		r.bg.StrokeColor = th.Color(theme.ColorNameDisabled, v)
		r.bg.StrokeWidth = th.Size(theme.SizeNameInputBorder)
		r.indicator.FillColor = th.Color(theme.ColorNameDisabled, v)
		return
	}

	if r.toggle.Toggled {
		r.bg.FillColor = th.Color(theme.ColorNamePrimary, v)
	} else {
		r.bg.FillColor = th.Color(theme.ColorNameInputBackground, v)
	}

	switch {
	case r.toggle.focused:
		r.bg.StrokeColor = th.Color(theme.ColorNameFocus, v)
	case r.toggle.hovered:
		r.bg.StrokeColor = th.Color(theme.ColorNameHover, v)
	default:
		r.bg.StrokeColor = th.Color(theme.ColorNameInputBorder, v)
	}
	r.bg.StrokeWidth = th.Size(theme.SizeNameInputBorder)

	r.indicator.FillColor = th.Color(theme.ColorNameForegroundOnPrimary, v)
}

func (r *toggleSwitchRenderer) Destroy() {}
