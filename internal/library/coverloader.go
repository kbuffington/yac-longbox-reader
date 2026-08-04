package library

import (
	"image"
	_ "image/jpeg" // YACReaderLibrary's pre-generated cover thumbnails are JPEGs
	_ "image/png"  // decodeCover's test fixtures are PNGs
	"os"
	"sync"
)

// coverCacheCapacity bounds how many decoded covers coverLoader keeps
// warm at once -- comfortably above what one screen of grid tiles can
// show, so scrolling away and back doesn't force a redecode, without
// unbounded memory growth for very large libraries.
const coverCacheCapacity = 200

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

	// decode is a field (not a bare function call) so tests can inject
	// a controllable fake instead of touching real files -- same
	// dependency-injection shape as View.dispatch.
	decode func(path string) (image.Image, error)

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
		cache:   newCoverCache(capacity),
		sem:     make(chan struct{}, workers),
		decode:  decodeCover,
		pending: make(map[string][]func(image.Image, bool)),
	}
}

// get returns hash's already-decoded cover, if cached, without starting
// a decode.
func (l *coverLoader) get(hash string) (image.Image, bool) {
	return l.cache.get(hash)
}

// load decodes the cover file at path in the background and calls done
// with the result once it's ready. If a decode for hash is already in
// flight, done is queued as an additional waiter on that same decode
// instead of starting a redundant one -- without this, a second tile
// requesting a hash whose decode is already running would simply never
// hear back, since a bare "already pending, skip" would silently drop
// its done callback. done is invoked from a background goroutine, never
// synchronously from load itself; callers touching Fyne widgets must
// hop back to the UI thread themselves (see View.setTileCover's use of
// dispatch), the same contract as engineworker.Worker.Submit.
func (l *coverLoader) load(hash, path string, done func(img image.Image, ok bool)) {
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
		img, err := l.decode(path)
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
// package's tests use.
func decodeCover(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}
