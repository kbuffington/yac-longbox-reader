# Multi-Library Config Support Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let the Settings dialog manage multiple configured libraries (add/rename/delete, and pick which one is active), replacing the current single-library-only config and dialog.

**Architecture:** `internal/config.Config` gains an `ActiveLibraryDir` field (names the active `LibraryConfig` by `Dir`) and an `ActiveLibrary()` helper. `internal/settings.Dialog` gains a staged library list plus two independent pieces of selection state — `editingDir` (which entry's Path/Name show in the form, changed by tapping a row's body) and `activeDir` (which entry becomes active on Save, changed by tapping a new `libraryRow`'s radio dot) — because conflating the two would mean renaming a non-active library always triggers a reopen. `cmd/longbox-reader/main.go`'s `openLibrary`/`openSettings` are rewired around the new config shape; `renameLibrary` is removed (folded into `openSettings`).

**Tech Stack:** Go, Fyne v2.8.0 (desktop UI), `fyne.io/fyne/v2/test` (headless widget testing).

**Design doc:** `docs/superpowers/specs/2026-08-14-multi-library-config-design.md` — read this first for the full rationale; this plan implements it directly.

---

## Task 1: `internal/config` — `ActiveLibraryDir` field and `ActiveLibrary()` helper

**Files:**
- Modify: `internal/config/config.go`
- Test: `internal/config/config_test.go`

- [ ] **Step 1: Write failing tests for `ActiveLibrary()`**

Add to `internal/config/config_test.go`:

```go
func TestActiveLibrary_MatchesActiveLibraryDir(t *testing.T) {
	cfg := Config{
		Libraries: []LibraryConfig{
			{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
			{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
		},
		ActiveLibraryDir: `E:\Comics\Manga\.yacreaderlibrary`,
	}
	lib, ok := cfg.ActiveLibrary()
	if !ok {
		t.Fatal("ActiveLibrary() ok = false, want true")
	}
	if lib.Name != "Manga" {
		t.Errorf("ActiveLibrary() = %+v, want the Manga entry", lib)
	}
}

func TestActiveLibrary_EmptyActiveLibraryDir_FallsBackToFirst(t *testing.T) {
	cfg := Config{
		Libraries: []LibraryConfig{
			{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
			{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
		},
	}
	lib, ok := cfg.ActiveLibrary()
	if !ok {
		t.Fatal("ActiveLibrary() ok = false, want true")
	}
	if lib.Name != "Image" {
		t.Errorf("ActiveLibrary() = %+v, want Libraries[0] (Image) since ActiveLibraryDir is empty", lib)
	}
}

func TestActiveLibrary_StaleActiveLibraryDir_FallsBackToFirst(t *testing.T) {
	cfg := Config{
		Libraries:        []LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}},
		ActiveLibraryDir: `D:\Deleted\.yacreaderlibrary`,
	}
	lib, ok := cfg.ActiveLibrary()
	if !ok {
		t.Fatal("ActiveLibrary() ok = false, want true")
	}
	if lib.Name != "Image" {
		t.Errorf("ActiveLibrary() = %+v, want Libraries[0] fallback for a non-matching ActiveLibraryDir", lib)
	}
}

func TestActiveLibrary_EmptyLibraries_ReturnsNotOK(t *testing.T) {
	cfg := Config{}
	_, ok := cfg.ActiveLibrary()
	if ok {
		t.Error("ActiveLibrary() ok = true for an empty Libraries list, want false")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test-quiet.ps1 ./internal/config/... -run TestActiveLibrary`
Expected: FAIL — `cfg.ActiveLibrary undefined (type Config has no field or method ActiveLibrary)`

- [ ] **Step 3: Add the `ActiveLibraryDir` field and `ActiveLibrary()` helper**

In `internal/config/config.go`, add the field to `Config` (right after `Libraries`):

```go
type Config struct {
	Libraries                      []LibraryConfig `json:"libraries"`
	ActiveLibraryDir               string          `json:"activeLibraryDir,omitempty"`
	WindowWidth                    int             `json:"windowWidth,omitempty"`
	WindowHeight                   int             `json:"windowHeight,omitempty"`
	WindowMaximized                bool            `json:"windowMaximized,omitempty"`
	LastFolderPath                 string          `json:"lastFolderPath,omitempty"`
	HideDuplicateSeriesNames       bool            `json:"hideDuplicateSeriesNames,omitempty"`
	HideFileExtensions             bool            `json:"hideFileExtensions,omitempty"`
	ReaderBackgroundBlack          bool            `json:"readerBackgroundBlack,omitempty"`
	ReaderPageDisplayMode          int             `json:"readerPageDisplayMode,omitempty"`
	ReaderSpreadAutoDetect         bool            `json:"readerSpreadAutoDetect,omitempty"`
	ReaderDetectBorders            bool            `json:"readerDetectBorders,omitempty"`
	ReaderBorderDetectionSensitive bool            `json:"readerBorderDetectionSensitive,omitempty"`
	ReaderShowProgressRing         bool            `json:"readerShowProgressRing,omitempty"`
	LibraryBlackBackground         bool            `json:"libraryBlackBackground,omitempty"`
}

// ActiveLibrary returns the entry in c.Libraries whose Dir matches
// c.ActiveLibraryDir, falling back to Libraries[0] if ActiveLibraryDir is
// empty or doesn't match any entry (e.g. an old config written before this
// field existed, or hand-edited JSON). ok is false only when Libraries
// itself is empty.
func (c Config) ActiveLibrary() (lib LibraryConfig, ok bool) {
	for _, l := range c.Libraries {
		if l.Dir == c.ActiveLibraryDir {
			return l, true
		}
	}
	if len(c.Libraries) > 0 {
		return c.Libraries[0], true
	}
	return LibraryConfig{}, false
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test-quiet.ps1 ./internal/config/... -run TestActiveLibrary`
Expected: PASS (all 4 tests)

- [ ] **Step 5: Update `Load()` to use `ActiveLibrary()`**

In `internal/config/config.go`, `Load()` currently has:

```go
	if len(cfg.Libraries) == 0 || cfg.Libraries[0].Dir == "" {
		return Config{}, false
	}
```

Replace with:

```go
	lib, ok := cfg.ActiveLibrary()
	if !ok || lib.Dir == "" {
		return Config{}, false
	}
```

- [ ] **Step 6: Update the `Config`/`Load` doc comments**

In `internal/config/config.go`, update the `Config` struct's doc comment. Replace:

```go
// Config is this app's local settings: the configured libraries and the
// last window size/maximize state. Libraries currently only ever holds
// zero or one entry -- there is no "add library"/switcher UI yet, so
// Libraries[0] (when present) is simply the active library. A future
// multi-library feature would add an explicit "which one is active"
// field; that isn't modeled yet since nothing can exercise it. No window
```

with:

```go
// Config is this app's local settings: the configured libraries and the
// last window size/maximize state. Libraries holds every configured
// library; ActiveLibraryDir names which one is active, by Dir (not
// index, so it survives add/delete/reorder) -- see ActiveLibrary(), which
// resolves it and is what every other package should call rather than
// reading Libraries directly. No window
```

Update `Load`'s doc comment. Replace:

```go
// Load reads and parses the config file at path. Any failure -- the file
// doesn't exist yet (first run), its contents are corrupt, the libraries
// list is empty, or its first entry has an empty Dir -- collapses to
```

with:

```go
// Load reads and parses the config file at path. Any failure -- the file
// doesn't exist yet (first run), its contents are corrupt, the libraries
// list is empty, or ActiveLibrary() resolves to an entry with an empty
// Dir -- collapses to
```

- [ ] **Step 7: Update the round-trip test**

In `internal/config/config_test.go`, `TestSave_ThenLoad_RoundTrips`'s `want` literal gains `ActiveLibraryDir`:

```go
	want := Config{
		Libraries:                      []LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}},
		ActiveLibraryDir:               `F:\Comics\Image\.yacreaderlibrary`,
		WindowWidth:                    1280,
		WindowHeight:                   800,
		WindowMaximized:                true,
		LastFolderPath:                 "/Image/Saga",
		HideDuplicateSeriesNames:       true,
		HideFileExtensions:             true,
		ReaderBackgroundBlack:          true,
		ReaderPageDisplayMode:          2,
		ReaderSpreadAutoDetect:         true,
		ReaderDetectBorders:            true,
		ReaderBorderDetectionSensitive: true,
		ReaderShowProgressRing:         true,
		LibraryBlackBackground:         true,
	}
```

- [ ] **Step 8: Run the full package test suite**

Run: `.\test-quiet.ps1 ./internal/config/...`
Expected: `ok`, all tests pass (existing `TestLoad_*` tests are unaffected by the `Load()` rewrite — verify this: `TestLoad_EmptyLibrariesList_ReturnsNotOK`'s `ActiveLibrary()` returns `ok=false` since `Libraries` is empty; `TestLoad_LibraryWithEmptyDir_ReturnsNotOK`'s single entry has `Dir=""` and `ActiveLibraryDir` is absent/empty from the JSON, so the loop's `l.Dir == c.ActiveLibraryDir` comparison is `"" == ""` — true — returning that entry, but `Load`'s own `lib.Dir == ""` check still catches it).

- [ ] **Step 9: Commit**

```bash
git add internal/config/config.go internal/config/config_test.go
git commit -m "$(cat <<'EOF'
Add Config.ActiveLibraryDir and ActiveLibrary() helper

Replaces the "Libraries[0] is always active" convention with an
explicit field naming the active library by Dir, so switching active
library doesn't require reordering the list -- see
docs/superpowers/specs/2026-08-14-multi-library-config-design.md.

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
EOF
)"
```

---

## Task 2: `internal/settings` — `libraryRowDot` widget

**Files:**
- Create: `internal/settings/libraryrow.go` (dot widget only for this task; the row widget is added in Task 3)
- Test: `internal/settings/libraryrow_test.go`

- [ ] **Step 1: Write failing tests**

Create `internal/settings/libraryrow_test.go`:

```go
package settings

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestNewLibraryRowDot_Active_FillsWithAccentColor(t *testing.T) {
	_ = test.NewApp()
	d := newLibraryRowDot(true, func() {})
	if d.circle.FillColor != libraryRowActiveColor {
		t.Errorf("circle.FillColor = %v, want %v (active)", d.circle.FillColor, libraryRowActiveColor)
	}
}

func TestNewLibraryRowDot_Inactive_TransparentFill(t *testing.T) {
	_ = test.NewApp()
	d := newLibraryRowDot(false, func() {})
	if d.circle.FillColor != color.Transparent {
		t.Errorf("circle.FillColor = %v, want transparent (inactive)", d.circle.FillColor)
	}
}

func TestLibraryRowDot_Tapped_InvokesOnTapped(t *testing.T) {
	_ = test.NewApp()
	var called bool
	d := newLibraryRowDot(false, func() { called = true })

	d.Tapped(&fyne.PointEvent{})

	if !called {
		t.Error("onTapped was not called")
	}
}

func TestLibraryRowDot_MinSize_IsNotCollapsed(t *testing.T) {
	_ = test.NewApp()
	d := newLibraryRowDot(false, func() {})
	min := d.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real, explicitly set size", min)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test-quiet.ps1 ./internal/settings/... -run TestLibraryRowDot`
Expected: FAIL — `undefined: newLibraryRowDot`

- [ ] **Step 3: Implement `libraryRowDot`**

Create `internal/settings/libraryrow.go`:

```go
package settings

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// libraryRowActiveColor fills the radio dot when a row is the staged-active
// library. Matches internal/library/tile.go's progressBarFillColor -- this
// app's existing reading-progress accent red -- reused deliberately as a
// "selected" signal, not a danger/destructive one. Duplicated here rather
// than exported across the package boundary, same precedent as
// internal/settings/toggle.go's toggleSwitch (itself duplicated from
// internal/reader).
var libraryRowActiveColor = color.NRGBA{R: 0xbe, G: 0x0e, B: 0x14, A: 0xff}

const libraryRowDotSize float32 = 14

// libraryRowDot is the small tappable radio-style indicator on the left of
// a libraryRow -- filled when its library is the staged-active one, an
// empty ring otherwise. A separate widget (rather than part of libraryRow's
// own Tapped) so tapping it fires onTapped without also firing the row
// body's own tap handler -- see libraryRow's doc comment.
type libraryRowDot struct {
	widget.BaseWidget
	active   bool
	onTapped func()

	circle *canvas.Circle
}

func newLibraryRowDot(active bool, onTapped func()) *libraryRowDot {
	d := &libraryRowDot{
		active:   active,
		onTapped: onTapped,
		circle:   canvas.NewCircle(color.Transparent),
	}
	d.applyColor()
	d.ExtendBaseWidget(d)
	return d
}

func (d *libraryRowDot) applyColor() {
	if d.active {
		d.circle.FillColor = libraryRowActiveColor
		d.circle.StrokeColor = libraryRowActiveColor
	} else {
		d.circle.FillColor = color.Transparent
		d.circle.StrokeColor = theme.Color(theme.ColorNameDisabled)
	}
	d.circle.StrokeWidth = 2
}

func (d *libraryRowDot) Tapped(_ *fyne.PointEvent) {
	if d.onTapped != nil {
		d.onTapped()
	}
}

func (d *libraryRowDot) CreateRenderer() fyne.WidgetRenderer {
	return &libraryRowDotRenderer{dot: d}
}

type libraryRowDotRenderer struct {
	dot *libraryRowDot
}

func (r *libraryRowDotRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.dot.circle}
}

func (r *libraryRowDotRenderer) MinSize() fyne.Size {
	return fyne.NewSize(libraryRowDotSize, libraryRowDotSize)
}

func (r *libraryRowDotRenderer) Layout(size fyne.Size) {
	d := size.Width
	if size.Height < d {
		d = size.Height
	}
	r.dot.circle.Resize(fyne.NewSize(d, d))
	r.dot.circle.Move(fyne.NewPos((size.Width-d)/2, (size.Height-d)/2))
}

func (r *libraryRowDotRenderer) Refresh() {
	r.dot.applyColor()
	r.dot.circle.Refresh()
	r.Layout(r.dot.Size())
	canvas.Refresh(r.dot)
}

func (r *libraryRowDotRenderer) Destroy() {}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test-quiet.ps1 ./internal/settings/... -run TestLibraryRowDot`
Expected: PASS (all 4 tests)

- [ ] **Step 5: Commit**

```bash
git add internal/settings/libraryrow.go internal/settings/libraryrow_test.go
git commit -m "$(cat <<'EOF'
Add libraryRowDot widget for the multi-library Settings list

A separately-tappable radio-dot indicator, split out from the row
body it'll sit inside of -- see the design doc's Interaction flows
section for why "stage as active" needs its own tap target distinct
from "select for viewing/renaming".

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
EOF
)"
```

---

## Task 3: `internal/settings` — `libraryRow` widget

**Files:**
- Modify: `internal/settings/libraryrow.go`
- Test: `internal/settings/libraryrow_test.go`

- [ ] **Step 1: Write failing tests**

Append to `internal/settings/libraryrow_test.go` (add `"longbox-reader/internal/config"` to the import block):

```go
func TestNewLibraryRow_ShowsNameAndPath(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, false, false, func() {}, func() {}, func() {})

	if r.nameLabel.Text != "Image" {
		t.Errorf("nameLabel.Text = %q, want %q", r.nameLabel.Text, "Image")
	}
	if want := `F:\Comics\Image`; r.pathLabel.Text != want {
		t.Errorf("pathLabel.Text = %q, want %q", r.pathLabel.Text, want)
	}
}

func TestNewLibraryRow_Active_DotIsActive(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, true, false, func() {}, func() {}, func() {})

	if !r.dot.active {
		t.Error("dot.active = false, want true")
	}
}

func TestNewLibraryRow_Editing_HighlightsBackground(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, false, true, func() {}, func() {}, func() {})

	if r.bg.FillColor != libraryRowEditingBackgroundColor {
		t.Errorf("bg.FillColor = %v, want %v (editing)", r.bg.FillColor, libraryRowEditingBackgroundColor)
	}
}

func TestNewLibraryRow_NotEditing_TransparentBackground(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, false, false, func() {}, func() {}, func() {})

	if r.bg.FillColor != color.Transparent {
		t.Errorf("bg.FillColor = %v, want transparent", r.bg.FillColor)
	}
}

func TestLibraryRow_TapBody_InvokesOnSelectOnly(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	var selected, activated, deleted bool
	r := newLibraryRow(lib, false, false,
		func() { activated = true },
		func() { selected = true },
		func() { deleted = true },
	)

	r.Tapped(&fyne.PointEvent{})

	if !selected {
		t.Error("onSelect was not called")
	}
	if activated || deleted {
		t.Error("tapping the row body also fired onActivate/onDelete, want only onSelect")
	}
}

func TestLibraryRow_TapDot_InvokesOnActivateOnly(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	var selected, activated, deleted bool
	r := newLibraryRow(lib, false, false,
		func() { activated = true },
		func() { selected = true },
		func() { deleted = true },
	)

	r.dot.Tapped(&fyne.PointEvent{})

	if !activated {
		t.Error("onActivate was not called")
	}
	if selected || deleted {
		t.Error("tapping the dot also fired onSelect/onDelete, want only onActivate")
	}
}

func TestLibraryRow_TapTrash_InvokesOnDeleteOnly(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	var selected, activated, deleted bool
	r := newLibraryRow(lib, false, false,
		func() { activated = true },
		func() { selected = true },
		func() { deleted = true },
	)

	r.trashBtn.Tapped(&fyne.PointEvent{})

	if !deleted {
		t.Error("onDelete was not called")
	}
	if selected || activated {
		t.Error("tapping the trash icon also fired onSelect/onActivate, want only onDelete")
	}
}

func TestLibraryRow_MinSize_IsNotCollapsed(t *testing.T) {
	_ = test.NewApp()
	lib := config.LibraryConfig{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}
	r := newLibraryRow(lib, false, false, func() {}, func() {}, func() {})
	min := r.MinSize()
	if min.Width < 2 || min.Height < 2 {
		t.Fatalf("MinSize() = %v, want a real size", min)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test-quiet.ps1 ./internal/settings/... -run TestLibraryRow_|TestNewLibraryRow_`
Expected: FAIL — `undefined: newLibraryRow`

- [ ] **Step 3: Implement `libraryRow`**

Append to `internal/settings/libraryrow.go` (add `"fyne.io/fyne/v2/container"` and `"longbox-reader/internal/config"` and `"longbox-reader/internal/firstrun"` to the import block):

```go
// libraryRowEditingBackgroundColor subtly highlights whichever row's
// Path/Name are currently loaded into the dialog's shared form fields --
// independent of libraryRowActiveColor, since viewing/renaming a library
// and staging it as active are two separate actions (see the design doc).
var libraryRowEditingBackgroundColor = color.NRGBA{R: 0x80, G: 0x80, B: 0x80, A: 0x28}

// libraryRow is one row in the Settings dialog's library list. Rows are
// immutable once built -- Dialog.refreshLibraryList discards and recreates
// the whole list from current state on any change, rather than mutating
// rows in place, so this widget has no Set* methods.
//
// Three independent tap targets, matching the design doc's Interaction
// flows section: the radio dot calls onActivate, the row body (name/path)
// calls onSelect, and the trash icon calls onDelete -- none of the three
// also triggers either of the others. This split exists because "view/
// rename a library" and "stage it as active" must stay independent:
// otherwise renaming a library that isn't currently active would always
// also stage it active, and Save would then unnecessarily reopen it.
type libraryRow struct {
	widget.BaseWidget
	onSelect func()

	dot       *libraryRowDot
	nameLabel *widget.Label
	pathLabel *widget.Label
	trashBtn  *widget.Button
	bg        *canvas.Rectangle
}

func newLibraryRow(lib config.LibraryConfig, active, editing bool, onActivate, onSelect, onDelete func()) *libraryRow {
	nameLabel := widget.NewLabel(lib.Name)
	nameLabel.TextStyle = fyne.TextStyle{Bold: true}
	pathLabel := widget.NewLabel(firstrun.DisplayPath(lib.Dir))
	pathLabel.Importance = widget.LowImportance

	trashBtn := widget.NewButtonWithIcon("", theme.DeleteIcon(), onDelete)
	trashBtn.Importance = widget.LowImportance

	bg := canvas.NewRectangle(color.Transparent)
	if editing {
		bg.FillColor = libraryRowEditingBackgroundColor
	}

	r := &libraryRow{
		onSelect:  onSelect,
		dot:       newLibraryRowDot(active, onActivate),
		nameLabel: nameLabel,
		pathLabel: pathLabel,
		trashBtn:  trashBtn,
		bg:        bg,
	}
	r.ExtendBaseWidget(r)
	return r
}

func (r *libraryRow) Tapped(_ *fyne.PointEvent) {
	if r.onSelect != nil {
		r.onSelect()
	}
}

func (r *libraryRow) CreateRenderer() fyne.WidgetRenderer {
	body := container.NewVBox(r.nameLabel, r.pathLabel)
	layout := container.NewBorder(nil, nil, r.dot, r.trashBtn, body)
	return &libraryRowRenderer{bg: r.bg, layout: layout}
}

type libraryRowRenderer struct {
	bg     *canvas.Rectangle
	layout *fyne.Container
}

func (rr *libraryRowRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{rr.bg, rr.layout}
}

func (rr *libraryRowRenderer) MinSize() fyne.Size {
	return rr.layout.MinSize()
}

func (rr *libraryRowRenderer) Layout(size fyne.Size) {
	rr.bg.Resize(size)
	rr.bg.Move(fyne.NewPos(0, 0))
	rr.layout.Resize(size)
	rr.layout.Move(fyne.NewPos(0, 0))
}

func (rr *libraryRowRenderer) Refresh() {
	rr.Layout(rr.layout.Size())
	canvas.Refresh(rr.bg)
}

func (rr *libraryRowRenderer) Destroy() {}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test-quiet.ps1 ./internal/settings/...`
Expected: `ok` (all libraryRow/libraryRowDot tests pass; existing settings_test.go tests still reference the pre-Task-4 `Show` signature so they still pass unaffected — this task doesn't touch settings.go)

- [ ] **Step 5: Commit**

```bash
git add internal/settings/libraryrow.go internal/settings/libraryrow_test.go
git commit -m "$(cat <<'EOF'
Add libraryRow widget for the multi-library Settings list

Composes libraryRowDot with name/path labels and a delete button via
container.NewBorder -- taps on the plain-text labels/background fall
through to the row's own Tapped (onSelect), while the dot and trash
button are real nested Tappable widgets that intercept their own taps
first, same hit-testing behavior every other custom widget in this
codebase already relies on.

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
EOF
)"
```

---

## Task 4: `internal/settings` — rewrite `Dialog`/`Show` for multi-library

This is one task rather than several because the pieces are tightly
coupled: `refreshLibraryList` wires up all three row callbacks
(`activateRow`/`selectRow`/`deleteRow`) at once, so there's no way to make
the file compile with only one of them implemented. Per this project's own
precedent for this class of change (the `library.New`/`reader.New` Options-
struct refactors earlier in this feature's history), this task replaces the
whole test file first (RED, as a bulk compile failure against the still-old
`Show` signature), then replaces the whole implementation (GREEN), rather
than alternating tiny steps that can't independently compile.

**Files:**
- Modify: `internal/settings/settings.go`
- Modify: `internal/settings/settings_test.go` (full replacement)

- [ ] **Step 1: Replace `internal/settings/settings_test.go` in full**

```go
package settings

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
)

func noopPick(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {}

func noopSave(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
}

func newWin(t *testing.T) fyne.Window {
	_ = test.NewApp()
	return test.NewTempWindow(t, widget.NewLabel(""))
}

// --- Construction / list rendering ---

func TestShow_MultiLibrary_RendersOneRowPerEntry(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}

	d := Show(win, libraries, libraries[1].Dir, false, false, false, noopPick, noopSave, func() {})

	if got := len(d.libraryListContainer.Objects); got != 2 {
		t.Fatalf("libraryListContainer has %d rows, want 2", got)
	}
}

func TestShow_MultiLibrary_ActiveRowDotIsActive(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}

	d := Show(win, libraries, libraries[1].Dir, false, false, false, noopPick, noopSave, func() {})

	row0 := d.libraryListContainer.Objects[0].(*libraryRow)
	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	if row0.dot.active {
		t.Error("row0 (Image) dot.active = true, want false (Manga is active)")
	}
	if !row1.dot.active {
		t.Error("row1 (Manga) dot.active = false, want true (it's the active library)")
	}
}

func TestShow_MultiLibrary_SeedsPathNameFromActiveEntry(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}

	d := Show(win, libraries, libraries[1].Dir, false, false, false, noopPick, noopSave, func() {})

	if want := `E:\Comics\Manga`; d.pathLabel.Text != want {
		t.Errorf("pathLabel.Text = %q, want %q", d.pathLabel.Text, want)
	}
	if d.nameEntry.Text != "Manga" {
		t.Errorf("nameEntry.Text = %q, want %q", d.nameEntry.Text, "Manga")
	}
}

func TestShow_MultiLibrary_SaveStartsEnabled(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	d := Show(win, libraries, libraries[0].Dir, false, false, false, noopPick, noopSave, func() {})

	if d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = true, want false (libraries is non-empty)")
	}
}

func TestShow_EmptyLibraries_ShowsPlaceholderAndDisabledSave(t *testing.T) {
	win := newWin(t)

	d := Show(win, nil, "", false, false, false, noopPick, noopSave, func() {})

	if got := len(d.libraryListContainer.Objects); got != 0 {
		t.Errorf("libraryListContainer has %d rows, want 0", got)
	}
	if d.pathLabel.Text != noLibrarySelected {
		t.Errorf("pathLabel.Text = %q, want %q", d.pathLabel.Text, noLibrarySelected)
	}
	if d.nameEntry.Text != "" {
		t.Errorf("nameEntry.Text = %q, want empty", d.nameEntry.Text)
	}
	if !d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = false, want true (libraries is empty)")
	}
}

func TestShow_SeedsHideDuplicateCheckFromCurrentValue(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	d := Show(win, libraries, libraries[0].Dir, true, false, false, noopPick, noopSave, func() {})

	if !d.hideDuplicateCheck.Checked {
		t.Error("hideDuplicateCheck.Checked = false, want true (seeded from currentHideDuplicateSeriesNames)")
	}
}

func TestShow_SeedsHideFileExtensionsCheckFromCurrentValue(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	d := Show(win, libraries, libraries[0].Dir, false, true, false, noopPick, noopSave, func() {})

	if !d.hideExtensionsCheck.Checked {
		t.Error("hideExtensionsCheck.Checked = false, want true (seeded from currentHideFileExtensions)")
	}
}

func TestShow_SeedsBlackBackgroundToggleFromCurrentValue(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	d := Show(win, libraries, libraries[0].Dir, false, false, true, noopPick, noopSave, func() {})

	if !d.blackBackgroundToggle.Toggled {
		t.Error("blackBackgroundToggle.Toggled = false, want true (seeded from currentBlackBackground)")
	}
}

// --- Select flow (row body tap) ---

func TestSelectRow_LoadsEntryIntoForm_WithoutTouchingActiveOrSave(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	d := Show(win, libraries, libraries[0].Dir, false, false, false, noopPick, noopSave, func() {})

	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.Tapped(&fyne.PointEvent{})

	if d.pathLabel.Text != `E:\Comics\Manga` {
		t.Errorf("pathLabel.Text = %q, want Manga's path", d.pathLabel.Text)
	}
	if d.nameEntry.Text != "Manga" {
		t.Errorf("nameEntry.Text = %q, want %q", d.nameEntry.Text, "Manga")
	}
	if d.activeDir != libraries[0].Dir {
		t.Errorf("activeDir = %q, want unchanged (%q) -- selecting a row must not activate it", d.activeDir, libraries[0].Dir)
	}
	if d.saveBtn.Disabled() {
		t.Error("saveBtn became disabled after selecting a row, want unchanged enabled state")
	}
}

func TestSelectRow_CommitsPendingEditOnPreviousRow(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	d := Show(win, libraries, libraries[0].Dir, false, false, false, noopPick, noopSave, func() {})

	d.nameEntry.SetText("My Comics")
	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.Tapped(&fyne.PointEvent{})

	if d.libraries[0].Name != "My Comics" {
		t.Errorf("libraries[0].Name = %q, want %q (edit committed before switching)", d.libraries[0].Name, "My Comics")
	}
}

// --- Activate flow (radio dot tap) ---

func TestActivateRow_MovesActiveDot_WithoutTouchingForm(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	// activeDir = editingDir = Manga at construction
	d := Show(win, libraries, libraries[1].Dir, false, false, false, noopPick, noopSave, func() {})

	row0 := d.libraryListContainer.Objects[0].(*libraryRow)
	row0.dot.Tapped(&fyne.PointEvent{})

	if d.activeDir != libraries[0].Dir {
		t.Errorf("activeDir = %q, want %q (Image, just activated)", d.activeDir, libraries[0].Dir)
	}
	if d.pathLabel.Text != `E:\Comics\Manga` || d.nameEntry.Text != "Manga" {
		t.Error("form fields changed after activating a row -- activate must not touch editingDir/the form")
	}
	if d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = true after activating a row, want false")
	}
}

// --- Add Library flow ---

func TestAddLibrary_ValidPick_AppendsSelectsAndActivates(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	var capturedOnChosen func(dir string)
	var gotStartDir string
	fakePick := func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
		gotStartDir = startDir
		capturedOnChosen = onChosen
	}

	d := Show(win, libraries, libraries[0].Dir, false, false, false, fakePick, noopSave, func() {})
	test.Tap(d.addLibBtn)

	if gotStartDir != libraries[0].Dir {
		t.Errorf("startDir = %q, want the active library's dir %q", gotStartDir, libraries[0].Dir)
	}
	if capturedOnChosen == nil {
		t.Fatal("tapping Add Library did not call pickLibrary")
	}
	capturedOnChosen(`E:\Comics\Manga\.yacreaderlibrary`)

	if len(d.libraries) != 2 {
		t.Fatalf("len(d.libraries) = %d, want 2", len(d.libraries))
	}
	if d.libraries[1].Name != "Manga" {
		t.Errorf("new entry Name = %q, want %q (derived from the picked folder)", d.libraries[1].Name, "Manga")
	}
	if d.editingDir != `E:\Comics\Manga\.yacreaderlibrary` {
		t.Error("editingDir was not set to the new entry")
	}
	if d.activeDir != `E:\Comics\Manga\.yacreaderlibrary` {
		t.Error("activeDir was not set to the new entry")
	}
	if d.pathLabel.Text != `E:\Comics\Manga` || d.nameEntry.Text != "Manga" {
		t.Error("form was not loaded with the new entry")
	}
	if got := len(d.libraryListContainer.Objects); got != 2 {
		t.Errorf("libraryListContainer has %d rows after Add, want 2", got)
	}
}

// TestAddLibrary_UsesActiveDirAsStartDir_EvenWhenEditingDirDiffers is the
// regression test for a bug caught during spec review: Add Library must
// start the picker at d.activeDir, not d.editingDir -- confirmed here by
// diverging the two (select a different row without activating it) before
// tapping Add.
func TestAddLibrary_UsesActiveDirAsStartDir_EvenWhenEditingDirDiffers(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	var gotStartDir string
	fakePick := func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
		gotStartDir = startDir
	}

	// activeDir = editingDir = Image at construction
	d := Show(win, libraries, libraries[0].Dir, false, false, false, fakePick, noopSave, func() {})
	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.Tapped(&fyne.PointEvent{}) // selects (not activates) Manga -- editingDir now diverges from activeDir

	test.Tap(d.addLibBtn)

	if gotStartDir != libraries[0].Dir {
		t.Errorf("startDir = %q, want the active dir %q, not the merely-selected editingDir", gotStartDir, libraries[0].Dir)
	}
}

func TestAddLibrary_DuplicateDir_LeavesListUnchanged(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	var capturedOnChosen func(dir string)
	fakePick := func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()) {
		capturedOnChosen = onChosen
	}

	d := Show(win, libraries, libraries[0].Dir, false, false, false, fakePick, noopSave, func() {})
	test.Tap(d.addLibBtn)
	capturedOnChosen(libraries[0].Dir) // pick the folder that's already added

	if len(d.libraries) != 1 {
		t.Errorf("len(d.libraries) = %d, want 1 (duplicate rejected)", len(d.libraries))
	}
	if d.editingDir != libraries[0].Dir || d.activeDir != libraries[0].Dir {
		t.Error("editingDir/activeDir changed after a rejected duplicate pick")
	}
}

// --- Delete flow ---

func TestDeleteRow_NonSelectedRow_LeavesStateUntouched(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
		{Name: "Sandman", Dir: `D:\Comics\Sandman\.yacreaderlibrary`},
	}
	d := Show(win, libraries, libraries[0].Dir, false, false, false, noopPick, noopSave, func() {})

	row2 := d.libraryListContainer.Objects[2].(*libraryRow)
	row2.trashBtn.Tapped(&fyne.PointEvent{})

	if len(d.libraries) != 2 {
		t.Fatalf("len(d.libraries) = %d, want 2", len(d.libraries))
	}
	if d.editingDir != libraries[0].Dir || d.activeDir != libraries[0].Dir {
		t.Error("editingDir/activeDir changed after deleting an unrelated row")
	}
}

func TestDeleteRow_EditingAndActiveRow_LastOne_ResetsToEmptyPlaceholder(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}
	d := Show(win, libraries, libraries[0].Dir, false, false, false, noopPick, noopSave, func() {})

	row0 := d.libraryListContainer.Objects[0].(*libraryRow)
	row0.trashBtn.Tapped(&fyne.PointEvent{})

	if len(d.libraries) != 0 {
		t.Fatalf("len(d.libraries) = %d, want 0", len(d.libraries))
	}
	if d.editingDir != "" || d.activeDir != "" {
		t.Errorf("editingDir=%q activeDir=%q, want both empty after deleting the last library", d.editingDir, d.activeDir)
	}
	if d.pathLabel.Text != noLibrarySelected {
		t.Errorf("pathLabel.Text = %q, want %q", d.pathLabel.Text, noLibrarySelected)
	}
	if d.nameEntry.Text != "" {
		t.Errorf("nameEntry.Text = %q, want empty", d.nameEntry.Text)
	}
	if !d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = false, want true (no libraries left)")
	}
}

func TestDeleteRow_EditingAndActiveRow_FallsBackBothToFirstRemaining(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	// editingDir = activeDir = Manga at construction
	d := Show(win, libraries, libraries[1].Dir, false, false, false, noopPick, noopSave, func() {})

	row1 := d.libraryListContainer.Objects[1].(*libraryRow)
	row1.trashBtn.Tapped(&fyne.PointEvent{})

	if d.editingDir != libraries[0].Dir {
		t.Errorf("editingDir = %q, want %q (first remaining)", d.editingDir, libraries[0].Dir)
	}
	if d.activeDir != libraries[0].Dir {
		t.Errorf("activeDir = %q, want %q (first remaining)", d.activeDir, libraries[0].Dir)
	}
	if d.pathLabel.Text != `F:\Comics\Image` || d.nameEntry.Text != "Image" {
		t.Error("form was not reloaded with the fallback entry")
	}
	if d.saveBtn.Disabled() {
		t.Error("saveBtn.Disabled() = true, want false (one library remains)")
	}
}

// --- Save / Cancel ---

func TestSave_CommitsPendingEditAndInvokesOnSaveWithFinalState(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{
		{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`},
		{Name: "Manga", Dir: `E:\Comics\Manga\.yacreaderlibrary`},
	}
	var gotLibs []config.LibraryConfig
	var gotActive string
	onSave := func(libs []config.LibraryConfig, active string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
		gotLibs, gotActive = libs, active
	}

	// editingDir = activeDir = Manga at construction
	d := Show(win, libraries, libraries[1].Dir, false, false, false, noopPick, onSave, func() {})
	d.nameEntry.SetText("My Manga")
	test.Tap(d.saveBtn)

	if len(gotLibs) != 2 || gotLibs[1].Name != "My Manga" {
		t.Errorf("onSave's libraries = %+v, want Manga's name updated to %q", gotLibs, "My Manga")
	}
	if gotActive != libraries[1].Dir {
		t.Errorf("onSave's activeDir = %q, want %q", gotActive, libraries[1].Dir)
	}
}

func TestSave_InvokesOnSaveWithCheckboxAndToggleValues(t *testing.T) {
	win := newWin(t)
	libraries := []config.LibraryConfig{{Name: "Image", Dir: `F:\Comics\Image\.yacreaderlibrary`}}

	var gotHideDup, gotHideExt, gotBlack bool
	onSave := func(libs []config.LibraryConfig, active string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
		gotHideDup, gotHideExt, gotBlack = hideDuplicateSeriesNames, hideFileExtensions, blackBackground
	}

	d := Show(win, libraries, libraries[0].Dir, false, false, false, noopPick, onSave, func() {})
	d.hideDuplicateCheck.SetChecked(true)
	d.hideExtensionsCheck.SetChecked(true)
	d.blackBackgroundToggle.SetToggled(true)
	test.Tap(d.saveBtn)

	if !gotHideDup || !gotHideExt || !gotBlack {
		t.Errorf("onSave(hideDup=%v, hideExt=%v, black=%v), want all true", gotHideDup, gotHideExt, gotBlack)
	}
}

func TestCancel_InvokesOnCancel(t *testing.T) {
	win := newWin(t)

	var called bool
	d := Show(win, nil, "", false, false, false, noopPick, noopSave, func() { called = true })
	test.Tap(d.cancelBtn)

	if !called {
		t.Error("tapping Cancel did not invoke onCancel")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail to compile**

Run: `.\test-quiet.ps1 ./internal/settings/...`
Expected: FAIL — build errors (`Show` still has the old signature; `d.libraryListContainer`/`d.libraries`/`d.editingDir`/`d.activeDir`/`d.addLibBtn` don't exist yet on `Dialog`)

- [ ] **Step 3: Replace `internal/settings/settings.go` in full**

```go
// Package settings implements the Library Settings dialog: a list of
// configured libraries (add/rename/delete, and which one is staged to
// become active), plus per-app settings that apply regardless of which
// library is active (hide-duplicate-series-names, hide-file-extensions,
// background color).
package settings

import (
	"fmt"
	"path/filepath"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/config"
	"longbox-reader/internal/firstrun"
)

// noLibrarySelected is shown in the path label when no library is
// configured yet (first run, or every library has been deleted from the
// staged list before Save).
const noLibrarySelected = "No library selected"

// Dialog is the handle Show returns for a shown Settings dialog. Its
// unexported fields let tests read staged state and drive button/row taps
// directly, the same way internal/library/view_test.go reads a *View's
// fields.
type Dialog struct {
	win         fyne.Window
	pickLibrary func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func())
	onSave      func(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool)
	onCancel    func()

	dialog                *dialog.CustomDialog
	pathLabel             *widget.Label
	nameEntry             *widget.Entry
	addLibBtn             *widget.Button
	hideDuplicateCheck    *widget.Check
	hideExtensionsCheck   *widget.Check
	blackBackgroundToggle *toggleSwitch
	saveBtn               *widget.Button
	cancelBtn             *widget.Button
	libraryListContainer  *fyne.Container

	libraries  []config.LibraryConfig // staged; local copy, mutated by Add/Delete/rename
	editingDir string                 // Dir of the entry loaded into pathLabel/nameEntry
	activeDir  string                 // Dir of the entry staged to become active on Save
}

// Show builds and displays a modal Settings dialog over win.
//
// libraries/activeDir describe the presently-configured state: libraries
// is copied into the dialog's own staged list (Add/Delete/rename only
// affect that copy until Save), and activeDir seeds both editingDir
// (which entry's Path/Name show in the form) and activeDir (which entry
// is staged to become active). An empty libraries slice means first run
// -- the list renders empty and Save starts disabled.
//
// Viewing/renaming a library (tapping its row body) and staging it as
// active (tapping its radio dot) are independent actions -- see
// libraryRow's doc comment and
// docs/superpowers/specs/2026-08-14-multi-library-config-design.md's
// Interaction flows section for why.
//
// pickLibrary is firstrun.PickLibrary in production, injected so tests
// can fake the folder-picker without touching the real OS dialog. Add
// Library calls it with activeDir (not editingDir) as startDir, so the
// picker opens already browsing near the currently-active library
// regardless of which row merely happens to be selected for viewing.
//
// onSave is called with the staged (libraries, activeDir,
// hideDuplicateSeriesNames, hideFileExtensions, blackBackground) when
// Save is pressed; the dialog does not persist or apply anything itself.
// onCancel is called when Cancel is pressed, unconditionally -- the
// caller decides what that means.
func Show(
	win fyne.Window,
	libraries []config.LibraryConfig,
	activeDir string,
	currentHideDuplicateSeriesNames bool,
	currentHideFileExtensions bool,
	currentBlackBackground bool,
	pickLibrary func(win fyne.Window, startDir string, onChosen func(dir string), onCancelled func()),
	onSave func(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool),
	onCancel func(),
) *Dialog {
	d := &Dialog{
		win:         win,
		pickLibrary: pickLibrary,
		onSave:      onSave,
		onCancel:    onCancel,
		libraries:   append([]config.LibraryConfig(nil), libraries...),
		editingDir:  activeDir,
		activeDir:   activeDir,
	}

	d.pathLabel = widget.NewLabel(noLibrarySelected)
	d.nameEntry = widget.NewEntry()
	d.loadEditingFields()

	d.hideExtensionsCheck = widget.NewCheck("Hide file extensions on issues", nil)
	d.hideExtensionsCheck.SetChecked(currentHideFileExtensions)

	d.hideDuplicateCheck = widget.NewCheck("Hide duplicate series names on issues", nil)
	d.hideDuplicateCheck.SetChecked(currentHideDuplicateSeriesNames)

	d.blackBackgroundToggle = newToggleSwitch(currentBlackBackground, nil)

	d.saveBtn = widget.NewButton("Save", func() {
		d.commitEditingName()
		d.dialog.Hide()
		d.onSave(d.libraries, d.activeDir, d.hideDuplicateCheck.Checked, d.hideExtensionsCheck.Checked, d.blackBackgroundToggle.Toggled)
	})
	if len(d.libraries) == 0 {
		d.saveBtn.Disable()
	}

	d.cancelBtn = widget.NewButton("Cancel", func() {
		d.dialog.Hide()
		d.onCancel()
	})

	d.addLibBtn = widget.NewButton("Add Library", func() {
		d.pickLibrary(d.win, d.activeDir, d.onLibraryPicked, func() {})
	})

	d.libraryListContainer = container.NewVBox()
	d.refreshLibraryList()

	bgRow := container.NewHBox(widget.NewLabel("White"), d.blackBackgroundToggle, widget.NewLabel("Black"))
	content := widget.NewForm(
		widget.NewFormItem("Libraries", container.NewVBox(d.libraryListContainer, d.addLibBtn)),
		widget.NewFormItem("Path", d.pathLabel),
		widget.NewFormItem("Name", d.nameEntry),
		widget.NewFormItem("", d.hideExtensionsCheck),
		widget.NewFormItem("", d.hideDuplicateCheck),
		widget.NewFormItem("Background color", bgRow),
	)

	d.dialog = dialog.NewCustomWithoutButtons("Settings", content, win)
	d.dialog.SetButtons([]fyne.CanvasObject{d.cancelBtn, d.saveBtn})
	d.dialog.Show()

	return d
}

// commitEditingName writes d.nameEntry.Text into whichever entry in
// d.libraries matches d.editingDir. A no-op if d.editingDir doesn't match
// any entry (e.g. the list is currently empty, or the matching entry was
// just deleted).
func (d *Dialog) commitEditingName() {
	for i := range d.libraries {
		if d.libraries[i].Dir == d.editingDir {
			d.libraries[i].Name = d.nameEntry.Text
			return
		}
	}
}

// loadEditingFields populates d.pathLabel/d.nameEntry from whichever
// entry in d.libraries matches d.editingDir, or shows the empty
// placeholder if none matches (d.editingDir == "", i.e. the list is
// empty).
func (d *Dialog) loadEditingFields() {
	for _, lib := range d.libraries {
		if lib.Dir == d.editingDir {
			d.pathLabel.SetText(firstrun.DisplayPath(lib.Dir))
			d.nameEntry.SetText(lib.Name)
			return
		}
	}
	d.pathLabel.SetText(noLibrarySelected)
	d.nameEntry.SetText("")
}

// selectRow is the Select flow: commits any in-progress edit, then loads
// dir's entry into the form. Wired as onSelect for each row's body. Does
// not touch d.activeDir -- see Dialog's doc comment.
func (d *Dialog) selectRow(dir string) {
	d.commitEditingName()
	d.editingDir = dir
	d.loadEditingFields()
	d.refreshLibraryList()
}

// activateRow is the Activate flow: stages dir as the library that
// becomes active on Save. Wired as onActivate for each row's radio dot.
// Does not touch d.editingDir/the form fields -- see Dialog's doc
// comment.
func (d *Dialog) activateRow(dir string) {
	d.activeDir = dir
	d.saveBtn.Enable()
	d.refreshLibraryList()
}

// deleteRow is the Delete flow: removes dir's entry from d.libraries,
// then independently falls back d.editingDir and d.activeDir if either
// pointed at the deleted entry -- the two can coincide or differ, and are
// handled independently either way.
func (d *Dialog) deleteRow(dir string) {
	for i, lib := range d.libraries {
		if lib.Dir == dir {
			d.libraries = append(d.libraries[:i], d.libraries[i+1:]...)
			break
		}
	}
	if d.editingDir == dir {
		if len(d.libraries) > 0 {
			d.editingDir = d.libraries[0].Dir
		} else {
			d.editingDir = ""
		}
		d.loadEditingFields()
	}
	if d.activeDir == dir {
		if len(d.libraries) > 0 {
			d.activeDir = d.libraries[0].Dir
		} else {
			d.activeDir = ""
		}
	}
	if len(d.libraries) == 0 {
		d.saveBtn.Disable()
	}
	d.refreshLibraryList()
}

// refreshLibraryList rebuilds d.libraryListContainer's rows from
// d.libraries/d.editingDir/d.activeDir. Rows are immutable once built
// (see libraryRow's doc comment), so any change to the list or either
// piece of staged selection state means discarding and recreating every
// row rather than mutating one in place.
func (d *Dialog) refreshLibraryList() {
	d.libraryListContainer.RemoveAll()
	for _, lib := range d.libraries {
		lib := lib
		row := newLibraryRow(lib, lib.Dir == d.activeDir, lib.Dir == d.editingDir,
			func() { d.activateRow(lib.Dir) },
			func() { d.selectRow(lib.Dir) },
			func() { d.deleteRow(lib.Dir) },
		)
		d.libraryListContainer.Add(row)
	}
}

// onLibraryPicked is pickLibrary's onChosen callback for Add Library. A
// duplicate Dir (already in d.libraries) is rejected with an error
// dialog, staged state left untouched. A valid new pick is appended, then
// staged as both editingDir and activeDir -- a freshly added library is
// immediately ready to rename and becomes the one that'll go active on
// Save, matching the single-library dialog's old "a fresh pick
// immediately stages and enables Save" behavior.
func (d *Dialog) onLibraryPicked(dir string) {
	for _, lib := range d.libraries {
		if lib.Dir == dir {
			dialog.ShowError(fmt.Errorf("%q is already added", firstrun.DisplayPath(dir)), d.win)
			return
		}
	}
	name := filepath.Base(firstrun.DisplayPath(dir))
	d.libraries = append(d.libraries, config.LibraryConfig{Name: name, Dir: dir})
	d.editingDir = dir
	d.activeDir = dir
	d.loadEditingFields()
	d.saveBtn.Enable()
	d.refreshLibraryList()
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test-quiet.ps1 ./internal/settings/...`
Expected: `ok`, every test passes

- [ ] **Step 5: `go vet` and `gofmt`**

Run: `.\verify.ps1`
Expected: clean build, `go vet` clean, `gofmt -l .` prints nothing, all tests pass (this also re-confirms `internal/config`/`internal/settings`/`internal/library` together, and that nothing elsewhere in the repo references the old `settings.Show`/`Dialog` shapes yet -- `cmd/longbox-reader/main.go` is not updated until Task 5, so expect `verify.ps1` to report a build failure in `cmd/longbox-reader` at this point; that's expected and resolved by Task 5, not a sign of a problem in this task)

- [ ] **Step 6: Commit**

```bash
git add internal/settings/settings.go internal/settings/settings_test.go
git commit -m "$(cat <<'EOF'
Rewrite Settings dialog for multi-library support

Show()/Dialog now work with the full configured library list instead
of a single active one: a new library list (add/rename/delete/select-
active), backed by two independent pieces of staged state -- which
row is loaded into the Path/Name form (editingDir) and which row will
become active on Save (activeDir). cmd/longbox-reader/main.go is
updated to match in the next commit.

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
EOF
)"
```

---

## Task 5: `cmd/longbox-reader/main.go` — wiring

**Files:**
- Modify: `cmd/longbox-reader/main.go`

- [ ] **Step 1: Rewrite `openLibrary`**

Replace (matched by exact code text below, not line numbers -- this block runs from `openLibrary`'s doc comment through the end of `renameLibrary`, roughly lines 46-103 as of this plan's writing):

```go
// openLibrary opens dir as the active library: a new enginestate.State (a
// new set of SQLite connections against dir's library.ydb/progress.db),
// closing the old one only once the new one has succeeded. Called only
// when dir is actually new (a fresh pick, or the very first library ever
// configured) -- openSettings' branch below is what keeps a rename-only
// Save from reaching this path, since briefly holding two sets of
// connections open against the *same* files, or rebuilding libraryView
// (discarding its unreadFirst/scroll state), would both be pointless for
// a change that never touched the actual library content.
func (a *application) openLibrary(dir, name string) {
	progressPath := filepath.Join(filepath.Dir(a.configPath), "progress.db")
	state, err := enginestate.Open(dir, progressPath)
	if err != nil {
		dialog.ShowError(err, a.win)
		return
	}
	if a.state != nil {
		a.state.Close()
	}
	a.state = state
	var currentDir string
	if len(a.cfg.Libraries) > 0 {
		currentDir = a.cfg.Libraries[0].Dir
	}
	if dir != currentDir {
		// Switching to a different library: the saved folder path belongs
		// to the previous one and is meaningless (or, worse, coincidentally
		// valid but wrong) here.
		a.cfg.LastFolderPath = ""
	}
	a.cfg.Libraries = []config.LibraryConfig{{Name: name, Dir: dir}}
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
	a.libraryView = library.New(a.win, a.worker, a.state, library.Options{
		OnSettings:               a.openSettings,
		OnOpenComic:              a.onOpenComic,
		InitialFolderPath:        a.cfg.LastFolderPath,
		OnFolderChanged:          a.onFolderChanged,
		HideDuplicateSeriesNames: a.cfg.HideDuplicateSeriesNames,
		HideFileExtensions:       a.cfg.HideFileExtensions,
		BlackBackground:          a.cfg.LibraryBlackBackground,
		LibraryName:              name,
		OnToggleFullScreen:       a.toggleFullScreen,
	})
	a.win.SetContent(a.libraryView.CanvasObject())
	applyTitleBarDarkMode(a.cfg.LibraryBlackBackground)
}

// renameLibrary updates just the active library's friendly name, without
// touching a.state or rebuilding a.libraryView -- see openLibrary's doc
// comment for why that matters.
func (a *application) renameLibrary(name string) {
	a.cfg.Libraries[0].Name = name
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
}
```

with:

```go
// openLibrary opens dir as the active library: a new enginestate.State (a
// new set of SQLite connections against dir's library.ydb/progress.db),
// closing the old one only once the new one has succeeded, then rebuilds
// libraryView. Callers are responsible for staging a.cfg.Libraries (and
// resetting a.cfg.LastFolderPath, if switching to a genuinely different
// library) before calling this -- openLibrary itself only sets
// a.cfg.ActiveLibraryDir = dir and persists, since "did the active
// library actually change" is something only a caller comparing before/
// after values can answer (see openSettings and main()'s startup block,
// its two callers).
func (a *application) openLibrary(dir, name string) {
	progressPath := filepath.Join(filepath.Dir(a.configPath), "progress.db")
	state, err := enginestate.Open(dir, progressPath)
	if err != nil {
		dialog.ShowError(err, a.win)
		return
	}
	if a.state != nil {
		a.state.Close()
	}
	a.state = state
	a.cfg.ActiveLibraryDir = dir
	if err := config.Save(a.configPath, a.cfg); err != nil {
		dialog.ShowError(err, a.win)
	}
	a.libraryView = library.New(a.win, a.worker, a.state, library.Options{
		OnSettings:               a.openSettings,
		OnOpenComic:              a.onOpenComic,
		InitialFolderPath:        a.cfg.LastFolderPath,
		OnFolderChanged:          a.onFolderChanged,
		HideDuplicateSeriesNames: a.cfg.HideDuplicateSeriesNames,
		HideFileExtensions:       a.cfg.HideFileExtensions,
		BlackBackground:          a.cfg.LibraryBlackBackground,
		LibraryName:              name,
		OnToggleFullScreen:       a.toggleFullScreen,
	})
	a.win.SetContent(a.libraryView.CanvasObject())
	applyTitleBarDarkMode(a.cfg.LibraryBlackBackground)
}
```

(`renameLibrary` is deleted outright -- its job is folded into `openSettings` below.)

- [ ] **Step 2: Rewrite `openSettings`**

Replace:

```go
// openSettings shows the Settings dialog (see internal/settings), wired
// as library.View's onSettings callback -- the gear icon's only action --
// and also called directly from main() in place of a direct picker call
// when no library is configured yet, so first run and later changes go
// through the same dialog.
func (a *application) openSettings() {
	current := config.LibraryConfig{}
	hasExisting := len(a.cfg.Libraries) > 0
	if hasExisting {
		current = a.cfg.Libraries[0]
	}
	settings.Show(a.win, current, hasExisting, a.cfg.HideDuplicateSeriesNames, a.cfg.HideFileExtensions, a.cfg.LibraryBlackBackground, firstrun.PickLibrary,
		func(name, dir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
			a.cfg.HideDuplicateSeriesNames = hideDuplicateSeriesNames
			a.cfg.HideFileExtensions = hideFileExtensions
			a.cfg.LibraryBlackBackground = blackBackground
			if hasExisting && dir == current.Dir {
				a.renameLibrary(name)
			} else {
				a.openLibrary(dir, name)
			}
			if a.libraryView != nil {
				a.libraryView.SetHideDuplicateSeriesNames(hideDuplicateSeriesNames)
				a.libraryView.SetHideFileExtensions(hideFileExtensions)
				a.libraryView.SetBlackBackground(blackBackground)
				a.libraryView.SetLibraryName(name)
			}
			applyTitleBarDarkMode(a.cfg.LibraryBlackBackground)
		},
		func() {
			if !hasExisting {
				a.quit()
			}
		},
	)
}
```

with:

```go
// openSettings shows the Settings dialog (see internal/settings), wired
// as library.View's onSettings callback -- the gear icon's only action --
// and also called directly from main() in place of a direct picker call
// when no library is configured yet, so first run and later changes go
// through the same dialog.
func (a *application) openSettings() {
	previousActiveDir := a.cfg.ActiveLibraryDir
	settings.Show(a.win, a.cfg.Libraries, previousActiveDir,
		a.cfg.HideDuplicateSeriesNames, a.cfg.HideFileExtensions, a.cfg.LibraryBlackBackground,
		firstrun.PickLibrary,
		func(libraries []config.LibraryConfig, activeDir string, hideDuplicateSeriesNames bool, hideFileExtensions bool, blackBackground bool) {
			a.cfg.HideDuplicateSeriesNames = hideDuplicateSeriesNames
			a.cfg.HideFileExtensions = hideFileExtensions
			a.cfg.LibraryBlackBackground = blackBackground
			a.cfg.Libraries = libraries

			if activeDir != previousActiveDir {
				// activeDir must be set before ActiveLibrary() resolves
				// below -- that helper reads a.cfg.ActiveLibraryDir, so
				// resolving it first would still return the outgoing
				// library, not the newly-selected one.
				a.cfg.ActiveLibraryDir = activeDir
				a.cfg.LastFolderPath = ""
				lib, _ := a.cfg.ActiveLibrary()
				a.openLibrary(lib.Dir, lib.Name)
			} else {
				a.cfg.ActiveLibraryDir = activeDir
				if err := config.Save(a.configPath, a.cfg); err != nil {
					dialog.ShowError(err, a.win)
				}
				if a.libraryView != nil {
					lib, _ := a.cfg.ActiveLibrary()
					a.libraryView.SetHideDuplicateSeriesNames(hideDuplicateSeriesNames)
					a.libraryView.SetHideFileExtensions(hideFileExtensions)
					a.libraryView.SetBlackBackground(blackBackground)
					a.libraryView.SetLibraryName(lib.Name)
				}
			}
			applyTitleBarDarkMode(a.cfg.LibraryBlackBackground)
		},
		func() {
			if len(a.cfg.Libraries) == 0 {
				a.quit()
			}
		},
	)
}
```

- [ ] **Step 3: Update the startup block**

In `main()`, replace:

```go
	if len(cfg.Libraries) > 0 {
		lib := cfg.Libraries[0]
		a.openLibrary(lib.Dir, lib.Name)
	} else {
```

with:

```go
	if lib, ok := cfg.ActiveLibrary(); ok {
		a.openLibrary(lib.Dir, lib.Name)
	} else {
```

(The rest of that `if`/`else` block, including the new-install seeding branch, is unchanged.)

- [ ] **Step 4: Build**

Run: `.\verify.ps1`
Expected: clean build, `go vet` clean, `gofmt -l .` prints nothing, all tests pass across the whole repo

- [ ] **Step 5: Commit**

```bash
git add cmd/longbox-reader/main.go
git commit -m "$(cat <<'EOF'
Wire main.go to the multi-library Settings dialog

openLibrary no longer stomps a.cfg.Libraries to a single entry --
callers stage the full list themselves. renameLibrary is removed;
openSettings' onSave closure now branches on whether the staged
activeDir actually changed, reopening the engine only when it did.
Startup resolves the library to open via Config.ActiveLibrary()
instead of Libraries[0].

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
EOF
)"
```

---

## Task 6: Manual GUI verification

**Files:** none (verification only)

- [ ] **Step 1: Build and launch**

```powershell
New-Item -ItemType Directory -Force scratch | Out-Null
.\build-gui.ps1
.\run-gui.ps1 -LogPath scratch\gui.log
```

- [ ] **Step 2: Screenshot the Settings dialog**

Use `send-keys.ps1`/`screenshot.ps1` to open Settings (the gear icon) and capture the library list -- confirm visually: the active library's row shows a filled red dot, the row currently loaded into Path/Name (initially the same one) has a subtle highlighted background, and an "Add Library" button sits below the list.

- [ ] **Step 3: Rename a non-active library, confirm no reload**

If only one library is configured, this step needs a second real `.yacreaderlibrary` folder to add first (see Step 4). With at least two libraries configured: tap a non-active row's body (highlight moves, dot doesn't), edit the Name field, tap Save. Confirm: the Library view does **not** flicker/reload (still showing the same folder/scroll position), and reopening Settings shows the renamed library in the list with the same library still active (dot unchanged).

- [ ] **Step 4: Add a second library and switch to it**

Tap "Add Library", pick a different `.yacreaderlibrary` folder (ask the user for a path if none is already known -- this can't be determined from the repo alone), confirm it's appended to the list and its dot is filled (auto-activated). Tap Save. Confirm the engine reopens -- the Library view now shows the new library's content. (`LibraryBlackBackground` is a single global setting, not per-library, so the title bar/background color won't change from this switch alone -- that's expected, not a bug to chase.)

- [ ] **Step 5: Delete the active library**

With at least two libraries configured, open Settings, tap the trash icon on the currently-active row. Confirm the dot moves to the remaining entry and Save stays enabled. Tap Save. Confirm the engine reopens against the fallback library.

- [ ] **Step 6: Delete down to the last library**

Open Settings, delete every row except one. Confirm Save stays enabled with one remaining. Delete that last one too. Confirm: the list is empty, Path shows "No library selected", Name is blank, and Save is disabled -- it cannot be pressed until "Add Library" is used again. Tap Cancel to back out without actually losing the real configured library (Cancel discards all staged changes, per design).

- [ ] **Step 7: Stop the GUI**

```powershell
.\stop-gui.ps1
```

No commit for this task -- it's verification only, not a code change.

**Note on this task's coverage:** the unit tests added in Task 4 exercise the dot/row-body/trash three-way tap-target split only via direct `.Tapped()` calls on the Go objects, not real driver-level hit-testing at specific pixel coordinates -- and this repo's `send-keys.ps1` only drives keyboard input, not mouse clicks. So this task's screenshot-based checks confirm layout but can't script-verify that clicking each of the three regions actually routes to the right one; do at least one manual mouse pass (actually clicking the dot vs. the row body vs. the trash icon) outside the scripted steps above.

---

## Task 7: Close out todo.md

**Files:**
- Modify: `todo.md`

- [ ] **Step 1: Check off item 3**

In `todo.md`, change:

```
- [ ] Add a way to store multiple libraries in our config. This means that the library settings will need a new display list for libraries and the ability to add, rename, delete (only from this app) multiple libraries. For now we can just select the active library here.
```

to:

```
- [x] Add a way to store multiple libraries in our config. This means that the library settings will need a new display list for libraries and the ability to add, rename, delete (only from this app) multiple libraries. For now we can just select the active library here.
```

- [ ] **Step 2: Commit**

```bash
git add todo.md
git commit -m "$(cat <<'EOF'
Check off todo item 3 (multi-library config support)

Co-Authored-By: Claude Sonnet 5 <noreply@anthropic.com>
EOF
)"
```
