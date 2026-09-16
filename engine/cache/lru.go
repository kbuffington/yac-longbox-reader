package cache

import (
	"container/list"
	"image"
	"sync"
)

// LRU is a fixed-capacity, concurrency-safe cache of decoded page
// images keyed by page index. Every Get/Put marks the entry as
// most-recently-used.
//
// Ownership contract: LRU stores and returns image.Image values
// directly, without defensive copying. Callers must not mutate an
// image after passing it to Put, nor mutate one received from Get —
// doing so will corrupt data visible to other holders of the same
// image.
type LRU struct {
	mu       sync.Mutex
	capacity int
	ll       *list.List
	items    map[int]*list.Element
}

type entry struct {
	page int
	data image.Image
}

func NewLRU(capacity int) *LRU {
	return &LRU{
		capacity: capacity,
		ll:       list.New(),
		items:    make(map[int]*list.Element),
	}
}

func (c *LRU) Get(page int) (image.Image, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[page]
	if !ok {
		return nil, false
	}
	c.ll.MoveToFront(el)
	return el.Value.(*entry).data, true
}

func (c *LRU) Put(page int, data image.Image) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.items[page]; ok {
		c.ll.MoveToFront(el)
		el.Value.(*entry).data = data
		return
	}
	el := c.ll.PushFront(&entry{page: page, data: data})
	c.items[page] = el
	if c.ll.Len() > c.capacity {
		oldest := c.ll.Back()
		if oldest != nil {
			c.ll.Remove(oldest)
			delete(c.items, oldest.Value.(*entry).page)
		}
	}
}

// Clear removes every cached entry, resetting the LRU to empty --
// capacity and all other state are unaffected, so a fresh Put/eviction
// cycle afterward behaves exactly like on a brand-new cache.
func (c *LRU) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ll = list.New()
	c.items = make(map[int]*list.Element)
}
