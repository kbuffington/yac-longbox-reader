# Reader Cover/Title Panel Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Show a centered "now reading" card (cover thumbnail + title chip) over the comic page whenever the Reader's top bar / progress bar / dismiss overlay are shown, per
`docs/superpowers/specs/2026-08-08-reader-cover-title-panel-design.md`.

**Architecture:** A new `coverPanel` widget (`internal/reader/coverpanel.go`) with its own custom `fyne.Layout` becomes the center child of `View.barsLayer`'s existing `container.NewBorder`, so it shows/hides via the same `Show()`/`Hide()` calls `showBars`/`hideBars` already make on `topBar`/`progressBar`. It decodes its cover file off the UI goroutine on its own one-shot goroutine (no shared worker pool needed — a Reader session loads exactly one cover, once). `cmd/longbox-reader/main.go` supplies the title text and cover file path as two new plain strings passed into `reader.New`.

**Tech Stack:** Go, Fyne v2.8.0 (`canvas.Image`, custom `fyne.Layout`, `widget.Label`), no new dependencies.

---

## File structure

- **Create** `internal/reader/coverpanel.go` — the `coverPanel` widget, its `coverPanelLayout`, `containFitSize`, `decodeCoverFile`, and the grey placeholder image helper.
- **Create** `internal/reader/coverpanel_test.go` — unit tests for all of the above.
- **Modify** `internal/reader/view.go` — `View` gains a `coverPanel` field; `New`/`newView` gain `title string, coverPath string` params; `barsLayer`'s Border gains `v.coverPanel` as its center object; `showBars`/`hideBars` gain one call each; package doc comment mentions the new element.
- **Modify** `internal/reader/view_test.go` — the four `newTestView*` helpers pass `"", ""` through to `newView`'s two new params (call sites of the *helpers* are unaffected — only the helpers' own bodies change); two existing show/hide tests gain `coverPanel` assertions.
- **Modify** `cmd/longbox-reader/main.go` — `windowTitleForComic`'s name-resolution logic is factored into a new `issueDisplayName` helper; `onOpenComic` passes `issueDisplayName(c)` and `a.state.CoverPath(c.Hash)` into `reader.New`.

---

### Task 1: `coverPanelLayout` — cover image sizing

**Files:**
- Create: `internal/reader/coverpanel.go`
- Test: `internal/reader/coverpanel_test.go`

- [ ] **Step 1: Write the failing tests**

```go
package reader

import (
	"image"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
)

func syncDispatch(fn func()) { fn() }

// sizeApproxEqual compares two fyne.Sizes with a small tolerance --
// float32 division (e.g. 738/23) doesn't always land on an exact value,
// so tests whose expected numbers come from that kind of division can't
// reliably use exact equality.
func sizeApproxEqual(a, b fyne.Size) bool {
	const epsilon = 0.01
	diffW := a.Width - b.Width
	diffH := a.Height - b.Height
	return diffW > -epsilon && diffW < epsilon && diffH > -epsilon && diffH < epsilon
}

func TestCoverPanelLayout_MinSize_ReturnsZero(t *testing.T) {
	got := coverPanelLayout{}.MinSize(nil)
	if got != (fyne.Size{}) {
		t.Errorf("MinSize() = %v, want (0, 0)", got)
	}
}

// TestContainFitSize covers containFitSize as a pure function -- no
// widget/canvas involved. Deliberately NOT tested by setting
// canvas.Image.Image to nil and reading it back through a real widget:
// canvas.Image only treats Image as "our data" when Resource and File
// are both empty. If either is ever set (as an earlier draft of
// coverPanel's broken-cover state did, via theme.BrokenImageIcon()),
// Fyne's own rendering resolves that Resource into Image on the next
// paint pass -- confirmed directly, this silently overwrote a nil
// sentinel with a rasterized icon the first time the widget was actually
// laid out. Exercising containFitSize directly sidesteps that class of
// bug entirely, and the widget-level tests below always set Image
// directly (never Resource/File) for the same reason.
func TestContainFitSize(t *testing.T) {
	cases := []struct {
		name       string
		img        image.Image
		maxW, maxH float32
		want       fyne.Size
	}{
		{"nil image fills box", nil, 200, 300, fyne.NewSize(200, 300)},
		{"square image, width-constrained by a portrait box", image.NewRGBA(image.Rect(0, 0, 100, 100)), 480, 738, fyne.NewSize(480, 480)},
		{"tall image, height-constrained", image.NewRGBA(image.Rect(0, 0, 100, 1000)), 180, 600, fyne.NewSize(60, 600)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := containFitSize(c.img, c.maxW, c.maxH)
			if !sizeApproxEqual(got, c.want) {
				t.Errorf("containFitSize(...) = %v, want %v", got, c.want)
			}
		})
	}
}

// TestCoverPanelLayout_CoverSize_BelowCap_ScalesWithWindow confirms the
// cover's bounding box scales with the window (60%) when that's smaller
// than the 480x738 cap: a square 600x600 window gives a square 360x360
// box, and a square source image fills it exactly. p.cover.Image is set
// directly to a real image (never via coverPath/setCoverBroken) -- see
// TestContainFitSize's doc comment for why.
func TestCoverPanelLayout_CoverSize_BelowCap_ScalesWithWindow(t *testing.T) {
	p := newCoverPanel("", "", syncDispatch)
	p.cover.Image = image.NewRGBA(image.Rect(0, 0, 10, 10))
	win := test.NewTempWindow(t, p)
	win.Resize(fyne.NewSize(600, 600))
	p.Resize(fyne.NewSize(600, 600))

	want := fyne.NewSize(360, 360)
	if got := p.cover.Size(); got != want {
		t.Errorf("cover.Size() = %v, want %v", got, want)
	}
}

// TestCoverPanelLayout_CoverSize_WidthCapBinds confirms the 480 width cap
// is actually applied (not just the 60% fraction): a very wide source
// image in a huge window is width-constrained down to exactly the 480
// cap, well short of the 60%-of-window figure (1200) that would apply if
// the cap weren't there.
func TestCoverPanelLayout_CoverSize_WidthCapBinds(t *testing.T) {
	p := newCoverPanel("", "", syncDispatch)
	p.cover.Image = image.NewRGBA(image.Rect(0, 0, 2000, 100))
	win := test.NewTempWindow(t, p)
	win.Resize(fyne.NewSize(2000, 2000))
	p.Resize(fyne.NewSize(2000, 2000))

	want := fyne.NewSize(480, 24)
	if got := p.cover.Size(); got != want {
		t.Errorf("cover.Size() = %v, want %v", got, want)
	}
}

// TestCoverPanelLayout_CoverSize_HeightCapBinds is
// TestCoverPanelLayout_CoverSize_WidthCapBinds's counterpart for the 738
// height cap: a very tall source image in a huge window is
// height-constrained down to exactly 738.
func TestCoverPanelLayout_CoverSize_HeightCapBinds(t *testing.T) {
	p := newCoverPanel("", "", syncDispatch)
	p.cover.Image = image.NewRGBA(image.Rect(0, 0, 100, 2000))
	win := test.NewTempWindow(t, p)
	win.Resize(fyne.NewSize(2000, 2000))
	p.Resize(fyne.NewSize(2000, 2000))

	want := fyne.NewSize(float32(100)*(738.0/2000.0), 738)
	if got := p.cover.Size(); !sizeApproxEqual(got, want) {
		t.Errorf("cover.Size() = %v, want %v", got, want)
	}
}

// TestCoverPanelLayout_CoverAspectPreserved confirms containFitSize's
// real (non-degenerate) math applies through the whole widget: a
// 100x1000 image contain-fit within a 180x600 box (60% of a 300x1000
// window, both below the 480x738 cap) is height-constrained -- scale =
// 600/1000 = 0.6, so displayed size is 60x600, not the full box.
func TestCoverPanelLayout_CoverAspectPreserved(t *testing.T) {
	p := newCoverPanel("", "", syncDispatch)
	p.cover.Image = image.NewRGBA(image.Rect(0, 0, 100, 1000))
	win := test.NewTempWindow(t, p)
	win.Resize(fyne.NewSize(300, 1000))
	p.Resize(fyne.NewSize(300, 1000))

	want := fyne.NewSize(60, 600)
	if got := p.cover.Size(); !sizeApproxEqual(got, want) {
		t.Errorf("cover.Size() = %v, want %v", got, want)
	}
}
```

**A note on why this differs from a naive first draft:** an earlier version of these tests tried to
use `coverPath=""` (the broken-cover state) as a cheap way to get a `nil` `cover.Image`, relying on
`containFitSize`'s "nil fills the box exactly" branch. That doesn't work: it requires the broken
state to be represented via `canvas.Image.Resource` (e.g. `theme.BrokenImageIcon()`), and Fyne's own
rendering resolves a set `Resource` into `Image` the first time the widget is actually laid out --
confirmed directly, this silently overwrote the `nil` sentinel with a rasterized icon partway through
a test, in a way that looked like the cap logic itself was broken until traced back. The fix (below,
Step 3) is to never use `Resource`/`File` for any of coverPanel's cover states, keeping `Image`
entirely under this code's own control -- the same convention `internal/library/tile.go`'s
`setCoverImage` already documents and relies on. The tests above route around the whole issue by
setting `p.cover.Image` directly (safe, since `Resource`/`File` are now never touched) or by testing
`containFitSize` as a pure function.

- [ ] **Step 2: Run to verify it fails**

Run: `.\test.ps1 ./internal/reader/... -run 'TestCoverPanelLayout|TestContainFitSize' -v`
Expected: build failure — `newCoverPanel`, `coverPanelLayout`, `containFitSize` don't exist yet.

- [ ] **Step 3: Implement `coverpanel.go` (cover-sizing pieces only for now)**

```go
// Package reader's coverPanel is the "now reading" card shown centered
// over the page whenever topBar/progressBar are shown (see
// View.showBars/hideBars): the comic's cover thumbnail, with its title
// in a dark chip directly below it. Purely informational -- it carries
// no tap handling of its own, so a tap on it falls through to
// pageArea's existing tap-to-dismiss behavior via the dismissOverlay it
// renders on top of (see view.go's pageAreaTapped).
package reader

import (
	"image"
	"image/color"
	_ "image/jpeg" // YACReaderLibrary's pre-generated cover thumbnails are JPEGs
	_ "image/png"  // this package's test fixtures are PNGs
	"os"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	// coverPanelMaxWidth/Height cap the cover's bounding box regardless
	// of window size -- comic-cover aspect ratio (480/738 ~= 0.65), so
	// the width and height caps rarely both bind on the same window
	// shape.
	coverPanelMaxWidth  float32 = 480
	coverPanelMaxHeight float32 = 738
	// coverPanelSizeFraction is what fraction of the space coverPanel is
	// given (see newView's barsLayer wiring) the cover's bounding box
	// targets, before the max-size caps above are applied. A starting
	// point tuned visually, not a hard requirement (see the design doc).
	coverPanelSizeFraction float32 = 0.6
	// titleChipMaxWidthFraction is the title chip's own cap, independent
	// of the cover's width -- most titles are wider than the cover, and
	// that's fine (see the design doc's "Layout & sizing" section).
	titleChipMaxWidthFraction float32 = 0.9
	// coverPanelGap is the fixed space between the cover and the title
	// chip beneath it.
	coverPanelGap float32 = 16
	// coverPanelProbeSize is a generously large width/height used to
	// measure widget.Label's natural (unwrapped) size before deciding
	// whether it needs to be width-constrained -- see coverPanelLayout.
	coverPanelProbeSize float32 = 4000
)

// coverPanelPlaceholder is a solid grey image shown in the cover slot
// until the real cover has decoded -- same idea as
// internal/library/tile.go's coverPlaceholder, duplicated here rather
// than exported across the package boundary (internal/reader stays
// decoupled from internal/library, same reasoning as this package
// duplicating stripKnownExtension instead of importing it).
var coverPanelPlaceholder = newSolidImage(color.Gray{Y: 0xd8}, 16, 23)

// coverPanelBroken is shown in the cover slot when coverPath is empty or
// the decode fails. Deliberately a plain solid image rather than
// theme.BrokenImageIcon() set via canvas.Image's Resource field: once
// Resource (or File) is non-empty, Fyne's own rendering re-decodes it
// into the Image field on every paint pass (confirmed directly -- a
// vector icon set via Resource gets rasterized into Image the first
// time the widget is actually laid out, clobbering whatever Image held
// before), which breaks both containFitSize's "nil Image" sentinel and
// this codebase's own established "set Image directly, Resource/File
// stay empty" convention (see setCoverImage below, and
// internal/library/tile.go's setCoverImage doc comment for the same
// convention there). Keeping every cover state -- placeholder, broken,
// loaded -- as a plain Image value avoids that entirely.
var coverPanelBroken = newSolidImage(color.NRGBA{R: 0x99, G: 0x40, B: 0x40, A: 0xff}, 16, 23)

func newSolidImage(c color.Color, w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

type coverPanel struct {
	widget.BaseWidget
	cover   *canvas.Image
	titleBg *canvas.Rectangle
	title   *widget.Label
	content fyne.CanvasObject
}

// newCoverPanel builds a coverPanel showing title, decoding coverPath in
// the background (see loadCover). Starts visible -- newView's own
// trailing hideBars() call is what actually hides it, same as
// topBar/progressBar.
func newCoverPanel(title, coverPath string, dispatch func(func())) *coverPanel {
	return newCoverPanelWithDecode(title, coverPath, decodeCoverFile, dispatch)
}

// newCoverPanelWithDecode is newCoverPanel's real constructor, taking
// decode explicitly so tests can inject a controllable fake instead of
// touching real files -- same dependency-injection shape as
// internal/library's coverLoader.decode field.
func newCoverPanelWithDecode(title, coverPath string, decode func(path string) (image.Image, error), dispatch func(func())) *coverPanel {
	p := &coverPanel{
		cover:   canvas.NewImageFromImage(coverPanelPlaceholder),
		titleBg: canvas.NewRectangle(color.Black),
		title:   widget.NewLabel(title),
	}
	p.cover.FillMode = canvas.ImageFillContain
	// p.title.Wrapping is set dynamically by coverPanelLayout.Layout on
	// every layout pass (see its doc comment), not fixed here.

	raw := container.New(coverPanelLayout{}, p.cover, p.titleBg, p.title)
	// overlayBarColors (progressbar.go) forces white text so the title
	// reads clearly against titleBg's black background -- canvas.Image
	// and canvas.Rectangle don't consult theme colors at all, so this
	// only ever affects p.title.
	p.content = container.NewThemeOverride(raw, overlayBarColors{theme.DefaultTheme()})
	p.ExtendBaseWidget(p)

	p.loadCover(coverPath, decode, dispatch)
	return p
}

// loadCover shows the broken-image state immediately for an empty path
// (no point starting a decode goroutine that can only fail), otherwise
// decodes off the UI goroutine and dispatches the result back -- same
// reasoning as internal/library's coverLoader, but without its worker
// pool/cache/dedup machinery: a Reader session loads exactly one cover,
// once, for as long as it's open.
func (p *coverPanel) loadCover(path string, decode func(string) (image.Image, error), dispatch func(func())) {
	if path == "" {
		p.setCoverBroken()
		return
	}
	go func() {
		img, err := decode(path)
		dispatch(func() {
			if err != nil {
				p.setCoverBroken()
				return
			}
			p.setCoverImage(img)
		})
	}()
}

// setCoverImage displays img as the cover -- see coverPanelBroken's doc
// comment for why Resource/File are always cleared rather than ever
// used to display a state.
func (p *coverPanel) setCoverImage(img image.Image) {
	p.cover.Image = img
	p.cover.Resource = nil
	p.cover.File = ""
	p.cover.Refresh()
	p.Refresh()
}

// setCoverBroken shows the broken-cover placeholder -- called for an
// empty coverPath or a decode failure.
func (p *coverPanel) setCoverBroken() {
	p.setCoverImage(coverPanelBroken)
}

func (p *coverPanel) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(p.content)
}

// decodeCoverFile opens and decodes an image file from disk -- the
// Reader's equivalent of internal/library/coverloader.go's decodeCover,
// minus that function's downscaling (a Reader session decodes its one
// cover exactly once, so the memory tradeoff that exists for a
// 200-entry grid cache doesn't apply here).
func decodeCoverFile(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	return img, nil
}

// coverPanelLayout centers a vertical "card" (cover image, then a fixed
// gap, then the title chip) within whatever space it's given -- see
// view.go's barsLayer wiring for what that space actually is (Border's
// center slot: full window width, window height minus
// topBar/progressBar's current heights).
type coverPanelLayout struct{}

// MinSize returns zero regardless of the card's natural content size,
// same reasoning as pagearea.go's pageSpreadLayout.MinSize: while the
// panel is shown, a non-zero MinSize here would impose an unwanted floor
// on barsLayer's own minimum size (a hidden child's MinSize isn't
// consulted at all, so this only matters while visible).
func (coverPanelLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(0, 0)
}

func (coverPanelLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	cover := objects[0].(*canvas.Image)
	chipBg := objects[1].(*canvas.Rectangle)
	title := objects[2].(*widget.Label)

	// A degenerate (0-sized) Layout pass happens at construction time --
	// container.NewThemeOverride's own constructor calls Refresh() on its
	// wrapped content before this widget has ever been given real
	// dimensions. Nothing meaningful can be laid out yet, so skip it.
	if size.Width <= 0 || size.Height <= 0 {
		return
	}

	boxW := size.Width * coverPanelSizeFraction
	if boxW > coverPanelMaxWidth {
		boxW = coverPanelMaxWidth
	}
	boxH := size.Height * coverPanelSizeFraction
	if boxH > coverPanelMaxHeight {
		boxH = coverPanelMaxHeight
	}
	coverSize := containFitSize(cover.Image, boxW, boxH)

	chipCapWidth := size.Width * titleChipMaxWidthFraction

	// Measure title's natural (unwrapped) width with Wrapping temporarily
	// off. This isn't optional bookkeeping: Fyne's RichText (which Label
	// renders through) only reports a real content-based MinSize().Width
	// when Wrapping is off -- with wrapping on, wrapped text can always
	// be squeezed into an arbitrarily narrow column one word at a time,
	// so MinSize().Width degenerates to just 2*theme.InnerPadding()
	// regardless of content (confirmed directly against Fyne's own
	// source, widget/richtext.go's textRenderer.calculateMin: the
	// content-width accumulation is inside an `if wrap == TextWrapOff`
	// guard). MinSize().Height has no such guard and stays meaningful
	// even with wrapping on, which is what the wrapped branch below
	// relies on. widget.Label's own RichText renderer insets its text by
	// theme.InnerPadding() on every side regardless of the box size it's
	// given (see internal/library/tile.go's titleStatusGap comment for
	// the same quirk), so both MinSize() results already include that
	// inset -- titleBg is sized to match exactly, with no additional
	// padding layered on top.
	title.Wrapping = fyne.TextWrapOff
	title.Resize(fyne.NewSize(coverPanelProbeSize, coverPanelProbeSize))
	natural := title.MinSize()

	var labelSize fyne.Size
	if natural.Width <= chipCapWidth {
		title.Resize(natural)
		labelSize = natural
	} else {
		title.Wrapping = fyne.TextWrapWord
		title.Resize(fyne.NewSize(chipCapWidth, coverPanelProbeSize))
		labelSize = fyne.NewSize(chipCapWidth, title.MinSize().Height)
		title.Resize(labelSize)
	}

	totalHeight := coverSize.Height + coverPanelGap + labelSize.Height
	top := (size.Height - totalHeight) / 2
	if top < 0 {
		top = 0
	}

	cover.Move(fyne.NewPos((size.Width-coverSize.Width)/2, top))
	cover.Resize(coverSize)

	chipPos := fyne.NewPos((size.Width-labelSize.Width)/2, top+coverSize.Height+coverPanelGap)
	chipBg.Move(chipPos)
	chipBg.Resize(labelSize)
	title.Move(chipPos)
}

// containFitSize returns the size an image with img's aspect ratio would
// render at, contain-fit within a maxW x maxH box (aspect preserved,
// never cropped) -- same math as pagearea.go's layoutFlushAgainstSeam,
// but centered rather than pushed to one edge, and taking the box
// dimensions directly rather than reading a canvas.Image's own current
// size. A nil img fills the box exactly, since there's no real aspect
// ratio to preserve -- coverPanel itself never actually passes nil here
// (see coverPanelBroken's doc comment), but this stays a defined,
// directly-testable behavior for a nil image in general.
func containFitSize(img image.Image, maxW, maxH float32) fyne.Size {
	if img == nil || maxW <= 0 || maxH <= 0 {
		return fyne.NewSize(maxW, maxH)
	}
	b := img.Bounds()
	imgW, imgH := float32(b.Dx()), float32(b.Dy())
	if imgW <= 0 || imgH <= 0 {
		return fyne.NewSize(maxW, maxH)
	}
	if scaledWidth := imgW * (maxH / imgH); scaledWidth <= maxW {
		return fyne.NewSize(scaledWidth, maxH)
	}
	return fyne.NewSize(maxW, imgH*(maxW/imgW))
}
```

- [ ] **Step 4: Run to verify it passes**

Run: `.\test.ps1 ./internal/reader/... -run 'TestCoverPanelLayout|TestContainFitSize' -v`
Expected: PASS (all cases)

- [ ] **Step 5: Commit**

```bash
git add internal/reader/coverpanel.go internal/reader/coverpanel_test.go
git commit -m "Add coverPanel widget with cover-image sizing"
```

---

### Task 2: Title chip sizing/wrapping

**Files:**
- Modify: `internal/reader/coverpanel_test.go`

- [ ] **Step 1: Write the failing tests**

Add `"fyne.io/fyne/v2/theme"` to `coverpanel_test.go`'s import block first — the tests below call
`theme.TextSize()`.

```go
// TestCoverPanelLayout_TitleChip_ShortTitle_HugsSingleLine confirms a
// short title's chip exactly matches the label's own rendered size (no
// extra padding), well under the 90%-of-window cap (proving it's
// hugging the text, not capped) but comfortably wider than
// 2*theme.InnerPadding() alone -- the degenerate value
// widget.Label.MinSize().Width falls back to whenever Wrapping is left
// on (see coverPanelLayout.Layout's doc comment); a regression back to
// measuring width with wrapping on would still pass a bare "< cap"
// check since that degenerate value is tiny, so this pins down that the
// measurement is actually content-based instead.
func TestCoverPanelLayout_TitleChip_ShortTitle_HugsSingleLine(t *testing.T) {
	p := newCoverPanel("Foo 1", "", syncDispatch)
	win := test.NewTempWindow(t, p)
	win.Resize(fyne.NewSize(2000, 2000))
	p.Resize(fyne.NewSize(2000, 2000))

	if got, want := p.titleBg.Size(), p.title.Size(); got != want {
		t.Errorf("titleBg.Size() = %v, want %v (exactly the label's own size)", got, want)
	}
	if cap := float32(2000) * titleChipMaxWidthFraction; p.titleBg.Size().Width >= cap {
		t.Errorf("titleBg.Size().Width = %v, want well under the %v cap (short title should hug, not cap)", p.titleBg.Size().Width, cap)
	}
	if minSane := float32(30); p.titleBg.Size().Width < minSane {
		t.Errorf("titleBg.Size().Width = %v, want > %v (content-based, not the wrapping-on degenerate minimum)", p.titleBg.Size().Width, minSane)
	}
}

// TestCoverPanelLayout_TitleChip_LongTitle_WrapsAndCapsWidth confirms a
// title too long to fit at the 90%-of-window cap wraps instead of
// exceeding it: width is pinned exactly to the cap, and height grows
// past a generous single-line bound, proving multiple lines were laid
// out.
func TestCoverPanelLayout_TitleChip_LongTitle_WrapsAndCapsWidth(t *testing.T) {
	long := ""
	for i := 0; i < 30; i++ {
		long += "Very Long Issue Title "
	}
	p := newCoverPanel(long, "", syncDispatch)
	win := test.NewTempWindow(t, p)
	win.Resize(fyne.NewSize(300, 1000))
	p.Resize(fyne.NewSize(300, 1000))

	wantWidth := float32(300) * titleChipMaxWidthFraction
	if got := p.titleBg.Size().Width; got != wantWidth {
		t.Errorf("titleBg.Size().Width = %v, want exactly %v (capped)", got, wantWidth)
	}
	if minMultiLine := theme.TextSize() * 1.5; p.titleBg.Size().Height <= minMultiLine {
		t.Errorf("titleBg.Size().Height = %v, want > %v (evidence of wrapping to multiple lines)", p.titleBg.Size().Height, minMultiLine)
	}
}

// TestCoverPanelLayout_ChipBelowCoverWithGap confirms the two-piece
// card's vertical relationship: the chip sits exactly coverPanelGap
// below the cover's bottom edge, and both are centered on the same
// vertical midline.
func TestCoverPanelLayout_ChipBelowCoverWithGap(t *testing.T) {
	p := newCoverPanel("Foo", "", syncDispatch)
	win := test.NewTempWindow(t, p)
	win.Resize(fyne.NewSize(800, 800))
	p.Resize(fyne.NewSize(800, 800))

	wantChipY := p.cover.Position().Y + p.cover.Size().Height + coverPanelGap
	if got := p.titleBg.Position().Y; got != wantChipY {
		t.Errorf("titleBg.Position().Y = %v, want %v (coverPanelGap below the cover)", got, wantChipY)
	}

	coverMid := p.cover.Position().X + p.cover.Size().Width/2
	chipMid := p.titleBg.Position().X + p.titleBg.Size().Width/2
	if diff := coverMid - chipMid; diff > 0.01 || diff < -0.01 {
		t.Errorf("cover midline = %v, chip midline = %v, want equal (both centered)", coverMid, chipMid)
	}
}
```

**A second root-cause correction, found running these tests:** Task 1's `Layout` measured title's natural
width by resizing it to a huge probe box and reading `MinSize()`, on the theory that `MinSize()` at a
generous width reports the text's true single-line size. That's wrong for a `widget.Label` with
`Wrapping` on: confirmed directly against Fyne's own source
(`widget/richtext.go`'s `textRenderer.calculateMin`), the content-width accumulation only happens
inside an `if wrap == TextWrapOff` branch -- with wrapping on, `MinSize().Width` always degenerates to
just `2*theme.InnerPadding()` (16px in the default theme) regardless of how long the text actually is,
since word-wrapped text can theoretically be squeezed into an arbitrarily narrow column one word at a
time. In practice this meant every title's chip was sized to a constant ~16px, which the *first* draft
of `TestCoverPanelLayout_TitleChip_ShortTitle_HugsSingleLine` didn't catch (its assertions were only
"matches the label's own size" and "under the cap" -- both trivially true even at 16px). The fix
(already applied above, in Task 1's `Layout`): measure natural width with `Wrapping` temporarily set to
`TextWrapOff` (where `MinSize().Width` *is* content-based), and only switch `Wrapping` on -- for the
actual wrapped-height measurement, which has no such guard -- once that natural width is confirmed to
exceed the cap. The `ShortTitle` test above now additionally asserts the chip is comfortably wider than
that 16px degenerate floor, so a regression back to measuring with wrapping on would fail loudly instead
of silently passing.

- [ ] **Step 2: Run to verify it fails**

Run: `.\test.ps1 ./internal/reader/... -run TestCoverPanelLayout_TitleChip -v`
Expected: FAIL — `TestCoverPanelLayout_TitleChip_ShortTitle_HugsSingleLine` and
`_LongTitle_WrapsAndCapsWidth` fail (the sizing logic from Task 1 already implements this, so
confirm what actually fails: if Task 1's implementation is correct, these should already pass —
this step exists to catch a mismatch between the design's stated behavior and what Task 1 actually
built; if they pass immediately, that's fine, skip to Step 4).

- [ ] **Step 3: Fix any mismatch found in Step 2**

If Step 2's tests failed, adjust `coverPanelLayout.Layout` (already written in Task 1) until they
pass — the algorithm is already in place; this task's tests are what pin down its exact behavior.

- [ ] **Step 4: Run to verify it passes**

Run: `.\test.ps1 ./internal/reader/... -run TestCoverPanelLayout -v`
Expected: PASS (all cases, including Task 1's)

- [ ] **Step 5: Commit**

```bash
git add internal/reader/coverpanel_test.go
git commit -m "Pin down coverPanel title-chip sizing/wrapping behavior"
```

---

### Task 3: Cover loading states (placeholder / broken / loaded)

**Files:**
- Modify: `internal/reader/coverpanel_test.go`

- [ ] **Step 1: Write the failing tests**

```go
func TestCoverPanel_New_SetsTitleText(t *testing.T) {
	p := newCoverPanel("Some Issue (2024)", "", syncDispatch)
	if got := p.title.Text; got != "Some Issue (2024)" {
		t.Errorf("title.Text = %q, want %q", got, "Some Issue (2024)")
	}
}

func TestCoverPanel_New_EmptyCoverPath_ShowsBrokenImmediately(t *testing.T) {
	p := newCoverPanel("", "", syncDispatch)
	if p.cover.Image != image.Image(coverPanelBroken) {
		t.Error("cover.Image != coverPanelBroken with an empty coverPath")
	}
	if p.cover.Resource != nil {
		t.Error("cover.Resource != nil with an empty coverPath -- coverPanel never sets Resource, see coverPanelBroken's doc comment")
	}
}

func TestCoverPanel_Load_ValidPath_DecodesAndDisplays(t *testing.T) {
	want := image.NewRGBA(image.Rect(0, 0, 5, 5))
	decode := func(path string) (image.Image, error) { return want, nil }
	pending := make(chan func(), 1)
	p := newCoverPanelWithDecode("Title", "irrelevant-path", decode, func(fn func()) { pending <- fn })

	select {
	case fn := <-pending:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("expected a dispatched cover update, got none within 2s")
	}

	if p.cover.Image != image.Image(want) {
		t.Error("cover.Image not set to the decoded image after a successful load")
	}
}

func TestCoverPanel_Load_DecodeError_ShowsBroken(t *testing.T) {
	decode := func(path string) (image.Image, error) { return nil, errors.New("boom") }
	pending := make(chan func(), 1)
	p := newCoverPanelWithDecode("Title", "irrelevant-path", decode, func(fn func()) { pending <- fn })

	select {
	case fn := <-pending:
		fn()
	case <-time.After(2 * time.Second):
		t.Fatal("expected a dispatched cover update, got none within 2s")
	}

	if p.cover.Image != image.Image(coverPanelBroken) {
		t.Error("expected coverPanelBroken after a decode error")
	}
}

// TestDecodeCoverFile_ReadsRealFile is a thin smoke test for the default
// decode function (as opposed to the injected fakes above), confirming
// it actually reads and decodes image bytes from disk.
func TestDecodeCoverFile_ReadsRealFile(t *testing.T) {
	path := writeTestCoverFile(t, 3, 4)

	img, err := decodeCoverFile(path)
	if err != nil {
		t.Fatalf("decodeCoverFile(%q) error = %v", path, err)
	}
	b := img.Bounds()
	if b.Dx() != 3 || b.Dy() != 4 {
		t.Errorf("decoded image bounds = %v, want 3x4", b)
	}
}
```

Add a small test-only helper (mirrors `internal/library/testhelpers_test.go`'s
`writeTestCoverFile`, duplicated rather than shared across the package boundary) to
`internal/reader/coverpanel_test.go`:

```go
func writeTestCoverFile(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 100, G: 150, B: 200, A: 255})
		}
	}
	path := filepath.Join(t.TempDir(), "cover.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("creating test cover file: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encoding test cover file: %v", err)
	}
	return path
}
```

Update `coverpanel_test.go`'s imports to add `"errors"`, `"image/color"`, `"os"`,
`"path/filepath"`, `"image/png"`, and `"time"` — `"image/color"` is used by `writeTestCoverFile`'s
`color.RGBA{...}` above, and was deliberately left out of Task 1's imports since nothing before
this point used it.

- [ ] **Step 2: Run to verify it fails**

Run: `.\test.ps1 ./internal/reader/... -run 'TestCoverPanel_|TestDecodeCoverFile' -v`
Expected: PASS immediately for most cases — `newCoverPanel`/`newCoverPanelWithDecode`/
`decodeCoverFile`/`setCoverBroken`/`setCoverImage` were all already implemented in Task 1 to make
the sizing tests constructible. If any of these fail, that's the real signal (e.g. a wiring bug in
`loadCover`); fix `coverpanel.go` until they pass. This task exists to pin down and verify the
loading-state behavior explicitly, not to introduce new production code.

- [ ] **Step 3: Fix anything Step 2 turned up, then re-run until it passes**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS (whole package)

- [ ] **Step 4: Commit**

```bash
git add internal/reader/coverpanel_test.go
git commit -m "Add coverPanel cover-loading state tests"
```

---

### Task 4: Wire `coverPanel` into `View`

**Files:**
- Modify: `internal/reader/view.go`
- Modify: `internal/reader/view_test.go`

- [ ] **Step 1: Update `view.go`'s package doc comment**

In the doc comment at the top of `view.go`, change:

```
// arrow-key/spacebar navigation (plus Home/End to jump straight to the
// first/last page, unaffected by menu visibility), a top overlay bar
// (pages-per-screen dropdown, settings cog) and a bottom overlay progress
// bar (current page, a draggable slider, total pages) that show together
```

to:

```
// arrow-key/spacebar navigation (plus Home/End to jump straight to the
// first/last page, unaffected by menu visibility), a top overlay bar
// (pages-per-screen dropdown, settings cog), a centered "now reading"
// card (cover thumbnail + title -- see coverpanel.go) and a bottom
// overlay progress bar (current page, a draggable slider, total pages)
// that all show together
```

- [ ] **Step 2: Add the `coverPanel` field to `View`**

In the `View` struct, add alongside the existing `topBar`/`progressBar`/`backButton` fields:

```go
	topBar         *topBar
	progressBar    *progressBar
	coverPanel     *coverPanel
	backButton     *backButton
```

- [ ] **Step 3: Add `title`/`coverPath` params to `New`/`newView`**

```go
func New(win fyne.Window, worker *engineworker.Worker, state Engine, title string, coverPath string, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), pageMode PageDisplayMode, onPageDisplayModeChanged func(mode PageDisplayMode), autoDetectSpreads bool, onSpreadAutoDetectChanged func(auto bool), onToggleFullScreen func()) *View {
	return newView(win, worker, state, title, coverPath, firstPage, onBack, backgroundWhite, onBackgroundColorChanged, pageMode, onPageDisplayModeChanged, autoDetectSpreads, onSpreadAutoDetectChanged, onToggleFullScreen, fyne.Do)
}

func newView(win fyne.Window, worker *engineworker.Worker, state Engine, title string, coverPath string, firstPage image.Image, onBack func(), backgroundWhite bool, onBackgroundColorChanged func(white bool), pageMode PageDisplayMode, onPageDisplayModeChanged func(mode PageDisplayMode), autoDetectSpreads bool, onSpreadAutoDetectChanged func(auto bool), onToggleFullScreen func(), dispatch func(func())) *View {
```

Also update `New`'s doc comment to mention the two new params (title/coverPath feed the new
cover/title card — see `docs/superpowers/specs/2026-08-08-reader-cover-title-panel-design.md`).

- [ ] **Step 4: Construct `coverPanel` and wire it into `barsLayer`**

Change:

```go
	v.topBar = newTopBar(v.pageMode, v.openReadingSettings, v.setPageDisplayMode)
	v.progressBar = newProgressBar(state.PageCount(), v.seekPage)
	v.backButton = newBackButton(backgroundWhite, v.back)
```

to:

```go
	v.topBar = newTopBar(v.pageMode, v.openReadingSettings, v.setPageDisplayMode)
	v.progressBar = newProgressBar(state.PageCount(), v.seekPage)
	v.coverPanel = newCoverPanel(title, coverPath, v.dispatch)
	v.backButton = newBackButton(backgroundWhite, v.back)
```

Change:

```go
	v.barsLayer = container.NewBorder(v.topBar, v.progressBar, nil, nil)
```

to:

```go
	v.barsLayer = container.NewBorder(v.topBar, v.progressBar, nil, nil, v.coverPanel)
```

- [ ] **Step 5: Wire `coverPanel` into `showBars`/`hideBars`**

These are one-line insertions into the existing function bodies — leave each function's doc comment
above it untouched; only the lines shown below change.

In `showBars`, insert `v.coverPanel.Show()` right after `v.progressBar.Show()` (before
`v.pageArea.SetOverlayVisible(true)`), so the body reads:

```go
	v.topBar.Show()
	v.progressBar.Show()
	v.coverPanel.Show()
	v.pageArea.SetOverlayVisible(true)
	v.barsLayer.Refresh()
	v.backButton.SetBarVisible(true)
	v.resetBarsHideTimer()
```

In `hideBars`, insert `v.coverPanel.Hide()` right after `v.progressBar.Hide()` (before
`v.pageArea.SetOverlayVisible(false)`), so the body reads:

```go
	v.topBar.Hide()
	v.progressBar.Hide()
	v.coverPanel.Hide()
	v.pageArea.SetOverlayVisible(false)
	v.backButton.SetBarVisible(false)
	if v.barsHideTimer != nil {
		v.barsHideTimer.Stop()
	}
```

- [ ] **Step 6: Update the four test helpers in `view_test.go`**

Each helper's own body threads two empty strings through to `newView` in the new `title,
coverPath` position — the helpers' own external signatures are unchanged, so none of their ~40
call sites (calls *to the helpers*) need editing. One test bypasses the helpers and calls
`newView` directly, though — see the next step.

```go
func newTestView(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, onBack func()) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, "", "", firstPage, onBack, false, nil, PageDisplaySingle, nil, false, nil, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	return v, pending
}
```

```go
func newTestViewWithBackground(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, backgroundWhite bool, onBackgroundColorChanged func(bool)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, "", "", firstPage, func() {}, backgroundWhite, onBackgroundColorChanged, PageDisplaySingle, nil, false, nil, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	return v, pending
}
```

```go
func newTestViewWithPages(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, pageMode PageDisplayMode, onPageDisplayModeChanged func(PageDisplayMode)) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, "", "", firstPage, func() {}, false, nil, pageMode, onPageDisplayModeChanged, false, nil, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	return v, pending
}
```

```go
func newTestViewWithAutoDetect(win fyne.Window, worker *engineworker.Worker, state Engine, firstPage image.Image, pageMode PageDisplayMode, autoDetectSpreads bool) (*View, chan func()) {
	pending := make(chan func(), 8)
	v := newView(win, worker, state, "", "", firstPage, func() {}, false, nil, pageMode, nil, autoDetectSpreads, nil, testToggleFullScreen(win), func(fn func()) { pending <- fn })
	return v, pending
}
```

- [ ] **Step 7: Update the one test that calls `newView` directly, bypassing all four helpers**

`TestView_SetSpreadAutoDetect_ReflowsImmediately` (`view_test.go`, currently around line 370) calls
`newView` directly rather than through a helper — it's the only such call site in the file. Change:

```go
	v := newView(win, worker, engine, pages[0], func() {}, false, nil, PageDisplayTwoPage, nil, false, func(auto bool) { gotChange = auto }, testToggleFullScreen(win), func(fn func()) { pending <- fn })
```

to:

```go
	v := newView(win, worker, engine, "", "", pages[0], func() {}, false, nil, PageDisplayTwoPage, nil, false, func(auto bool) { gotChange = auto }, testToggleFullScreen(win), func(fn func()) { pending <- fn })
```

Before moving on, grep the file for any other direct `newView(` call to make sure this was the only
one: `grep -n "newView(" internal/reader/view_test.go` — every match should be either one of the
four helper definitions (already updated in Step 6) or this one line.

- [ ] **Step 8: Extend the two existing show/hide tests with `coverPanel` assertions**

In `TestView_MenusStartHidden`, add after the existing `progressBar.Visible()` check:

```go
	if v.coverPanel.Visible() {
		t.Error("coverPanel.Visible() = true immediately after newView, want false")
	}
```

In `TestView_KeyEnter_TogglesBars`, change both combined conditions to include `coverPanel`:

```go
	handler(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if !v.topBar.Visible() || !v.progressBar.Visible() || !v.coverPanel.Visible() || !v.pageArea.dismissOverlay.Visible() {
		t.Fatal("bars/overlay not all shown after KeyReturn while hidden")
	}

	handler(&fyne.KeyEvent{Name: fyne.KeyReturn})
	if v.topBar.Visible() || v.progressBar.Visible() || v.coverPanel.Visible() || v.pageArea.dismissOverlay.Visible() {
		t.Error("bars/overlay not all hidden after a second KeyReturn (toggle)")
	}
```

- [ ] **Step 9: Run the whole package's tests**

Run: `.\test.ps1 ./internal/reader/... -v`
Expected: PASS (every test in the package, including all the pre-existing ones — this is the step
that would catch a signature-mismatch typo across the four helpers or a missed direct `newView`
call site)

- [ ] **Step 10: Commit**

```bash
git add internal/reader/view.go internal/reader/view_test.go
git commit -m "Wire coverPanel into View's show/hide-bars cycle"
```

---

### Task 5: Wire `main.go`

**Files:**
- Modify: `cmd/longbox-reader/main.go`

- [ ] **Step 1: Extract `issueDisplayName` and update `windowTitleForComic`**

Replace:

```go
// windowTitleForComic returns the OS title bar text to show while c is
// open in the Reader: c.Title if YACReader has that metadata set (never
// has a file extension baked in), else c.FileName with a trailing
// .cbz/.cbr extension stripped -- a file extension never belongs in a
// window title, and always suffixed with " - "+appTitle so the
// taskbar/alt-tab entry still reads as this app, not just the issue
// name.
func windowTitleForComic(c yacreader.Comic) string {
	name := c.Title
	if name == "" {
		name = stripKnownExtension(c.FileName)
	}
	return name + " - " + appTitle
}
```

with:

```go
// issueDisplayName returns c's display name: c.Title if YACReader has
// that metadata set (never has a file extension baked in), else
// c.FileName with a trailing .cbz/.cbr extension stripped -- a file
// extension never belongs in a display name. Shared by
// windowTitleForComic (OS title bar) and onOpenComic (the Reader's
// cover/title panel), so both always agree on the same issue name.
func issueDisplayName(c yacreader.Comic) string {
	if c.Title != "" {
		return c.Title
	}
	return stripKnownExtension(c.FileName)
}

// windowTitleForComic returns the OS title bar text to show while c is
// open in the Reader: issueDisplayName(c), always suffixed with
// " - "+appTitle so the taskbar/alt-tab entry still reads as this app,
// not just the issue name.
func windowTitleForComic(c yacreader.Comic) string {
	return issueDisplayName(c) + " - " + appTitle
}
```

- [ ] **Step 2: Pass the two new args into `reader.New`**

In `onOpenComic`, change:

```go
			view := reader.New(a.win, a.worker, a.state, result.(image.Image), a.backToLibrary, a.cfg.ReaderBackgroundWhite, a.onReaderBackgroundColorChanged, reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode), a.onReaderPageDisplayModeChanged, a.cfg.ReaderSpreadAutoDetect, a.onReaderSpreadAutoDetectChanged, a.toggleFullScreen)
```

to:

```go
			view := reader.New(a.win, a.worker, a.state, issueDisplayName(c), a.state.CoverPath(c.Hash), result.(image.Image), a.backToLibrary, a.cfg.ReaderBackgroundWhite, a.onReaderBackgroundColorChanged, reader.PageDisplayMode(a.cfg.ReaderPageDisplayMode), a.onReaderPageDisplayModeChanged, a.cfg.ReaderSpreadAutoDetect, a.onReaderSpreadAutoDetectChanged, a.toggleFullScreen)
```

- [ ] **Step 3: Build**

`cmd/longbox-reader` needs `CGO_ENABLED=1` + MinGW (see CLAUDE.md) — use the checked-in script:

Run: `.\build-gui.ps1`
Expected: builds cleanly to `bin\longbox-reader.exe`, no compile errors

- [ ] **Step 4: Commit**

```bash
git add cmd/longbox-reader/main.go
git commit -m "Pass issue name and cover path into the Reader for its cover/title panel"
```

---

### Task 6: Full verification + manual smoke test

**Files:** none (verification only)

- [ ] **Step 1: Run the full CI-equivalent check**

Run: `.\verify.ps1`
Expected: `go build ./...`, `go vet ./...`, `gofmt -l .` (no output), and `go test ./...` all pass

- [ ] **Step 2: Manual GUI smoke test**

Launch `bin\longbox-reader.exe` (confirm no stale instance is already running first — `ps -W` or
similar — since this app has no single-instance guard). Open a comic, then press Enter to show the
menus. Confirm:

- The cover thumbnail and a dark title chip appear centered on screen, together with the top bar
  and progress bar.
- The title text matches the issue name (no `.cbz`/`.cbr` extension, no " - Longbox Reader" suffix
  — that suffix only belongs in the OS title bar).
- Pressing Escape (or tapping anywhere) hides the card along with the other bars.
- Resizing the window (or pressing F for fullscreen) while the menus are shown reflows the card
  smoothly, and the cover never visibly exceeds a sensible fraction of the window.
- A very long issue title's chip wraps to a second line rather than running off the window edge.
- Try a comic whose cover file is missing or unreadable, if one is available, and confirm the
  broken-image icon shows rather than a crash or blank space.

Report back to the user for confirmation before considering this feature done — per CLAUDE.md,
type-checking and the test suite verify code correctness, not feature correctness, and this is a
purely visual feature that needs eyes on it.

- [ ] **Step 3: Address any issues found in Step 2, or hand off**

If the manual smoke test surfaces a visual issue (e.g. the 60%/480×738/90% figures need tuning —
flagged in the design doc as starting points, not hard requirements), adjust the relevant constant
in `coverpanel.go` and re-run Steps 1-2 until the user confirms it looks right.
