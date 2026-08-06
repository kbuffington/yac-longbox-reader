package cache

import (
	"image"
	"sync"
)

// PageDecoder decodes a single page into pixels, ready for the cache.
// Implementations wrap an archive.Archive plus whatever image decoding
// (image.Decode) its raw bytes need -- Prefetcher itself has no opinion
// on how a page becomes pixels, only that it does.
type PageDecoder interface {
	PageCount() int
	DecodePage(i int) (image.Image, error)
}

// Prefetcher decodes pages ahead of the current reading position into
// an LRU cache using a small worker pool, so page turns hit a warm
// cache instead of blocking on decode. The worker pool is enforced by
// a semaphore shared across all calls to Ahead for the lifetime of the
// Prefetcher, so concurrent decodes stay capped at workers regardless
// of how many times Ahead is called or how quickly.
type Prefetcher struct {
	decoder PageDecoder
	cache   *LRU
	sem     chan struct{}

	mu      sync.Mutex
	pending map[int]bool
}

// NewPrefetcher creates a Prefetcher backed by decoder and cache, with
// up to workers concurrent decodes in flight at once. workers is
// clamped to a minimum of 1: a value less than 1 would otherwise
// either block forever on first use (0, an unbuffered semaphore) or
// panic (negative, an invalid channel buffer size).
func NewPrefetcher(decoder PageDecoder, cache *LRU, workers int) *Prefetcher {
	if workers < 1 {
		workers = 1
	}
	return &Prefetcher{
		decoder: decoder,
		cache:   cache,
		sem:     make(chan struct{}, workers),
		pending: make(map[int]bool),
	}
}

// Ahead kicks off background decoding of the given page indices that
// aren't already cached or already in flight, and returns immediately;
// results land in the cache asynchronously.
func (p *Prefetcher) Ahead(pages []int) {
	go func() {
		var wg sync.WaitGroup
		for _, i := range pages {
			if i < 0 || i >= p.decoder.PageCount() {
				continue
			}
			if _, ok := p.cache.Get(i); ok {
				continue
			}
			p.mu.Lock()
			if p.pending[i] {
				p.mu.Unlock()
				continue
			}
			p.pending[i] = true
			p.mu.Unlock()

			wg.Add(1)
			p.sem <- struct{}{}
			go func(page int) {
				defer wg.Done()
				defer func() { <-p.sem }()
				data, err := p.decoder.DecodePage(page)
				if err != nil {
					p.mu.Lock()
					delete(p.pending, page)
					p.mu.Unlock()
					return // decode errors surface again on-demand at read time
				}
				p.cache.Put(page, data)
				p.mu.Lock()
				delete(p.pending, page)
				p.mu.Unlock()
			}(i)
		}
		wg.Wait()
	}()
}
