package singleinstance

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func testNames(t *testing.T) (mutex, sock string) {
	return fmt.Sprintf(`Local\LongboxReaderTest-%s-%d`, t.Name(), os.Getpid()), filepath.Join(t.TempDir(), "i.sock")
}

func receive(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case got := <-ch:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for forwarded arg")
		return ""
	}
}

func TestAcquire_ForwardsToOwner(t *testing.T) {
	mutex, sock := testNames(t)
	srv, fwd, err := Acquire(mutex, sock, "")
	if err != nil || srv == nil || fwd {
		t.Fatalf("owner Acquire() = %v, %v, %v", srv, fwd, err)
	}
	defer srv.Close()
	got := make(chan string, 1)
	srv.Serve(func(arg string) { got <- arg })

	for _, arg := range []string{`C:\x.cbz`, ""} {
		srv2, fwd, err := Acquire(mutex, sock, arg)
		if err != nil || srv2 != nil || !fwd {
			t.Fatalf("second Acquire() = %v, %v, %v; want forwarded", srv2, fwd, err)
		}
		if g := receive(t, got); g != arg {
			t.Errorf("received %q, want %q", g, arg)
		}
	}
}

func TestAcquire_RemovesStaleSocket(t *testing.T) {
	mutex, sock := testNames(t)
	if err := os.WriteFile(sock, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv, _, err := Acquire(mutex, sock, "")
	if err != nil || srv == nil {
		t.Fatalf("Acquire() over stale socket = %v, %v", srv, err)
	}
	srv.Close()
}

func TestAcquire_OwnerReleasedAfterClose(t *testing.T) {
	mutex, sock := testNames(t)
	srv, _, err := Acquire(mutex, sock, "")
	if err != nil || srv == nil {
		t.Fatalf("first Acquire() = %v, %v", srv, err)
	}
	srv.Close()
	srv, _, err = Acquire(mutex, sock, "")
	if err != nil || srv == nil {
		t.Fatalf("Acquire() after Close = %v, %v; want owner", srv, err)
	}
	srv.Close()
}

func TestAcquire_ConcurrentOneOwner(t *testing.T) {
	mutex, sock := testNames(t)
	const n = 8
	got := make(chan string, n)
	var mu sync.Mutex
	var owners []*Server
	var forwarded int
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			srv, fwd, err := Acquire(mutex, sock, fmt.Sprint(i))
			if err != nil {
				t.Errorf("Acquire(%d) error = %v", i, err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if srv != nil {
				srv.Serve(func(arg string) { got <- arg })
				owners = append(owners, srv)
			}
			if fwd {
				forwarded++
			}
		}(i)
	}
	wg.Wait()
	if len(owners) != 1 || forwarded != n-1 {
		t.Fatalf("owners = %d, forwarded = %d; want 1, %d", len(owners), forwarded, n-1)
	}
	defer owners[0].Close()
	for i := 0; i < n-1; i++ {
		receive(t, got)
	}
}
