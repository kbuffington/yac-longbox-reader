# Fyne UI — Engine Foundations Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.
>
> **Do NOT create a git worktree for this work.** Work directly in the current checkout on `master`.

**Goal:** Build the three foundational, GUI-independent pieces the Fyne UI depends on: the `comic.AdoptIfNotPending` Engine export, the local app config store, and the serialized engine-worker threading backbone — per `docs/superpowers/specs/2026-08-03-fyne-ui-design.md`. No Fyne/GUI code yet; everything here is pure Go and unit-testable without a display.

**Architecture:** `AdoptIfNotPending` is extracted from `comic.Session.Open`'s existing inline logic into an exported `engine/comic` function, used both by `Open` itself and (in a later plan) a UI's Session-less grid read/unread toggle. `internal/config` persists the app's settings (configured `.yacreaderlibrary` directory, window size) as JSON in the OS user-config directory. `internal/engineworker` provides a generic single-goroutine serialized work queue — the mechanism that will let a future Fyne UI call into `comic.Session` (documented as not safe for concurrent use) without racing, without this package knowing anything about Fyne itself.

**Tech Stack:** Go, `encoding/json`, `os.UserConfigDir()`. No new external dependencies.

---

## Before You Start

Read `docs/superpowers/specs/2026-08-03-fyne-ui-design.md`'s "Architecture" and "Local app config" sections — this plan implements exactly what they describe for the non-GUI pieces. This is **plan 1 of 3** building the Fyne UI (Engine foundations → Library browsing → Reader); the other two depend on what's built here, but aren't part of this plan.

Every task ends with the relevant package-scoped `go test` passing before moving on. `gofmt -l .` and `go vet ./...` are safe to run after any task.

---

### Task 1: Extract `comic.AdoptIfNotPending`

**Files:**
- Modify: `engine/comic/session.go`
- Test: `engine/comic/session_test.go`

`Session.Open` (lines 66–76 today) already contains exactly the logic a
Session-less caller (a future UI's grid read/unread toggle) needs: check
whether a hash has a pending local change, and if not, adopt the freshly
supplied `library.ydb` value. This task extracts it into its own exported
function, with `Open` calling it instead of duplicating the logic.

- [ ] **Step 1: Write the failing tests**

Add to `engine/comic/session_test.go`:

```go
func TestAdoptIfNotPending_NotPending_AdoptsFreshValue(t *testing.T) {
	store := newTestStore(t)
	if err := AdoptIfNotPending(store, "adopt-direct-hash", 7, true); err != nil {
		t.Fatalf("AdoptIfNotPending() error = %v", err)
	}
	rec, ok, err := store.Get("adopt-direct-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 7 || !rec.Read {
		t.Errorf("Get() = %+v, want CurrentPage=7 Read=true", rec)
	}
	pending, err := store.IsPending("adopt-direct-hash")
	if err != nil || pending {
		t.Errorf("IsPending() = %v, %v; want false, nil", pending, err)
	}
}

func TestAdoptIfNotPending_Pending_KeepsLocalValue(t *testing.T) {
	store := newTestStore(t)
	if err := store.SetCurrentPage("pending-direct-hash", 3); err != nil {
		t.Fatalf("SetCurrentPage() error = %v", err)
	}
	if err := AdoptIfNotPending(store, "pending-direct-hash", 99, true); err != nil {
		t.Fatalf("AdoptIfNotPending() error = %v", err)
	}
	rec, ok, err := store.Get("pending-direct-hash")
	if err != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 3 || rec.Read {
		t.Errorf("Get() = %+v, want CurrentPage=3 Read=false (pending local value preserved, not overwritten)", rec)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./engine/comic/... -run TestAdoptIfNotPending -v`
Expected: compile error (`AdoptIfNotPending` undefined).

- [ ] **Step 3: Extract the function and update `Open`**

In `engine/comic/session.go`, replace:

```go
	pending, err := store.IsPending(hash)
	if err != nil {
		arc.Close()
		return nil, fmt.Errorf("check pending progress for %q: %w", hash, err)
	}
	if !pending {
		if err := store.SetSynced(hash, yacCurrentPage, yacRead); err != nil {
			arc.Close()
			return nil, fmt.Errorf("sync progress for %q: %w", hash, err)
		}
	}
```

with:

```go
	if err := AdoptIfNotPending(store, hash, yacCurrentPage, yacRead); err != nil {
		arc.Close()
		return nil, err
	}
```

Then add the extracted function (e.g. right after `Open`, before `Checkpoint`):

```go
// AdoptIfNotPending checks whether hash has a local change that hasn't yet
// been pushed to library.ydb (see progress.Store.IsPending). If not, it
// adopts yacCurrentPage/yacRead as hash's new local state via SetSynced --
// this is the same "trust library.ydb's fresh value unless something local
// is still pending" rule Open applies when opening a comic, extracted so a
// caller that needs the identical guarantee without opening a Session (a
// UI's grid read/unread toggle, which writes progress without opening the
// archive) can reuse it instead of re-deriving the logic.
func AdoptIfNotPending(store *progress.Store, hash string, yacCurrentPage int, yacRead bool) error {
	pending, err := store.IsPending(hash)
	if err != nil {
		return fmt.Errorf("check pending progress for %q: %w", hash, err)
	}
	if !pending {
		if err := store.SetSynced(hash, yacCurrentPage, yacRead); err != nil {
			return fmt.Errorf("sync progress for %q: %w", hash, err)
		}
	}
	return nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./engine/comic/... -v`
Expected: PASS for all tests, including the two new ones and every
pre-existing test (this is a behavior-preserving refactor —
`TestSession_Open_NotPending_AdoptsFreshYACReaderValue` and
`TestSession_Open_Pending_KeepsLocalValue` must still pass unchanged, since
`Open`'s externally-visible behavior hasn't changed).

- [ ] **Step 5: Commit**

```bash
git add engine/comic/session.go engine/comic/session_test.go
git commit -m "Extract AdoptIfNotPending from Session.Open for Session-less callers"
```

---

### Task 2: `internal/config` — local app settings store

**Files:**
- Create: `internal/config/config.go`
- Test: `internal/config/config_test.go`

Per the design spec's "Local app config" section: a small JSON file in the
OS user-config directory, holding the configured `.yacreaderlibrary`
directory path (not the `library.ydb` file path, and not its parent) and
window size. "If missing or invalid, the first-run picker runs" — both
cases collapse to the same `ok=false` result; this package never treats a
missing/corrupt config as a fatal error.

- [ ] **Step 1: Write the failing tests**

Create `internal/config/config_test.go`:

```go
package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_MissingFile_ReturnsNotOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist.json")
	cfg, ok := Load(path)
	if ok {
		t.Fatalf("Load() ok = true for a missing file, want false (got %+v)", cfg)
	}
}

func TestLoad_CorruptJSON_ReturnsNotOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not valid json"), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
	cfg, ok := Load(path)
	if ok {
		t.Fatalf("Load() ok = true for corrupt JSON, want false (got %+v)", cfg)
	}
}

func TestLoad_EmptyLibraryDir_ReturnsNotOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"libraryDir":""}`), 0o644); err != nil {
		t.Fatalf("os.WriteFile() error = %v", err)
	}
	cfg, ok := Load(path)
	if ok {
		t.Fatalf("Load() ok = true for an empty libraryDir, want false (got %+v)", cfg)
	}
}

func TestSave_ThenLoad_RoundTrips(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	want := Config{LibraryDir: `F:\Comics\Image\.yacreaderlibrary`, WindowWidth: 1280, WindowHeight: 800}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, ok := Load(path)
	if !ok {
		t.Fatal("Load() ok = false after Save(), want true")
	}
	if got != want {
		t.Errorf("Load() = %+v, want %+v", got, want)
	}
}

func TestSave_CreatesParentDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does", "not", "exist", "yet", "config.json")
	if err := Save(path, Config{LibraryDir: "somewhere"}); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config file not created: %v", err)
	}
}

func TestPath_UnderUserConfigDir(t *testing.T) {
	p, err := Path()
	if err != nil {
		t.Fatalf("Path() error = %v", err)
	}
	userConfigDir, err := os.UserConfigDir()
	if err != nil {
		t.Skipf("os.UserConfigDir() unavailable in this environment: %v", err)
	}
	wantPrefix := filepath.Join(userConfigDir, "longbox-reader")
	if filepath.Dir(p) != wantPrefix {
		t.Errorf("Path() = %q, want it under %q", p, wantPrefix)
	}
	if filepath.Base(p) != "config.json" {
		t.Errorf("Path() base = %q, want \"config.json\"", filepath.Base(p))
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/config/... -v`
Expected: compile error (package `internal/config` doesn't exist yet).

- [ ] **Step 3: Implement the package**

Create `internal/config/config.go`:

```go
// Package config persists this app's own local settings -- separate from
// library.ydb and the progress store -- as a small JSON file in the OS
// user-config directory.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config is this app's local settings: the configured .yacreaderlibrary
// directory path (not the library.ydb file path, and not its parent) and
// the last window size. No window *position* field -- Fyne's standard
// desktop API doesn't expose a reliable cross-platform way to get/set
// window position, only size, so persisting one wouldn't be usable.
type Config struct {
	LibraryDir   string `json:"libraryDir"`
	WindowWidth  int    `json:"windowWidth,omitempty"`
	WindowHeight int    `json:"windowHeight,omitempty"`
}

// Path returns this app's config file path in the OS user-config
// directory. Does not check whether the file or its parent directory
// actually exist yet.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("determine user config dir: %w", err)
	}
	return filepath.Join(dir, "longbox-reader", "config.json"), nil
}

// Load reads and parses the config file at path. Any failure -- the file
// doesn't exist yet (first run), its contents are corrupt, or LibraryDir
// is empty -- collapses to ok=false: per the design spec, "if missing or
// invalid, the first-run picker runs." There is no case where this
// function should be treated as a fatal error by its caller.
func Load(path string) (cfg Config, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, false
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, false
	}
	if cfg.LibraryDir == "" {
		return Config{}, false
	}
	return cfg, true
}

// Save writes cfg to path as indented JSON, creating path's parent
// directory if it doesn't exist yet.
func Save(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write config file: %w", err)
	}
	return nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/config/... -v`
Expected: PASS for all tests.

- [ ] **Step 5: Commit**

```bash
git add internal/config/config.go internal/config/config_test.go
git commit -m "Add internal/config: local app settings store"
```

---

### Task 3: `internal/engineworker` — serialized work queue

**Files:**
- Create: `internal/engineworker/worker.go`
- Test: `internal/engineworker/worker_test.go`

Per the design spec's Architecture section: "An engine worker goroutine
owns the active `comic.Session`... It drains a request channel one item at
a time." This task builds that primitive as a generic, GUI-agnostic
queue — it doesn't know about `comic.Session`, Fyne, or anything else; a
later plan will use it to hold Engine state. `Submit` **must only be called
from a single goroutine** (documented below) — Go channels only guarantee
delivery order for sends from one goroutine, and this package assumes its
caller is a UI's own single event-handling goroutine, matching how
`comic.Session` itself is documented as not safe for concurrent use.

- [ ] **Step 1: Write the failing tests**

Create `internal/engineworker/worker_test.go`:

```go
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
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/engineworker/... -v`
Expected: compile error (package `internal/engineworker` doesn't exist yet).

- [ ] **Step 3: Implement the package**

Create `internal/engineworker/worker.go`:

```go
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
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/engineworker/... -v`
Expected: PASS for all tests.

- [ ] **Step 5: Run with the race detector**

Per `CLAUDE.md`'s race-detector instructions — this package is exactly the
kind of concurrency-sensitive code that warrants it:

```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go test ./internal/engineworker/... -race -count=1
# unset CGO_ENABLED and remove that PATH entry afterward
```
Expected: PASS, no data races reported.

- [ ] **Step 6: Commit**

```bash
git add internal/engineworker/worker.go internal/engineworker/worker_test.go
git commit -m "Add internal/engineworker: generic serialized work queue"
```

---

### Task 4: Final verification

- [ ] **Step 1: Full build and static checks**

```bash
go build ./...
go vet ./...
gofmt -l .
```
Expected: all clean, `gofmt -l .` prints nothing.

- [ ] **Step 2: Full test suite**

```bash
go test ./...
```
Expected: all packages PASS.

- [ ] **Step 3: Final commit (if any cleanup was needed)**

If Steps 1–2 required any fixes, commit them now with a clear message.
Otherwise, this task is done once Steps 1–2 both pass.
