package cache

import (
	"fmt"
	"sync"
	"testing"
)

func TestLRU_EvictsOldest(t *testing.T) {
	c := NewLRU(2)
	c.Put(1, []byte("a"))
	c.Put(2, []byte("b"))
	c.Put(3, []byte("c")) // should evict page 1

	if _, ok := c.Get(1); ok {
		t.Error("page 1 should have been evicted")
	}
	if data, ok := c.Get(2); !ok || string(data) != "b" {
		t.Errorf("page 2 = %q, %v; want \"b\", true", data, ok)
	}
	if data, ok := c.Get(3); !ok || string(data) != "c" {
		t.Errorf("page 3 = %q, %v; want \"c\", true", data, ok)
	}
}

func TestLRU_GetRefreshesRecency(t *testing.T) {
	c := NewLRU(2)
	c.Put(1, []byte("a"))
	c.Put(2, []byte("b"))
	c.Get(1)              // touch page 1, making page 2 the oldest
	c.Put(3, []byte("c")) // should evict page 2, not page 1

	if _, ok := c.Get(2); ok {
		t.Error("page 2 should have been evicted")
	}
	if _, ok := c.Get(1); !ok {
		t.Error("page 1 should still be cached (recently touched)")
	}
}

func TestLRU_CapacityOne(t *testing.T) {
	c := NewLRU(1)
	c.Put(1, []byte("a"))
	c.Put(2, []byte("b")) // should evict page 1, the only slot

	if _, ok := c.Get(1); ok {
		t.Error("page 1 should have been evicted from a capacity-1 cache")
	}
	if data, ok := c.Get(2); !ok || string(data) != "b" {
		t.Errorf("page 2 = %q, %v; want \"b\", true", data, ok)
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
	c.Put(1, []byte("a"))
	c.Put(1, []byte("b")) // same key, new value

	data, ok := c.Get(1)
	if !ok {
		t.Fatal("page 1 should still be cached")
	}
	if string(data) != "b" {
		t.Errorf("page 1 = %q; want \"b\" (overwrite should replace stored value)", data)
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
					c.Put(page, []byte(fmt.Sprintf("g%d-i%d", id, i)))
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
