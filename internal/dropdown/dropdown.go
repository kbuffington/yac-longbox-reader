// Package dropdown is a hand-rolled replacement for widget.Select, shared by
// the Reader's page-display selector and the Library's filter.
package dropdown

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Inset is the padding between the dropdown button/option-row
// text and their own edges -- matches the literal 8px inset
// backButton/settingsButton already use for their icon insets.
const Inset float32 = 8

// Palette is a dropdown's literal colors (never routed through theme
// colors): FG for text, caret, and borders; BG for the button; PopupBG for
// the open list. Row highlight fills are FG at low alpha -- hover
// deliberately stronger than selected, so a row that's both (true at open
// time, since the keyboard highlight starts on the selected option) shows
// hover rather than an ambiguous double-strength fill.
type Palette struct {
	FG, BG, PopupBG color.Color
}

// Dark is white on black -- the Reader's top bar.
var Dark = Palette{FG: color.White, BG: color.Black, PopupBG: color.Black}

func (p Palette) fill(alpha uint8) color.Color {
	r, g, b, _ := p.FG.RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: alpha}
}

func (p Palette) selectedFill() color.Color { return p.fill(0x26) }
func (p Palette) hoverFill() color.Color    { return p.fill(0x40) }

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
type Dropdown struct {
	widget.DisableableWidget
	Options   []string
	Selected  int
	OnChanged func(index int)

	palette   Palette
	showCaret bool
	minWidth  float32

	hovered     bool
	focused     bool
	open        bool
	highlighted int // keyboard-navigated index while open; not committed to Selected until Enter

	btnBg *canvas.Rectangle
	label *canvas.Text
	caret *canvas.Image
	// leadIcon shows the selected option's icon before the label on the
	// button (never on the list rows) -- see SetOptionIcons. icons are the
	// untinted sources, tinted their palette-colored versions, aspects
	// their viewBox width/height.
	leadIcon *canvas.Image
	icons    []fyne.Resource
	tinted   []fyne.Resource
	aspects  []float32

	caretClosedRes fyne.Resource
	caretOpenRes   fyne.Resource

	popUp *widget.PopUp
	rows  []*row
}

// New builds a dropdown showing options, starting on selected (a
// 0-based index into options), drawn in palette. onChanged may be nil.
func New(options []string, selected int, palette Palette, showCaret bool, onChanged func(index int)) *Dropdown {
	d := &Dropdown{
		Options:   options,
		Selected:  selected,
		OnChanged: onChanged,
		palette:   palette,
		showCaret: showCaret,
		minWidth:  widestOptionWidth(options),
	}
	d.caretClosedRes, d.caretOpenRes = caretIcons(palette.FG)
	d.btnBg = canvas.NewRectangle(palette.BG)
	d.label = canvas.NewText(options[selected], palette.FG)
	d.leadIcon = canvas.NewImageFromResource(nil)
	d.leadIcon.FillMode = canvas.ImageFillContain
	d.leadIcon.Hide()
	if showCaret {
		d.caret = canvas.NewImageFromResource(d.caretClosedRes)
		d.caret.FillMode = canvas.ImageFillContain
	}
	d.ExtendBaseWidget(d)
	return d
}

func widestOptionWidth(options []string) float32 {
	var maxW float32
	for _, opt := range options {
		if w := canvas.NewText(opt, color.White).MinSize().Width; w > maxW {
			maxW = w
		}
	}
	return maxW
}

// caretIcons recolors Fyne's built-in drop-down/drop-up glyphs into
// literal fg -- not run through Fyne's theme-coloring machinery, same
// reasoning as the Reader backButton's backArrowIcons(). The color is part
// of each resource name, since Fyne caches SVG rasters by name.
// RecolorSVG returns the original content unchanged on error -- per its
// own doc comment -- an already-safe fallback.
func caretIcons(fg color.Color) (closed, open fyne.Resource) {
	return tint(theme.MenuDropDownIcon(), "dropdownCaretClosed", fg), tint(theme.MenuDropUpIcon(), "dropdownCaretOpen", fg)
}

func tint(src fyne.Resource, name string, fg color.Color) fyne.Resource {
	r, g, b, a := fg.RGBA()
	recolored, _ := canvas.RecolorSVG(src.Content(), fg)
	return fyne.NewStaticResource(fmt.Sprintf("%s%04x%04x%04x%04x", name, r, g, b, a), recolored)
}

// LeadingIcon returns the selected option's untinted icon, or nil.
func (d *Dropdown) LeadingIcon() fyne.Resource {
	if d.Selected < len(d.icons) {
		return d.icons[d.Selected]
	}
	return nil
}

// SetOptionIcons gives each option an SVG icon (icons[i] for Options[i]),
// shown tinted with the palette's FG before the selected label on the
// button -- the open list's rows don't show them. Each is drawn at the
// button's icon height and its own viewBox aspect; the button reserves the
// widest, so switching options never resizes it.
func (d *Dropdown) SetOptionIcons(icons []fyne.Resource) {
	d.icons = icons
	d.aspects = make([]float32, len(icons))
	for i, ic := range icons {
		d.aspects[i] = svgAspect(ic.Content())
	}
	d.tintIcons()
	d.leadIcon.Show()
	d.Refresh()
}

func (d *Dropdown) tintIcons() {
	d.tinted = make([]fyne.Resource, len(d.icons))
	for i, ic := range d.icons {
		d.tinted[i] = tint(ic, "dropdownLead"+ic.Name(), d.palette.FG)
	}
	d.leadIcon.Resource = nil // force the next Refresh to reload
}

// svgAspect returns an SVG's viewBox width/height, or 1 if unreadable.
func svgAspect(content []byte) float32 {
	dec := xml.NewDecoder(bytes.NewReader(content))
	for {
		tok, err := dec.Token()
		if err != nil {
			return 1
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		for _, a := range start.Attr {
			if a.Name.Local != "viewBox" {
				continue
			}
			var x, y, w, h float32
			if _, err := fmt.Sscan(strings.ReplaceAll(a.Value, ",", " "), &x, &y, &w, &h); err == nil && w > 0 && h > 0 {
				return w / h
			}
		}
		return 1
	}
}

// SetPalette recolors the dropdown, e.g. for a light/dark background
// switch. Applies to the button immediately and to the list the next time
// it opens.
func (d *Dropdown) SetPalette(p Palette) {
	d.palette = p
	d.caretClosedRes, d.caretOpenRes = caretIcons(p.FG)
	d.label.Color = p.FG
	if d.icons != nil {
		d.tintIcons()
	}
	d.Refresh()
}

// Choose selects option index exactly as if the user had picked it from
// the open list (fires OnChanged if it changed) -- for callers' tests,
// which can't reach the list's rows from another package.
func (d *Dropdown) Choose(index int) {
	d.commit(index)
}

func (d *Dropdown) Tapped(_ *fyne.PointEvent) {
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

func (d *Dropdown) MouseIn(_ *desktop.MouseEvent) {
	d.hovered = true
	d.Refresh()
}

func (d *Dropdown) MouseMoved(_ *desktop.MouseEvent) {}

func (d *Dropdown) MouseOut() {
	d.hovered = false
	d.Refresh()
}

func (d *Dropdown) FocusGained() {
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
func (d *Dropdown) FocusLost() {
	d.focused = false
	if d.open {
		d.hidePopup()
	}
	d.Refresh()
}

func (d *Dropdown) TypedRune(_ rune) {}

func (d *Dropdown) TypedKey(e *fyne.KeyEvent) {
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
// which calls the same Canvas.Focus), builds one row per option,
// and shows them in a black/white-bordered box directly below the
// button, centered on it.
func (d *Dropdown) openPopup() {
	c := fyne.CurrentApp().Driver().CanvasForObject(d)
	if c == nil {
		return
	}
	c.Focus(d)

	d.highlighted = d.Selected
	d.rows = make([]*row, len(d.Options))
	rowObjs := make([]fyne.CanvasObject, len(d.Options))
	for i, opt := range d.Options {
		row := newRow(opt, i, i == d.Selected, d.palette, d.commit)
		row.SetKeyHighlighted(i == d.highlighted)
		d.rows[i] = row
		rowObjs[i] = row
	}

	border := canvas.NewRectangle(d.palette.PopupBG)
	border.StrokeColor = d.palette.FG
	border.StrokeWidth = 1
	content := container.NewStack(border, container.NewVBox(rowObjs...))

	d.popUp = widget.NewPopUp(content, c)
	// Centered under the button, clamped inside the window (PopUp doesn't).
	abs := fyne.CurrentApp().Driver().AbsolutePositionForObject(d)
	popW := d.popUp.MinSize().Width
	x := abs.X + (d.Size().Width-popW)/2
	x = max(0, min(x, c.Size().Width-popW))
	d.popUp.ShowAtPosition(fyne.NewPos(x, abs.Y+d.Size().Height))

	d.open = true
	d.Refresh()
}

func (d *Dropdown) setHighlighted(i int) {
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
// row's own Tapped (mouse) and TypedKey's Enter/Space-while-open
// (keyboard); safe to call even if FocusLost's cleanup already hid the
// popup first -- hidePopup/closeAndUnfocus are idempotent, so both paths
// converge on the same end state regardless of which ran first.
func (d *Dropdown) commit(index int) {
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
func (d *Dropdown) closeAndUnfocus() {
	d.hidePopup()
	if c := fyne.CurrentApp().Driver().CanvasForObject(d); c != nil {
		c.Unfocus()
	}
}

// hidePopup is the passive half of closing: hides the popup and resets
// open/rows state without touching canvas focus at all. The only piece
// FocusLost is allowed to call.
func (d *Dropdown) hidePopup() {
	if d.popUp != nil {
		d.popUp.Hide()
		d.popUp = nil
	}
	d.rows = nil
	d.open = false
}

func (d *Dropdown) CreateRenderer() fyne.WidgetRenderer {
	r := &renderer{d: d}
	r.Refresh()
	return r
}

type renderer struct {
	d *Dropdown
}

func (r *renderer) Objects() []fyne.CanvasObject {
	objs := []fyne.CanvasObject{r.d.btnBg, r.d.leadIcon, r.d.label}
	if r.d.showCaret {
		objs = append(objs, r.d.caret)
	}
	return objs
}

func (r *renderer) MinSize() fyne.Size {
	th := r.d.Theme()
	icon := th.Size(theme.SizeNameInlineIcon)
	width := r.d.minWidth + Inset*2 + r.leadWidth(icon)
	if r.d.showCaret {
		width += icon + Inset
	}
	return fyne.NewSize(width, icon+Inset)
}

// leadWidth is the space the option icons take before the label -- the
// widest icon plus a gap -- or 0 with no icons.
func (r *renderer) leadWidth(icon float32) float32 {
	var widest float32
	for _, a := range r.d.aspects {
		widest = max(widest, a)
	}
	if widest == 0 {
		return 0
	}
	return icon*widest + Inset
}

func (r *renderer) Layout(size fyne.Size) {
	th := r.d.Theme()
	icon := th.Size(theme.SizeNameInlineIcon)

	r.d.btnBg.Resize(size)
	r.d.btnBg.Move(fyne.NewPos(0, 0))

	lead := r.leadWidth(icon)
	if lead > 0 && r.d.Selected < len(r.d.aspects) {
		// Centered within the reserved slot.
		w := icon * r.d.aspects[r.d.Selected]
		r.d.leadIcon.Resize(fyne.NewSize(w, icon))
		r.d.leadIcon.Move(fyne.NewPos(Inset+(lead-Inset-w)/2, (size.Height-icon)/2))
	}

	labelWidth := size.Width - Inset*2 - lead
	if r.d.showCaret {
		labelWidth -= icon + Inset
	}
	labelHeight := r.d.label.MinSize().Height
	r.d.label.Move(fyne.NewPos(Inset+lead, (size.Height-labelHeight)/2))
	r.d.label.Resize(fyne.NewSize(labelWidth, labelHeight))

	if r.d.showCaret {
		r.d.caret.Resize(fyne.NewSquareSize(icon))
		r.d.caret.Move(fyne.NewPos(size.Width-Inset-icon, (size.Height-icon)/2))
	}
}

func (r *renderer) Refresh() {
	d := r.d
	d.label.Text = d.Options[d.Selected]
	if d.Selected < len(d.tinted) && d.leadIcon.Resource != d.tinted[d.Selected] {
		d.leadIcon.Resource = d.tinted[d.Selected]
		d.leadIcon.Refresh() // reloads the image; the widget Refresh alone doesn't
	}

	// Hover outline only; hidden while the list is open, which has its own.
	if d.hovered && !d.open {
		d.btnBg.StrokeColor = d.palette.FG
		d.btnBg.StrokeWidth = 1
	} else {
		d.btnBg.StrokeColor = color.Transparent
		d.btnBg.StrokeWidth = 0
	}
	d.btnBg.FillColor = d.palette.BG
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

func (r *renderer) Destroy() {}

// row is one option in dropdown's open list -- its own small
// hand-rolled widget so it gets independent Tapped/hover handling
// without pulling in Fyne's themed widget.Button/widget.List.
type row struct {
	widget.BaseWidget
	text           string
	index          int
	selected       bool
	mouseHovered   bool
	keyHighlighted bool
	onTapped       func(index int)
	palette        Palette

	bg    *canvas.Rectangle
	label *canvas.Text
}

func newRow(text string, index int, selected bool, palette Palette, onTapped func(index int)) *row {
	r := &row{
		text:     text,
		index:    index,
		selected: selected,
		onTapped: onTapped,
		palette:  palette,
		bg:       canvas.NewRectangle(color.Transparent),
		label:    canvas.NewText(text, palette.FG),
	}
	r.ExtendBaseWidget(r)
	return r
}

func (r *row) Tapped(_ *fyne.PointEvent) {
	if r.onTapped != nil {
		r.onTapped(r.index)
	}
}

func (r *row) MouseIn(_ *desktop.MouseEvent) {
	r.mouseHovered = true
	r.Refresh()
}

func (r *row) MouseMoved(_ *desktop.MouseEvent) {}

func (r *row) MouseOut() {
	r.mouseHovered = false
	r.Refresh()
}

// SetKeyHighlighted marks whether dropdown's own keyboard Up/Down
// navigation currently points at this row -- independent of
// mouseHovered, so moving the mouse off a row the keyboard has
// highlighted doesn't clear the keyboard's own highlight.
func (r *row) SetKeyHighlighted(h bool) {
	if h == r.keyHighlighted {
		return
	}
	r.keyHighlighted = h
	r.Refresh()
}

func (r *row) CreateRenderer() fyne.WidgetRenderer {
	rr := &rowRenderer{row: r}
	rr.Refresh()
	return rr
}

type rowRenderer struct {
	row *row
}

func (rr *rowRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{rr.row.bg, rr.row.label}
}

func (rr *rowRenderer) MinSize() fyne.Size {
	lbl := rr.row.label.MinSize()
	return fyne.NewSize(lbl.Width+Inset*2, lbl.Height+Inset)
}

func (rr *rowRenderer) Layout(size fyne.Size) {
	rr.row.bg.Resize(size)
	rr.row.bg.Move(fyne.NewPos(0, 0))
	lblHeight := rr.row.label.MinSize().Height
	rr.row.label.Move(fyne.NewPos(Inset, (size.Height-lblHeight)/2))
	rr.row.label.Resize(fyne.NewSize(size.Width-Inset*2, lblHeight))
}

func (rr *rowRenderer) Refresh() {
	row := rr.row
	switch {
	case row.mouseHovered || row.keyHighlighted:
		row.bg.FillColor = row.palette.hoverFill()
	case row.selected:
		row.bg.FillColor = row.palette.selectedFill()
	default:
		row.bg.FillColor = color.Transparent
	}
	row.bg.Refresh()
	row.label.Refresh()
	rr.Layout(row.Size())
	canvas.Refresh(row)
}

func (rr *rowRenderer) Destroy() {}
