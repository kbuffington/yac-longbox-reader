# Dialog Shell Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace Fyne's `dialog.CustomDialog` chrome (fixed-size title, always-centered buttons, neither
overridable through its public API) with a new `internal/dialogshell` package built directly on
`widget.NewModalPopUp`, giving a larger/clearly-separated title and a right-aligned button row. Migrate
the Reading Settings dialog to it.

**Architecture:** `internal/dialogshell.New(title, content, win) *Shell` builds a `widget.PopUp` whose
content is a layout the shell fully owns (title row, passed-through content, button row), replacing
`dialog.NewCustomWithoutButtons(title, content, win)` at the one call site that migrates in this plan.
`Shell.SetButtons`/`Show`/`Hide` mirror `dialog.CustomDialog`'s existing call shape exactly, so the
migration is a near drop-in swap.

**Tech Stack:** Go, Fyne v2.8.0 (`widget.PopUp`, `container.NewBorder`, `layout.NewCustomPaddedLayout`,
`container.NewThemeOverride`).

**Spec:** `docs/superpowers/specs/2026-08-19-dialog-shell-design.md`

---

### Task 1: `internal/dialogshell` package

**Files:**
- Create: `internal/dialogshell/dialogshell.go`
- Create: `internal/dialogshell/dialogshell_test.go`

- [ ] **Step 1: Write the failing tests**

Create `internal/dialogshell/dialogshell_test.go`:

```go
package dialogshell

import (
	"math"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// TestSizedTextTheme_Size_RedirectsTextToTitleTextSize and
// TestSizedTextTheme_Size_PassesThroughOtherNames mirror the shape of
// internal/settings/bookmarksdialog_test.go's TestSizedTextTheme_Size_
// RedirectsTextToGivenSize/TestSizedTextTheme_Size_PassesThroughOtherNames
// for its own sizedTextTheme -- same redirect-one-lookup-through-the-embedded-
// Theme shape, this package's own duplicate per the design doc.
func TestSizedTextTheme_Size_RedirectsTextToTitleTextSize(t *testing.T) {
	base := theme.DefaultTheme()
	st := sizedTextTheme{base, TitleTextSize}

	if got := st.Size(theme.SizeNameText); got != TitleTextSize {
		t.Errorf("Size(SizeNameText) = %v, want %v", got, TitleTextSize)
	}
}

func TestSizedTextTheme_Size_PassesThroughOtherNames(t *testing.T) {
	base := theme.DefaultTheme()
	st := sizedTextTheme{base, TitleTextSize}

	got := st.Size(theme.SizeNamePadding)
	want := base.Size(theme.SizeNamePadding)
	if got != want {
		t.Errorf("Size(SizeNamePadding) = %v, want unchanged %v", got, want)
	}
}

func TestNew_TitleLabel_TextAndBoldStyle(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	s := New("My Title", widget.NewLabel("body"), win)

	if s.titleLabel.Text != "My Title" {
		t.Errorf("titleLabel.Text = %q, want %q", s.titleLabel.Text, "My Title")
	}
	if !s.titleLabel.TextStyle.Bold {
		t.Error("titleLabel.TextStyle.Bold = false, want true")
	}
}

// TestShell_SetButtons_RightAlignsButtonRow confirms the button row sits
// flush against the dialog's right edge (within its own padded content
// width), not centered the way Fyne's built-in dialog.CustomDialog
// always positions its buttons -- this is the whole point of this
// package. Verified via real layout math (container.NewBorder's right
// slot is moved to size.Width-rightWidth with no extra padding on that
// edge -- confirmed against fyne's own layout/borderlayout.go), not
// just structural presence.
func TestShell_SetButtons_RightAlignsButtonRow(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	s := New("Title", widget.NewLabel("body"), win)
	btn := widget.NewButton("Close", func() {})
	s.SetButtons([]fyne.CanvasObject{btn})

	const dialogWidth = float32(400)
	s.popup.Content.Resize(fyne.NewSize(dialogWidth, 300))

	availableWidth := dialogWidth - 2*outerPadding
	rowWidth := s.buttonsRow.Size().Width
	wantX := availableWidth - rowWidth
	gotX := s.buttonsRow.Position().X
	if math.Abs(float64(gotX-wantX)) > 0.5 {
		t.Errorf("buttonsRow.Position().X = %v, want %v (right-aligned within available width %v)", gotX, wantX, availableWidth)
	}
}

// TestShell_SetButtons_ReplacesPreviousButtons guards against a second
// SetButtons call appending instead of replacing -- e.g. if a future
// dialog rebuilds its button row in response to some state change.
func TestShell_SetButtons_ReplacesPreviousButtons(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))

	s := New("Title", widget.NewLabel("body"), win)
	s.SetButtons([]fyne.CanvasObject{widget.NewButton("First", func() {})})

	second := widget.NewButton("Second", func() {})
	s.SetButtons([]fyne.CanvasObject{second})

	if got := len(s.buttonsRow.Objects); got != 1 {
		t.Fatalf("buttonsRow has %d objects, want 1", got)
	}
	if s.buttonsRow.Objects[0] != fyne.CanvasObject(second) {
		t.Error("buttonsRow.Objects[0] is not the second button -- SetButtons should replace, not append")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `.\test.ps1 ./internal/dialogshell/... -v`
Expected: FAIL to compile — `internal/dialogshell` doesn't exist yet (no `dialogshell.go`), so
`sizedTextTheme`, `TitleTextSize`, `New`, `s.titleLabel`, `s.popup`, `outerPadding`, `s.buttonsRow`, and
`SetButtons` are all undefined.

- [ ] **Step 3: Write the implementation**

Create `internal/dialogshell/dialogshell.go`:

```go
// Package dialogshell provides a modal dialog shell built directly on
// widget.NewModalPopUp, replacing Fyne's dialog.CustomDialog chrome --
// whose title/button layout can't be restyled through its own public
// API -- with a larger, clearly-separated title and a right-aligned
// button row. See docs/superpowers/specs/2026-08-19-dialog-shell-design.md.
package dialogshell

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// TitleTextSize is the shell's title font size -- larger than the
// theme's default text size, so a dialog's title reads clearly as a
// title rather than blending in with its body content.
const TitleTextSize float32 = 18

// outerPadding surrounds the whole dialog, replacing the padding Fyne's
// own dialogLayout used to supply. titleBottomPadding separates the
// title from the content below it; buttonsTopPadding separates the
// button row from the content above it. Starting values, not final --
// see the design doc's Verification section: adjust after looking at a
// real screenshot.
const (
	outerPadding       float32 = 20
	titleBottomPadding float32 = 16
	buttonsTopPadding  float32 = 16
)

// sizedTextTheme redirects widget.Label's text-size lookup
// (theme.SizeNameText) to a fixed textSize, leaving every other lookup
// -- including color, which is what keeps the title theme-reactive
// across a light/dark switch -- unchanged. Same shape as
// internal/settings/bookmarksdialog.go's sizedTextTheme, duplicated
// rather than shared across the package boundary per this codebase's
// established precedent for small helper types (the shared-package
// exception made for internal/dialogshell itself doesn't extend to
// unrelated helpers like this one).
type sizedTextTheme struct {
	fyne.Theme
	textSize float32
}

func (t sizedTextTheme) Size(name fyne.ThemeSizeName) float32 {
	if name == theme.SizeNameText {
		return t.textSize
	}
	return t.Theme.Size(name)
}

// Shell is the handle New returns for a shown dialog.
type Shell struct {
	popup      *widget.PopUp
	titleLabel *widget.Label
	buttonsRow *fyne.Container
}

// New builds and returns a Shell showing title and content over win, but
// does not display it -- call SetButtons (optional) and then Show.
// Mirrors dialog.NewCustomWithoutButtons(title, content, win)'s exact
// argument order, so migrating a call site from that Fyne built-in is a
// near drop-in swap.
func New(title string, content fyne.CanvasObject, win fyne.Window) *Shell {
	titleLabel := widget.NewLabelWithStyle(title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	sizedTitle := container.NewThemeOverride(titleLabel, sizedTextTheme{theme.DefaultTheme(), TitleTextSize})
	titleRow := container.New(layout.NewCustomPaddedLayout(0, titleBottomPadding, 0, 0), sizedTitle)

	buttonsRow := container.NewHBox()
	buttonsAligned := container.NewBorder(nil, nil, nil, buttonsRow)
	buttonsWrap := container.New(layout.NewCustomPaddedLayout(buttonsTopPadding, 0, 0, 0), buttonsAligned)

	body := container.NewBorder(titleRow, buttonsWrap, nil, nil, content)
	outer := container.New(layout.NewCustomPaddedLayout(outerPadding, outerPadding, outerPadding, outerPadding), body)

	return &Shell{
		popup:      widget.NewModalPopUp(outer, win.Canvas()),
		titleLabel: titleLabel,
		buttonsRow: buttonsRow,
	}
}

// SetButtons sets the row of buttons shown right-aligned at the bottom.
func (s *Shell) SetButtons(buttons []fyne.CanvasObject) {
	s.buttonsRow.RemoveAll()
	for _, b := range buttons {
		s.buttonsRow.Add(b)
	}
	s.buttonsRow.Refresh()
}

// Show displays the dialog.
func (s *Shell) Show() {
	s.popup.Show()
}

// Hide dismisses the dialog.
func (s *Shell) Hide() {
	s.popup.Hide()
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `.\test.ps1 ./internal/dialogshell/... -v`
Expected: PASS — all 5 tests green.

- [ ] **Step 5: Commit**

```bash
git add internal/dialogshell/dialogshell.go internal/dialogshell/dialogshell_test.go
git commit -m "$(cat <<'EOF'
Add internal/dialogshell: a modal dialog shell with a styled title and right-aligned buttons

Fyne's dialog.CustomDialog bakes in a fixed-size title and always-centered
buttons with no public API to override either. This builds directly on
widget.NewModalPopUp instead, the same primitive CustomDialog itself uses,
giving full control of title size/padding and button alignment.
EOF
)"
```

---

### Task 2: Migrate Reading Settings to `dialogshell`

**Files:**
- Modify: `internal/reader/readingsettings.go`
- Test (no changes expected, run as regression check): `internal/reader/readingsettings_test.go`

- [ ] **Step 1: Swap the import and dialog type**

In `internal/reader/readingsettings.go`, replace the import block:

```go
import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)
```

with:

```go
import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/dialogshell"
)
```

Change the `readingSettingsDialog` struct's `dialog` field type:

```go
type readingSettingsDialog struct {
	dialog                *dialog.CustomDialog
```

becomes:

```go
type readingSettingsDialog struct {
	dialog                *dialogshell.Shell
```

Change the dialog construction (near the end of `showReadingSettings`):

```go
	d.dialog = dialog.NewCustomWithoutButtons("Reading Settings", content, win)
```

becomes:

```go
	d.dialog = dialogshell.New("Reading Settings", content, win)
```

The two lines after it (`d.closeBtn = widget.NewButton(...)`, `d.dialog.SetButtons(...)`) and
`d.dialog.Show()` are unchanged — `dialogshell.Shell` has the same `SetButtons`/`Show`/`Hide` method
shapes as `dialog.CustomDialog`.

- [ ] **Step 2: Build to verify it compiles**

Run: `.\verify.ps1`

(`verify.ps1` runs `go build ./...` first, which needs the `CGO_ENABLED=1`/MinGW setup this app's own
`cmd/longbox-reader` package requires — plain `go build` on just this package would also work but
`verify.ps1` is the documented way to get the right environment without repeating the setup inline, per
CLAUDE.md.)

Expected: build succeeds.

- [ ] **Step 3: Run the existing Reading Settings test suite as a regression check**

Run: `.\test.ps1 ./internal/reader/... -run TestShowReadingSettings -v`
Expected: PASS — every existing test in `readingsettings_test.go` still passes unmodified. These tests
never touch `d.dialog`'s concrete type (only `d.toggle`, `d.autoDetectCheck`, etc., and `test.Tap` on
controls), so migrating the dialog's chrome shouldn't change any of their outcomes.

- [ ] **Step 4: Commit**

```bash
git add internal/reader/readingsettings.go
git commit -m "$(cat <<'EOF'
Migrate Reading Settings dialog to internal/dialogshell

Swaps dialog.NewCustomWithoutButtons for dialogshell.New -- same call
shape, so nothing else in the file changes. Gets the larger/padded title
and right-aligned Close button dialogshell provides.
EOF
)"
```

---

### Task 3: Full verification

**Files:** none (verification only)

- [ ] **Step 1: Run the full CI-equivalent check**

Run: `.\verify.ps1`
Expected: `go build ./...`, `go vet ./...`, `gofmt -l .` (prints nothing), and `go test ./...` all pass —
confirms nothing outside `internal/dialogshell`/`internal/reader/readingsettings.go` was affected.

- [ ] **Step 2: Manually look at the real dialog**

This step is inherently iterative — the design doc deliberately left the exact padding/size constants as
starting values to adjust "after a real screenshot," so treat the sub-steps below as a loop, not a single
pass.

1. Build the GUI: `.\build-gui.ps1`
2. Launch it detached, capturing its console output for troubleshooting:
   `.\run-gui.ps1 -LogPath scratch\dialogshell-run.log`
3. Navigate into a comic in the Reader: use `.\send-keys.ps1` to drive the Library view (e.g. arrow keys
   + `{ENTER}` to open a folder/comic, mirroring CLAUDE.md's own documented example) — the exact sequence
   depends on whatever library/comics are already configured in this dev environment (this workflow has
   been used repeatedly before, per the many prior screenshots already in `scratch\`).
4. Open Reading Settings: the topbar's gear icon has no dedicated keyboard shortcut (confirmed — grepped
   `internal/reader/view.go` for `openReadingSettings`'s only caller, `newTopBar`'s button wiring). Try
   Tab-focusing to it and activating with `{ENTER}`/`{SPACE}` via `.\send-keys.ps1`, confirming with an
   intermediate `.\screenshot.ps1` whether focus actually landed on the gear button before pressing
   Enter — Fyne's Tab order follows widget construction order, not visual position, so this may take a
   couple of tries. If keyboard navigation doesn't reach it within a few attempts, ask the user to click
   the gear icon once while the window is up, then continue from the next sub-step.
5. Capture it: `.\screenshot.ps1 -Path scratch\dialogshell-readingsettings.png`, then
   `.\crop-zoom.ps1 -InPath scratch\dialogshell-readingsettings.png -OutPath scratch\dialogshell-readingsettings-crop.png -X <x> -Y <y> -Width <w> -Height <h> -Scale 2` to inspect the dialog itself
   up close (pick `-X`/`-Y`/`-Width`/`-Height` from where the dialog actually renders in the full
   screenshot — read the full image first).
6. Look at the cropped image. Check: does the title (`"Reading Settings"`) read clearly larger/bolder
   than the body text, with visible breathing room above it and between it and the first row below? Is
   the Close button sitting at the bottom-right, with visible padding from the dialog's right/bottom
   edges, rather than centered?
7. If anything looks cramped, misaligned, or oversized, adjust `outerPadding`/`titleBottomPadding`/
   `buttonsTopPadding`/`TitleTextSize` in `internal/dialogshell/dialogshell.go`, then repeat from
   sub-step 1 (rebuild) until it looks right. Re-run `.\test.ps1 ./internal/dialogshell/... -v` after any
   constant change — the `TestShell_SetButtons_RightAlignsButtonRow` test only checks alignment position,
   not any specific padding value, so it should keep passing regardless of what the constants end up at;
   if it stops passing, that's a real regression to investigate, not a test to loosen.

- [ ] **Step 3: Commit any constant adjustments from Step 2**

Only if Step 2 changed `internal/dialogshell/dialogshell.go`'s constants:

```bash
git add internal/dialogshell/dialogshell.go
git commit -m "$(cat <<'EOF'
Tune dialogshell padding/title size constants after visual verification

Starting values from the initial implementation looked <describe what was
off> in a real screenshot of Reading Settings; adjusted to <describe the
new values/why>.
EOF
)"
```

(Fill in the commit message's specifics based on what Step 2 actually found — don't commit this template
text verbatim.)

---

## Non-goals (see design doc)

- No migration of Library Settings (`internal/settings.Show`) or the Bookmarks dialog
  (`internal/settings.ShowBookmarks`) — future work.
- No new visual elements beyond title size/padding and button alignment (no divider line, no icon
  support, no button style changes).
