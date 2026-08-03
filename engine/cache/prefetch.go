package cache

import "sync"

// PageDecoder decodes the raw bytes of a single page. Implementations
// wrap an archive.Archive.
type PageDecoder interface {
	PageCount() int
	PageBytes(i int) ([]byte, error)
}

// Prefetcher decodes pages ahead of the current reading position into
// an LRU cache using a small worker pool, so page turns hit a warm
// cache instead of blocking on decode.
type Prefetcher struct {
	decoder PageDecoder
	cache   *LRU
	workers int

	mu      sync.Mutex
	pending map[int]bool
}

func NewPrefetcher(decoder PageDecoder, cache *LRU, workers int) *Prefetcher {
	return &Prefetcher{
		decoder: decoder,
		cache:   cache,
		workers: workers,
		pending: make(map[int]bool),
	}
}

// Ahead kicks off background decoding of the given page indices that
// aren't already cached or already in flight, and returns immediately;
// results land in the cache asynchronously.
func (p *Prefetcher) Ahead(pages []int) {
	go func() {
		sem := make(chan struct{}, p.workers)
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
			sem <- struct{}{}
			go func(page int) {
				defer wg.Done()
				defer func() { <-sem }()
				data, err := p.decoder.PageBytes(page)
				p.mu.Lock()
				delete(p.pending, page)
				p.mu.Unlock()
				if err != nil {
					return // decode errors surface again on-demand at read time
				}
				p.cache.Put(page, data)
			}(i)
		}
		wg.Wait()
	}()
}
