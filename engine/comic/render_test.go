package comic

import (
	"errors"
	"image"
	"testing"

	"longbox-reader/engine/archive"
)

// rendererArchive is a PageRenderer whose PageBytes must never be used.
// It records the box of the last PageImage call.
type rendererArchive struct {
	img        image.Image
	maxW, maxH *int
}

func newRendererArchive(img image.Image) rendererArchive {
	return rendererArchive{img: img, maxW: new(int), maxH: new(int)}
}

func (r rendererArchive) Pages() []archive.Page { return []archive.Page{{Name: "page0001.pdf"}} }
func (r rendererArchive) PageBytes(int) ([]byte, error) {
	return nil, errors.New("PageBytes should not be called")
}
func (r rendererArchive) Close() error { return nil }
func (r rendererArchive) PageImage(_, maxW, maxH int) (image.Image, error) {
	*r.maxW, *r.maxH = maxW, maxH
	return r.img, nil
}

func TestDecodeArchivePage_PrefersPageRenderer(t *testing.T) {
	want := image.NewRGBA(image.Rect(0, 0, 3, 4))
	arc := newRendererArchive(want)
	got, err := decodeArchivePage(arc, 0, 300, 400)
	if err != nil {
		t.Fatalf("decodeArchivePage() error = %v", err)
	}
	if got != image.Image(want) {
		t.Error("decodeArchivePage didn't return PageImage's image")
	}
	if *arc.maxW != 300 || *arc.maxH != 400 {
		t.Errorf("PageImage box = %dx%d, want 300x400", *arc.maxW, *arc.maxH)
	}
}

func TestPageDecoder_RendersAtDisplayCap(t *testing.T) {
	arc := newRendererArchive(image.NewRGBA(image.Rect(0, 0, 3, 4)))
	dc := &displayCap{}
	dc.set(640, 480)
	if _, err := (pageDecoder{arc: arc, cap: dc}).DecodePage(0); err != nil {
		t.Fatal(err)
	}
	if *arc.maxW != 640 || *arc.maxH != 480 {
		t.Errorf("PageImage box = %dx%d, want 640x480", *arc.maxW, *arc.maxH)
	}
}
