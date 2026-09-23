package yacreader

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// DB provides read-only access to a YACReaderLibrary library.ydb file.
type DB struct {
	sql *sql.DB

	// optionalCols resolves, once, the select expressions for columns
	// older YACReaderLibrary schemas lack -- see optionalColumns.
	optionalColsOnce sync.Once
	optionalCols     optionalColumns
}

// ErrLibraryBusy indicates a read against library.ydb hit SQLite lock
// contention (SQLITE_BUSY/SQLITE_LOCKED) that persisted past the
// busy_timeout window -- most likely because YACReaderLibrary is
// mid-rescan and holds a write lock for longer than the timeout. Callers
// (e.g. a UI) can check for this with errors.Is to show a distinct
// "library busy, retrying..." indicator instead of a generic error.
var ErrLibraryBusy = errors.New("library busy")

// ErrComicNotFound indicates a write-back targeted a hash with no matching
// comic_info row -- e.g. the comic was removed from library.ydb (by a
// rescan after the file was deleted) since this app last saw it.
var ErrComicNotFound = errors.New("comic not found in library.ydb")

// ErrLibraryLocked indicates library.ydb's containing folder currently
// holds one of YACReaderLibrary's own maintenance.lock/repair.lock files,
// meaning YACReaderLibrary is actively rescanning or repairing the
// library. Writer refuses to write while either is present rather than
// risk racing that rewrite. errors.Is-checkable; distinct from
// ErrLibraryBusy, which is SQLite-level lock contention rather than an
// explicit maintenance marker.
var ErrLibraryLocked = errors.New("library locked for YACReaderLibrary maintenance")

// maintenanceLockFileNames are the lock files YACReaderLibrary drops next
// to library.ydb while mid-rescan/repair -- checked by Writer, never by
// DB: a stale read during maintenance is far cheaper than blocking every
// read in the app, and SQLite's own busy_timeout (ErrLibraryBusy) already
// covers real read-side contention.
var maintenanceLockFileNames = []string{"maintenance.lock", "repair.lock"}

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

// wrapWriteErr is wrapQueryErr for the write path: same wrapping, plus a
// console log line (see checkNotLocked) when the result is ErrLibraryBusy
// -- the write path's own equivalent of the maintenance-lock log, so any
// write blocked by a lock (SQLite contention or a YACReaderLibrary
// maintenance file) is visible on the console either way, not just one.
func wrapWriteErr(op string, err error) error {
	wrapped := wrapQueryErr(op, err)
	if errors.Is(wrapped, ErrLibraryBusy) {
		log.Printf("yacreader: write blocked by library lock: %v", wrapped)
	}
	return wrapped
}

// Writer provides write access to library.ydb's progress-related
// comic_info columns (currentPage, read, hasBeenOpened, lastTimeOpened)
// only -- it never touches any other column or table. Scanning, indexing,
// and cover generation remain YACReaderLibrary's job. A distinct type from
// DB (which is opened read-only via mode=ro at the driver level and is
// physically incapable of writing), not a mode flag on it, so read and
// write access stay visibly separate at the type level.
type Writer struct {
	sql *sql.DB
	dir string
}

// OpenWriter opens the library.ydb file at path for writing back progress.
// Uses the same busy_timeout DSN pragma pattern Open does, for the same
// reason: applied to every physical connection the pool opens, not just
// whichever one happens to serve the first call. Deliberately does not
// pin the pool to one connection the way progress.Store does (its
// SetMaxOpenConns(1)): that pattern serializes an app-owned writer against
// itself, but here SQLite already serializes actual writes at the file
// level regardless of pool size, and Checkpoint's own retry loop absorbs
// contention -- so there's nothing per-connection pinning would add. If a
// future caller ever shares one *Writer across concurrently-checkpointing
// Sessions, revisit this.
func OpenWriter(path string) (*Writer, error) {
	sqlDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s?_pragma=busy_timeout(%d)", path, busyTimeoutMillis))
	if err != nil {
		return nil, fmt.Errorf("open library.ydb for writing %q: %w", path, err)
	}
	var busyTimeout int
	if err := sqlDB.QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("open library.ydb for writing %q: %w", path, err)
	}
	if busyTimeout != busyTimeoutMillis {
		sqlDB.Close()
		return nil, fmt.Errorf("open library.ydb for writing %q: busy_timeout not applied (got %d, want %d)", path, busyTimeout, busyTimeoutMillis)
	}
	return &Writer{sql: sqlDB, dir: filepath.Dir(path)}, nil
}

func (w *Writer) Close() error { return w.sql.Close() }

// checkNotLocked returns ErrLibraryLocked, naming the specific lock file
// found, if w's library folder currently holds a YACReaderLibrary
// maintenance lock file -- also logged to the console (see wrapWriteErr's
// doc comment) since the caller otherwise just sees the write silently
// stay pending. Every Writer write method calls this first.
func (w *Writer) checkNotLocked() error {
	for _, name := range maintenanceLockFileNames {
		lockPath := filepath.Join(w.dir, name)
		if _, err := os.Stat(lockPath); err == nil {
			err := fmt.Errorf("%s: %w", lockPath, ErrLibraryLocked)
			log.Printf("yacreader: write blocked by library lock: %v", err)
			return err
		}
	}
	return nil
}

// WriteProgress pushes currentPage/read back to hash's comic_info row,
// converting currentPage from this Engine's 0-based convention to
// YACReaderLibrary's 1-based on-disk convention (the inverse of
// yacToZeroBasedPage), and also sets hasBeenOpened=1 and lastTimeOpened=now.
// Only these four columns are ever touched. Returns ErrComicNotFound
// (errors.Is-checkable) if no row matches hash, distinct from lock
// contention (errors.Is(err, ErrLibraryBusy), via the same detection the
// read path already uses).
func (w *Writer) WriteProgress(hash string, currentPage int, read bool) error {
	if err := w.checkNotLocked(); err != nil {
		return fmt.Errorf("write progress for hash %q: %w", hash, err)
	}
	yacCurrentPage := currentPage + 1
	result, err := w.sql.Exec(`
		UPDATE comic_info
		SET currentPage = ?, read = ?, hasBeenOpened = 1, lastTimeOpened = ?
		WHERE hash = ?`,
		yacCurrentPage, read, time.Now().Unix(), hash)
	if err != nil {
		return wrapWriteErr(fmt.Sprintf("write progress for hash %q", hash), err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("write progress for hash %q: %w", hash, err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("write progress for hash %q: %w", hash, ErrComicNotFound)
	}
	return nil
}

// ResetProgress clears hash's stored progress entirely: back to the
// first page, unread, and not-yet-opened. Unlike WriteProgress, which
// always sets hasBeenOpened=1 (a comic actually being read is
// definitionally "opened"), this is the one write path that can ever
// set it back to 0 -- for the grid's "Mark as unread" clear-progress
// action, explicitly undoing that so a cleared comic reads as
// genuinely untouched again rather than "page 1 of N". Only these four
// columns are ever touched, same as WriteProgress; same
// ErrComicNotFound behavior too.
func (w *Writer) ResetProgress(hash string) error {
	if err := w.checkNotLocked(); err != nil {
		return fmt.Errorf("reset progress for hash %q: %w", hash, err)
	}
	result, err := w.sql.Exec(`
		UPDATE comic_info
		SET currentPage = 1, read = 0, hasBeenOpened = 0, lastTimeOpened = ?
		WHERE hash = ?`,
		time.Now().Unix(), hash)
	if err != nil {
		return wrapWriteErr(fmt.Sprintf("reset progress for hash %q", hash), err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("reset progress for hash %q: %w", hash, err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("reset progress for hash %q: %w", hash, ErrComicNotFound)
	}
	return nil
}

// MarkFolderRead marks every comic inside folderPath's subtree (the
// folder itself and every descendant folder, recursively, matched via a
// path-prefix subquery -- see subtreePathPrefix) read or unread, in one
// statement instead of one round trip per comic: a folder of even a few
// hundred comics marked one at a time, each its own transaction, was
// taking on the order of seconds and made the UI stall for the
// duration. read=true sets currentPage to each comic's own last page
// (falling back to 1 for a comic with no numPages recorded) and
// hasBeenOpened=1, the bulk equivalent of WriteProgress; read=false
// resets currentPage/hasBeenOpened back to their defaults, the bulk
// equivalent of ResetProgress. A no-op, not an error, if the subtree has
// no comics.
func (w *Writer) MarkFolderRead(folderPath string, read bool) error {
	if err := w.checkNotLocked(); err != nil {
		return fmt.Errorf("mark folder %q read=%v: %w", folderPath, read, err)
	}
	where := `id IN (
		SELECT c.comicInfoId FROM comic c
		JOIN folder f ON c.parentId = f.id
		WHERE f.path = ? OR f.path LIKE ?)`
	var query string
	if read {
		query = `
			UPDATE comic_info
			SET currentPage = CASE WHEN numPages IS NOT NULL AND numPages > 0 THEN numPages ELSE 1 END,
			    read = 1, hasBeenOpened = 1, lastTimeOpened = ?
			WHERE ` + where
	} else {
		query = `
			UPDATE comic_info
			SET currentPage = 1, read = 0, hasBeenOpened = 0, lastTimeOpened = ?
			WHERE ` + where
	}
	_, err := w.sql.Exec(query, time.Now().Unix(), folderPath, subtreePathPrefix(folderPath))
	if err != nil {
		return wrapWriteErr(fmt.Sprintf("mark folder %q read=%v", folderPath, read), err)
	}
	return nil
}
