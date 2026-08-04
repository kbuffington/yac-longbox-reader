package engineworker

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestWorker_RunsSubmittedWork(t *testing.T) {
	w := New()
	defer w.Close()

	done := make(chan struct{})
	var gotResult any
	var gotErr error
	w.Submit(func() (any, error) {
		return "hello", nil
	}, func(result any, err error) {
		gotResult = result
		gotErr = err
		close(done)
	})

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("callback never fired")
	}
	if gotErr != nil {
		t.Fatalf("callback err = %v, want nil", gotErr)
	}
	if gotResult != "hello" {
		t.Errorf("callback result = %v, want %q", gotResult, "hello")
	}
}

func TestWorker_CallbackReceivesError(t *testing.T) {
	w := New()
	defer w.Close()

	wantErr := errors.New("boom")
	done := make(chan struct{})
	var gotErr error
	w.Submit(func() (any, error) {
		return nil, wantErr
	}, func(result any, err error) {
		gotErr = err
		close(done)
	})

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("callback never fired")
	}
	if !errors.Is(gotErr, wantErr) {
		t.Errorf("callback err = %v, want %v", gotErr, wantErr)
	}
}

// TestWorker_ProcessesRequestsSerially is the core correctness test: the
// whole point of this package is that comic.Session (not safe for
// concurrent use) can be driven through it safely. This proves the
// worker's execution of successive Do functions never overlaps, by
// tracking how many are "in flight" at once across many submissions.
func TestWorker_ProcessesRequestsSerially(t *testing.T) {
	w := New()
	defer w.Close()

	const n = 20
	var mu sync.Mutex
	inFlight := 0
	maxInFlight := 0
	var wg sync.WaitGroup
	wg.Add(n)

	for i := 0; i < n; i++ {
		w.Submit(func() (any, error) {
			mu.Lock()
			inFlight++
			if inFlight > maxInFlight {
				maxInFlight = inFlight
			}
			mu.Unlock()

			time.Sleep(5 * time.Millisecond)

			mu.Lock()
			inFlight--
			mu.Unlock()
			return nil, nil
		}, func(any, error) {
			wg.Done()
		})
	}

	wg.Wait()
	if maxInFlight != 1 {
		t.Errorf("maxInFlight = %d, want 1 (requests must never run concurrently)", maxInFlight)
	}
}

// TestWorker_PanicRecovered is the regression test for exactly the failure
// mode described in the design spec's Error Handling section: an
// unrecovered panic in one submitted closure must not silently kill the
// worker goroutine and hang everything submitted after it.
func TestWorker_PanicRecovered(t *testing.T) {
	w := New()
	defer w.Close()

	done := make(chan struct{})
	var gotErr error
	w.Submit(func() (any, error) {
		panic("boom")
	}, func(result any, err error) {
		gotErr = err
		close(done)
	})

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("callback never fired after a panic -- worker likely died")
	}
	if gotErr == nil {
		t.Fatal("callback err = nil after a panic, want non-nil")
	}

	done2 := make(chan struct{})
	w.Submit(func() (any, error) { return "still alive", nil }, func(result any, err error) {
		if result != "still alive" {
			t.Errorf("post-panic result = %v, want %q", result, "still alive")
		}
		close(done2)
	})
	select {
	case <-done2:
	case <-time.After(time.Second):
		t.Fatal("worker did not process a request after recovering from a panic")
	}
}
