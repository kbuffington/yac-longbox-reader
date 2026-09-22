// Package backdrop renders and caches the Library view's per-folder
// background images: a comic's first page with its top cropped off,
// downscaled and re-encoded as a small JPEG. Fyne-free, like the rest of
// engine/.
package backdrop

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"

	"longbox-reader/engine/comic"
)

const (
	cropTopFraction    = 0.30 // top share of the page dropped: titles/logos
	cropBottomFraction = 0.30 // bottom share dropped: credits/ads/barcodes
	cropSidePx         = 2    // px dropped from each of the left/right edges: scan/border gutters
	maxWidth           = 800  // px; wider pages are downscaled, narrower never upscaled
	jpegQuality        = 35   // size over fidelity; the image sits under a heavy tint
)

// render crops src's top cropTopFraction, bottom cropBottomFraction and
// cropSidePx off each side, all before any scaling, then downscales to at
// most maxWidth wide (aspect kept, never upscaled) and returns it
// JPEG-encoded. Crop is the source rectangle of the single scale call, so
// it works on any decoded image type and honors a non-zero Bounds().Min.
// ApproxBiLinear, not bicubic: one-time background work, and quality is
// irrelevant under the tint.
func render(src image.Image) ([]byte, error) {
	b := src.Bounds()
	top := b.Min.Y + int(math.Round(float64(b.Dy())*cropTopFraction))
	bottom := b.Max.Y - int(math.Round(float64(b.Dy())*cropBottomFraction))
	// A literal, not image.Rect, which would swap an inverted range into a valid one.
	crop := image.Rectangle{
		Min: image.Pt(b.Min.X+cropSidePx, top),
		Max: image.Pt(b.Max.X-cropSidePx, bottom),
	}
	if crop.Empty() {
		return nil, fmt.Errorf("page too small to crop: %v", b)
	}

	w, h := crop.Dx(), crop.Dy()
	if w > maxWidth {
		h = int(math.Round(float64(h) * maxWidth / float64(w)))
		if h < 1 {
			h = 1
		}
		w = maxWidth
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, crop, draw.Src, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, fmt.Errorf("encode backdrop: %w", err)
	}
	return buf.Bytes(), nil
}

// Store loads backdrop images from an on-disk cache, generating and
// caching one from a comic's archive on a miss. Safe for concurrent use.
type Store struct {
	dir    string
	decode func(archivePath string) (image.Image, error) // comic.DecodeCoverPage; a field so tests can inject
}

// NewStore returns a Store caching JPEGs under dir (created on first
// write).
func NewStore(dir string) *Store {
	return &Store{dir: dir, decode: comic.DecodeCoverPage}
}

// Load returns hash's backdrop. A cached <hash>.jpg is decoded directly;
// on a miss (or an undecodable cache file) archivePath's first page is
// decoded, rendered, written to the cache best-effort (a write failure
// still returns the image), and the JPEG bytes decoded -- so a hit and a
// miss always yield identical pixels, as *image.YCbCr (4:2:0), a fraction
// of an RGBA's memory.
func (s *Store) Load(hash, archivePath string) (image.Image, error) {
	cachePath := filepath.Join(s.dir, hash+".jpg")
	if img, err := decodeFile(cachePath); err == nil {
		return img, nil
	}

	page, err := s.decode(archivePath)
	if err != nil {
		return nil, err
	}
	data, err := render(page)
	if err != nil {
		return nil, err
	}
	_ = s.write(cachePath, data)
	return jpeg.Decode(bytes.NewReader(data))
}

func decodeFile(path string) (image.Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return jpeg.Decode(bytes.NewReader(data))
}

// write stores data at path via a temp file + rename, so a crash mid-write
// never leaves a truncated <hash>.jpg.
func (s *Store) write(path string, data []byte) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
