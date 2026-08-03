package cache

import (
	"fmt"
	"testing"
	"time"
)

type fakeDecoder struct {
	pages [][]byte
}

func (f *fakeDecoder) PageCount() int { return len(f.pages) }
func (f *fakeDecoder) PageBytes(i int) ([]byte, error) {
	if i < 0 || i >= len(f.pages) {
		return nil, fmt.Errorf("out of range")
	}
	return f.pages[i], nil
}

func TestPrefetcher_Ahead_PopulatesCache(t *testing.T) {
	decoder := &fakeDecoder{pages: [][]byte{[]byte("p0"), []byte("p1"), []byte("p2")}}
	c := NewLRU(10)
	p := NewPrefetcher(decoder, c, 2)

	p.Ahead([]int{1, 2})

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		_, ok1 := c.Get(1)
		_, ok2 := c.Get(2)
		if ok1 && ok2 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("prefetched pages did not appear in cache within timeout")
}
