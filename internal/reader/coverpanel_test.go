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
