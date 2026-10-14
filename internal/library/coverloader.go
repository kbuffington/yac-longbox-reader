package library

import (
	"image"
	"image/color"
	_ "image/jpeg" // YACReaderLibrary's pre-generated cover thumbnails are JPEGs
	_ "image/png"  // decodeCover's test fixtures are PNGs
	"math"
	"os"
	"sync"
	"sync/atomic"

	"golang.org/x/image/draw"

	"longbox-reader/engine/comic"
)

// coverPixelSize is the pixel box covers are cached at: the tile's cover
// size times the canvas scale, i.e. exactly what's drawn -- not full-size
// pixels nobody can see (a heap profile once showed full-size covers at
// ~73% of the app's heap). Covers already cached keep their size if the
// scale changes (e.g. the window moves to another monitor).
func coverPixelSize(scale float32) (w, h int) {
	if scale <= 0 {
		scale = 1
	}
	return int(math.Ceil(float64(tileImageWidth * scale))), int(math.Ceil(float64(tileImageHeight * scale)))
}

// coverCacheCapacity bounds how many decoded covers coverLoader keeps
// warm at once -- comfortably above what one screen of grid tiles can
// show, so scrolling away and back doesn't force a redecode, without
// unbounded memory growth for very large libraries.
const coverCacheCapacity = 200

// minCoverHeightToWidthRatio is the minimum height:width ratio a
// decoded cover is allowed to keep before decodeCover center-crops it
// down to this ratio. Guards against unusually wide "covers". The
// Library grid intentionally coerces normal portrait covers to
// exactly fill their tile; this just bounds how far off-ratio the
// input to that stretch can be.
const minCoverHeightToWidthRatio = 1.4

// coverWorkers bounds how many cover decodes run concurrently. Unlike
// comic.Session (which engineworker.Worker deliberately serializes onto
// one goroutine, since Session isn't safe for concurrent use), decoding
// a cover file touches no shared engine state, so a small dedicated
// pool -- mirroring engine/cache.Prefetcher's shape -- runs several in
// parallel instead of queuing behind unrelated Engine calls on the
// single engineworker.Worker goroutine.
const coverWorkers = 4

// coverLoader decodes comic cover thumbnails off the UI goroutine into a
// coverCache, so populating a grid never blocks on file I/O or JPEG
// decode. This matters because canvas.Image.Refresh() decodes
// synchronously wherever it's called (see tile.go's setCoverImage doc);
// View.updateItem runs inside a closure dispatched onto Fyne's single
// main/event-loop goroutine (fyne.Do), so any decoding done there
// directly blocks repaint and input for as long as it takes to decode
// every visible tile's cover.
//
// Shape mirrors engine/cache.Prefetcher (semaphore-bounded worker pool,
// pending-set dedup) but keyed by comic hash instead of page index, and
// producing a decoded image.Image instead of raw bytes -- kept in
// internal/library rather than engine/cache because that's Fyne-facing
// and engine/ deliberately has no GUI dependency.
type coverLoader struct {
	cache *coverCache
	sem   chan struct{}

	// decode/decodeArchive are fields, not bare calls, so tests can inject
	// a fake instead of touching real files/archives.
	decode        func(path string) (image.Image, error) // decodeCover: a real comic's disk-file cover
	decodeArchive func(path string) (image.Image, error) // comic.DecodeCoverPage: an unindexed comic's first page

	scaleBits atomic.Uint32 // math.Float32bits of the canvas scale -- see setScale

	mu      sync.Mutex
	pending map[string][]func(image.Image, bool)
}

// newCoverLoader creates a coverLoader backed by a coverCache of the
// given capacity, with up to workers concurrent decodes in flight at
// once. workers is clamped to a minimum of 1, same rationale as
// NewPrefetcher: a value less than 1 would otherwise either block
// forever on first use (0) or panic (negative, an invalid channel
// buffer size).
func newCoverLoader(capacity, workers int) *coverLoader {
	if workers < 1 {
		workers = 1
	}
	return &coverLoader{
		cache:         newCoverCache(capacity),
		sem:           make(chan struct{}, workers),
		decode:        decodeCover,
		decodeArchive: comic.DecodeCoverPage,
		pending:       make(map[string][]func(image.Image, bool)),
	}
}

// setScale sets the canvas scale later decodes size covers for (see
// coverPixelSize). Defaults to 1.
func (l *coverLoader) setScale(scale float32) {
	l.scaleBits.Store(math.Float32bits(scale))
}

// fit scales a decoded, already-cropped cover to the current pixel size.
func (l *coverLoader) fit(img image.Image) image.Image {
	w, h := coverPixelSize(math.Float32frombits(l.scaleBits.Load()))
	return scaleToFit(img, w, h)
}

// get returns hash's already-decoded cover, if cached, without starting
// a decode.
func (l *coverLoader) get(hash string) (image.Image, bool) {
	return l.cache.get(hash)
}

// load decodes a real comic's disk-file cover in the background and
// calls done once ready. See loadWith for the dedup/decode mechanics.
func (l *coverLoader) load(hash, path string, done func(img image.Image, ok bool)) {
	l.loadWith(hash, func() (image.Image, error) {
		img, err := l.decode(path)
		if err != nil {
			return nil, err
		}
		return l.fit(img), nil
	}, done)
}

// loadArchiveCover decodes an unindexed comic's own first page as its
// cover (no covers/<hash>.jpg exists yet), applying the same crop/scale
// as decodeCover. See loadWith for the dedup/decode mechanics.
func (l *coverLoader) loadArchiveCover(hash, path string, done func(img image.Image, ok bool)) {
	l.loadWith(hash, func() (image.Image, error) {
		img, err := l.decodeArchive(path)
		if err != nil {
			return nil, err
		}
		return l.fit(cropToMinAspectRatio(img, minCoverHeightToWidthRatio)), nil
	}, done)
}

// loadWith runs decode in the background and calls done once ready,
// caching a successful result under hash. A decode already in flight for
// hash queues done as an extra waiter instead of starting a redundant
// one. done runs on a background goroutine, never synchronously; callers
// touching Fyne widgets must hop back to the UI thread themselves (see
// View.setTileCover's use of dispatch).
func (l *coverLoader) loadWith(hash string, decode func() (image.Image, error), done func(img image.Image, ok bool)) {
	l.mu.Lock()
	if waiters, ok := l.pending[hash]; ok {
		l.pending[hash] = append(waiters, done)
		l.mu.Unlock()
		return
	}
	l.pending[hash] = []func(image.Image, bool){done}
	l.mu.Unlock()

	go func() {
		l.sem <- struct{}{}
		img, err := decode()
		<-l.sem

		l.mu.Lock()
		waiters := l.pending[hash]
		delete(l.pending, hash)
		l.mu.Unlock()

		ok := err == nil
		if ok {
			l.cache.put(hash, img)
		}
		for _, w := range waiters {
			w(img, ok)
		}
	}()
}

// decodeCover is coverLoader's default decode function: open and decode
// an image file from disk. YACReaderLibrary's own covers are JPEGs;
// image.Decode is format-sniffing anyway (see the blank jpeg/png
// imports above), so this also just works for the PNG fixtures this
// package's tests use. Crops too-wide covers (cropToMinAspectRatio);
// scaling to the display size is coverLoader.fit's job.
func decodeCover(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	return cropToMinAspectRatio(img, minCoverHeightToWidthRatio), nil
}

// subImager is satisfied by every stdlib image type image.Decode can
// return (YCbCr for JPEG, NRGBA/RGBA/Paletted/etc. for PNG) -- used to
// crop via a cheap bounds-adjusted view instead of copying pixels, the
// same trick scaleToFit's early-return relies on for the "already fits"
// case.
type subImager interface {
	SubImage(r image.Rectangle) image.Image
}

// cropToMinAspectRatio returns img unchanged if its height:width ratio
// is already >= minRatio, or a copy center-cropped (equal amounts
// trimmed from left and right, height untouched) down to the narrowest
// width that reaches minRatio otherwise. See minCoverHeightToWidthRatio's
// doc comment for why decodeCover calls this before scaleToFit.
func cropToMinAspectRatio(img image.Image, minRatio float64) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 || float64(h)/float64(w) >= minRatio {
		return img
	}

	targetW := int(math.Floor(float64(h) / minRatio))
	if targetW < 1 {
		targetW = 1
	}
	if targetW >= w {
		return img
	}

	si, ok := img.(subImager)
	if !ok {
		return img
	}
	offset := (w - targetW) / 2
	return si.SubImage(image.Rect(b.Min.X+offset, b.Min.Y, b.Min.X+offset+targetW, b.Max.Y))
}

// scaleToFit returns img unchanged if it already fits within maxW x maxH
// in both dimensions, or a copy scaled down -- aspect ratio preserved,
// never upscaled -- to fit within that bounding box otherwise.
func scaleToFit(img image.Image, maxW, maxH int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW && h <= maxH {
		return img
	}

	scale := math.Min(float64(maxW)/float64(w), float64(maxH)/float64(h))
	newW := int(math.Round(float64(w) * scale))
	newH := int(math.Round(float64(h) * scale))
	if newW < 1 {
		newW = 1
	}
	if newH < 1 {
		newH = 1
	}

	// ApproxBiLinear, not the higher-quality CatmullRom (bicubic) this
	// used originally to speed up caching.
	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return rgbaToYCbCr(dst)
}

// rgbaToYCbCr converts src to YCbCr 4:2:0 -- the same chroma subsampling
// the source JPEGs already use, so this costs no additional visible
// quality beyond what the source already has, while using roughly a
// third the memory of keeping the RGBA scale result (4 bytes/pixel vs
// ~1.5 bytes/pixel for 4:2:0).
func rgbaToYCbCr(src *image.RGBA) *image.YCbCr {
	b := src.Bounds()
	dst := image.NewYCbCr(b, image.YCbCrSubsampleRatio420)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := src.At(x, y).RGBA()
			yy, cb, cr := color.RGBToYCbCr(uint8(r>>8), uint8(g>>8), uint8(bl>>8))
			dst.Y[dst.YOffset(x, y)] = yy
			dst.Cb[dst.COffset(x, y)] = cb
			dst.Cr[dst.COffset(x, y)] = cr
		}
	}
	return dst
}
