package library

import (
	"errors"
	"image"
	"image/color"
	"sync/atomic"
	"testing"
	"time"
)

func TestCoverLoader_Load_PopulatesCacheAndCallsDone(t *testing.T) {
	l := newCoverLoader(10, 2)
	l.decode = func(path string) (image.Image, error) {
		return fakeCoverImage(7), nil
	}

	done := make(chan bool, 1)
	l.load("h1", "irrelevant-path", func(img image.Image, ok bool) {
		done <- ok && img != nil
	})

	select {
	case ok := <-done:
		if !ok {
			t.Fatal("done callback reported failure, want success with a non-nil image")
		}
	case <-time.After(time.Second):
		t.Fatal("done callback was not invoked within 1s")
	}

	if _, ok := l.get("h1"); !ok {
		t.Error("hash h1 should be cached after a successful decode")
	}
}

func TestCoverLoader_Load_DecodeErrorReportsNotOK(t *testing.T) {
	l := newCoverLoader(10, 2)
	l.decode = func(path string) (image.Image, error) {
		return nil, errors.New("boom")
	}

	done := make(chan bool, 1)
	l.load("h1", "irrelevant-path", func(img image.Image, ok bool) {
		done <- ok
	})

	select {
	case ok := <-done:
		if ok {
			t.Error("done reported ok=true after a decode error, want false")
		}
	case <-time.After(time.Second):
		t.Fatal("done callback was not invoked within 1s")
	}
	if _, ok := l.get("h1"); ok {
		t.Error("hash h1 should not be cached after a failed decode")
	}
}

// TestCoverLoader_Load_DedupsConcurrentRequestsForSameHash is the
// regression case for a real bug in the naive "boolean pending flag"
// version of this design: a second tile requesting the same
// not-yet-cached hash while the first decode is still in flight must
// still be notified when it completes -- otherwise that second tile
// would be stuck showing its placeholder forever, since nothing else
// would ever re-drive it back to setCoverImage.
func TestCoverLoader_Load_DedupsConcurrentRequestsForSameHash(t *testing.T) {
	l := newCoverLoader(10, 2)
	started := make(chan struct{})
	release := make(chan struct{})
	var decodeCalls atomic.Int32
	l.decode = func(path string) (image.Image, error) {
		decodeCalls.Add(1)
		close(started)
		<-release
		return fakeCoverImage(1), nil
	}

	var got1, got2 atomic.Bool
	l.load("h1", "p", func(img image.Image, ok bool) { got1.Store(ok) })

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first decode never started")
	}

	doneCh := make(chan struct{})
	l.load("h1", "p", func(img image.Image, ok bool) {
		got2.Store(ok)
		close(doneCh)
	})
	close(release)

	select {
	case <-doneCh:
	case <-time.After(time.Second):
		t.Fatal("second caller's done callback was not invoked within 1s")
	}

	if !got1.Load() || !got2.Load() {
		t.Errorf("got1=%v got2=%v, want both true (both waiters notified from one decode)", got1.Load(), got2.Load())
	}
	if calls := decodeCalls.Load(); calls != 1 {
		t.Errorf("decode called %d times, want exactly 1 (second request should join the in-flight one, not start a new decode)", calls)
	}
}

// TestCoverLoader_LoadArchiveCover_PopulatesCacheAndCallsDone mirrors
// TestCoverLoader_Load_PopulatesCacheAndCallsDone for loadArchiveCover.
func TestCoverLoader_LoadArchiveCover_PopulatesCacheAndCallsDone(t *testing.T) {
	l := newCoverLoader(10, 2)
	l.decodeArchive = func(path string) (image.Image, error) {
		return fakeCoverImage(7), nil
	}

	done := make(chan bool, 1)
	l.loadArchiveCover("h1", "irrelevant-path", func(img image.Image, ok bool) {
		done <- ok && img != nil
	})

	select {
	case ok := <-done:
		if !ok {
			t.Fatal("done callback reported failure, want success with a non-nil image")
		}
	case <-time.After(time.Second):
		t.Fatal("done callback was not invoked within 1s")
	}

	if _, ok := l.get("h1"); !ok {
		t.Error("hash h1 should be cached after a successful archive decode")
	}
}

// TestCoverLoader_LoadArchiveCover_DecodeErrorReportsNotOK mirrors
// TestCoverLoader_Load_DecodeErrorReportsNotOK for loadArchiveCover.
func TestCoverLoader_LoadArchiveCover_DecodeErrorReportsNotOK(t *testing.T) {
	l := newCoverLoader(10, 2)
	l.decodeArchive = func(path string) (image.Image, error) {
		return nil, errors.New("boom")
	}

	done := make(chan bool, 1)
	l.loadArchiveCover("h1", "irrelevant-path", func(img image.Image, ok bool) {
		done <- ok
	})

	select {
	case ok := <-done:
		if ok {
			t.Error("done reported ok=true after a decode error, want false")
		}
	case <-time.After(time.Second):
		t.Fatal("done callback was not invoked within 1s")
	}
	if _, ok := l.get("h1"); ok {
		t.Error("hash h1 should not be cached after a failed archive decode")
	}
}

// TestCoverLoader_LoadArchiveCover_DedupsConcurrentRequestsForSameHash
// mirrors TestCoverLoader_Load_DedupsConcurrentRequestsForSameHash --
// load and loadArchiveCover share the same pending map (loadWith).
func TestCoverLoader_LoadArchiveCover_DedupsConcurrentRequestsForSameHash(t *testing.T) {
	l := newCoverLoader(10, 2)
	started := make(chan struct{})
	release := make(chan struct{})
	var decodeCalls atomic.Int32
	l.decodeArchive = func(path string) (image.Image, error) {
		decodeCalls.Add(1)
		close(started)
		<-release
		return fakeCoverImage(1), nil
	}

	var got1, got2 atomic.Bool
	l.loadArchiveCover("h1", "p", func(img image.Image, ok bool) { got1.Store(ok) })

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first decode never started")
	}

	doneCh := make(chan struct{})
	l.loadArchiveCover("h1", "p", func(img image.Image, ok bool) {
		got2.Store(ok)
		close(doneCh)
	})
	close(release)

	select {
	case <-doneCh:
	case <-time.After(time.Second):
		t.Fatal("second caller's done callback was not invoked within 1s")
	}

	if !got1.Load() || !got2.Load() {
		t.Errorf("got1=%v got2=%v, want both true (both waiters notified from one decode)", got1.Load(), got2.Load())
	}
	if calls := decodeCalls.Load(); calls != 1 {
		t.Errorf("decode called %d times, want exactly 1 (second request should join the in-flight one, not start a new decode)", calls)
	}
}

// TestCoverLoader_LoadArchiveCover_CropsAndScales confirms
// loadArchiveCover applies the same crop/scale steps as decodeCover,
// rather than caching raw page-0 pixels.
func TestCoverLoader_LoadArchiveCover_CropsAndScales(t *testing.T) {
	l := newCoverLoader(10, 2)
	l.decodeArchive = func(path string) (image.Image, error) {
		return image.NewRGBA(image.Rect(0, 0, 900, 1200)), nil // exceeds coverMaxWidth/coverMaxHeight
	}

	done := make(chan image.Image, 1)
	l.loadArchiveCover("h1", "p", func(img image.Image, ok bool) {
		if !ok {
			t.Error("done reported ok=false, want true")
		}
		done <- img
	})

	select {
	case img := <-done:
		b := img.Bounds()
		if b.Dx() > coverMaxWidth || b.Dy() > coverMaxHeight {
			t.Errorf("decoded image bounds = %v, want within %dx%d", b, coverMaxWidth, coverMaxHeight)
		}
	case <-time.After(time.Second):
		t.Fatal("done callback was not invoked within 1s")
	}
}

// TestCoverLoader_DecodeCover_ReadsRealFile is a thin smoke test for the
// default decode function (as opposed to the injected fake used above),
// confirming it actually reads and decodes image bytes from disk rather
// than e.g. always erroring or being unused dead code.
func TestCoverLoader_DecodeCover_ReadsRealFile(t *testing.T) {
	path := writeTestCoverFile(t, 3, 5) // h/w = 1.667, above minCoverHeightToWidthRatio so decodeCover doesn't crop it

	img, err := decodeCover(path)
	if err != nil {
		t.Fatalf("decodeCover(%q) error = %v", path, err)
	}
	b := img.Bounds()
	if b.Dx() != 3 || b.Dy() != 5 {
		t.Errorf("decoded image bounds = %v, want 3x5", b)
	}
}

// TestCoverLoader_DecodeCover_DownscalesLargeImage is the regression test
// for the real memory issue this downscaling exists to fix: a heap
// profile showed decoded covers averaging ~800KB each (YACReaderLibrary's
// pre-generated thumbnails run several hundred pixels per side) held in a
// 200-entry cache -- ~73% of the app's steady-state heap -- despite the
// Library view only ever displaying them at a 160x230 tile. A source
// image larger than coverMaxWidth x coverMaxHeight in both dimensions
// must come back scaled down to fit within that box, aspect ratio
// preserved (not stretched/cropped).
func TestCoverLoader_DecodeCover_DownscalesLargeImage(t *testing.T) {
	path := writeTestCoverFile(t, 800, 1200) // 2:3, above minCoverHeightToWidthRatio (so decodeCover's crop step is a no-op) and larger than coverMaxWidth x coverMaxHeight in both dimensions

	img, err := decodeCover(path)
	if err != nil {
		t.Fatalf("decodeCover(%q) error = %v", path, err)
	}
	b := img.Bounds()
	if b.Dx() > coverMaxWidth || b.Dy() > coverMaxHeight {
		t.Fatalf("decoded image bounds = %v, want within %dx%d", b, coverMaxWidth, coverMaxHeight)
	}
	wantRatio := 800.0 / 1200.0
	gotRatio := float64(b.Dx()) / float64(b.Dy())
	if diff := wantRatio - gotRatio; diff > 0.01 || diff < -0.01 {
		t.Errorf("decoded image bounds = %v (ratio %.4f), want aspect ratio preserved (~%.4f)", b, gotRatio, wantRatio)
	}
}

func TestScaleToFit_ImageWithinBounds_ReturnsUnchanged(t *testing.T) {
	src := fakeCoverImage(10)
	got := scaleToFit(src, coverMaxWidth, coverMaxHeight)
	if got != image.Image(src) {
		t.Errorf("scaleToFit() returned a different image for one already within bounds, want the original unchanged")
	}
}

func TestScaleToFit_ImageExceedsBounds_ScalesDownPreservingAspectRatio(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 900, 1200))
	got := scaleToFit(img, coverMaxWidth, coverMaxHeight)
	b := got.Bounds()
	if b.Dx() > coverMaxWidth || b.Dy() > coverMaxHeight {
		t.Fatalf("scaleToFit() bounds = %v, want within %dx%d", b, coverMaxWidth, coverMaxHeight)
	}
	wantRatio := 900.0 / 1200.0
	gotRatio := float64(b.Dx()) / float64(b.Dy())
	if diff := wantRatio - gotRatio; diff > 0.01 || diff < -0.01 {
		t.Errorf("scaleToFit() bounds = %v (ratio %.4f), want aspect ratio preserved (~%.4f)", b, gotRatio, wantRatio)
	}
}

// TestScaleToFit_ImageExceedsBounds_ReturnsYCbCrNotRGBA locks in the
// memory-efficient storage format: a heap profile after the initial
// downscale fix (which scaled into and cached *image.RGBA) showed the
// cache still costing ~110MB for 200 covers -- 4 bytes/pixel adds up.
// YCbCr 4:2:0 (the same chroma subsampling the source JPEGs already use,
// so no additional visible quality loss) uses ~1.5 bytes/pixel instead,
// cutting the cache's footprint by roughly 2.7x at the same pixel
// dimensions -- measured to bring the 200-cover cache down to ~41MB.
func TestScaleToFit_ImageExceedsBounds_ReturnsYCbCrNotRGBA(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 900, 1200))
	got := scaleToFit(img, coverMaxWidth, coverMaxHeight)
	if _, ok := got.(*image.YCbCr); !ok {
		t.Errorf("scaleToFit() returned %T, want *image.YCbCr (more memory-efficient than RGBA for caching)", got)
	}
}

func TestCropToMinAspectRatio_AlreadyTallEnough_ReturnsUnchanged(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 100, 300)) // h/w = 3.0, well above minCoverHeightToWidthRatio
	got := cropToMinAspectRatio(src, minCoverHeightToWidthRatio)
	if got != image.Image(src) {
		t.Errorf("cropToMinAspectRatio() returned a different image for one already tall enough, want the original unchanged")
	}
}

func TestCropToMinAspectRatio_ExactlyAtThreshold_ReturnsUnchanged(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 100, 140)) // h/w = 1.4 = minCoverHeightToWidthRatio exactly
	got := cropToMinAspectRatio(src, minCoverHeightToWidthRatio)
	if got != image.Image(src) {
		t.Errorf("cropToMinAspectRatio() returned a different image at exactly minRatio, want unchanged (only ratios strictly below minRatio should crop)")
	}
}

// TestCropToMinAspectRatio_TooWide_CropsCenteredToMinRatio covers the
// actual target case: an unusually wide "cover" (e.g. a scanned
// double-page spread) narrowed to minRatio by trimming equal amounts
// off the left and right, not by squashing/scaling.
func TestCropToMinAspectRatio_TooWide_CropsCenteredToMinRatio(t *testing.T) {
	w, h := 200, 100 // h/w = 0.5, below minCoverHeightToWidthRatio
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			src.Set(x, y, color.RGBA{R: uint8(x), A: 255}) // column-distinct color so the crop offset is checkable
		}
	}

	got := cropToMinAspectRatio(src, minCoverHeightToWidthRatio)

	b := got.Bounds()
	wantW := 71 // floor(h / minRatio) = floor(100 / 1.4) = 71, the narrowest width that keeps h/w >= minCoverHeightToWidthRatio
	if b.Dx() != wantW || b.Dy() != h {
		t.Fatalf("cropToMinAspectRatio() bounds = %v, want %dx%d", b, wantW, h)
	}
	gotRatio := float64(b.Dy()) / float64(b.Dx())
	if gotRatio < minCoverHeightToWidthRatio {
		t.Errorf("cropped ratio = %.4f, want >= %.4f", gotRatio, minCoverHeightToWidthRatio)
	}

	wantOffset := (w - wantW) / 2 // 64: centered, so this many columns trimmed off the left
	leftR, _, _, _ := got.At(b.Min.X, 0).RGBA()
	if got8 := uint8(leftR >> 8); int(got8) != wantOffset {
		t.Errorf("leftmost cropped pixel's R = %d, want %d (source column at the centered offset)", got8, wantOffset)
	}
	rightR, _, _, _ := got.At(b.Max.X-1, 0).RGBA()
	wantRightSrcX := wantOffset + wantW - 1
	if got8 := uint8(rightR >> 8); int(got8) != wantRightSrcX {
		t.Errorf("rightmost cropped pixel's R = %d, want %d (source column at the centered offset)", got8, wantRightSrcX)
	}
}

// TestCoverLoader_DecodeCover_CropsWideCoverToMinRatio is the
// integration case through the real decode path: a too-wide source
// file on disk must come back center-cropped to minCoverHeightToWidthRatio
// before tile.go's ImageFillStretch ever sees it, not passed through
// at its original (absurd) ratio.
func TestCoverLoader_DecodeCover_CropsWideCoverToMinRatio(t *testing.T) {
	path := writeTestCoverFile(t, 200, 100) // h/w = 0.5, below minCoverHeightToWidthRatio

	img, err := decodeCover(path)
	if err != nil {
		t.Fatalf("decodeCover(%q) error = %v", path, err)
	}

	b := img.Bounds()
	if b.Dx() != 71 || b.Dy() != 100 {
		t.Fatalf("decoded image bounds = %v, want 71x100 (cropped to minCoverHeightToWidthRatio, well within coverMaxWidth/coverMaxHeight so scaleToFit is a no-op)", b)
	}
}
