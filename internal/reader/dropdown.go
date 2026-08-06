package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// dropdownInset is the padding between the dropdown button/option-row
// text and their own edges -- matches the literal 8px inset
// backButton/settingsButton already use for their icon insets.
const dropdownInset float32 = 8

// dropdownSelectedFill/dropdownHoverFill are the open list's row
// highlight fills -- both a literal, low-alpha white, since the list
// always sits on the literal-black content box built in openPopup
// (never routed through theme colors). dropdownHoverFill is
// deliberately stronger than dropdownSelectedFill: when a row is both
// the persistently selected option and the one currently under the
// mouse/keyboard highlight (true at open time, since the keyboard
// highlight starts on the selected option), hover wins rather than the
// two fills stacking into an ambiguous double-strength look.
var (
	dropdownSelectedFill = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x26}
	dropdownHoverFill    = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x40}
)

// dropdown is a hand-rolled replacement for widget.Select -- see
// docs/superpowers/specs/2026-08-06-reader-dropdown-widget-design.md.
// Selecting an option updates Selected and calls OnChanged with the new
// index; OnChanged fires only when the selection actually changes.
//
// Keyboard-focus invariant: this widget is only ever focused while its
// option list is open (see openPopup/closeAndUnfocus/FocusLost below) --
// Fyne routes all typed-key events exclusively to whichever widget holds
// focus, with no fallthrough to the reader's own global shortcuts
// (arrow-key page turns, F, Escape), so staying focused any longer than
// that would silently break them.
type dropdown struct {
	widget.DisableableWidget
	Options   []string
	Selected  int
	OnChanged func(index int)

	bg        color.Color
	showCaret bool
	minWidth  float32

	hovered     bool
	focused     bool
	open        bool
	highlighted int // keyboard-navigated index while open; not committed to Selected until Enter

	btnBg *canvas.Rectangle
	label *canvas.Text
	caret *canvas.Image

	caretClosedRes fyne.Resource
	caretOpenRes   fyne.Resource

	popUp *widget.PopUp
	rows  []*dropdownRow
}

// newDropdown builds a dropdown showing options, starting on selected (a
// 0-based index into options). bg is the button/list's background
// color; text and the caret are always literal white regardless of bg,
// which is correct for topBar's black background -- the only caller
// today. onChanged may be nil.
func newDropdown(options []string, selected int, bg color.Color, showCaret bool, onChanged func(index int)) *dropdown {
	d := &dropdown{
		Options:   options,
		Selected:  selected,
		OnChanged: onChanged,
		bg:        bg,
		showCaret: showCaret,
		minWidth:  dropdownWidestOptionWidth(options),
	}
	d.caretClosedRes, d.caretOpenRes = dropdownCaretIcons()
	d.btnBg = canvas.NewRectangle(bg)
	d.label = canvas.NewText(options[selected], color.White)
	if showCaret {
		d.caret = canvas.NewImageFromResource(d.caretClosedRes)
		d.caret.FillMode = canvas.ImageFillContain
	}
	d.ExtendBaseWidget(d)
	return d
}

func dropdownWidestOptionWidth(options []string) float32 {
	var maxW float32
	for _, opt := range options {
		if w := canvas.NewText(opt, color.White).MinSize().Width; w > maxW {
			maxW = w
		}
	}
	return maxW
}

// dropdownCaretIcons recolors Fyne's built-in drop-down/drop-up glyphs
// into literal white -- not run through Fyne's theme-coloring machinery,
// same reasoning as backButton's backArrowIcons(). RecolorSVG returns
// the original (theme-tinted, not literal) content unchanged on error --
// per its own doc comment -- so there's nothing useful to do with a
// non-nil error here beyond that already-safe fallback.
func dropdownCaretIcons() (closed, open fyne.Resource) {
	closedBytes, _ := canvas.RecolorSVG(theme.MenuDropDownIcon().Content(), color.White)
	openBytes, _ := canvas.RecolorSVG(theme.MenuDropUpIcon().Content(), color.White)
	return fyne.NewStaticResource("dropdownCaretClosedWhite", closedBytes),
		fyne.NewStaticResource("dropdownCaretOpenWhite", openBytes)
}

func (d *dropdown) Tapped(_ *fyne.PointEvent) {
	if d.Disabled() {
		return
	}
	if d.open {
		d.closeAndUnfocus()
		d.Refresh()
		return
	}
	d.openPopup()
}

func (d *dropdown) MouseIn(_ *desktop.MouseEvent) {
	d.hovered = true
	d.Refresh()
}

func (d *dropdown) MouseMoved(_ *desktop.MouseEvent) {}

func (d *dropdown) MouseOut() {
	d.hovered = false
	d.Refresh()
}

func (d *dropdown) FocusGained() {
	if d.Disabled() {
		return
	}
	d.focused = true
	d.Refresh()
}

// FocusLost only ever does passive cleanup (hide the popup, clear open
// state) -- it must NEVER call Canvas.Focus/Unfocus itself. See this
// file's package-level doc / the plan task header for why: Fyne's
// FocusManager.focus doesn't clear its own "currently focused" pointer
// until after FocusLost() returns, so a Canvas.Unfocus() call from
// inside FocusLost recurses back into FocusLost on this same
// still-registered widget and stack-overflows. Fyne has already cleared
// focus for us by the time FocusLost runs, from whatever triggered it
// (an outside tap, clicking the page area, Tab to another widget) --
// there's nothing left for this method to unfocus.
func (d *dropdown) FocusLost() {
	d.focused = false
	if d.open {
		d.hidePopup()
	}
	d.Refresh()
}

func (d *dropdown) TypedRune(_ rune) {}

func (d *dropdown) TypedKey(e *fyne.KeyEvent) {
	if d.Disabled() {
		return
	}
	if !d.open {
		switch e.Name {
		case fyne.KeySpace, fyne.KeyReturn, fyne.KeyEnter, fyne.KeyDown:
			d.openPopup()
		}
		return
	}
	switch e.Name {
	case fyne.KeyDown:
		d.setHighlighted(d.highlighted + 1)
	case fyne.KeyUp:
		d.setHighlighted(d.highlighted - 1)
	case fyne.KeySpace, fyne.KeyReturn, fyne.KeyEnter:
		d.commit(d.highlighted)
	case fyne.KeyEscape:
		d.closeAndUnfocus()
		d.Refresh()
	}
}

// openPopup requests keyboard focus (Fyne widgets must do this
// themselves on tap/open -- confirmed by reading widget.Select.Tapped,
// which calls the same Canvas.Focus), builds one dropdownRow per option,
// and shows them in a black/white-bordered box directly below the
// button.
func (d *dropdown) openPopup() {
	c := fyne.CurrentApp().Driver().CanvasForObject(d)
	if c == nil {
		return
	}
	c.Focus(d)

	d.highlighted = d.Selected
	d.rows = make([]*dropdownRow, len(d.Options))
	rowObjs := make([]fyne.CanvasObject, len(d.Options))
	for i, opt := range d.Options {
		row := newDropdownRow(opt, i, i == d.Selected, d.commit)
		row.SetKeyHighlighted(i == d.highlighted)
		d.rows[i] = row
		rowObjs[i] = row
	}

	border := canvas.NewRectangle(color.Black)
	border.StrokeColor = color.White
	border.StrokeWidth = 1
	content := container.NewStack(border, container.NewVBox(rowObjs...))

	d.popUp = widget.NewPopUp(content, c)
	d.popUp.ShowAtRelativePosition(fyne.NewPos(0, d.Size().Height), d)

	d.open = true
	d.Refresh()
}

func (d *dropdown) setHighlighted(i int) {
	if i < 0 {
		i = 0
	} else if i >= len(d.Options) {
		i = len(d.Options) - 1
	}
	if i == d.highlighted {
		return
	}
	if d.highlighted < len(d.rows) {
		d.rows[d.highlighted].SetKeyHighlighted(false)
	}
	d.highlighted = i
	if d.highlighted < len(d.rows) {
		d.rows[d.highlighted].SetKeyHighlighted(true)
	}
}

// commit applies index as the new Selected -- firing OnChanged only if
// it actually changed -- and closes the popup. Used by both a
// dropdownRow's own Tapped (mouse) and TypedKey's Enter/Space-while-open
// (keyboard); safe to call even if FocusLost's cleanup already hid the
// popup first -- hidePopup/closeAndUnfocus are idempotent, so both paths
// converge on the same end state regardless of which ran first.
func (d *dropdown) commit(index int) {
	changed := index != d.Selected
	d.Selected = index
	d.closeAndUnfocus()
	if changed && d.OnChanged != nil {
		d.OnChanged(index)
	}
	d.Refresh()
}

// closeAndUnfocus hides the popup and releases keyboard focus -- every
// close path this widget itself initiates (re-tapping the button while
// open, Escape, a row's Tapped via commit) goes through this. Never call
// from FocusLost -- see FocusLost's own doc comment.
func (d *dropdown) closeAndUnfocus() {
	d.hidePopup()
	if c := fyne.CurrentApp().Driver().CanvasForObject(d); c != nil {
		c.Unfocus()
	}
}

// hidePopup is the passive half of closing: hides the popup and resets
// open/rows state without touching canvas focus at all. The only piece
// FocusLost is allowed to call.
func (d *dropdown) hidePopup() {
	if d.popUp != nil {
		d.popUp.Hide()
		d.popUp = nil
	}
	d.rows = nil
	d.open = false
}

func (d *dropdown) CreateRenderer() fyne.WidgetRenderer {
	r := &dropdownRenderer{d: d}
	r.Refresh()
	return r
}

type dropdownRenderer struct {
	d *dropdown
}

func (r *dropdownRenderer) Objects() []fyne.CanvasObject {
	objs := []fyne.CanvasObject{r.d.btnBg, r.d.label}
	if r.d.showCaret {
		objs = append(objs, r.d.caret)
	}
	return objs
}

func (r *dropdownRenderer) MinSize() fyne.Size {
	th := r.d.Theme()
	icon := th.Size(theme.SizeNameInlineIcon)
	width := r.d.minWidth + dropdownInset*2
	if r.d.showCaret {
		width += icon + dropdownInset
	}
	return fyne.NewSize(width, icon+dropdownInset)
}

func (r *dropdownRenderer) Layout(size fyne.Size) {
	th := r.d.Theme()
	icon := th.Size(theme.SizeNameInlineIcon)

	r.d.btnBg.Resize(size)
	r.d.btnBg.Move(fyne.NewPos(0, 0))

	labelWidth := size.Width - dropdownInset*2
	if r.d.showCaret {
		labelWidth -= icon + dropdownInset
	}
	labelHeight := r.d.label.MinSize().Height
	r.d.label.Move(fyne.NewPos(dropdownInset, (size.Height-labelHeight)/2))
	r.d.label.Resize(fyne.NewSize(labelWidth, labelHeight))

	if r.d.showCaret {
		r.d.caret.Resize(fyne.NewSquareSize(icon))
		r.d.caret.Move(fyne.NewPos(size.Width-dropdownInset-icon, (size.Height-icon)/2))
	}
}

func (r *dropdownRenderer) Refresh() {
	d := r.d
	d.label.Text = d.Options[d.Selected]

	if d.hovered || d.open {
		d.btnBg.StrokeColor = color.White
		d.btnBg.StrokeWidth = 1
	} else {
		d.btnBg.StrokeColor = color.Transparent
		d.btnBg.StrokeWidth = 0
	}
	d.btnBg.FillColor = d.bg
	d.btnBg.Refresh()
	d.label.Refresh()

	if d.showCaret {
		if d.open {
			d.caret.Resource = d.caretOpenRes
		} else {
			d.caret.Resource = d.caretClosedRes
		}
		d.caret.Refresh()
	}

	r.Layout(d.Size())
	canvas.Refresh(d)
}

func (r *dropdownRenderer) Destroy() {}

// dropdownRow is one option in dropdown's open list -- its own small
// hand-rolled widget so it gets independent Tapped/hover handling
// without pulling in Fyne's themed widget.Button/widget.List.
type dropdownRow struct {
	widget.BaseWidget
	text           string
	index          int
	selected       bool
	mouseHovered   bool
	keyHighlighted bool
	onTapped       func(index int)

	bg    *canvas.Rectangle
	label *canvas.Text
}

func newDropdownRow(text string, index int, selected bool, onTapped func(index int)) *dropdownRow {
	r := &dropdownRow{
		text:     text,
		index:    index,
		selected: selected,
		onTapped: onTapped,
		bg:       canvas.NewRectangle(color.Transparent),
		label:    canvas.NewText(text, color.White),
	}
	r.ExtendBaseWidget(r)
	return r
}

func (r *dropdownRow) Tapped(_ *fyne.PointEvent) {
	if r.onTapped != nil {
		r.onTapped(r.index)
	}
}

func (r *dropdownRow) MouseIn(_ *desktop.MouseEvent) {
	r.mouseHovered = true
	r.Refresh()
}

func (r *dropdownRow) MouseMoved(_ *desktop.MouseEvent) {}

func (r *dropdownRow) MouseOut() {
	r.mouseHovered = false
	r.Refresh()
}

// SetKeyHighlighted marks whether dropdown's own keyboard Up/Down
// navigation currently points at this row -- independent of
// mouseHovered, so moving the mouse off a row the keyboard has
// highlighted doesn't clear the keyboard's own highlight.
func (r *dropdownRow) SetKeyHighlighted(h bool) {
	if h == r.keyHighlighted {
		return
	}
	r.keyHighlighted = h
	r.Refresh()
}

func (r *dropdownRow) CreateRenderer() fyne.WidgetRenderer {
	rr := &dropdownRowRenderer{row: r}
	rr.Refresh()
	return rr
}

type dropdownRowRenderer struct {
	row *dropdownRow
}

func (rr *dropdownRowRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{rr.row.bg, rr.row.label}
}

func (rr *dropdownRowRenderer) MinSize() fyne.Size {
	lbl := rr.row.label.MinSize()
	return fyne.NewSize(lbl.Width+dropdownInset*2, lbl.Height+dropdownInset)
}

func (rr *dropdownRowRenderer) Layout(size fyne.Size) {
	rr.row.bg.Resize(size)
	rr.row.bg.Move(fyne.NewPos(0, 0))
	lblHeight := rr.row.label.MinSize().Height
	rr.row.label.Move(fyne.NewPos(dropdownInset, (size.Height-lblHeight)/2))
	rr.row.label.Resize(fyne.NewSize(size.Width-dropdownInset*2, lblHeight))
}

func (rr *dropdownRowRenderer) Refresh() {
	row := rr.row
	switch {
	case row.mouseHovered || row.keyHighlighted:
		row.bg.FillColor = dropdownHoverFill
	case row.selected:
		row.bg.FillColor = dropdownSelectedFill
	default:
		row.bg.FillColor = color.Transparent
	}
	row.bg.Refresh()
	row.label.Refresh()
	rr.Layout(row.Size())
	canvas.Refresh(row)
}

func (rr *dropdownRowRenderer) Destroy() {}
