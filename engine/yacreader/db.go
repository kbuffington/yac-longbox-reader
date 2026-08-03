package yacreader

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"

	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// DB provides read-only access to a YACReaderLibrary library.ydb file.
type DB struct {
	sql *sql.DB
}

// ErrLibraryBusy indicates a read against library.ydb hit SQLite lock
// contention (SQLITE_BUSY/SQLITE_LOCKED) that persisted past the
// busy_timeout window -- most likely because YACReaderLibrary is
// mid-rescan and holds a write lock for longer than the timeout. Callers
// (e.g. a UI) can check for this with errors.Is to show a distinct
// "library busy, retrying..." indicator instead of a generic error.
var ErrLibraryBusy = errors.New("library busy")

// busyTimeoutMillis is the SQLite busy_timeout, in milliseconds, applied to
// every connection opened against library.ydb (see Open). It's shared
// between the DSN construction and the eager readback that confirms the
// pragma actually took effect, so the two can't drift apart.
const busyTimeoutMillis = 5000

// Open opens the library.ydb file at path in read-only mode. A
// busy_timeout is set on the DSN so it's applied to every physical
// connection database/sql's pool ever opens (not just the first one it
// happens to hand back) -- brief lock contention with YACReaderLibrary
// (which may be mid-rescan) then resolves via SQLite's internal retry
// instead of failing immediately.
func Open(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(%d)", path, busyTimeoutMillis))
	if err != nil {
		return nil, fmt.Errorf("open library.ydb %q: %w", path, err)
	}
	// Eager connectivity/pragma check -- sql.Open is lazy, so without this
	// a missing/unopenable file wouldn't surface until the first real
	// query. Asserting the value (rather than just scanning it) also
	// confirms the DSN's busy_timeout pragma actually took effect on this
	// connection, not merely that the file opened.
	var busyTimeout int
	if err := sqlDB.QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("open library.ydb %q: %w", path, err)
	}
	if busyTimeout != busyTimeoutMillis {
		sqlDB.Close()
		return nil, fmt.Errorf("open library.ydb %q: busy_timeout not applied (got %d, want %d)", path, busyTimeout, busyTimeoutMillis)
	}
	return &DB{sql: sqlDB}, nil
}

func (db *DB) Close() error { return db.sql.Close() }

// isBusyOrLocked reports whether err represents SQLite lock contention
// (SQLITE_BUSY or SQLITE_LOCKED). It prefers the driver's structured
// error code (modernc.org/sqlite's *sqlite.Error.Code()) and only falls
// back to matching the error string if err isn't that concrete type,
// e.g. because a future driver version wraps things differently.
func isBusyOrLocked(err error) bool {
	if err == nil {
		return false
	}
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		return isBusyOrLockedCode(sqliteErr.Code())
	}
	msg := err.Error()
	return strings.Contains(msg, "SQLITE_BUSY") || strings.Contains(msg, "SQLITE_LOCKED")
}

// isBusyOrLockedCode reports whether code -- a raw SQLite result code as
// returned by *sqlite.Error.Code() -- represents SQLITE_BUSY or
// SQLITE_LOCKED. This driver enables sqlite3_extended_result_codes, so code
// may legitimately be an extended result code such as SQLITE_BUSY_RECOVERY
// (261), SQLITE_BUSY_SNAPSHOT (517), SQLITE_BUSY_TIMEOUT (773), or
// SQLITE_LOCKED_SHAREDCACHE (262) rather than the bare primary code. Per
// SQLite's own documented encoding, an extended result code is always
// primary | (extended << 8), so masking with 0xff recovers the primary
// code regardless of which extended variant was returned.
func isBusyOrLockedCode(code int) bool {
	switch code & 0xff {
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
		return true
	default:
		return false
	}
}

// wrapQueryErr wraps err with op context, additionally tagging it with
// ErrLibraryBusy when it represents lock contention so callers can
// detect that specific condition via errors.Is(err, ErrLibraryBusy)
// without string-matching driver errors themselves.
func wrapQueryErr(op string, err error) error {
	if err == nil {
		return nil
	}
	if isBusyOrLocked(err) {
		return fmt.Errorf("%s: %w: %w", op, ErrLibraryBusy, err)
	}
	return fmt.Errorf("%s: %w", op, err)
}
