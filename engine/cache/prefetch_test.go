package cache

import (
	"fmt"
	"image"
	"sync/atomic"
	"testing"
	"time"
)

type fakeDecoder struct {
	pages []image.Image
}

func (f *fakeDecoder) PageCount() int { return len(f.pages) }
func (f *fakeDecoder) DecodePage(i int) (image.Image, error) {
	if i < 0 || i >= len(f.pages) {
		return nil, fmt.Errorf("out of range")
	}
	return f.pages[i], nil
}

// concurrencyTrackingDecoder simulates decode work with a small sleep
// and records both the number of decodes completed and the peak
// number observed in flight at once, so tests can assert the worker
// pool actually bounds concurrency.
type concurrencyTrackingDecoder struct {
	pages []image.Image

	inFlight  atomic.Int32
	peak      atomic.Int32
	completed atomic.Int32
	sleep     time.Duration
}

func (f *concurrencyTrackingDecoder) PageCount() int { return len(f.pages) }
func (f *concurrencyTrackingDecoder) DecodePage(i int) (image.Image, error) {
	if i < 0 || i >= len(f.pages) {
		return nil, fmt.Errorf("out of range")
	}
	cur := f.inFlight.Add(1)
	for {
		p := f.peak.Load()
		if cur <= p || f.peak.CompareAndSwap(p, cur) {
			break
		}
	}
	time.Sleep(f.sleep)
	f.inFlight.Add(-1)
	f.completed.Add(1)
	return f.pages[i], nil
}

func TestPrefetcher_Ahead_PopulatesCache(t *testing.T) {
	decoder := &fakeDecoder{pages: []image.Image{testImage(), testImage(), testImage()}}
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

// TestPrefetcher_Ahead_BoundedConcurrency proves the semaphore is
// shared across Ahead calls: firing several calls in quick succession
// with disjoint page sets must never let more than `workers` decodes
// run concurrently, even though the total page count far exceeds
// workers.
func TestPrefetcher_Ahead_BoundedConcurrency(t *testing.T) {
	const workers = 2
	const numCalls = 5
	const pagesPerCall = 2
	const totalPages = numCalls * pagesPerCall

	pages := make([]image.Image, totalPages)
	for i := range pages {
		pages[i] = testImage()
	}
	decoder := &concurrencyTrackingDecoder{pages: pages, sleep: 30 * time.Millisecond}
	c := NewLRU(totalPages)
	p := NewPrefetcher(decoder, c, workers)

	for call := 0; call < numCalls; call++ {
		set := make([]int, 0, pagesPerCall)
		for j := 0; j < pagesPerCall; j++ {
			set = append(set, call*pagesPerCall+j)
		}
		p.Ahead(set)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if decoder.completed.Load() >= totalPages {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := decoder.completed.Load(); got < totalPages {
		t.Fatalf("expected %d decodes to complete, only %d did", totalPages, got)
	}

	if peak := decoder.peak.Load(); peak > workers {
		t.Fatalf("observed peak concurrency %d exceeds worker limit %d", peak, workers)
	}
}

// TestNewPrefetcher_ClampsInvalidWorkers confirms that constructing a
// Prefetcher with workers <= 0 no longer leaves it permanently unable
// to prefetch (previously: 0 blocked forever on the first semaphore
// send, and negative values panicked make(chan struct{}, negative)).
// Instead workers should be clamped to 1 and prefetching should still
// complete.
func TestNewPrefetcher_ClampsInvalidWorkers(t *testing.T) {
	for _, workers := range []int{0, -5} {
		t.Run(fmt.Sprintf("workers=%d", workers), func(t *testing.T) {
			decoder := &fakeDecoder{pages: []image.Image{testImage(), testImage()}}
			c := NewLRU(10)
			p := NewPrefetcher(decoder, c, workers)

			p.Ahead([]int{0})

			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				if _, ok := c.Get(0); ok {
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
			t.Fatal("prefetched page did not appear in cache within timeout")
		})
	}
}
