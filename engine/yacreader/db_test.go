package yacreader

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// TestOpenReadOnly exercises Open() against a real on-disk SQLite file
// (not ":memory:" — the read-only enforcement below only means anything
// against an actual file) and confirms both that Open() succeeds and that
// the resulting *DB genuinely rejects writes, i.e. that the "?mode=ro" DSN
// parameter is doing its job rather than just looking right in the source.
func TestOpenReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "library.ydb")

	// Create the file read-write first and load the (trimmed) schema, then
	// close that connection before reopening it read-only via Open().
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
