package comic

import (
	"errors"
	"image"
	"testing"

	"longbox-reader/engine/archive"
)

// rendererArchive is a PageRenderer whose PageBytes must never be used.
type rendererArchive struct{ img image.Image }

func (r rendererArchive) Pages() []archive.Page { return []archive.Page{{Name: "page0001.pdf"}} }
func (r rendererArchive) PageBytes(int) ([]byte, error) {
	return nil, errors.New("PageBytes should not be called")
}
func (r rendererArchive) Close() error                       { return nil }
func (r rendererArchive) PageImage(int) (image.Image, error) { return r.img, nil }

func TestDecodeArchivePage_PrefersPageRenderer(t *testing.T) {
	want := image.NewRGBA(image.Rect(0, 0, 3, 4))
	got, err := decodeArchivePage(rendererArchive{img: want}, 0)
	if err != nil {
		t.Fatalf("decodeArchivePage() error = %v", err)
	}
	if got != image.Image(want) {
		t.Error("decodeArchivePage didn't return PageImage's image")
	}
}
