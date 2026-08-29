package yacreader

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// captureLog redirects the standard logger's output to a buffer for the
// duration of the calling test, restoring it on cleanup -- used to assert
// Writer's write-blocked-by-lock console logging without depending on
// log's default os.Stderr target.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prevOut, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	log.SetFlags(0)
	t.Cleanup(func() {
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	})
	return &buf
}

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
// insertComicInfo seeds a single comic_info row directly (bypassing any
// application logic) so writer tests have something to target.
func insertComicInfo(t *testing.T, path, hash string, currentPage int, read, hasBeenOpened bool) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() (seed) error = %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(
		`INSERT INTO comic_info (title, numPages, hash, currentPage, read, hasBeenOpened) VALUES (?, ?, ?, ?, ?, ?)`,
		"Test Comic", 10, hash, currentPage, read, hasBeenOpened,
	); err != nil {
		t.Fatalf("seed comic_info: %v", err)
	}
}

func TestOpenWriter_CanWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	if _, err := w.sql.Exec(
		`INSERT INTO folder (id, parentId, name, path) VALUES (99, 1, 'writable', '/writable')`,
	); err != nil {
		t.Fatalf("write through OpenWriter()'d connection failed: %v", err)
	}
}

// TestWriteProgress_MaintenanceLockPresent_RefusesToWrite and its sibling
// below confirm Writer refuses to write -- not even attempting the SQL,
// per the unchanged row -- whenever YACReaderLibrary's own
// maintenance.lock or repair.lock sits next to library.ydb, since either
// means YACReaderLibrary is actively rescanning/repairing and a write
// here could race that.
func TestWriteProgress_MaintenanceLockPresent_RefusesToWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "library.ydb")
	setupLibraryFile(t, path)
	insertComicInfo(t, path, "target-hash", 1, false, false)
	if err := os.WriteFile(filepath.Join(dir, "maintenance.lock"), nil, 0o644); err != nil {
		t.Fatalf("write maintenance.lock: %v", err)
	}

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	err = w.WriteProgress("target-hash", 9, true)
	if !errors.Is(err, ErrLibraryLocked) {
		t.Fatalf("WriteProgress() error = %v, want errors.Is(err, ErrLibraryLocked) = true", err)
	}

	currentPage, read, _ := comicInfoRow(t, path, "target-hash")
	if currentPage != 1 || read {
		t.Errorf("comic_info row changed despite the lock: currentPage=%d read=%v, want unchanged (1, false)", currentPage, read)
	}
}

func TestResetProgress_RepairLockPresent_RefusesToWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "library.ydb")
	setupLibraryFile(t, path)
	insertComicInfo(t, path, "target-hash", 9, true, true)
	if err := os.WriteFile(filepath.Join(dir, "repair.lock"), nil, 0o644); err != nil {
		t.Fatalf("write repair.lock: %v", err)
	}

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	err = w.ResetProgress("target-hash")
	if !errors.Is(err, ErrLibraryLocked) {
		t.Fatalf("ResetProgress() error = %v, want errors.Is(err, ErrLibraryLocked) = true", err)
	}

	currentPage, read, hasBeenOpened := comicInfoRow(t, path, "target-hash")
	if currentPage != 9 || !read || !hasBeenOpened {
		t.Errorf("comic_info row changed despite the lock: currentPage=%d read=%v hasBeenOpened=%v, want unchanged (9, true, true)", currentPage, read, hasBeenOpened)
	}
}

func TestMarkFolderRead_LockPresent_RefusesToWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "library.ydb")
	setupLibraryFile(t, path)
	seedFolderSubtree(t, path)
	if err := os.WriteFile(filepath.Join(dir, "maintenance.lock"), nil, 0o644); err != nil {
		t.Fatalf("write maintenance.lock: %v", err)
	}

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	err = w.MarkFolderRead("/Saga", true)
	if !errors.Is(err, ErrLibraryLocked) {
		t.Fatalf("MarkFolderRead() error = %v, want errors.Is(err, ErrLibraryLocked) = true", err)
	}

	currentPage, read, _ := comicInfoRow(t, path, "saga-hash")
	if currentPage != 1 || read {
		t.Errorf("comic_info row changed despite the lock: currentPage=%d read=%v, want unchanged (1, false)", currentPage, read)
	}
}

// TestWriteProgress_MaintenanceLockPresent_LogsToConsole confirms a write
// refused by a maintenance lock is also logged to the console -- the only
// place a developer/user watching the app's console (see CLAUDE.md's
// run-gui.ps1 -LogPath) can see it happening, since the caller otherwise
// just sees the progress push silently stay pending.
func TestWriteProgress_MaintenanceLockPresent_LogsToConsole(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "library.ydb")
	setupLibraryFile(t, path)
	insertComicInfo(t, path, "target-hash", 1, false, false)
	if err := os.WriteFile(filepath.Join(dir, "maintenance.lock"), nil, 0o644); err != nil {
		t.Fatalf("write maintenance.lock: %v", err)
	}
	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	buf := captureLog(t)
	if err := w.WriteProgress("target-hash", 9, true); !errors.Is(err, ErrLibraryLocked) {
		t.Fatalf("WriteProgress() error = %v, want errors.Is(err, ErrLibraryLocked) = true", err)
	}
	if buf.Len() == 0 {
		t.Error("no console log emitted for a write blocked by a maintenance lock")
	}
}

// TestWriteProgress_BusyContention_LogsToConsole is
// TestWriteProgress_ReturnsErrLibraryBusyOnSustainedLockContention's
// logging counterpart: SQLite-level lock contention on a write should
// also be logged, not just YACReaderLibrary's own maintenance lock files.
func TestWriteProgress_BusyContention_LogsToConsole(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	insertComicInfo(t, path, "busy-hash", 1, false, false)

	sqlDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=busy_timeout(50)", path))
	if err != nil {
		t.Fatalf("sql.Open() (writer under test) error = %v", err)
	}
	defer sqlDB.Close()
	w := &Writer{sql: sqlDB}

	lockerDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() (lock holder) error = %v", err)
	}
	defer lockerDB.Close()
	lockerDB.SetMaxOpenConns(1)
	if _, err := lockerDB.Exec("PRAGMA locking_mode=EXCLUSIVE"); err != nil {
		t.Fatalf("set locking_mode=EXCLUSIVE: %v", err)
	}
	if _, err := lockerDB.Exec("INSERT INTO folder (id, parentId, name, path) VALUES (999, 1, 'lockholder', '/lockholder')"); err != nil {
		t.Fatalf("lock holder: trigger exclusive lock acquisition: %v", err)
	}

	buf := captureLog(t)
	if err := w.WriteProgress("busy-hash", 5, true); !errors.Is(err, ErrLibraryBusy) {
		t.Fatalf("WriteProgress() error = %v, want errors.Is(err, ErrLibraryBusy) = true", err)
	}
	if buf.Len() == 0 {
		t.Error("no console log emitted for a write blocked by lock contention")
	}
}

// TestWriteProgress_NoLock_DoesNotLog guards against over-logging: an
// ordinary, unblocked write shouldn't print anything.
func TestWriteProgress_NoLock_DoesNotLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	insertComicInfo(t, path, "target-hash", 1, false, false)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	buf := captureLog(t)
	if err := w.WriteProgress("target-hash", 9, true); err != nil {
		t.Fatalf("WriteProgress() error = %v", err)
	}
	if buf.Len() != 0 {
		t.Errorf("console log emitted for an ordinary write with no lock: %q", buf.String())
	}
}

// TestOpen_LockFilePresent_ReadsStillSucceed confirms the lock-file check
// is write-only: YACReaderLibrary mid-rescan still leaves library.ydb
// readable, and reads have SQLite's own busy_timeout (ErrLibraryBusy) to
// handle actual contention, so there's no reason to block them here too.
func TestOpen_LockFilePresent_ReadsStillSucceed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "library.ydb")
	setupLibraryFile(t, path)
	if err := os.WriteFile(filepath.Join(dir, "maintenance.lock"), nil, 0o644); err != nil {
		t.Fatalf("write maintenance.lock: %v", err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v, want nil (reads unaffected by the lock file)", err)
	}
	defer db.Close()

	if _, err := db.FolderTree(); err != nil {
		t.Errorf("FolderTree() error = %v, want nil (reads unaffected by the lock file)", err)
	}
}

func TestWriteProgress_UpdatesOnlyFourColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	insertComicInfo(t, path, "target-hash", 1, false, false)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	if err := w.WriteProgress("target-hash", 9, true); err != nil {
		t.Fatalf("WriteProgress() error = %v", err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open() (verify) error = %v", err)
	}
	defer db.Close()
	var title string
	var numPages, currentPage int
	var read, hasBeenOpened bool
	if err := db.sql.QueryRow(
		`SELECT title, numPages, currentPage, read, hasBeenOpened FROM comic_info WHERE hash = ?`, "target-hash",
	).Scan(&title, &numPages, &currentPage, &read, &hasBeenOpened); err != nil {
		t.Fatalf("query comic_info: %v", err)
	}
	if title != "Test Comic" || numPages != 10 {
		t.Errorf("unrelated columns changed: title=%q numPages=%d, want unchanged (Test Comic, 10)", title, numPages)
	}
	if currentPage != 10 {
		t.Errorf("currentPage = %d, want 10 (0-based 9 -> 1-based 10)", currentPage)
	}
	if !read {
		t.Error("read = false, want true")
	}
	if !hasBeenOpened {
		t.Error("hasBeenOpened = false, want true")
	}
}

func TestWriteProgress_ZeroBasedToOneBasedConversion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	insertComicInfo(t, path, "conv-hash", 1, false, false)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	if err := w.WriteProgress("conv-hash", 0, false); err != nil {
		t.Fatalf("WriteProgress() error = %v", err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open() (verify) error = %v", err)
	}
	defer db.Close()
	var currentPage int
	if err := db.sql.QueryRow(`SELECT currentPage FROM comic_info WHERE hash = ?`, "conv-hash").Scan(&currentPage); err != nil {
		t.Fatalf("query comic_info: %v", err)
	}
	if currentPage != 1 {
		t.Errorf("currentPage = %d, want 1 (0-based page 0 -> 1-based 1)", currentPage)
	}
}

// TestResetProgress_ClearsAllFourColumns confirms ResetProgress -- the
// grid's "Mark as unread" clear-progress action, distinct from
// WriteProgress -- writes currentPage back to the first page, read to
// false, and (unlike WriteProgress, which always forces this to true)
// hasBeenOpened back to false too, so a cleared comic reads as
// genuinely untouched again rather than "page 1 of N".
func TestResetProgress_ClearsAllFourColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	insertComicInfo(t, path, "target-hash", 9, true, true)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	if err := w.ResetProgress("target-hash"); err != nil {
		t.Fatalf("ResetProgress() error = %v", err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open() (verify) error = %v", err)
	}
	defer db.Close()
	var title string
	var numPages, currentPage int
	var read, hasBeenOpened bool
	if err := db.sql.QueryRow(
		`SELECT title, numPages, currentPage, read, hasBeenOpened FROM comic_info WHERE hash = ?`, "target-hash",
	).Scan(&title, &numPages, &currentPage, &read, &hasBeenOpened); err != nil {
		t.Fatalf("query comic_info: %v", err)
	}
	if title != "Test Comic" || numPages != 10 {
		t.Errorf("unrelated columns changed: title=%q numPages=%d, want unchanged (Test Comic, 10)", title, numPages)
	}
	if currentPage != 1 {
		t.Errorf("currentPage = %d, want 1 (the first page, 1-based)", currentPage)
	}
	if read {
		t.Error("read = true, want false")
	}
	if hasBeenOpened {
		t.Error("hasBeenOpened = true, want false")
	}
}

func TestResetProgress_HashNotFound(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	err = w.ResetProgress("nonexistent-hash")
	if err == nil {
		t.Fatal("ResetProgress() error = nil for a hash with no comic_info row, want non-nil")
	}
	if !errors.Is(err, ErrComicNotFound) {
		t.Errorf("ResetProgress() error = %v, want errors.Is(err, ErrComicNotFound) = true", err)
	}
}

// seedFolderSubtree builds root(1, "/") -> Saga(2, "/Saga") -> Deluxe(3,
// "/Saga/Deluxe"), each of the latter two holding one comic, plus a
// sibling folder Manga(4, "/Manga") with its own comic -- enough
// structure to prove MarkFolderRead reaches nested descendants but
// leaves unrelated siblings alone.
func seedFolderSubtree(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() (seed) error = %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		INSERT INTO folder (id, parentId, name, path) VALUES (1, 1, 'root', '/');
		INSERT INTO folder (id, parentId, name, path) VALUES (2, 1, 'Saga', '/Saga');
		INSERT INTO folder (id, parentId, name, path) VALUES (3, 2, 'Deluxe', '/Saga/Deluxe');
		INSERT INTO folder (id, parentId, name, path) VALUES (4, 1, 'Manga', '/Manga');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read, hasBeenOpened) VALUES (1, 'Saga 01', 44, 'saga-hash', 1, 0, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (1, 2, 1, 'Saga 01.cbz', NULL);
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read, hasBeenOpened) VALUES (2, 'Deluxe 01', 10, 'deluxe-hash', 1, 0, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (2, 3, 2, 'Deluxe 01.cbz', NULL);
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read, hasBeenOpened) VALUES (3, 'Manga 01', 20, 'manga-hash', 1, 0, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (3, 4, 3, 'Manga 01.cbz', NULL);
	`); err != nil {
		t.Fatalf("seed folder subtree: %v", err)
	}
}

// comicInfoRow reads back the four Writer-owned columns for hash, for
// tests to assert against.
func comicInfoRow(t *testing.T, path, hash string) (currentPage int, read, hasBeenOpened bool) {
	t.Helper()
	db, err := Open(path)
	if err != nil {
		t.Fatalf("Open() (verify) error = %v", err)
	}
	defer db.Close()
	if err := db.sql.QueryRow(
		`SELECT currentPage, read, hasBeenOpened FROM comic_info WHERE hash = ?`, hash,
	).Scan(&currentPage, &read, &hasBeenOpened); err != nil {
		t.Fatalf("query comic_info for %q: %v", hash, err)
	}
	return currentPage, read, hasBeenOpened
}

func TestMarkFolderRead_MarksReadRecursively(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	seedFolderSubtree(t, path)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	if err := w.MarkFolderRead("/Saga", true); err != nil {
		t.Fatalf("MarkFolderRead() error = %v", err)
	}

	if page, read, opened := comicInfoRow(t, path, "saga-hash"); page != 44 || !read || !opened {
		t.Errorf("Saga comic = (page=%d read=%v opened=%v), want (44 true true)", page, read, opened)
	}
	if page, read, opened := comicInfoRow(t, path, "deluxe-hash"); page != 10 || !read || !opened {
		t.Errorf("nested Deluxe comic = (page=%d read=%v opened=%v), want (10 true true)", page, read, opened)
	}
	if page, read, opened := comicInfoRow(t, path, "manga-hash"); page != 1 || read || opened {
		t.Errorf("sibling Manga comic = (page=%d read=%v opened=%v), want (1 false false) -- unaffected", page, read, opened)
	}
}

func TestMarkFolderRead_Unread_ResetsAllFourColumns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	seedFolderSubtree(t, path)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	if err := w.MarkFolderRead("/Saga", true); err != nil {
		t.Fatalf("MarkFolderRead(true) error = %v", err)
	}
	if err := w.MarkFolderRead("/Saga", false); err != nil {
		t.Fatalf("MarkFolderRead(false) error = %v", err)
	}

	for _, hash := range []string{"saga-hash", "deluxe-hash"} {
		if page, read, opened := comicInfoRow(t, path, hash); page != 1 || read || opened {
			t.Errorf("%s = (page=%d read=%v opened=%v), want (1 false false)", hash, page, read, opened)
		}
	}
}

// TestMarkFolderRead_Root_ReachesEveryComic confirms root's path ("/")
// normalizes correctly (see subtreePathPrefix) rather than producing a
// "//​%" pattern that would match nothing.
func TestMarkFolderRead_Root_ReachesEveryComic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	seedFolderSubtree(t, path)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	if err := w.MarkFolderRead("/", true); err != nil {
		t.Fatalf("MarkFolderRead() error = %v", err)
	}

	for _, hash := range []string{"saga-hash", "deluxe-hash", "manga-hash"} {
		if _, read, _ := comicInfoRow(t, path, hash); !read {
			t.Errorf("%s not marked read after MarkFolderRead(\"/\", true)", hash)
		}
	}
}

func TestMarkFolderRead_NumPagesZero_FallsBackToPageOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	seedDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() (seed) error = %v", err)
	}
	if _, err := seedDB.Exec(`
		INSERT INTO folder (id, parentId, name, path) VALUES (1, 1, 'root', '/');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (1, 'No Pages', 0, 'no-pages-hash', 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (1, 1, 1, 'no-pages.cbz', NULL);
	`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := seedDB.Close(); err != nil {
		t.Fatalf("close seed db: %v", err)
	}

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	if err := w.MarkFolderRead("/", true); err != nil {
		t.Fatalf("MarkFolderRead() error = %v", err)
	}

	if page, read, _ := comicInfoRow(t, path, "no-pages-hash"); page != 1 || !read {
		t.Errorf("comic = (page=%d read=%v), want (1 true) -- numPages=0 falls back to page 1, not 0", page, read)
	}
}

func TestMarkFolderRead_NoMatchingComics_NoError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	seedFolderSubtree(t, path)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	if err := w.MarkFolderRead("/Nonexistent", true); err != nil {
		t.Errorf("MarkFolderRead() error = %v, want nil for a path matching no comics", err)
	}
}

func TestWriteProgress_HashNotFound(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)

	w, err := OpenWriter(path)
	if err != nil {
		t.Fatalf("OpenWriter() error = %v", err)
	}
	defer w.Close()

	err = w.WriteProgress("nonexistent-hash", 0, false)
	if err == nil {
		t.Fatal("WriteProgress() error = nil for a hash with no comic_info row, want non-nil")
	}
	if !errors.Is(err, ErrComicNotFound) {
		t.Errorf("WriteProgress() error = %v, want errors.Is(err, ErrComicNotFound) = true", err)
	}
}

// TestWriteProgress_ReturnsErrLibraryBusyOnSustainedLockContention mirrors
// TestFolderTree_ReturnsErrLibraryBusyOnSustainedLockContention's pattern
// (deliberately tiny busy_timeout, real lock contention via
// locking_mode=EXCLUSIVE + a real write) applied to the write path instead
// of the read path.
func TestWriteProgress_ReturnsErrLibraryBusyOnSustainedLockContention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupLibraryFile(t, path)
	insertComicInfo(t, path, "busy-hash", 1, false, false)

	sqlDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=busy_timeout(50)", path))
	if err != nil {
		t.Fatalf("sql.Open() (writer under test) error = %v", err)
	}
	defer sqlDB.Close()
	w := &Writer{sql: sqlDB}

	lockerDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() (lock holder) error = %v", err)
	}
	defer lockerDB.Close()
	lockerDB.SetMaxOpenConns(1)
	if _, err := lockerDB.Exec("PRAGMA locking_mode=EXCLUSIVE"); err != nil {
		t.Fatalf("set locking_mode=EXCLUSIVE: %v", err)
	}
	if _, err := lockerDB.Exec("INSERT INTO folder (id, parentId, name, path) VALUES (999, 1, 'lockholder', '/lockholder')"); err != nil {
		t.Fatalf("lock holder: trigger exclusive lock acquisition: %v", err)
	}

	err = w.WriteProgress("busy-hash", 5, true)
	if err == nil {
		t.Fatal("WriteProgress() error = nil while a lock is held, want a wrapped SQLITE_BUSY error")
	}
	if !errors.Is(err, ErrLibraryBusy) {
		t.Fatalf("WriteProgress() error = %v, want errors.Is(err, ErrLibraryBusy) = true", err)
	}
}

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
