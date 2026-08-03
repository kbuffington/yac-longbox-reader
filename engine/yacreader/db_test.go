package yacreader

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// setupLibraryFile creates a fresh library.ydb-shaped SQLite file at path,
// loading the (trimmed) schema, and returns after closing the setup
// connection so the file is free for the caller to reopen however it likes.
func setupLibraryFile(t *testing.T, path string) {
	t.Helper()
	setupDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() (setup) error = %v", err)
	}
	if _, err := setupDB.Exec(schemaSQL); err != nil {
		setupDB.Close()
		t.Fatalf("create schema: %v", err)
	}
	if err := setupDB.Close(); err != nil {
		t.Fatalf("close setup db: %v", err)
	}
}

// TestIsBusyOrLockedCode is the regression test for the bug where
// isBusyOrLockedCode (called isBusyOrLocked's underlying code check)
// compared a *sqlite.Error's Code() against the bare primary result codes
// only. modernc.org/sqlite enables sqlite3_extended_result_codes, so a real
// busy/locked error's Code() can come back as one of several extended
// variants (e.g. SQLITE_BUSY_RECOVERY, SQLITE_LOCKED_SHAREDCACHE) instead of
// the primary SQLITE_BUSY/SQLITE_LOCKED values -- an exact-match comparison
// silently misclassifies all of those as "not busy". The function takes a
// bare int rather than an *sqlite.Error because modernc.org/sqlite's Error
// type has unexported fields and no exported constructor, so there's no way
// for a test in this package to construct one with an arbitrary Code(); the
// int-level classification is what's actually worth covering directly, and
// it's the same logic exercised no matter how the code is boxed.
func TestIsBusyOrLockedCode(t *testing.T) {
	tests := []struct {
		name string
		code int
		want bool
	}{
		{"SQLITE_BUSY (primary)", sqlite3.SQLITE_BUSY, true},
		{"SQLITE_LOCKED (primary)", sqlite3.SQLITE_LOCKED, true},
		{"SQLITE_BUSY_RECOVERY (extended)", sqlite3.SQLITE_BUSY_RECOVERY, true},
		{"SQLITE_BUSY_SNAPSHOT (extended)", sqlite3.SQLITE_BUSY_SNAPSHOT, true},
		{"SQLITE_BUSY_TIMEOUT (extended)", sqlite3.SQLITE_BUSY_TIMEOUT, true},
		{"SQLITE_LOCKED_SHAREDCACHE (extended)", sqlite3.SQLITE_LOCKED_SHAREDCACHE, true},
		{"SQLITE_LOCKED_VTAB (extended)", sqlite3.SQLITE_LOCKED_VTAB, true},
		{"SQLITE_OK", sqlite3.SQLITE_OK, false},
		{"SQLITE_ERROR", sqlite3.SQLITE_ERROR, false},
		{"SQLITE_READONLY", sqlite3.SQLITE_READONLY, false},
		// An extended code whose primary component is neither BUSY nor
		// LOCKED -- confirms the 0xff mask doesn't cause a false
		// positive by accidentally lining up with SQLITE_BUSY/LOCKED's
		// low byte for an unrelated extended error family.
		{"SQLITE_IOERR|(1<<8) (extended, unrelated)", sqlite3.SQLITE_IOERR | (1 << 8), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isBusyOrLockedCode(tt.code); got != tt.want {
				t.Errorf("isBusyOrLockedCode(%d) = %v, want %v", tt.code, got, tt.want)
			}
		})
	}
}

// TestOpenReadOnly exercises Open() against a real on-disk SQLite file
// (not ":memory:" — the read-only enforcement below only means anything
// against an actual file) and confirms both that Open() succeeds and that
// the resulting *DB genuinely rejects writes, i.e. that the "?mode=ro" DSN
// parameter is doing its job rather than just looking right in the source.
func TestOpenReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	if _, err := db.sql.Exec(
		`INSERT INTO folder (id, parentId, name, path) VALUES (99, 1, 'nope', '/nope')`,
	); err == nil {
		t.Fatal("write through Open()'d DB succeeded, want error (read-only mode not enforced)")
	}
}

// TestOpen_BusyTimeoutAppliesToEveryPooledConnection is the regression test
// for the bug where busy_timeout was set via a one-off sqlDB.Exec() call,
// which database/sql's connection pool routes to whichever single physical
// connection happens to be idle at that moment -- every other connection
// the pool later opens gets SQLite's default busy_timeout=0. It forces the
// pool to open several distinct physical connections (by checking several
// *sql.Conn out simultaneously, without returning any of them, so the pool
// can't just keep reusing one idle connection) and asserts every single one
// reports the 5000ms busy_timeout, which only holds if the pragma is set at
// the DSN level (applied to each new connection as it's opened) rather than
// via a single ad hoc Exec.
func TestOpen_BusyTimeoutAppliesToEveryPooledConnection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	ctx := context.Background()
	const numConns = 5
	conns := make([]*sql.Conn, numConns)
	for i := 0; i < numConns; i++ {
		c, err := db.sql.Conn(ctx)
		if err != nil {
			t.Fatalf("db.sql.Conn() [%d] error = %v", i, err)
		}
		conns[i] = c
	}
	defer func() {
		for _, c := range conns {
			c.Close()
		}
	}()

	for i, c := range conns {
		var busyTimeout int
		if err := c.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
			t.Fatalf("conn %d: query PRAGMA busy_timeout: %v", i, err)
		}
		if busyTimeout != 5000 {
			t.Errorf("conn %d: busy_timeout = %d, want 5000 (pragma not applied to this pooled connection)", i, busyTimeout)
		}
	}
}

// TestFolderTree_ConcurrentReadersSurviveLockContention reproduces the
// reviewer's scenario directly: a writer holds an exclusive file lock
// briefly (well within the 5s busy_timeout) while several goroutines call
// FolderTree() concurrently through the same *DB. Before the DSN fix, most
// of these would hit connections lacking the busy_timeout pragma and fail
// immediately with SQLITE_BUSY; after the fix, every connection the pool
// opens retries through the lock and all readers succeed.
func TestFolderTree_ConcurrentReadersSurviveLockContention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()

	// Simulate a writer (e.g. YACReaderLibrary mid-rescan) that holds an
	// exclusive lock on the file for a short time. PRAGMA
	// locking_mode=EXCLUSIVE takes (and, per SQLite's docs, holds
	// indefinitely) the database-level exclusive lock the first time the
	// connection writes, which gives us a controllable window instead of
	// racing real write timing. MaxOpenConns(1) pins writerDB to a single
	// physical connection so the pragma and the lock it causes persist
	// across separate Exec calls (each Exec merely checks the one
	// connection out of the pool's idle list and returns it, rather than
	// closing it) -- exactly the pinning trick progress.Store already
	// uses for writers, and the reason this test uses plain Exec calls on
	// *sql.DB instead of a checked-out *sql.Conn: closing a *sql.Conn
	// only returns it to the pool, it does not release the underlying
	// SQLite-level lock, so the lock would never actually be released.
	// Only actually closing the *sql.DB (or the driver connection
	// itself) does that.
	writerDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() (writer) error = %v", err)
	}
	writerDB.SetMaxOpenConns(1)
	if _, err := writerDB.Exec("PRAGMA locking_mode=EXCLUSIVE"); err != nil {
		t.Fatalf("set locking_mode=EXCLUSIVE: %v", err)
	}
	// Per SQLite's locking_mode docs, EXCLUSIVE mode only takes (and
	// holds) a SHARED lock on the connection's first *read* -- the
	// EXCLUSIVE lock is taken (and then held indefinitely) on the first
	// *write*. A plain SELECT here would leave other readers unblocked,
	// so an actual write is required to reproduce contention.
	if _, err := writerDB.Exec("INSERT INTO folder (id, parentId, name, path) VALUES (999, 1, 'lockholder', '/lockholder')"); err != nil {
		t.Fatalf("writer: trigger exclusive lock acquisition: %v", err)
	}

	const numReaders = 4
	var wg sync.WaitGroup
	errs := make([]error, numReaders)
	for i := 0; i < numReaders; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = db.FolderTree()
		}(i)
	}

	// Give the readers time to actually hit the lock and start waiting in
	// SQLite's busy handler before releasing it -- comfortably within the
	// 5s busy_timeout, so a working retry should never see SQLITE_BUSY.
	// Closing writerDB (rather than a checked-out *sql.Conn) is what
	// actually releases the SQLite-level lock here.
	time.Sleep(200 * time.Millisecond)
	if err := writerDB.Close(); err != nil {
		t.Fatalf("release writer lock: %v", err)
	}

	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("reader %d: FolderTree() error = %v, want nil (busy_timeout should retry through the lock)", i, err)
		}
	}
}

// TestFolderTree_ReturnsErrLibraryBusyOnSustainedLockContention forces the
// busy path deliberately (via a deliberately tiny busy_timeout, so the test
// doesn't need to hold a lock for multiple seconds) and asserts
// errors.Is(err, ErrLibraryBusy) -- the mechanism a caller (e.g. a UI) needs
// to show a distinct "library busy, retrying..." indicator instead of a
// generic error.
func TestFolderTree_ReturnsErrLibraryBusyOnSustainedLockContention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)

	sqlDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(50)", path))
	if err != nil {
		t.Fatalf("sql.Open() (reader) error = %v", err)
	}
	defer sqlDB.Close()
	db := &DB{sql: sqlDB}

	writerDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() (writer) error = %v", err)
	}
	defer writerDB.Close()
	writerDB.SetMaxOpenConns(1)

	ctx := context.Background()
	writerConn, err := writerDB.Conn(ctx)
	if err != nil {
		t.Fatalf("writerDB.Conn() error = %v", err)
	}
	defer writerConn.Close()
	if _, err := writerConn.ExecContext(ctx, "PRAGMA locking_mode=EXCLUSIVE"); err != nil {
		t.Fatalf("set locking_mode=EXCLUSIVE: %v", err)
	}
	// Per SQLite's locking_mode docs, EXCLUSIVE mode only takes (and
	// holds) a SHARED lock on the connection's first *read* -- the
	// EXCLUSIVE lock is taken (and then held indefinitely) on the first
	// *write*. A plain SELECT here would leave other readers unblocked,
	// so an actual write is required to reproduce contention.
	if _, err := writerConn.ExecContext(ctx, "INSERT INTO folder (id, parentId, name, path) VALUES (999, 1, 'lockholder', '/lockholder')"); err != nil {
		t.Fatalf("writer: trigger exclusive lock acquisition: %v", err)
	}

	// The writer never releases the lock during this call, so the reader's
	// 50ms busy_timeout is guaranteed to expire while it's still held.
	_, err = db.FolderTree()
	if err == nil {
		t.Fatal("FolderTree() error = nil while writer holds an exclusive lock, want a wrapped SQLITE_BUSY error")
	}
	if !errors.Is(err, ErrLibraryBusy) {
		t.Fatalf("FolderTree() error = %v, want errors.Is(err, ErrLibraryBusy) = true", err)
	}
}
