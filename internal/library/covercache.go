package library

import (
	"container/list"
	"image"
	"sync"
)

// coverCache is a fixed-capacity, concurrency-safe cache of decoded
// cover thumbnails keyed by comic hash. It's the string-keyed,
// image.Image-valued counterpart of engine/cache.LRU -- kept separate
// (rather than genericizing that one) because decoding into image.Image
// is Fyne-facing, and engine/ deliberately has no GUI dependency.
type coverCache struct {
	mu       sync.Mutex
	capacity int
	ll       *list.List
	items    map[string]*list.Element
}

type coverCacheEntry struct {
	hash string
	img  image.Image
}

func newCoverCache(capacity int) *coverCache {
	return &coverCache{
		capacity: capacity,
		ll:       list.New(),
		items:    make(map[string]*list.Element),
	}
}

func (c *coverCache) get(hash string) (image.Image, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[hash]
	if !ok {
		return nil, false
	}
	c.ll.MoveToFront(el)
	return el.Value.(*coverCacheEntry).img, true
}

func (c *coverCache) put(hash string, img image.Image) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[hash]; ok {
		c.ll.MoveToFront(el)
		el.Value.(*coverCacheEntry).img = img
		return
	}
	el := c.ll.PushFront(&coverCacheEntry{hash: hash, img: img})
	c.items[hash] = el
	if c.ll.Len() > c.capacity {
		oldest := c.ll.Back()
		if oldest != nil {
			c.ll.Remove(oldest)
			delete(c.items, oldest.Value.(*coverCacheEntry).hash)
		}
	}
}
