# Reader Manga Mode Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Right-to-left "manga mode" in the Reader, toggled per comic or per folder via a topBar button + modal, persisted in `progress.db`.

**Architecture:** `engine/progress` gets two tables (per-comic override, per-folder default) and a resolving `MangaMode` query; `enginestate` wraps them. `internal/reader` gets a single `View.mangaMode` flag driving key/tap direction, spread slot order, a mirrored `seekSlider`, swapped `progressBar` sides, and continue-indicator labels; a `mangaButton` in `topBar` opens a `dialogshell` modal. `cmd/longbox-reader` looks the setting up before building the view and persists changes via `Options.OnMangaModeChanged`, same pattern as other Reader settings.

**Tech Stack:** Go, Fyne v2.8, `modernc.org/sqlite`.

**Spec:** `docs/superpowers/specs/2026-09-22-reader-manga-mode-design.md`

**Rules for the executor:**
- Use repo scripts, not bare `go` commands: `.\test-quiet.ps1 <pkgs> -run <Test>` for loops, `.\verify.ps1` before calling a task done, `.\verify.ps1 -Race` after Task 1/2 (they touch a `*sql.DB`).
- **Never `git commit` without the user's explicit approval in that turn** (standing user rule). Each "Commit" step = stage + propose the message + ask.
- Keep comments tight (user trims wordy doc comments). No "task N" references in code.

---

## File map

| File | Change |
|---|---|
| `engine/progress/store.go` | `manga_comic`/`manga_folder` schema; `MangaMode`, `SetComicMangaMode`, `SetFolderMangaMode` |
| `engine/progress/store_test.go` | store tests |
| `internal/enginestate/state.go` | 3 wrappers |
| `internal/enginestate/state_test.go` (whichever file holds `TestFolderResumeChild_WrapsProgressStore`) | wrapper test |
| `internal/reader/seekslider.go` (+test) | `RightToLeft` field |
| `internal/reader/progressbar.go` (+test) | `SetRightToLeft` |
| `internal/reader/continueindicator.go` (+test) | `SetNext` label switch |
| `internal/reader/mangabutton.go` (+test) | new: topBar toggle button |
| `internal/reader/mangadialog.go` (+test) | new: modal + `MangaScope` |
| `internal/reader/topbar.go` | hold `mangaBtn` |
| `internal/reader/view.go` | options, flag, keys, taps, spread swap, `setMangaMode` |
| `internal/reader/view_test.go` | view tests |
| `internal/library/view.go` (+test) | `CurrentFolderComics()` |
| `cmd/longbox-reader/main.go` | lookup + persist wiring |
| `CLAUDE.md` | short "Manga mode" section |

---

### Task 1: progress store — manga tables + methods

**Files:**
- Modify: `engine/progress/store.go`
- Test: `engine/progress/store_test.go`

- [ ] **Step 1: Write failing tests** (append to `store_test.go`)

```go
func TestMangaMode_DefaultsOff(t *testing.T) {
	s := newTestStore(t)
	on, err := s.MangaMode("h1", "lib", "/A")
	if err != nil || on {
		t.Fatalf("MangaMode() = %v, %v, want false, nil", on, err)
	}
}

func TestMangaMode_FolderAppliesToComicWithoutOverride(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetFolderMangaMode("lib", "/A", true, nil); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.MangaMode("h1", "lib", "/A"); !on {
		t.Error("comic in manga folder: MangaMode = false, want true")
	}
	if on, _ := s.MangaMode("h1", "lib", "/B"); on {
		t.Error("comic in other folder: MangaMode = true, want false")
	}
	if on, _ := s.MangaMode("h1", "otherlib", "/A"); on {
		t.Error("same folder path, other library: MangaMode = true, want false")
	}
}

func TestMangaMode_ComicOverrideBeatsFolder(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetFolderMangaMode("lib", "/A", true, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SetComicMangaMode("h1", false); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.MangaMode("h1", "lib", "/A"); on {
		t.Error("explicit comic disable inside manga folder: MangaMode = true, want false")
	}
	if on, _ := s.MangaMode("h2", "lib", "/A"); !on {
		t.Error("sibling without override: MangaMode = false, want true")
	}
}

func TestSetFolderMangaMode_ClearsListedComicOverrides(t *testing.T) {
	s := newTestStore(t)
	for _, h := range []string{"h1", "h2", "h3"} {
		if err := s.SetComicMangaMode(h, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetFolderMangaMode("lib", "/A", false, []string{"h1", "h2"}); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.MangaMode("h1", "lib", "/A"); on {
		t.Error("h1 override should be cleared, folder says off")
	}
	if on, _ := s.MangaMode("h3", "lib", "/A"); !on {
		t.Error("h3 not listed: its override should survive")
	}
}

func TestSetComicMangaMode_Overwrites(t *testing.T) {
	s := newTestStore(t)
	_ = s.SetComicMangaMode("h1", true)
	_ = s.SetComicMangaMode("h1", false)
	if on, _ := s.MangaMode("h1", "lib", "/A"); on {
		t.Error("second SetComicMangaMode(false) didn't overwrite")
	}
}

func TestMangaMode_SurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetComicMangaMode("h1", true); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path) // schema creation must be idempotent
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s.Close()
	if on, _ := s.MangaMode("h1", "lib", "/A"); !on {
		t.Error("MangaMode lost across reopen")
	}
}
```

- [ ] **Step 2: Run, confirm fail**

Run: `.\test-quiet.ps1 ./engine/progress/... -run Manga`
Expected: FAIL (build error: `s.MangaMode undefined`).

- [ ] **Step 3: Implement** in `store.go`

After `folderResumeSchemaSQL`:

```go
const mangaSchemaSQL = `
CREATE TABLE IF NOT EXISTS manga_comic (
	hash    TEXT PRIMARY KEY,
	enabled INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS manga_folder (
	library_dir TEXT NOT NULL,
	folder_path TEXT NOT NULL,
	enabled     INTEGER NOT NULL,
	PRIMARY KEY (library_dir, folder_path)
);`
```

In `Open`, after the `folderResumeSchemaSQL` exec:

```go
	if _, err := sqlDB.Exec(mangaSchemaSQL); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("create manga schema: %w", err)
	}
```

Methods (after `GetFolderResume`):

```go
// MangaMode resolves hash's effective manga setting: its own override,
// else its folder's, else false.
func (s *Store) MangaMode(hash, libraryDir, folderPath string) (bool, error) {
	var enabled bool
	err := s.sql.QueryRow(`SELECT enabled FROM manga_comic WHERE hash = ?`, hash).Scan(&enabled)
	if err == nil {
		return enabled, nil
	}
	if err != sql.ErrNoRows {
		return false, fmt.Errorf("get comic manga mode for %q: %w", hash, err)
	}
	err = s.sql.QueryRow(`SELECT enabled FROM manga_folder WHERE library_dir = ? AND folder_path = ?`, libraryDir, folderPath).Scan(&enabled)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get folder manga mode for %q %q: %w", libraryDir, folderPath, err)
	}
	return enabled, nil
}

// SetComicMangaMode upserts hash's per-comic override.
func (s *Store) SetComicMangaMode(hash string, enabled bool) error {
	_, err := s.sql.Exec(`
		INSERT INTO manga_comic (hash, enabled) VALUES (?, ?)
		ON CONFLICT(hash) DO UPDATE SET enabled = excluded.enabled`, hash, enabled)
	if err != nil {
		return fmt.Errorf("set comic manga mode for %q: %w", hash, err)
	}
	return nil
}

// SetFolderMangaMode upserts the folder default and drops per-comic
// overrides for hashes (the folder's comics), in one transaction.
func (s *Store) SetFolderMangaMode(libraryDir, folderPath string, enabled bool, hashes []string) error {
	tx, err := s.sql.Begin()
	if err != nil {
		return fmt.Errorf("set folder manga mode: begin: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
		INSERT INTO manga_folder (library_dir, folder_path, enabled) VALUES (?, ?, ?)
		ON CONFLICT(library_dir, folder_path) DO UPDATE SET enabled = excluded.enabled`,
		libraryDir, folderPath, enabled); err != nil {
		return fmt.Errorf("set folder manga mode for %q %q: %w", libraryDir, folderPath, err)
	}
	for _, h := range hashes {
		if _, err := tx.Exec(`DELETE FROM manga_comic WHERE hash = ?`, h); err != nil {
			return fmt.Errorf("clear comic manga mode for %q: %w", h, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("set folder manga mode: commit: %w", err)
	}
	return nil
}
```

Note: `modernc.org/sqlite` accepts Go `bool` params (stored as 0/1) and scans INTEGER into `bool`; existing `read` column already relies on this.

- [ ] **Step 4: Run, confirm pass**

Run: `.\test-quiet.ps1 ./engine/progress/...`
Expected: `ok`.

- [ ] **Step 5: Race check**

Run: `.\verify.ps1 -Race` — expected clean.

- [ ] **Step 6: Commit** (ask first) — `progress: manga mode tables`

---

### Task 2: enginestate wrappers

**Files:**
- Modify: `internal/enginestate/state.go` (after `FolderResumeChild`)
- Test: same test file as `TestFolderResumeChild_WrapsProgressStore`

- [ ] **Step 1: Failing test**

```go
func TestMangaMode_WrapsProgressStore(t *testing.T) {
	dir := newTestLibraryWithNestedFolder(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if err := s.SetFolderMangaMode("/Saga", true, []string{"hX"}); err != nil {
		t.Fatal(err)
	}
	if on, err := s.MangaMode("hY", "/Saga"); err != nil || !on {
		t.Fatalf("MangaMode(folder default) = %v, %v, want true", on, err)
	}
	if err := s.SetComicMangaMode("hY", false); err != nil {
		t.Fatal(err)
	}
	if on, _ := s.MangaMode("hY", "/Saga"); on {
		t.Error("comic override not applied")
	}
	// Keyed by this State's libraryDir, not a global folder path.
	if on, _ := s.progress.MangaMode("hZ", "some-other-lib", "/Saga"); on {
		t.Error("folder row leaked across libraryDir")
	}
}
```

- [ ] **Step 2: Run, confirm fail** — `.\test-quiet.ps1 ./internal/enginestate/... -run MangaMode` → build error.

- [ ] **Step 3: Implement**

```go
// MangaMode returns hash's effective manga setting (see progress.Store.MangaMode).
func (s *State) MangaMode(hash, folderPath string) (bool, error) {
	return s.progress.MangaMode(hash, s.libraryDir, folderPath)
}

func (s *State) SetComicMangaMode(hash string, enabled bool) error {
	return s.progress.SetComicMangaMode(hash, enabled)
}

// SetFolderMangaMode sets folderPath's default and clears overrides for hashes.
func (s *State) SetFolderMangaMode(folderPath string, enabled bool, hashes []string) error {
	return s.progress.SetFolderMangaMode(s.libraryDir, folderPath, enabled, hashes)
}
```

- [ ] **Step 4: Run, confirm pass**, then `.\verify.ps1 -Race`.
- [ ] **Step 5: Commit** (ask first) — `enginestate: manga mode wrappers`

---

### Task 3: seekSlider right-to-left

**Files:**
- Modify: `internal/reader/seekslider.go`
- Test: `internal/reader/seekslider_test.go`

- [ ] **Step 1: Failing tests**

```go
func TestSeekSlider_RightToLeft_TapRightEdgeIsMin(t *testing.T) {
	var got int
	s := newSeekSlider(0, 22, func(v int) { got = v })
	s.RightToLeft = true
	s.Resize(fyne.NewSize(200, 40))

	s.Tapped(&fyne.PointEvent{Position: fyne.NewPos(200, 20)})
	if got != 0 {
		t.Errorf("tap at right edge = %d, want 0", got)
	}
	s.Tapped(&fyne.PointEvent{Position: fyne.NewPos(0, 20)})
	if got != 22 {
		t.Errorf("tap at left edge = %d, want 22", got)
	}
}

func TestSeekSlider_RightToLeft_ValueRoundTripsThroughThumbPosition(t *testing.T) {
	s := newSeekSlider(0, 22, func(int) {})
	s.RightToLeft = true
	s.Resize(fyne.NewSize(200, 40))

	for _, want := range []int{0, 5, 11, 17, 22} {
		s.Value = want
		s.Refresh()
		centerX := s.thumbOuter.Position().X + s.thumbOuter.Size().Width/2
		s.Tapped(&fyne.PointEvent{Position: fyne.NewPos(centerX, 20)})
		if s.Value != want {
			t.Errorf("round trip for %d landed on %d", want, s.Value)
		}
	}
}

// Fill must run from the right edge to the thumb.
func TestSeekSlider_RightToLeft_FillAnchoredRight(t *testing.T) {
	s := newSeekSlider(0, 10, func(int) {})
	s.RightToLeft = true
	s.Resize(fyne.NewSize(200, 40))
	s.Value = 0
	s.Refresh()
	if w := s.trackFill.Size().Width; w != 0 {
		t.Errorf("fill width at value 0 = %v, want 0", w)
	}
	s.Value = 10
	s.Refresh()
	trackRight := float32(200 - thumbOuterDiameter/2)
	if got := s.trackFill.Position().X + s.trackFill.Size().Width; got != trackRight {
		t.Errorf("fill right edge = %v, want %v", got, trackRight)
	}
	if got := s.trackFill.Position().X; got != thumbOuterDiameter/2 {
		t.Errorf("fill left edge at max = %v, want %v", got, thumbOuterDiameter/2)
	}
}
```

- [ ] **Step 2: Run, confirm fail** — `.\test-quiet.ps1 ./internal/reader/... -run SeekSlider_RightToLeft`.

- [ ] **Step 3: Implement**

Add field to `seekSlider` (after `OnSeek`):

```go
	// RightToLeft mirrors the slider: Min at the right edge, fill grows leftward.
	RightToLeft bool
```

In `valueAt`, after computing and clamping `ratio`:

```go
	if s.RightToLeft {
		ratio = 1 - ratio
	}
```

In `thumbCenterX`, replace the final return with:

```go
	ratio := float64(s.Value-s.Min) / float64(s.Max-s.Min)
	if s.RightToLeft {
		ratio = 1 - ratio
	}
	return thumbOuterDiameter/2 + float32(ratio)*usable
```

In `seekSliderRenderer.Layout`, replace the fill block with:

```go
	fillLeft := trackLeft
	fillWidth := centerX - trackLeft
	if s.RightToLeft {
		fillLeft = centerX
		fillWidth = size.Width - thumbOuterDiameter/2 - centerX
	}
	if fillWidth < 0 {
		fillWidth = 0
	}
	s.trackFill.Resize(fyne.NewSize(fillWidth, trackHeight))
	s.trackFill.Move(fyne.NewPos(fillLeft, trackY))
```

- [ ] **Step 4: Run** `.\test-quiet.ps1 ./internal/reader/... -run SeekSlider` → all pass.
- [ ] **Step 5: Commit** (ask first) — `reader: right-to-left seekSlider`

---

### Task 4: progressBar side swap

**Files:**
- Modify: `internal/reader/progressbar.go`
- Test: `internal/reader/progressbar_test.go`

Approach: keep every widget, rebuild only the container arrangement. `p.content`'s object order stays `[bg, bar, leftCover, rightCover]` — `progressBarLayout` already places `objects[2]` left / `objects[3]` right and reserves space per `hasNeighbor`, so swapping which cover is in which slot is enough.

- [ ] **Step 1: Failing tests** (check `progressbar_test.go` for its existing constructor helper and reuse it; below uses `newProgressBar` directly)

```go
func newTestProgressBar(t *testing.T) *progressBar {
	t.Helper()
	_ = test.NewApp()
	return newProgressBar(progressBarOptions{
		Total: 10, HasPrevious: true, HasNext: true,
		OnSkipPrevious: func() {}, OnSkipNext: func() {},
		OnSeek: func(int) {}, Dispatch: func(fn func()) { fn() },
	})
}

func TestProgressBar_SetRightToLeft_SwapsSides(t *testing.T) {
	p := newTestProgressBar(t)
	p.SetRightToLeft(true)
	layoutInWindow(t, p)

	if !p.slider.RightToLeft {
		t.Error("slider.RightToLeft = false, want true")
	}
	objs := p.content.(*fyne.Container).Objects
	if objs[2] != p.nextCover || objs[3] != p.prevCover {
		t.Error("covers not swapped: want nextCover left, prevCover right")
	}
	if absX(p.nextBtn) >= absX(p.prevBtn) {
		t.Error("nextBtn should be left of prevBtn in RTL")
	}
	if absX(p.totalLabel) >= absX(p.currentLabel) {
		t.Error("totalLabel should be left of currentLabel in RTL")
	}
}

func TestProgressBar_SetRightToLeft_FalseRestoresLTR(t *testing.T) {
	p := newTestProgressBar(t)
	p.SetRightToLeft(true)
	p.SetRightToLeft(false)
	layoutInWindow(t, p)

	objs := p.content.(*fyne.Container).Objects
	if objs[2] != p.prevCover || objs[3] != p.nextCover {
		t.Error("covers not restored")
	}
	if absX(p.prevBtn) >= absX(p.nextBtn) || absX(p.currentLabel) >= absX(p.totalLabel) {
		t.Error("LTR order not restored")
	}
}

func layoutInWindow(t *testing.T, o fyne.CanvasObject) {
	t.Helper()
	w := test.NewTempWindow(t, o)
	w.Resize(fyne.NewSize(800, 80))
}

func absX(o fyne.CanvasObject) float32 {
	return fyne.CurrentApp().Driver().AbsolutePositionForObject(o).X
}
```

If `progressbar_test.go` already has equivalent helpers (grep `AbsolutePositionForObject`/`NewTempWindow`), reuse them instead.

- [ ] **Step 2: Run, confirm fail** — `.\test-quiet.ps1 ./internal/reader/... -run ProgressBar_SetRightToLeft`.

- [ ] **Step 3: Implement**

Add fields to `progressBar`: `bg *canvas.Rectangle`, `rightToLeft bool`. Change `p.content` to be held as `*fyne.Container` (type stays `fyne.CanvasObject` field; store the container).

In `newProgressBar`, replace everything from `scrubber := ...` through `p.content = ...` with:

```go
	p.bg = canvas.NewRectangle(progressBarRed)
	p.content = container.New(progressBarLayout{})
	p.arrange()
```

New method:

```go
// arrange (re)builds the bar's containers for the current direction.
// RTL puts next/total/nextCover on the left, prev/current/prevCover right.
func (p *progressBar) arrange() {
	startLabel, endLabel := fyne.CanvasObject(p.currentLabel), fyne.CanvasObject(p.totalLabel)
	startBtn, endBtn := fyne.CanvasObject(p.prevBtn), fyne.CanvasObject(p.nextBtn)
	startCover, endCover := fyne.CanvasObject(p.prevCover), fyne.CanvasObject(p.nextCover)
	if p.rightToLeft {
		startLabel, endLabel = endLabel, startLabel
		startBtn, endBtn = endBtn, startBtn
		startCover, endCover = endCover, startCover
	}

	// scrubber gets its own padding so only it is inset; buttons stretch
	// to the bar's full height so their hover fill covers the whole bar.
	scrubber := container.NewBorder(nil, nil, startLabel, endLabel, p.slider)
	mutedScrubber := container.NewThemeOverride(scrubber, overlayBarColors{theme.DefaultTheme()})
	scrubberPadded := container.New(layout.NewCustomPaddedLayout(progressBarPadding, progressBarPadding, progressBarPadding, progressBarPadding), mutedScrubber)

	// CustomPaddedHBoxLayout(0): button sits flush against its divider.
	left := container.New(layout.NewCustomPaddedHBoxLayout(0), startBtn, newProgressBarDivider())
	right := container.New(layout.NewCustomPaddedHBoxLayout(0), newProgressBarDivider(), endBtn)
	p.bar = container.NewBorder(nil, nil, left, right, scrubberPadded)

	c := p.content.(*fyne.Container)
	c.Objects = []fyne.CanvasObject{p.bg, p.bar, startCover, endCover}
	c.Refresh()
}

// SetRightToLeft mirrors the bar for manga mode.
func (p *progressBar) SetRightToLeft(rtl bool) {
	if rtl == p.rightToLeft {
		return
	}
	p.rightToLeft = rtl
	p.slider.RightToLeft = rtl
	p.slider.Refresh()
	p.arrange()
}
```

Keep the existing explanatory comments from the replaced block where they still apply (trimmed as above). Update `progressBarLayout.Layout`'s local names: `prevCover, nextCover` → `leftCover, rightCover` (behavior unchanged; `hasNeighbor` checks now follow whichever cover sits on that side).

- [ ] **Step 4: Run** `.\test-quiet.ps1 ./internal/reader/...` → all pass (existing progressBar tests must still pass).
- [ ] **Step 5: Commit** (ask first) — `reader: progressBar right-to-left arrangement`

---

### Task 5: continueIndicator label switch

Indicators stay pinned to their physical edge with outward-pointing icons; in manga mode the left-edge one means "next issue" and the right-edge one "previous issue". Only the label text changes.

**Files:**
- Modify: `internal/reader/continueindicator.go`
- Test: `internal/reader/continueindicator_test.go`

- [ ] **Step 1: Failing test**

```go
func TestContinueIndicator_SetNext_SwitchesLabel(t *testing.T) {
	c := newContinueIndicator(continueIndicatorLeft)
	c.SetNext(true)
	if c.label.Text != "Continue to\nnext issue" {
		t.Errorf("label = %q after SetNext(true)", c.label.Text)
	}
	c.SetNext(false)
	if c.label.Text != "Continue to\nprevious issue" {
		t.Errorf("label = %q after SetNext(false)", c.label.Text)
	}
	if got, want := c.icon.Resource.Name(), theme.NavigateBackIcon().Name(); got != want {
		t.Errorf("icon changed to %q, want %q (edge icon fixed)", got, want)
	}
}
```

- [ ] **Step 2: Run, confirm fail.**

- [ ] **Step 3: Implement** — replace `labelForSide` body and add `SetNext`:

```go
const (
	continueNextLabel = "Continue to\nnext issue"
	continuePrevLabel = "Continue to\nprevious issue"
)

func labelForSide(side continueIndicatorSide) string {
	if side == continueIndicatorLeft {
		return continuePrevLabel
	}
	return continueNextLabel
}

// SetNext sets whether this indicator announces the next issue (true) or
// the previous one -- flipped per edge in manga mode.
func (c *continueIndicator) SetNext(next bool) {
	if next {
		c.label.SetText(continueNextLabel)
	} else {
		c.label.SetText(continuePrevLabel)
	}
}
```

- [ ] **Step 4: Run** `.\test-quiet.ps1 ./internal/reader/... -run ContinueIndicator` → pass.
- [ ] **Step 5: Commit** (ask first) — `reader: continueIndicator SetNext`

---

### Task 6: mangaButton + topBar

**Files:**
- Create: `internal/reader/mangabutton.go`, `internal/reader/mangabutton_test.go`
- Modify: `internal/reader/topbar.go`

- [ ] **Step 1: Failing tests** (`mangabutton_test.go`)

```go
package reader

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func TestMangaButton_TapCallsOnTapped(t *testing.T) {
	_ = test.NewApp()
	called := false
	b := newMangaButton(false, func() { called = true })
	b.Tapped(&fyne.PointEvent{})
	if !called {
		t.Error("onTapped not called")
	}
}

func TestMangaButton_ActiveFillsRed(t *testing.T) {
	_ = test.NewApp()
	b := newMangaButton(false, nil)
	test.NewTempWindow(t, b)
	if b.bg.FillColor == progressBarRed {
		t.Error("inactive button filled red")
	}
	b.SetActive(true)
	if b.bg.FillColor != progressBarRed {
		t.Errorf("active FillColor = %v, want progressBarRed", b.bg.FillColor)
	}
	b.SetActive(false)
	if b.bg.FillColor == progressBarRed {
		t.Error("deactivated button still red")
	}
}

func TestTopBar_HasMangaButton(t *testing.T) {
	_ = test.NewApp()
	tb := newTopBar(PageDisplaySingle, func() {}, func(PageDisplayMode) {})
	if tb.mangaBtn == nil {
		t.Fatal("topBar.mangaBtn is nil")
	}
}
```

- [ ] **Step 2: Run, confirm fail.**

- [ ] **Step 3: Implement** `mangabutton.go`

```go
package reader

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// mangaButton is topBar's manga-mode toggle: white "Manga" text styled
// like the pages dropdown, filled progressBarRed while active. Hand-rolled
// for the same reason as settingsButton (widget.Button's own chip is
// illegible on topBar's black) and never Focusable, so it can't steal the
// Reader's key handling.
type mangaButton struct {
	widget.BaseWidget
	onTapped func()
	active   bool
	hovered  bool

	bg    *canvas.Rectangle
	label *canvas.Text
}

func newMangaButton(active bool, onTapped func()) *mangaButton {
	b := &mangaButton{
		onTapped: onTapped,
		active:   active,
		bg:       canvas.NewRectangle(color.Black),
		label:    canvas.NewText("Manga", color.White),
	}
	b.bg.CornerRadius = 6
	b.ExtendBaseWidget(b)
	return b
}

// SetActive sets the highlighted state.
func (b *mangaButton) SetActive(active bool) {
	b.active = active
	b.Refresh()
}

func (b *mangaButton) Tapped(_ *fyne.PointEvent) {
	if b.onTapped != nil {
		b.onTapped()
	}
}

func (b *mangaButton) MouseIn(_ *desktop.MouseEvent) { b.hovered = true; b.Refresh() }
func (b *mangaButton) MouseMoved(_ *desktop.MouseEvent) {}
func (b *mangaButton) MouseOut()                        { b.hovered = false; b.Refresh() }

func (b *mangaButton) CreateRenderer() fyne.WidgetRenderer {
	r := &mangaButtonRenderer{b: b}
	r.Refresh()
	return r
}

type mangaButtonRenderer struct{ b *mangaButton }

func (r *mangaButtonRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.b.bg, r.b.label}
}

// MinSize matches dropdown's height so the two sit flush in topBar.
func (r *mangaButtonRenderer) MinSize() fyne.Size {
	icon := r.b.Theme().Size(theme.SizeNameInlineIcon)
	return fyne.NewSize(r.b.label.MinSize().Width+dropdownInset*2, icon+dropdownInset)
}

func (r *mangaButtonRenderer) Layout(size fyne.Size) {
	r.b.bg.Resize(size)
	r.b.bg.Move(fyne.NewPos(0, 0))
	ls := r.b.label.MinSize()
	r.b.label.Resize(ls)
	r.b.label.Move(fyne.NewPos((size.Width-ls.Width)/2, (size.Height-ls.Height)/2))
}

func (r *mangaButtonRenderer) Refresh() {
	b := r.b
	if b.active {
		b.bg.FillColor = progressBarRed
	} else {
		b.bg.FillColor = color.Black
	}
	if b.hovered {
		b.bg.StrokeColor = color.White
		b.bg.StrokeWidth = 1
	} else {
		b.bg.StrokeColor = color.Transparent
		b.bg.StrokeWidth = 0
	}
	b.bg.Refresh() // see settingsButton: canvas.Refresh(b) alone misses Stroke changes
	b.label.Refresh()
	r.Layout(b.Size())
	canvas.Refresh(b)
}

func (r *mangaButtonRenderer) Destroy() {}
```

`topbar.go`: add field `mangaBtn *mangaButton` to `topBar`; in `newTopBar`:

```go
	t.mangaBtn = newMangaButton(false, nil) // View wires onTapped/active (see newView)
	right := container.NewHBox(t.mangaBtn, t.pagesDropdown, t.settingsBtn)
```

Update the `topBar` doc comment's first sentence to mention the manga toggle.

- [ ] **Step 4: Run** `.\test-quiet.ps1 ./internal/reader/...` → pass.
- [ ] **Step 5: Commit** (ask first) — `reader: manga toggle button in topBar`

---

### Task 7: manga dialog

**Files:**
- Create: `internal/reader/mangadialog.go`, `internal/reader/mangadialog_test.go`

- [ ] **Step 1: Failing tests**

```go
package reader

import (
	"testing"

	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func TestMangaDialog_TitleFollowsState(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	d := showMangaModeDialog(win, false, func(MangaScope) {}, func() {})
	if got := d.dialog.Title(); got != "Enable Manga Mode" {
		t.Errorf("title = %q, want Enable Manga Mode", got)
	}
	d.hide()
	d = showMangaModeDialog(win, true, func(MangaScope) {}, func() {})
	if got := d.dialog.Title(); got != "Disable Manga Mode" {
		t.Errorf("title = %q, want Disable Manga Mode", got)
	}
}

func TestMangaDialog_Buttons(t *testing.T) {
	_ = test.NewApp()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	cases := []struct {
		name      string
		btn       func(d *mangaModeDialog) *widget.Button
		wantScope MangaScope
		wantCall  bool
	}{
		{"comic", func(d *mangaModeDialog) *widget.Button { return d.comicBtn }, MangaScopeComic, true},
		{"folder", func(d *mangaModeDialog) *widget.Button { return d.folderBtn }, MangaScopeFolder, true},
		{"cancel", func(d *mangaModeDialog) *widget.Button { return d.cancelBtn }, 0, false},
	}
	for _, c := range cases {
		var called, closed bool
		var got MangaScope
		d := showMangaModeDialog(win, false, func(s MangaScope) { called = true; got = s }, func() { closed = true })
		test.Tap(c.btn(d))
		if called != c.wantCall || (called && got != c.wantScope) {
			t.Errorf("%s: called=%v scope=%v, want %v/%v", c.name, called, got, c.wantCall, c.wantScope)
		}
		if !closed {
			t.Errorf("%s: onClose not called", c.name)
		}
	}
}
```

`dialogshell.Shell` has no `Title()` accessor. Add one to `internal/dialogshell/dialogshell.go`:

```go
// Title returns the dialog's title text.
func (s *Shell) Title() string { return s.titleLabel.Text }
```

- [ ] **Step 2: Run, confirm fail.**

- [ ] **Step 3: Implement** `mangadialog.go`

```go
package reader

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"longbox-reader/internal/dialogshell"
)

// MangaScope is where a manga-mode change applies.
type MangaScope int

const (
	MangaScopeComic MangaScope = iota
	MangaScopeFolder
)

// mangaModeDialog asks where to apply a manga-mode toggle.
type mangaModeDialog struct {
	dialog                       *dialogshell.Shell
	comicBtn, folderBtn, cancelBtn *widget.Button
	onClose                      func()
}

// showMangaModeDialog shows the Enable/Disable prompt for the current
// state. onChoose gets the picked scope (not called on Cancel); onClose
// runs on every dismissal, before onChoose.
func showMangaModeDialog(win fyne.Window, enabled bool, onChoose func(MangaScope), onClose func()) *mangaModeDialog {
	title := "Enable Manga Mode"
	if enabled {
		title = "Disable Manga Mode"
	}
	d := &mangaModeDialog{onClose: onClose}
	d.dialog = dialogshell.New(title, layout.NewSpacer(), win)
	choose := func(s MangaScope) func() {
		return func() {
			d.hide()
			onChoose(s)
		}
	}
	d.comicBtn = widget.NewButton("Just this comic", choose(MangaScopeComic))
	d.folderBtn = widget.NewButton("Every comic in folder", choose(MangaScopeFolder))
	d.cancelBtn = widget.NewButton("Cancel", d.hide)
	d.dialog.SetButtons([]fyne.CanvasObject{d.comicBtn, d.folderBtn, d.cancelBtn})
	d.dialog.Show()
	return d
}

func (d *mangaModeDialog) hide() {
	d.dialog.Hide()
	d.onClose()
}
```

Mark `comicBtn` as `Importance = widget.HighImportance` only if other dialogs in the repo do the same for their primary action (grep `HighImportance` in `internal/settings`); otherwise leave default.

- [ ] **Step 4: Run** `.\test-quiet.ps1 ./internal/reader/... ./internal/dialogshell/... -run "MangaDialog|Shell"` → pass.
- [ ] **Step 5: Commit** (ask first) — `reader: manga mode dialog`

---

### Task 8: View integration

**Files:**
- Modify: `internal/reader/view.go`
- Test: `internal/reader/view_test.go`

- [ ] **Step 1: Test helper + failing tests** (append to `view_test.go`)

```go
// newTestViewWithManga is newTestView plus manga mode, pageMode, and the
// manga change callback.
func newTestViewWithManga(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, pageMode PageDisplayMode, manga bool, onChanged func(bool, MangaScope)) (*View, chan func()) {
	pending := make(chan func(), 8)
	opts := Options{
		FirstPage:          firstPage,
		OnBack:             func() {},
		BackgroundBlack:    true,
		PageMode:           pageMode,
		MangaMode:          manga,
		OnMangaModeChanged: onChanged,
		OnToggleFullScreen: testToggleFullScreen(win),
	}
	v := newView(win, worker, state, opts, func(fn func()) { pending <- fn })
	return v, pending
}

func TestView_Manga_LeftKeyAdvances_RightKeyGoesBack(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithManga(win, worker, engine, engine.pages[1], PageDisplaySingle, true, nil)
	win.SetContent(v.CanvasObject())

	v.typedKey(&fyne.KeyEvent{Name: fyne.KeyLeft})
	drainOne(t, pending)
	if engine.current != 2 {
		t.Fatalf("Left in manga: current = %d, want 2", engine.current)
	}
	v.typedKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	drainOne(t, pending)
	if engine.current != 1 {
		t.Fatalf("Right in manga: current = %d, want 1", engine.current)
	}
	v.typedKey(&fyne.KeyEvent{Name: fyne.KeySpace})
	drainOne(t, pending)
	if engine.current != 2 {
		t.Fatalf("Space in manga: current = %d, want 2 (still forward)", engine.current)
	}
}

func TestView_Manga_TapZonesFlip(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 1}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithManga(win, worker, engine, engine.pages[1], PageDisplaySingle, true, nil)
	win.SetContent(v.CanvasObject())

	v.pageAreaTapped(tapZoneLeft)
	drainOne(t, pending)
	if engine.current != 2 {
		t.Fatalf("left tap in manga: current = %d, want 2", engine.current)
	}
	v.pageAreaTapped(tapZoneRight)
	drainOne(t, pending)
	if engine.current != 1 {
		t.Fatalf("right tap in manga: current = %d, want 1", engine.current)
	}
}

func TestView_Manga_TwoPageSpread_EarlierPageOnRight(t *testing.T) {
	_ = test.NewApp()
	pages := testPages(4)
	engine := &fakeEngine{pages: pages, current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestViewWithManga(win, worker, engine, pages[0], PageDisplayTwoPage, true, nil)
	win.SetContent(v.CanvasObject())
	drainOne(t, pending)

	if v.pageImageRight.Image != pages[0] || v.pageImageLeft.Image != pages[1] {
		t.Error("manga spread: want page 0 on the right, page 1 on the left")
	}
}

func TestView_Manga_InitialStateAppliedToChrome(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, true, nil)

	if !v.topBar.mangaBtn.active {
		t.Error("mangaBtn not active")
	}
	if !v.progressBar.rightToLeft {
		t.Error("progressBar not RTL")
	}
	if v.continuePrevIndicator.label.Text != continueNextLabel {
		t.Errorf("left-edge indicator label = %q, want next-issue label", v.continuePrevIndicator.label.Text)
	}
}

func TestView_MangaDialog_ComicScope_TogglesAndReports(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	var gotOn bool
	var gotScope MangaScope = -1
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, func(on bool, s MangaScope) { gotOn, gotScope = on, s })
	win.SetContent(v.CanvasObject())

	v.openMangaDialog()
	if v.mangaDialog == nil {
		t.Fatal("mangaDialog nil after open")
	}
	test.Tap(v.mangaDialog.folderBtn)

	if !v.mangaMode || !gotOn || gotScope != MangaScopeFolder {
		t.Errorf("after folder pick: mangaMode=%v cb=(%v,%v), want true/(true,Folder)", v.mangaMode, gotOn, gotScope)
	}
	if v.mangaDialog != nil {
		t.Error("mangaDialog not cleared after choice")
	}
	if !v.topBar.mangaBtn.active || !v.progressBar.rightToLeft {
		t.Error("chrome not updated after enabling")
	}
}

func TestView_MangaDialog_Cancel_NoChange(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	called := false
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, func(bool, MangaScope) { called = true })
	win.SetContent(v.CanvasObject())

	v.openMangaDialog()
	test.Tap(v.mangaDialog.cancelBtn)
	if v.mangaMode || called {
		t.Error("Cancel changed state or fired callback")
	}
}

func TestView_MangaDialog_Open_SwallowsPageKeys(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{pages: testPages(3), current: 0}
	worker := engineworker.New()
	defer worker.Close()
	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, _ := newTestViewWithManga(win, worker, engine, engine.pages[0], PageDisplaySingle, false, nil)
	win.SetContent(v.CanvasObject())

	v.openMangaDialog()
	v.typedKey(&fyne.KeyEvent{Name: fyne.KeyRight})
	if engine.current != 0 {
		t.Error("page turned while manga dialog open")
	}
	v.typedKey(&fyne.KeyEvent{Name: fyne.KeyEscape})
	if v.mangaDialog != nil {
		t.Error("Escape didn't close manga dialog")
	}
}
```

Note: `pageImageLeft.Image == pages[1]` relies on `showPageSlot` assigning `img` unchanged when `detectBorders` is off (it does: `pageImg.Image = img`), and `testPages` returning distinct pointers.

- [ ] **Step 2: Run, confirm fail** — `.\test-quiet.ps1 ./internal/reader/... -run Manga`.

- [ ] **Step 3: Implement** in `view.go`

`Options` (after `OnContinueToNextIssueChanged`):

```go
	// MangaMode seeds right-to-left reading; OnMangaModeChanged reports a
	// manga dialog choice so the caller can persist it at that scope.
	MangaMode          bool
	OnMangaModeChanged func(enabled bool, scope MangaScope)
```

`View` fields (near `continueToNextIssue`):

```go
	mangaMode          bool
	onMangaModeChanged func(enabled bool, scope MangaScope)
	// mangaDialog is non-nil while the manga prompt is open.
	mangaDialog *mangaModeDialog
```

`newView` struct literal: add `mangaMode: opts.MangaMode, onMangaModeChanged: opts.OnMangaModeChanged,`.

After `v.continuePrevIndicator = newContinueIndicator(continueIndicatorLeft)`:

```go
	v.topBar.mangaBtn.onTapped = v.openMangaDialog
	v.applyMangaChrome()
```

New methods (place after `setContinueToNextIssue`):

```go
// applyMangaChrome syncs direction-dependent widgets to v.mangaMode.
func (v *View) applyMangaChrome() {
	v.topBar.mangaBtn.SetActive(v.mangaMode)
	v.progressBar.SetRightToLeft(v.mangaMode)
	v.continueIndicator.SetNext(!v.mangaMode)
	v.continuePrevIndicator.SetNext(v.mangaMode)
}

func (v *View) openMangaDialog() {
	if v.mangaDialog != nil {
		return
	}
	v.mangaDialog = showMangaModeDialog(v.win, v.mangaMode,
		func(scope MangaScope) { v.setMangaMode(!v.mangaMode, scope) },
		func() { v.mangaDialog = nil })
}

// setMangaMode applies a manga dialog choice immediately, reflows the
// current spread (slot order depends on it), and reports it.
func (v *View) setMangaMode(on bool, scope MangaScope) {
	v.mangaMode = on
	v.applyMangaChrome()
	v.syncContinueIndicator()
	if v.pageMode != PageDisplaySingle {
		v.turnToSpread(v.state.CurrentPage())
	}
	if v.onMangaModeChanged != nil {
		v.onMangaModeChanged(on, scope)
	}
}

// turnLeft/turnRight map physical direction to reading direction.
func (v *View) turnLeft() {
	if v.mangaMode {
		v.nextPage()
	} else {
		v.prevPage()
	}
}

func (v *View) turnRight() {
	if v.mangaMode {
		v.prevPage()
	} else {
		v.nextPage()
	}
}
```

`typedKey`: add at the top of the function:

```go
	if v.mangaDialog != nil {
		if e.Name == fyne.KeyEscape {
			v.mangaDialog.hide()
		}
		return
	}
```

and replace the first two cases:

```go
	case fyne.KeySpace:
		v.nextPage()
	case fyne.KeyRight:
		v.turnRight()
	case fyne.KeyLeft:
		v.turnLeft()
```

`pageAreaTapped`: replace body with direction-mapped zones:

```go
func (v *View) pageAreaTapped(zone tapZone) {
	forwardZone, backZone := tapZoneRight, tapZoneLeft
	if v.mangaMode {
		forwardZone, backZone = tapZoneLeft, tapZoneRight
	}
	if v.topBar.Visible() {
		if zone == forwardZone && v.canContinueToNextIssue() {
			v.nextPage()
			return
		}
		if zone == backZone && v.canContinueToPreviousIssue() {
			v.prevPage()
			return
		}
		v.hideBars()
		return
	}
	switch zone {
	case backZone:
		v.prevPage()
	case tapZoneCenter:
		v.showBars()
	case forwardZone:
		v.nextPage()
	}
}
```

`syncContinueIndicator`: pick physical widgets by direction:

```go
func (v *View) syncContinueIndicator() {
	nextInd, prevInd := v.continueIndicator, v.continuePrevIndicator
	if v.mangaMode {
		nextInd, prevInd = prevInd, nextInd
	}
	if v.canContinueToNextIssue() {
		nextInd.Show()
	} else {
		nextInd.Hide()
	}
	if v.canContinueToPreviousIssue() {
		prevInd.Show()
	} else {
		prevInd.Hide()
	}
}
```

`showSpread`: first statement:

```go
	if v.mangaMode && hasRight {
		left, right = right, left
		leftFailed, rightFailed = rightFailed, leftFailed
		leftAnimBytes, rightAnimBytes = rightAnimBytes, leftAnimBytes
	}
```

Update doc comments on `showSpread`, `pageAreaTapped`, `typedKey`, and `syncContinueIndicator` with one line each noting manga mode flips direction.

- [ ] **Step 4: Run** `.\test-quiet.ps1 ./internal/reader/...` → all pass (existing tests unchanged since `MangaMode` defaults false).
- [ ] **Step 5: Add auto-detect spread coverage** — copy `TestView_Manga_TwoPageSpread_EarlierPageOnRight` with `newTestViewWithAutoDetect`-style options (`AutoDetectSpreads: true`, tall pages via `testTallPage()` so pairs form) plus `MangaMode: true`; assert same swap. Run again → pass.
- [ ] **Step 6: Commit** (ask first) — `reader: manga mode view integration`

---

### Task 9: Library folder hashes + main.go wiring

**Files:**
- Modify: `internal/library/view.go`, `cmd/longbox-reader/main.go`
- Test: `internal/library/view_test.go`

- [ ] **Step 1: Failing test** — use the existing `view_test.go` fixture that builds a Library View showing a folder with comics (grep for a test calling `NeighboringComic` and copy its setup):

```go
func TestView_CurrentFolderComics(t *testing.T) {
	// setup: same as the NeighboringComic test fixture, folder with >=2 comics
	// (+ one unindexed comic if the fixture supports it)
	path, hashes := v.CurrentFolderComics()
	if path != <fixture folder path> {
		t.Errorf("path = %q", path)
	}
	// want every comic hash in cachedItems (indexed and unindexed), no folders
}
```

Fill in the fixture specifics from that test; assert exact hash slice.

- [ ] **Step 2: Run, confirm fail.**

- [ ] **Step 3: Implement** in `internal/library/view.go` (after `NeighboringComic`):

```go
// CurrentFolderComics returns the displayed folder's library-relative
// path and the hashes of every comic in it (indexed and unindexed).
func (v *View) CurrentFolderComics() (folderPath string, hashes []string) {
	folderPath = v.path[len(v.path)-1].Path
	for _, item := range v.cachedItems {
		switch {
		case item.comic != nil:
			hashes = append(hashes, item.comic.Hash)
		case item.unindexedComic != nil:
			hashes = append(hashes, item.unindexedComic.Hash)
		}
	}
	return folderPath, hashes
}
```

**Verify path format:** confirm `yacreader.Folder.Path` and `UnindexedComic.FolderPath` use the same library-relative form (e.g. both `"/Saga/Deluxe"`, root = `"/"`) — the unindexed-open path keys its folder row by `folderPath` passed into `onOpenUnindexedComic`, indexed opens by `CurrentFolderComics`'s path. If they differ, normalize in `CurrentFolderComics` / main.go before persisting, and note it in CLAUDE.md.

- [ ] **Step 4: main.go — lookup on open.** In `openComicInReader`, before `loading := ...`:

```go
	mangaFolder, mangaHashes := a.libraryView.CurrentFolderComics()
	var mangaMode bool
```

Inside the worker job, after the open succeeds (before `return img, err`):

```go
		if on, mErr := a.state.MangaMode(c.Hash, mangaFolder); mErr != nil {
			log.Printf("manga mode lookup for %s: %v", c.Hash, mErr)
		} else {
			mangaMode = on
		}
```

(`mangaMode` is written on the worker goroutine and read in the `fyne.Do` closure, which is dispatched from the worker's callback afterward — happens-after, no race.) Use whatever logging call main.go already uses (grep `log.Printf`/`fmt.Println`); add the import only if needed.

Add to the `reader.Options` literal:

```go
				MangaMode:          mangaMode,
				OnMangaModeChanged: a.mangaModeSaver(c.Hash, mangaFolder, mangaHashes),
```

Same in `onOpenUnindexedComic`, using `hash`, `folderPath`, and `_, mangaHashes := a.libraryView.CurrentFolderComics()` (folder path from the parameter).

New method:

```go
// mangaModeSaver persists a Reader manga-mode choice on the worker.
// Errors are logged, same as other Reader settings.
func (a *application) mangaModeSaver(hash, folderPath string, folderHashes []string) func(bool, reader.MangaScope) {
	return func(on bool, scope reader.MangaScope) {
		a.worker.Submit(func() (any, error) {
			if scope == reader.MangaScopeFolder {
				return nil, a.state.SetFolderMangaMode(folderPath, on, folderHashes)
			}
			return nil, a.state.SetComicMangaMode(hash, on)
		}, func(_ any, err error) {
			if err != nil {
				log.Printf("save manga mode: %v", err)
			}
		})
	}
}
```

- [ ] **Step 5:** `.\verify.ps1` → build, vet, gofmt, tests all clean.
- [ ] **Step 6: Commit** (ask first) — `wire manga mode persistence`

---

### Task 10: Docs + manual verification

- [ ] **Step 1: CLAUDE.md** — add after "Reader border detection":

```markdown
## Reader manga mode (`internal/reader`, `engine/progress`)

Right-to-left reading. Design doc: `docs/superpowers/specs/2026-09-22-reader-manga-mode-design.md`.

- Stored in `progress.db`: `manga_comic(hash)` override beats `manga_folder(library_dir, folder_path)` default, else off. Explicit `enabled` column so a comic can opt out of a manga folder. Folder choice clears overrides for the folder's comics (hashes passed by caller -- no folder column per comic, since hashes can move folders).
- `View.mangaMode` is the one flag: Left/Right keys and tap zones flip (Space/scroll/Home/End don't), `showSpread` swaps slot order, `seekSlider.RightToLeft` mirrors, `progressBar.SetRightToLeft` rebuilds its containers with sides swapped, continue indicators stay on their edge but swap labels.
```

- [ ] **Step 2: Manual check**
  - `.\build-gui.ps1`, then `.\run-gui.ps1 -LogPath scratch\manga.log`.
  - Open a comic; `.\send-keys.ps1 -Keys "{ENTER}"` to show bars; `.\screenshot.ps1 -Path scratch\manga-off.png`.
  - Click the Manga button (by hand, or ask user), pick "Just this comic"; screenshot `scratch\manga-on.png`. Check: button red, progress fill from right, prev/next covers swapped, labels swapped. `.\crop-zoom.ps1` on the progress bar for detail.
  - `.\send-keys.ps1 -Keys "{LEFT}"` → page advances; screenshot.
  - Switch to "2 pages": earlier page on the right.
  - Back out, reopen: setting persists. Try "Every comic in folder" on a sibling; open another comic in the folder → on. Disable just-this-comic on one → only that one off.
  - Read `scratch\manga.log` for any "manga mode" errors.
- [ ] **Step 3:** `.\verify.ps1 -Race` final.
- [ ] **Step 4: Commit** (ask first) — `docs: manga mode notes`
