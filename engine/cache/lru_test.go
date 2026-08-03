package cache

import "testing"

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
