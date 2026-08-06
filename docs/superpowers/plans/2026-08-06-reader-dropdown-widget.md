# Reader Dropdown Widget Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a hand-rolled `dropdown` widget to `internal/reader` (replacing `widget.Select`'s look), and wire it into the reading top bar as a "1 page"/"2 pages" selector just left of the settings cog — persisting the selection to config, but not yet changing how pages render.

**Architecture:** One new self-contained widget file (`dropdown.go` + `dropdownRow`, its option-list row helper), then three files updated together in one commit to wire it in (`topbar.go`, `view.go`, `main.go`) plus one new `config.Config` field. Mirrors the existing `toggleSwitch`/`backButton`/`settingsButton` pattern throughout: literal colors, hand-rolled renderers, no Fyne theme chrome.

**Tech Stack:** Go, Fyne v2.8.0 (`canvas`, `container`, `widget`, `theme`, `driver/desktop`).

**Design doc:** `docs/superpowers/specs/2026-08-06-reader-dropdown-widget-design.md` — read this first for the *why* behind the keyboard-focus contract below; this plan only restates what's needed to implement it correctly.

---

## Critical implementation detail: don't call `Canvas.Unfocus()`/`Focus()` from `FocusLost()`

This is the one place a wrong-looking-right implementation will compile, pass a casual manual test, and then stack-overflow the first time a user's mouse click causes `FocusLost` to fire while `Canvas.Unfocus()` is *also* called from inside it. Verified directly against Fyne v2.8.0's source (`internal/app/focus_manager.go`, `FocusManager.focus`):

```go
func (f *FocusManager) focus(obj fyne.Focusable) {
    if f.focused == obj {
        return
    }
    if f.focused != nil {
        f.focused.FocusLost()   // f.focused is NOT YET updated when this runs
    }
    f.focused = obj              // only cleared/updated *after* FocusLost() returns
    ...
}
```

`f.focused` still points at the widget currently having `FocusLost()` called on it, for the *entire duration* of that call. If `dropdown.FocusLost()` calls `Canvas.Unfocus()` (which resolves to this same `focus(nil)` machinery), it finds `f.focused` still non-nil and pointing at itself, calls `FocusLost()` again — infinite recursion.

**The fix, enforced by the code below:** `FocusLost()` only ever does passive cleanup (hide the popup, clear `open` state, `Refresh()`) — it never touches `Canvas.Focus`/`Unfocus`. Every *other* close path (a row's `Tapped`, `Escape`, Enter-to-commit) goes through `closeAndUnfocus`, which does call `Canvas.Unfocus()` — safe there because those paths are fresh, top-level dispatches, never nested inside another `FocusLost` call.

---

### Task 1: `ReaderTwoPageMode` config field

**Files:**
- Modify: `internal/config/config.go:51-60` (the `Config` struct and its doc comment)
- Test: `internal/config/config_test.go:67-90` (`TestSave_ThenLoad_RoundTrips`)

- [ ] **Step 1: Extend the round-trip test to cover the new field**

Edit `internal/config/config_test.go`, adding `ReaderTwoPageMode: true,` to the `want` literal in `TestSave_ThenLoad_RoundTrips`:

```go
	want := Config{
		Libraries:                []LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}},
		WindowWidth:              1280,
		WindowHeight:             800,
		WindowMaximized:          true,
		LastFolderPath:           "/Image/Saga",
		HideDuplicateSeriesNames: true,
		HideFileExtensions:       true,
		ReaderBackgroundWhite:    true,
		ReaderTwoPageMode:        true,
	}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/config/... -run TestSave_ThenLoad_RoundTrips -v`
Expected: FAIL — compile error, `Config` has no field `ReaderTwoPageMode`.

- [ ] **Step 3: Add the field**

Edit `internal/config/config.go`. Add `ReaderTwoPageMode bool` to the `Config` struct, and extend the struct's doc comment (which narrates each field's zero-value reasoning individually) with the same treatment `ReaderBackgroundWhite` gets:

```go
// ... ReaderBackgroundWhite is the Reader view's
// Reading Settings "Background color" toggle: false (the zero value, so
// also whatever an existing config.json without this key reads as)
// means black, true means white -- chosen specifically so the "default
// to black" requirement falls out of Go's ordinary zero value, unlike
// HideFileExtensions above, with no first-run special-casing needed.
// ReaderTwoPageMode is the reading top bar's "1 page"/"2 pages" dropdown
// (see internal/reader's dropdown.go/topbar.go): false (the zero value)
// means "1 page", true means "2 pages" -- same zero-value-falls-out
// reasoning as ReaderBackgroundWhite. Selecting "2 pages" only persists
// the preference today; nothing reads it back to actually change page
// layout yet (see docs/superpowers/specs/2026-08-06-reader-dropdown-widget-design.md).
type Config struct {
	Libraries                []LibraryConfig `json:"libraries"`
	WindowWidth              int             `json:"windowWidth,omitempty"`
	WindowHeight             int             `json:"windowHeight,omitempty"`
	WindowMaximized          bool            `json:"windowMaximized,omitempty"`
	LastFolderPath           string          `json:"lastFolderPath,omitempty"`
	HideDuplicateSeriesNames bool            `json:"hideDuplicateSeriesNames,omitempty"`
	HideFileExtensions       bool            `json:"hideFileExtensions,omitempty"`
	ReaderBackgroundWhite    bool            `json:"readerBackgroundWhite,omitempty"`
	ReaderTwoPageMode        bool            `json:"readerTwoPageMode,omitempty"`
}
```

- [ ] **Step 4: Run the full config package tests to verify they pass**

Run: `go test ./internal/config/... -v`
Expected: PASS, all tests including `TestSave_ThenLoad_RoundTrips`.

- [ ] **Step 5: Commit**

```bash
git add internal/config/config.go internal/config/config_test.go
git commit -m "Add ReaderTwoPageMode config field for the reader's pages-per-screen dropdown"
```

---

### Task 2: Build the `dropdown` widget

**Files:**
- Create: `internal/reader/dropdown.go`
- Test: `internal/reader/dropdown_test.go`

This widget is one cohesive, stateful unit (open/closed state, keyboard highlight, mouse hover, and the focus-safety contract above are all interdependent) — matching how every existing custom widget in this package (`toggle.go`, `backbutton.go`) landed as one complete file with its full test file in a single commit (confirmed via `git log --oneline -- internal/reader/toggle.go`). So this task's TDD loop is "write the whole test file, watch it fail to compile, write the whole implementation, watch it pass" rather than one test at a time — fracturing a single state machine's tests across many partial-implementation steps would leave the file in states that can't meaningfully compile or run.

- [ ] **Step 1: Write the full test file**

Create `internal/reader/dropdown_test.go`:

```go
package reader

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestNewDropdown_InitialState(t *testing.T) {
	_ = test.NewApp()
	d := newDropdown([]string{"1 page", "2 pages"}, 0, color.Black, true, nil)

	if d.Selected != 0 {
		t.Errorf("Selected = %d, want 0", d.Selected)
	}
	if d.label.Text != "1 page" {
		t.Errorf("label.Text = %q, want %q", d.label.Text, "1 page")
	}
}

func TestNewDropdown_InitialState_SecondOption(t *testing.T) {
	_ = test.NewApp()
	d := newDropdown([]string{"1 page", "2 pages"}, 1, color.Black, true, nil)

	if d.label.Text != "2 pages" {
		t.Errorf("label.Text = %q, want %q", d.label.Text, "2 pages")
	}
}

func TestDropdown_MinSize_SameRegardlessOfSelected(t *testing.T) {
	_ = test.NewApp()
	a := newDropdown([]string{"1 page", "2 pages"}, 0, color.Black, true, nil)
	b := newDropdown([]string{"1 page", "2 pages"}, 1, color.Black, true, nil)

	if a.MinSize() != b.MinSize() {
		t.Errorf("MinSize() differs by Selected: %v (index 0) vs %v (index 1), want equal (fixed-width contract)", a.MinSize(), b.MinSize())
	}
}

func TestDropdown_Tapped_OpensPopup(t *testing.T) {
	_ = test.NewApp()
	d := newDropdown([]string{"1 page", "2 pages"}, 0, color.Black, true, nil)
	_ = test.NewTempWindow(t, d)

	d.Tapped(&fyne.PointEvent{})

	if !d.open {
		t.Fatal("open = false after Tapped, want true")
	}
	if len(d.rows) != 2 {
		t.Fatalf("len(rows) = %d, want 2", len(d.rows))
	}
}

func TestDropdown_TapRow_SelectsAndFiresOnChangedAndCloses(t *testing.T) {
	_ = test.NewApp()
	var got []int
	d := newDropdown([]string{"1 page", "2 pages"}, 0, color.Black, true, func(i int) { got = append(got, i) })
	_ = test.NewTempWindow(t, d)

	d.Tapped(&fyne.PointEvent{})
	d.rows[1].Tapped(&fyne.PointEvent{})

	if d.Selected != 1 {
		t.Errorf("Selected = %d, want 1", d.Selected)
	}
	if len(got) != 1 || got[0] != 1 {
		t.Errorf("OnChanged calls = %v, want [1]", got)
	}
	if d.open {
		t.Error("open = true after selecting a row, want false")
	}
}

func TestDropdown_TapRow_SameSelection_DoesNotFireOnChanged(t *testing.T) {
	_ = test.NewApp()
	called := false
	d := newDropdown([]string{"1 page", "2 pages"}, 0, color.Black, true, func(int) { called = true })
	_ = test.NewTempWindow(t, d)

	d.Tapped(&fyne.PointEvent{})
	d.rows[0].Tapped(&fyne.PointEvent{})

	if called {
		t.Error("OnChanged was called for selecting the already-current option")
	}
}

func TestDropdown_Keyboard_OpenNavigateCommit(t *testing.T) {
	_ = test.NewApp()
	var got int
	called := false
	d := newDropdown([]string{"1 page", "2 pages"}, 0, color.Black, true, func(i int) { called = true; got = i })
	_ = test.NewTempWindow(t, d)

	d.FocusGained()
	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	if !d.open {
		t.Fatal("open = false after Enter while focused, want true")
	}

	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	if d.highlighted != 1 {
		t.Fatalf("highlighted = %d after Down, want 1", d.highlighted)
	}
	if d.Selected != 0 {
		t.Fatalf("Selected = %d after Down (before commit), want unchanged 0", d.Selected)
	}

	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	if d.open {
		t.Error("open = true after Enter commits, want false")
	}
	if d.Selected != 1 {
		t.Errorf("Selected = %d after commit, want 1", d.Selected)
	}
	if !called || got != 1 {
		t.Errorf("OnChanged called = %v with %v, want true with 1", called, got)
	}
}

func TestDropdown_Escape_ClosesWithoutChangingSelected(t *testing.T) {
	_ = test.NewApp()
	called := false
	d := newDropdown([]string{"1 page", "2 pages"}, 0, color.Black, true, func(int) { called = true })
	_ = test.NewTempWindow(t, d)

	d.FocusGained()
	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	d.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})

	if d.open {
		t.Error("open = true after Escape, want false")
	}
	if d.Selected != 0 {
		t.Errorf("Selected = %d after Escape, want unchanged 0", d.Selected)
	}
	if called {
		t.Error("OnChanged was called on Escape, want no call")
	}
}

func TestDropdown_FocusLost_ClosesPopupWithoutChangingSelected(t *testing.T) {
	_ = test.NewApp()
	d := newDropdown([]string{"1 page", "2 pages"}, 0, color.Black, true, nil)
	_ = test.NewTempWindow(t, d)

	d.Tapped(&fyne.PointEvent{})
	if !d.open {
		t.Fatal("setup: open = false after Tapped, want true")
	}

	d.FocusLost()

	if d.open {
		t.Error("open = true after FocusLost, want false")
	}
	if d.Selected != 0 {
		t.Errorf("Selected = %d after FocusLost, want unchanged 0", d.Selected)
	}
}

func TestDropdown_Hover_ShowsAndHidesBorder(t *testing.T) {
	_ = test.NewApp()
	d := newDropdown([]string{"1 page", "2 pages"}, 0, color.Black, true, nil)

	d.MouseIn(nil)
	if d.btnBg.StrokeWidth == 0 {
		t.Error("btnBg.StrokeWidth = 0 while hovered, want a visible hover border")
	}

	d.MouseOut()
	if d.btnBg.StrokeWidth != 0 {
		t.Errorf("btnBg.StrokeWidth = %v after MouseOut, want 0", d.btnBg.StrokeWidth)
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/reader/... -run TestDropdown -v` (also matches `TestNewDropdown_*`)
Expected: FAIL — compile error, `dropdown`/`newDropdown` undefined.

- [ ] **Step 3: Write the implementation**

Create `internal/reader/dropdown.go`:

```go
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
```

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/reader/... -run TestDropdown -v` and `go test ./internal/reader/... -run TestNewDropdown -v`
Expected: PASS, all cases.

- [ ] **Step 5: Run `go vet` and `gofmt` on the new files**

Run: `go vet ./internal/reader/... && gofmt -l internal/reader/dropdown.go internal/reader/dropdown_test.go`
Expected: no vet errors, `gofmt -l` prints nothing (already formatted).

- [ ] **Step 6: Commit**

```bash
git add internal/reader/dropdown.go internal/reader/dropdown_test.go
git commit -m "Add hand-rolled dropdown widget for internal/reader"
```

---

### Task 3: Wire the dropdown into topBar, View, and main.go

**Files:**
- Modify: `internal/reader/topbar.go` (whole file — structural change to the constructor signature and layout)
- Modify: `internal/reader/topbar_test.go`
- Modify: `internal/reader/view.go:52-155` (struct fields, `New`/`newView`, add `setTwoPageMode`)
- Modify: `internal/reader/view_test.go:76-96` (the three `newTestView*` helpers)
- Modify: `cmd/longbox-reader/main.go:127-151`

These three files change together because `newTopBar`'s new signature, `View`'s new constructor params, and `main.go`'s new `reader.New(...)` call are all part of one compile-time contract — no intermediate commit between them would build.

- [ ] **Step 1: Update `topbar_test.go`'s existing tests for the new signature, and add the new dropdown test**

Replace the full contents of `internal/reader/topbar_test.go`:

```go
package reader

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestNewTopBar_SetsTitle(t *testing.T) {
	tb := newTopBar("Saga 01", false, func() {}, func(bool) {})

	if tb.titleLabel.Text != "Saga 01" {
		t.Errorf("titleLabel.Text = %q, want %q", tb.titleLabel.Text, "Saga 01")
	}
}

func TestTopBar_SettingsButton_InvokesOnSettings(t *testing.T) {
	_ = test.NewApp()
	var settingsCalled bool
	tb := newTopBar("", false, func() { settingsCalled = true }, func(bool) {})

	test.Tap(tb.settingsBtn)

	if !settingsCalled {
		t.Error("onSettings was not invoked")
	}
}

// TestTopBar_PagesDropdown_InvokesOnPagesChanged confirms the dropdown
// built by newTopBar is wired to onPagesChanged -- selecting "2 pages"
// (index 1) should report twoPage=true.
func TestTopBar_PagesDropdown_InvokesOnPagesChanged(t *testing.T) {
	_ = test.NewApp()
	var got bool
	called := false
	tb := newTopBar("", false, func() {}, func(twoPage bool) { called = true; got = twoPage })
	_ = test.NewTempWindow(t, tb)

	tb.pagesDropdown.Tapped(&fyne.PointEvent{})
	tb.pagesDropdown.rows[1].Tapped(&fyne.PointEvent{})

	if !called || !got {
		t.Errorf("onPagesChanged called = %v with %v, want true with true", called, got)
	}
}
```

- [ ] **Step 2: Run topbar tests to verify they fail**

Run: `go test ./internal/reader/... -run TestTopBar -v` and `go test ./internal/reader/... -run TestNewTopBar -v`
Expected: FAIL — compile error, `newTopBar` called with the wrong number of arguments (still the old 2-arg signature in `topbar.go` and `view.go`).

- [ ] **Step 3: Rewrite `topbar.go`**

Replace the full contents of `internal/reader/topbar.go`:

```go
package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// dropdownPagesPerScreenOptions is the pages-per-screen selector's fixed
// option list. Selecting either option only updates this control's own
// label and the persisted preference (see View.setTwoPageMode) --
// actually laying out two pages side by side is tracked separately (see
// the Fyne UI design doc's "Two-page spread reading mode"
// future-extensibility item).
var dropdownPagesPerScreenOptions = []string{"1 page", "2 pages"}

// topBar is the Reader's top-of-screen overlay: a fixed black bar with
// the comic title, a pages-per-screen dropdown, and a settings cog on
// the right (opens the Reading Settings dialog -- see readingsettings.go).
// Like progressBar, it fades in when Up is pressed and auto-hides after
// progressBarHideDelay (see View.showBars), and floats over the page
// image rather than sharing layout space with it, so its own show/hide
// never resizes the image.
//
// The back button is deliberately not part of this bar: it needs to
// stay visible even while topBar is faded out (see backbutton.go), which
// requires it to live in its own overlay layer outside topBar's
// show/hide lifecycle (View wires that layer separately). leftSpacer
// below just reserves the same footprint in topBar's own layout so the
// title label doesn't render underneath where the back button visually
// sits.
type topBar struct {
	widget.BaseWidget
	titleLabel    *widget.Label
	pagesDropdown *dropdown
	settingsBtn   *settingsButton
	content       fyne.CanvasObject
}

// newTopBar builds a topBar showing title, seeded with the
// pages-per-screen dropdown's initial selection (twoPageMode: false =
// "1 page", true = "2 pages") and wired to onPagesChanged/onSettings.
func newTopBar(title string, twoPageMode bool, onSettings func(), onPagesChanged func(twoPage bool)) *topBar {
	t := &topBar{}

	initial := 0
	if twoPageMode {
		initial = 1
	}
	t.pagesDropdown = newDropdown(dropdownPagesPerScreenOptions, initial, color.Black, true, func(i int) {
		onPagesChanged(i == 1)
	})
	t.settingsBtn = newSettingsButton(onSettings)
	t.titleLabel = widget.NewLabel(title)

	leftSpacer := canvas.NewRectangle(color.Transparent)
	leftSpacer.SetMinSize(fyne.NewSize(backButtonSize, backButtonSize))

	right := container.NewHBox(t.pagesDropdown, t.settingsBtn)
	bar := container.NewBorder(nil, nil, leftSpacer, right, t.titleLabel)
	mutedBar := container.NewThemeOverride(bar, overlayBarColors{theme.DefaultTheme()})
	padded := container.New(layout.NewCustomPaddedLayout(progressBarPadding, progressBarPadding, progressBarPadding, progressBarPadding), mutedBar)

	bg := canvas.NewRectangle(color.Black)
	t.content = container.NewStack(bg, padded)

	t.ExtendBaseWidget(t)
	return t
}

func (t *topBar) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(t.content)
}
```

- [ ] **Step 4: Update `view.go`'s struct, `New`/`newView`, and add `setTwoPageMode`**

In `internal/reader/view.go`, find the `View` struct's field block (currently ending):

```go
	// onBackgroundColorChanged reports a Reading Settings background-color
	// change to the caller (cmd/longbox-reader persists it to config.json)
	// -- see setBackgroundWhite.
	onBackgroundColorChanged func(white bool)

	busy bool // true while a page-turn/close request is in flight
```

Replace with:

```go
	// onBackgroundColorChanged reports a Reading Settings background-color
	// change to the caller (cmd/longbox-reader persists it to config.json)
	// -- see setBackgroundWhite.
	onBackgroundColorChanged func(white bool)

	// onPagesPerScreenChanged reports a pages-per-screen dropdown
	// selection to the caller (cmd/longbox-reader persists it to
	// config.json) -- see setTwoPageMode. Doesn't affect rendering yet;
	// see setTwoPageMode's own doc comment.
	onPagesPerScreenChanged func(twoPage bool)

	busy bool // true while a page-turn/close request is in flight
```

Find the end of the struct:

```go
	backgroundWhite bool
}
```

Replace with:

```go
	backgroundWhite bool
	twoPageMode     bool
}
```

Find `New`:

```go
func New(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool)) *View {
	return newView(win, worker, state, c, firstPage, onBack, backgroundWhite, onBackgroundColorChanged, fyne.Do)
}
```

Replace with:

```go
func New(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), twoPageMode bool, onPagesPerScreenChanged func(twoPage bool)) *View {
	return newView(win, worker, state, c, firstPage, onBack, backgroundWhite, onBackgroundColorChanged, twoPageMode, onPagesPerScreenChanged, fyne.Do)
}
```

Find `newView`'s signature and the start of its body:

```go
func newView(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), dispatch func(func())) *View {
	v := &View{
		worker:                   worker,
		state:                    state,
		win:                      win,
		dispatch:                 dispatch,
		onBack:                   onBack,
		onBackgroundColorChanged: onBackgroundColorChanged,
		backgroundWhite:          backgroundWhite,
	}

	v.topBar = newTopBar(comicTitle(c), v.openReadingSettings)
```

Replace with:

```go
func newView(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), twoPageMode bool, onPagesPerScreenChanged func(twoPage bool), dispatch func(func())) *View {
	v := &View{
		worker:                   worker,
		state:                    state,
		win:                      win,
		dispatch:                 dispatch,
		onBack:                   onBack,
		onBackgroundColorChanged: onBackgroundColorChanged,
		backgroundWhite:          backgroundWhite,
		onPagesPerScreenChanged:  onPagesPerScreenChanged,
		twoPageMode:              twoPageMode,
	}

	v.topBar = newTopBar(comicTitle(c), v.twoPageMode, v.openReadingSettings, v.setTwoPageMode)
```

Find `setBackgroundWhite`'s closing brace (end of that method):

```go
func (v *View) setBackgroundWhite(white bool) {
	v.backgroundWhite = white
	v.pageArea.SetBackgroundColor(backgroundColor(white))
	v.backButton.SetPageBackgroundWhite(white)
	if v.onBackgroundColorChanged != nil {
		v.onBackgroundColorChanged(white)
	}
}
```

Add immediately after it:

```go

// setTwoPageMode records the pages-per-screen dropdown's selection and
// reports it to the caller (cmd/longbox-reader persists it to
// config.json) via onPagesPerScreenChanged -- unlike setBackgroundWhite,
// it doesn't touch pageArea or any rendering path: two-page layout isn't
// implemented yet (see the design doc's Non-goals), so this only
// persists the preference for a future reader that does honor it. The
// dropdown already updates its own button label internally when tapped,
// so there's nothing to push back to topBar here.
func (v *View) setTwoPageMode(twoPage bool) {
	v.twoPageMode = twoPage
	if v.onPagesPerScreenChanged != nil {
		v.onPagesPerScreenChanged(twoPage)
	}
}
```

- [ ] **Step 5: Update `view_test.go`'s constructor helpers and add the new integration test**

In `internal/reader/view_test.go`, replace:

```go
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, onBack, false, nil, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithBackground is newTestView plus explicit control over the
// background-color constructor param and its change callback, for tests
// that exercise the Reading Settings background-color feature.
func newTestViewWithBackground(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, backgroundWhite bool, onBackgroundColorChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, func() {}, backgroundWhite, onBackgroundColorChanged, func(fn func()) { pending <- fn })
	return v, pending
}
```

with:

```go
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, onBack func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, onBack, false, nil, false, nil, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithBackground is newTestView plus explicit control over the
// background-color constructor param and its change callback, for tests
// that exercise the Reading Settings background-color feature.
func newTestViewWithBackground(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, backgroundWhite bool, onBackgroundColorChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, func() {}, backgroundWhite, onBackgroundColorChanged, false, nil, func(fn func()) { pending <- fn })
	return v, pending
}

// newTestViewWithPages is newTestView plus explicit control over the
// twoPageMode constructor param and its change callback, for tests that
// exercise the pages-per-screen dropdown.
func newTestViewWithPages(win fyne.Window, worker *engineworker.Worker, state Engine, c yacreader.Comic, firstPage image.Image, twoPageMode bool, onPagesPerScreenChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, c, firstPage, func() {}, false, nil, twoPageMode, onPagesPerScreenChanged, func(fn func()) { pending <- fn })
	return v, pending
}
```

Then add this new test at the end of the file:

```go

// TestView_TwoPageMode_SeedsDropdownAndInvokesCallback confirms New's
// twoPageMode param seeds topBar's dropdown to the right option, and
// that changing the selection reports back through
// onPagesPerScreenChanged -- the same round trip
// TestView_SetBackgroundWhite_UpdatesPageAreaAndCallsCallback covers for
// the background-color toggle.
func TestView_TwoPageMode_SeedsDropdownAndInvokesCallback(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(1), current: 0}
	worker := engineworker.New()
	defer worker.Close()

	var called bool
	var got bool
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithPages(win, worker, engine, yacreader.Comic{}, testPage(), true, func(twoPage bool) {
		called = true
		got = twoPage
	})
	win.SetContent(v.CanvasObject())

	if v.topBar.pagesDropdown.Selected != 1 {
		t.Errorf("topBar.pagesDropdown.Selected = %d, want 1 (twoPageMode=true seeds index 1)", v.topBar.pagesDropdown.Selected)
	}

	v.topBar.pagesDropdown.Tapped(&fyne.PointEvent{})
	v.topBar.pagesDropdown.rows[0].Tapped(&fyne.PointEvent{})

	if !called || got {
		t.Errorf("onPagesPerScreenChanged called = %v with %v, want true with false", called, got)
	}
}
```

- [ ] **Step 6: Update `main.go`'s `onOpenComic` and add `onReaderPagesPerScreenChanged`**

In `cmd/longbox-reader/main.go`, replace:

```go
			view := reader.New(a.win, a.worker, a.state, c, result.(image.Image), a.backToLibrary, a.cfg.ReaderBackgroundWhite, a.onReaderBackgroundColorChanged)
```

with:

```go
			view := reader.New(a.win, a.worker, a.state, c, result.(image.Image), a.backToLibrary, a.cfg.ReaderBackgroundWhite, a.onReaderBackgroundColorChanged, a.cfg.ReaderTwoPageMode, a.onReaderPagesPerScreenChanged)
```

Then, immediately after `onReaderBackgroundColorChanged`'s closing brace, add:

```go

// onReaderPagesPerScreenChanged persists the pages-per-screen dropdown's
// selection (see internal/reader.View's onPagesPerScreenChanged param) --
// called immediately as the dropdown selection changes, matching
// onReaderBackgroundColorChanged's apply-immediately behavior. The
// preference isn't read back anywhere yet (two-page layout isn't
// implemented), but persisting it now means it's already durable once
// that lands.
func (a *application) onReaderPagesPerScreenChanged(twoPage bool) {
	a.cfg.ReaderTwoPageMode = twoPage
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}
```

- [ ] **Step 7: Build everything and run the full reader/config/cmd test suites**

This needs `CGO_ENABLED=1` and MinGW on `PATH` (see `CLAUDE.md`'s "Commands" section — `cmd/longbox-reader` needs cgo for Fyne's desktop driver, and `go build ./...`/`go test ./...` compile every package under `./...`):

```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go build ./...
go test ./internal/reader/... ./internal/config/... ./cmd/... -v
```

Expected: build succeeds, all tests PASS, including the three new/updated ones (`TestTopBar_PagesDropdown_InvokesOnPagesChanged`, `TestView_TwoPageMode_SeedsDropdownAndInvokesCallback`, and every pre-existing test in `topbar_test.go`/`view_test.go` still passing with the new call signatures).

- [ ] **Step 8: `go vet` and `gofmt` check**

```bash
go vet ./...
gofmt -l .
```

Expected: no vet errors; `gofmt -l .` prints nothing.

(Leave `CGO_ENABLED`/`PATH` set for Task 4, which needs them too; unset them afterward per `CLAUDE.md`.)

- [ ] **Step 9: Commit**

```bash
git add internal/reader/topbar.go internal/reader/topbar_test.go internal/reader/view.go internal/reader/view_test.go cmd/longbox-reader/main.go
git commit -m "Wire the pages-per-screen dropdown into topBar, View, and config persistence"
```

---

### Task 4: Full verification and manual smoke test

**Files:** none (verification only)

- [ ] **Step 1: Run the full CI-equivalent check**

```powershell
.\verify.ps1
```

Expected: `go build ./...`, `go vet ./...`, `gofmt -l .` (no output), and `go test ./...` all succeed.

- [ ] **Step 2: Build and run the GUI app for a manual smoke test**

```powershell
.\build-gui.ps1
.\bin\longbox-reader.exe
```

Open a comic and, in the reading top bar, confirm:
- The dropdown reads "1 page" by default (or "2 pages" if `config.json` already has `readerTwoPageMode: true` from a prior run), sits immediately left of the settings cog, with square (not rounded) corners.
- Hovering it shows a white outline; clicking it opens a black, white-bordered option list below it with square corners.
- Clicking "2 pages" updates the button's label to "2 pages" and closes the list; the page itself doesn't change layout (expected -- that's future work).
- Reopen the list, click outside it (e.g. the page image) -- it closes.
- Reopen the list via Tab-to-focus + Enter, use Up/Down to move the highlight, Enter to commit -- confirm the label updates.
- With the list closed, confirm arrow-key page turning (Right/Left/Space) and `F`/`Escape` still work exactly as before -- this is the regression this plan's keyboard-focus contract exists to prevent.
- Close and reopen the app; confirm the dropdown's selection persisted (reads `config.json`'s `readerTwoPageMode`).

- [ ] **Step 3: Report results**

No commit for this task (verification only). If anything in Step 2 doesn't match, fix it in the relevant file from Task 2/3 and re-run Steps 1-2 before considering the plan complete.
