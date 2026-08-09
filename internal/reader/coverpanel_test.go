package reader

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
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
// widget/canvas involved -- so its results can't be disturbed by Fyne's
// own rendering pipeline (see coverPanelBroken's doc comment in
// coverpanel.go for a case where that actually happened).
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
// box, and a square source image fills it exactly.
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
