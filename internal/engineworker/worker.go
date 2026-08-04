// Package engineworker provides a generic single-goroutine serialized work
// queue. It has no GUI dependency and knows nothing about the Engine
// specifically -- it exists so a future caller (a Fyne UI) can drive
// something that must never be touched concurrently, like comic.Session,
// safely: only one goroutine ever runs a submitted function.
package engineworker

import "fmt"

// requestQueueCapacity bounds how many not-yet-started requests Submit can
// enqueue before it starts blocking the caller -- comfortably larger than
// realistic UI usage, so it exists purely as a backpressure safety valve,
// not a normal operating limit.
const requestQueueCapacity = 64

// Worker serializes arbitrary units of work onto a single background
// goroutine. Submit must only be called from a single goroutine (e.g. a
// UI's own event-handling goroutine) -- Worker does not serialize
// submissions themselves, only the work it runs, and Go channels only
// guarantee delivery order for sends from one goroutine.
type Worker struct {
	requests chan request
	done     chan struct{}
}

type request struct {
	do       func() (any, error)
	callback func(any, error)
}

// New starts the worker's background goroutine and returns a ready-to-use
// Worker. Call Close when done to stop the goroutine.
func New() *Worker {
	w := &Worker{
		requests: make(chan request, requestQueueCapacity),
		done:     make(chan struct{}),
	}
	go w.run()
	return w
}

func (w *Worker) run() {
	for {
		select {
		case req := <-w.requests:
			result, err := runRecovered(req.do)
			if req.callback != nil {
				req.callback(result, err)
			}
		case <-w.done:
			return
		}
	}
}

// runRecovered runs do, converting a panic into a normal error result
// instead of letting it kill the worker goroutine -- without this, one
// unexpected edge case would silently hang every request submitted after
// it, with no visible symptom beyond the UI never responding again.
func runRecovered(do func() (any, error)) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("engine worker: recovered from panic: %v", r)
		}
	}()
	return do()
}

// Submit queues do to run on the worker goroutine and returns immediately
// -- it does not wait for do to run. When do finishes, callback (if
// non-nil) is invoked with its result, also on the worker goroutine, never
// automatically marshaled to any UI thread: this package has no GUI
// dependency and doesn't know what UI, if any, is calling it. A caller
// that needs to update a GUI from callback is responsible for hopping back
// to its own event loop itself (e.g. with Fyne's fyne.Do).
func (w *Worker) Submit(do func() (any, error), callback func(any, error)) {
	w.requests <- request{do: do, callback: callback}
}

// Close stops the worker goroutine. Safe to call once; not safe to call
// concurrently with itself or with Submit. Does not wait for or drain any
// requests still queued -- acceptable for this app's use (a UI window
// closing, with nothing left waiting on those results).
func (w *Worker) Close() {
	close(w.done)
}
