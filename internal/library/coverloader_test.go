package library

import (
	"errors"
	"image"
	"sync/atomic"
	"testing"
	"time"
)

func TestCoverLoader_Load_PopulatesCacheAndCallsDone(t *testing.T) {
	l := newCoverLoader(10, 2)
	l.decode = func(path string) (image.Image, error) {
		return fakeCoverImage(7), nil
	}

	done := make(chan bool, 1)
	l.load("h1", "irrelevant-path", func(img image.Image, ok bool) {
		done <- ok && img != nil
	})

	select {
	case ok := <-done:
		if !ok {
			t.Fatal("done callback reported failure, want success with a non-nil image")
		}
	case <-time.After(time.Second):
		t.Fatal("done callback was not invoked within 1s")
	}

	if _, ok := l.get("h1"); !ok {
		t.Error("hash h1 should be cached after a successful decode")
	}
}

func TestCoverLoader_Load_DecodeErrorReportsNotOK(t *testing.T) {
	l := newCoverLoader(10, 2)
	l.decode = func(path string) (image.Image, error) {
		return nil, errors.New("boom")
	}

	done := make(chan bool, 1)
	l.load("h1", "irrelevant-path", func(img image.Image, ok bool) {
		done <- ok
	})

	select {
	case ok := <-done:
		if ok {
			t.Error("done reported ok=true after a decode error, want false")
		}
	case <-time.After(time.Second):
		t.Fatal("done callback was not invoked within 1s")
	}
	if _, ok := l.get("h1"); ok {
		t.Error("hash h1 should not be cached after a failed decode")
	}
}

// TestCoverLoader_Load_DedupsConcurrentRequestsForSameHash is the
// regression case for a real bug in the naive "boolean pending flag"
// version of this design: a second tile requesting the same
// not-yet-cached hash while the first decode is still in flight must
// still be notified when it completes -- otherwise that second tile
// would be stuck showing its placeholder forever, since nothing else
// would ever re-drive it back to setCoverImage.
func TestCoverLoader_Load_DedupsConcurrentRequestsForSameHash(t *testing.T) {
	l := newCoverLoader(10, 2)
	started := make(chan struct{})
	release := make(chan struct{})
	var decodeCalls atomic.Int32
	l.decode = func(path string) (image.Image, error) {
		decodeCalls.Add(1)
		close(started)
		<-release
		return fakeCoverImage(1), nil
	}

	var got1, got2 atomic.Bool
	l.load("h1", "p", func(img image.Image, ok bool) { got1.Store(ok) })

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("first decode never started")
	}

	doneCh := make(chan struct{})
	l.load("h1", "p", func(img image.Image, ok bool) {
		got2.Store(ok)
		close(doneCh)
	})
	close(release)

	select {
	case <-doneCh:
	case <-time.After(time.Second):
		t.Fatal("second caller's done callback was not invoked within 1s")
	}

	if !got1.Load() || !got2.Load() {
		t.Errorf("got1=%v got2=%v, want both true (both waiters notified from one decode)", got1.Load(), got2.Load())
	}
	if calls := decodeCalls.Load(); calls != 1 {
		t.Errorf("decode called %d times, want exactly 1 (second request should join the in-flight one, not start a new decode)", calls)
	}
}

// TestCoverLoader_DecodeCover_ReadsRealFile is a thin smoke test for the
// default decode function (as opposed to the injected fake used above),
// confirming it actually reads and decodes image bytes from disk rather
// than e.g. always erroring or being unused dead code.
func TestCoverLoader_DecodeCover_ReadsRealFile(t *testing.T) {
	path := writeTestCoverFile(t, 3, 4)

	img, err := decodeCover(path)
	if err != nil {
		t.Fatalf("decodeCover(%q) error = %v", path, err)
	}
	b := img.Bounds()
	if b.Dx() != 3 || b.Dy() != 4 {
		t.Errorf("decoded image bounds = %v, want 3x4", b)
	}
}
