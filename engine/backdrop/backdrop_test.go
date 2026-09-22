package backdrop

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

// cropRows is how many of a page's h rows render drops from the top and
// bottom. Tests derive every expectation from render's tuning constants,
// so retuning them never breaks a test.
func cropRows(h int) (top, bottom int) {
	return int(math.Round(float64(h) * cropTopFraction)), int(math.Round(float64(h) * cropBottomFraction))
}

// markedPage returns a w x h page whose surviving region is green and
// whose to-be-cropped regions are loud: top rows red, bottom rows
// magenta, side gutter columns black. A correct render leaves only green.
func markedPage(w, h int) *image.RGBA {
	top, bottom := cropRows(h)
	red := color.RGBA{R: 220, G: 30, B: 30, A: 255}
	magenta := color.RGBA{R: 220, G: 30, B: 220, A: 255}
	black := color.RGBA{A: 255}
	green := color.RGBA{R: 30, G: 200, B: 30, A: 255}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := green
			switch {
			case y < top:
				c = red
			case y >= h-bottom:
				c = magenta
			case x < cropSidePx || x >= w-cropSidePx:
				c = black
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// wantSize is render's output size for a w x h page: crops applied, then
// downscaled to maxWidth if still wider.
func wantSize(w, h int) (int, int) {
	top, bottom := cropRows(h)
	cw, ch := w-2*cropSidePx, h-top-bottom
	if cw > maxWidth {
		ch = int(math.Round(float64(ch) * maxWidth / float64(cw)))
		cw = maxWidth
	}
	return cw, ch
}

// assertRenderedMarkedPage checks img has wantSize(w, h) and that its four
// true corners and center are green -- any cropped-away color surviving
// at an edge (or bleeding in from one) fails it.
func assertRenderedMarkedPage(t *testing.T, img image.Image, w, h int) {
	t.Helper()
	wantW, wantH := wantSize(w, h)
	got := img.Bounds()
	if got.Dx() != wantW || got.Dy() != wantH {
		t.Fatalf("bounds = %v, want %dx%d", got, wantW, wantH)
	}
	for _, p := range []image.Point{{0, 0}, {wantW - 1, 0}, {0, wantH - 1}, {wantW - 1, wantH - 1}, {wantW / 2, wantH / 2}} {
		if r, g, b := rgbAt(img, p.X, p.Y); !isGreen(r, g, b) {
			t.Errorf("pixel %v = (%d,%d,%d), want green: a cropped region survived", p, r, g, b)
		}
	}
}

func rgbAt(img image.Image, x, y int) (r, g, b uint8) {
	r16, g16, b16, _ := img.At(x, y).RGBA()
	return uint8(r16 >> 8), uint8(g16 >> 8), uint8(b16 >> 8)
}

func isGreen(r, g, b uint8) bool { return g > 150 && r < 100 && b < 100 }

func renderDecoded(t *testing.T, src image.Image) image.Image {
	t.Helper()
	data, err := render(src)
	if err != nil {
		t.Fatalf("render() error = %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("rendered bytes are not a valid JPEG: %v", err)
	}
	return img
}

func TestRender_CropsTopBottomAndSideGutters(t *testing.T) {
	img := renderDecoded(t, markedPage(400, 1000))

	assertRenderedMarkedPage(t, img, 400, 1000)
}

// Decoded pages can carry a non-zero Min (e.g. a SubImage) -- the crop
// must be relative to it. Everything outside the marked page is white, so
// a crop that strays past its edges shows up as a non-green corner.
func TestRender_HonorsNonZeroBoundsOrigin(t *testing.T) {
	canvas := image.NewRGBA(image.Rect(0, 0, 600, 1100))
	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(canvas, image.Rect(100, 50, 500, 1050), markedPage(400, 1000), image.Point{}, draw.Src)

	img := renderDecoded(t, canvas.SubImage(image.Rect(100, 50, 500, 1050)))

	assertRenderedMarkedPage(t, img, 400, 1000)
}

func TestRender_DownscalesToMaxWidth(t *testing.T) {
	w := maxWidth + 800
	img := renderDecoded(t, markedPage(w, 2000))

	assertRenderedMarkedPage(t, img, w, 2000)
	if got := img.Bounds().Dx(); got != maxWidth {
		t.Errorf("width = %d, want %d", got, maxWidth)
	}
}

func TestRender_NeverUpscales(t *testing.T) {
	w := maxWidth - 200
	img := renderDecoded(t, markedPage(w, 1200))

	assertRenderedMarkedPage(t, img, w, 1200)
	if got, want := img.Bounds().Dx(), w-2*cropSidePx; got != want {
		t.Errorf("width = %d, want %d (unscaled, only gutter-cropped)", got, want)
	}
}

func TestRender_PageNoWiderThanGutters_Errors(t *testing.T) {
	if _, err := render(image.NewRGBA(image.Rect(0, 0, 2*cropSidePx, 100))); err == nil {
		t.Error("render(gutters-only page) error = nil, want an error")
	}
}

func TestRender_EmptyPage_Errors(t *testing.T) {
	if _, err := render(image.NewRGBA(image.Rect(0, 0, 0, 0))); err == nil {
		t.Error("render(empty) error = nil, want an error")
	}
}

// countingDecoder stands in for comic.DecodeCoverPage.
type countingDecoder struct {
	calls atomic.Int32
	page  image.Image
	err   error
}

func (d *countingDecoder) decode(string) (image.Image, error) {
	d.calls.Add(1)
	return d.page, d.err
}

func newTestStore(dir string, d *countingDecoder) *Store {
	s := NewStore(dir)
	s.decode = d.decode
	return s
}

func TestLoad_Miss_GeneratesAndPersists(t *testing.T) {
	dir := t.TempDir()
	d := &countingDecoder{page: markedPage(400, 1000)}

	img, err := newTestStore(dir, d).Load("abc", "ignored.cbz")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if _, ok := img.(*image.YCbCr); !ok {
		t.Errorf("Load() image type = %T, want *image.YCbCr (memory-light 4:2:0)", img)
	}
	if _, err := os.Stat(filepath.Join(dir, "abc.jpg")); err != nil {
		t.Errorf("cache file not written: %v", err)
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(leftovers) != 0 {
		t.Errorf("temp files left behind: %v", leftovers)
	}
}

func TestLoad_Hit_SkipsArchiveAndMatchesMissPixels(t *testing.T) {
	dir := t.TempDir()
	missImg, err := newTestStore(dir, &countingDecoder{page: markedPage(400, 1000)}).Load("abc", "x.cbz")
	if err != nil {
		t.Fatalf("Load() miss error = %v", err)
	}

	// A fresh store on the same dir (an app restart) must not touch the archive.
	d := &countingDecoder{err: errors.New("archive must not be opened on a cache hit")}
	hitImg, err := newTestStore(dir, d).Load("abc", "x.cbz")
	if err != nil {
		t.Fatalf("Load() hit error = %v", err)
	}
	if n := d.calls.Load(); n != 0 {
		t.Errorf("archive decoder called %d times on a cache hit, want 0", n)
	}

	a, b := missImg.(*image.YCbCr), hitImg.(*image.YCbCr)
	if !bytes.Equal(a.Y, b.Y) || !bytes.Equal(a.Cb, b.Cb) || !bytes.Equal(a.Cr, b.Cr) {
		t.Error("hit and miss returned different pixels")
	}
}

func TestLoad_CorruptCacheFile_Regenerated(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "abc.jpg"), []byte("not a jpeg"), 0o644); err != nil {
		t.Fatalf("write corrupt cache file: %v", err)
	}
	d := &countingDecoder{page: markedPage(400, 1000)}

	if _, err := newTestStore(dir, d).Load("abc", "x.cbz"); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if n := d.calls.Load(); n != 1 {
		t.Errorf("archive decoder called %d times, want 1 (regenerate)", n)
	}

	broken := &countingDecoder{err: errors.New("must be a cache hit now")}
	if _, err := newTestStore(dir, broken).Load("abc", "x.cbz"); err != nil {
		t.Errorf("Load() after regeneration error = %v, want the repaired file to hit", err)
	}
}

func TestLoad_UnwritableCacheDir_StillReturnsImage(t *testing.T) {
	// A regular file where the cache dir should be: MkdirAll fails.
	dir := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(dir, []byte("x"), 0o644); err != nil {
		t.Fatalf("create blocker file: %v", err)
	}

	img, err := newTestStore(dir, &countingDecoder{page: markedPage(400, 1000)}).Load("abc", "x.cbz")
	if err != nil {
		t.Fatalf("Load() error = %v, want nil (cache write is best-effort)", err)
	}
	if img == nil {
		t.Error("Load() image = nil, want the generated image")
	}
}

func TestLoad_DecodeFailure_ReturnsErrorAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	d := &countingDecoder{err: errors.New("corrupt archive")}

	if _, err := newTestStore(dir, d).Load("abc", "x.cbz"); err == nil {
		t.Fatal("Load() error = nil, want the decode error")
	}
	if _, err := os.Stat(filepath.Join(dir, "abc.jpg")); !os.IsNotExist(err) {
		t.Errorf("cache file exists after a failed decode (stat err = %v)", err)
	}
}

func TestLoad_ConcurrentSameHash(t *testing.T) {
	dir := t.TempDir()
	s := newTestStore(dir, &countingDecoder{page: markedPage(400, 1000)})

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Load("abc", "x.cbz")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent Load() error = %v", err)
		}
	}
	if leftovers, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(leftovers) != 0 {
		t.Errorf("temp files left behind: %v", leftovers)
	}
	if _, err := decodeFile(filepath.Join(dir, "abc.jpg")); err != nil {
		t.Errorf("cache file unreadable after concurrent writes: %v", err)
	}
}
