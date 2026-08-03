package yacreader

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// DB provides read-only access to a YACReaderLibrary library.ydb file.
type DB struct {
	sql *sql.DB
}

// Open opens the library.ydb file at path in read-only mode. A
// busy_timeout is set so brief lock contention with YACReaderLibrary
// (which may be mid-rescan) resolves via SQLite's internal retry
// instead of failing immediately.
func Open(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s?mode=ro", path))
	if err != nil {
		return nil, fmt.Errorf("open library.ydb: %w", err)
	}
	if _, err := sqlDB.Exec("PRAGMA busy_timeout=5000"); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("set busy_timeout: %w", err)
	}
	return &DB{sql: sqlDB}, nil
}

func (db *DB) Close() error { return db.sql.Close() }
