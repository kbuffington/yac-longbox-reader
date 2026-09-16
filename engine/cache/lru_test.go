package cache

import (
	"image"
	"sync"
	"testing"
)

// testImage returns a distinct *image.Gray value each call, so tests can
// tell entries apart by identity (==) the same way the old []byte tests
// compared decoded content -- LRU stores and returns exactly what it was
// given, no defensive copying (see lru.go's ownership-contract comment).
func testImage() image.Image {
	return image.NewGray(image.Rect(0, 0, 1, 1))
}

func TestLRU_EvictsOldest(t *testing.T) {
	c := NewLRU(2)
	a, b, cc := testImage(), testImage(), testImage()
	c.Put(1, a)
	c.Put(2, b)
	c.Put(3, cc) // should evict page 1

	if _, ok := c.Get(1); ok {
		t.Error("page 1 should have been evicted")
	}
	if got, ok := c.Get(2); !ok || got != b {
		t.Errorf("page 2 = %v, %v; want %v, true", got, ok, b)
	}
	if got, ok := c.Get(3); !ok || got != cc {
		t.Errorf("page 3 = %v, %v; want %v, true", got, ok, cc)
	}
}

func TestLRU_GetRefreshesRecency(t *testing.T) {
	c := NewLRU(2)
	c.Put(1, testImage())
	c.Put(2, testImage())
	c.Get(1)              // touch page 1, making page 2 the oldest
	c.Put(3, testImage()) // should evict page 2, not page 1

	if _, ok := c.Get(2); ok {
		t.Error("page 2 should have been evicted")
	}
	if _, ok := c.Get(1); !ok {
		t.Error("page 1 should still be cached (recently touched)")
	}
}

func TestLRU_CapacityOne(t *testing.T) {
	c := NewLRU(1)
	c.Put(1, testImage())
	b := testImage()
	c.Put(2, b) // should evict page 1, the only slot

	if _, ok := c.Get(1); ok {
		t.Error("page 1 should have been evicted from a capacity-1 cache")
	}
	if got, ok := c.Get(2); !ok || got != b {
		t.Errorf("page 2 = %v, %v; want %v, true", got, ok, b)
	}
	if got := c.ll.Len(); got != 1 {
		t.Errorf("internal list length = %d; want 1", got)
	}
	if got := len(c.items); got != 1 {
		t.Errorf("internal map length = %d; want 1", got)
	}
}

func TestLRU_PutOverwritesExistingKey(t *testing.T) {
	c := NewLRU(2)
	c.Put(1, testImage())
	b := testImage()
	c.Put(1, b) // same key, new value

	got, ok := c.Get(1)
	if !ok {
		t.Fatal("page 1 should still be cached")
	}
	if got != b {
		t.Errorf("page 1 = %v; want %v (overwrite should replace stored value)", got, b)
	}
	if got := c.ll.Len(); got != 1 {
		t.Errorf("internal list length = %d; want 1 (overwrite must not add a second entry)", got)
	}
	if got := len(c.items); got != 1 {
		t.Errorf("internal map length = %d; want 1 (overwrite must not add a second entry)", got)
	}
}

// TestLRU_ConcurrentAccess exercises Get/Put from many goroutines at once
// against a shared, small-capacity LRU and checks internal invariants
// afterward. This complements (rather than replaces) running the suite
// with `go test -race`, which catches data races directly; this test
// additionally verifies the cache's list/map bookkeeping stays consistent
// and within capacity under concurrent load.
func TestLRU_ConcurrentAccess(t *testing.T) {
	const (
		numGoroutines    = 32
		opsPerGoroutine  = 2000
		numDistinctPages = 16
		cacheCapacity    = 8
	)

	c := NewLRU(cacheCapacity)

	var wg sync.WaitGroup
	wg.Add(numGoroutines)
	for g := 0; g < numGoroutines; g++ {
		go func(id int) {
			defer wg.Done()
			for i := 0; i < opsPerGoroutine; i++ {
				page := (id + i) % numDistinctPages
				if i%2 == 0 {
					c.Put(page, testImage())
				} else {
					c.Get(page)
				}
			}
		}(g)
	}
	wg.Wait()

	// Internal invariants: the list and map must never drift out of
	// sync with each other, and the cache must never exceed its
	// configured capacity.
	c.mu.Lock()
	listLen := c.ll.Len()
	mapLen := len(c.items)
	c.mu.Unlock()

	if listLen != mapLen {
		t.Errorf("internal list/map drifted out of sync: ll.Len()=%d, len(items)=%d", listLen, mapLen)
	}
	if listLen > cacheCapacity {
		t.Errorf("cache exceeded capacity: ll.Len()=%d, capacity=%d", listLen, cacheCapacity)
	}
}

// TestLRU_Clear_RemovesAllEntriesAndAllowsNormalReuse covers both halves
// of Clear()'s contract: every existing entry is gone immediately
// afterward, and the cache behaves exactly like a fresh one afterward --
// capacity/LRU-ordering bookkeeping must not be left in some
// half-reset state.
func TestLRU_Clear_RemovesAllEntriesAndAllowsNormalReuse(t *testing.T) {
	c := NewLRU(2)
	c.Put(1, testImage())
	c.Put(2, testImage())

	c.Clear()

	if _, ok := c.Get(1); ok {
		t.Error("page 1 still present after Clear()")
	}
	if _, ok := c.Get(2); ok {
		t.Error("page 2 still present after Clear()")
	}

	a, b, cc := testImage(), testImage(), testImage()
	c.Put(3, a)
	c.Put(4, b)
	c.Put(5, cc) // should evict page 3, the oldest since Clear()

	if _, ok := c.Get(3); ok {
		t.Error("page 3 should have been evicted after Clear() + 3 Puts at capacity 2")
	}
	if got, ok := c.Get(4); !ok || got != b {
		t.Errorf("page 4 = %v, %v; want %v, true", got, ok, b)
	}
	if got, ok := c.Get(5); !ok || got != cc {
		t.Errorf("page 5 = %v, %v; want %v, true", got, ok, cc)
	}
}
