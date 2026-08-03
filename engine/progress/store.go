package progress

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store is the app-owned record of reading progress, keyed by each
// comic's content hash so it survives YACReaderLibrary rescans.
type Store struct {
	sql *sql.DB
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS progress (
	hash         TEXT PRIMARY KEY,
	current_page INTEGER NOT NULL DEFAULT 0,
	read         INTEGER NOT NULL DEFAULT 0,
	last_opened  INTEGER
);`

// Open opens (creating if needed) the progress store at path, in WAL
// mode so a hard crash mid-write can't corrupt it.
func Open(path string) (*Store, error) {
	sqlDB, err := sql.Open("sqlite", fmt.Sprintf("file:%s", path))
	if err != nil {
		return nil, fmt.Errorf("open progress store: %w", err)
	}
	var mode string
	if err := sqlDB.QueryRow("PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("set WAL mode: %w", err)
	}
	if mode != "wal" {
		sqlDB.Close()
		return nil, fmt.Errorf("WAL mode not supported on this filesystem (got journal_mode=%q)", mode)
	}
	// SQLite allows only one writer at a time; pin the pool to a single
	// connection so database/sql serializes concurrent access instead of
	// racing goroutines into immediate SQLITE_BUSY errors.
	sqlDB.SetMaxOpenConns(1)
	if _, err := sqlDB.Exec(schemaSQL); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("create schema: %w", err)
	}
	return &Store{sql: sqlDB}, nil
}

func (s *Store) Close() error { return s.sql.Close() }

// Record is one comic's saved reading progress.
type Record struct {
	Hash        string
	CurrentPage int
	Read        bool
	LastOpened  int64
}

// Get returns the saved record for hash, or ok=false if none exists yet.
func (s *Store) Get(hash string) (rec Record, ok bool, err error) {
	row := s.sql.QueryRow(`SELECT hash, current_page, read, last_opened FROM progress WHERE hash = ?`, hash)
	var lastOpened sql.NullInt64
	err = row.Scan(&rec.Hash, &rec.CurrentPage, &rec.Read, &lastOpened)
	if err == sql.ErrNoRows {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, fmt.Errorf("get progress for %q: %w", hash, err)
	}
	rec.LastOpened = lastOpened.Int64
	return rec, true, nil
}

// ImportIfMissing seeds a record from YACReaderLibrary's existing state,
// but only if this app has never recorded progress for this hash
// before. After this call, the app owns this comic's progress going
// forward.
func (s *Store) ImportIfMissing(hash string, currentPage int, read bool) error {
	_, err := s.sql.Exec(`
		INSERT INTO progress (hash, current_page, read, last_opened)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(hash) DO NOTHING`,
		hash, currentPage, read, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("import progress for %q: %w", hash, err)
	}
	return nil
}

// maxHashesPerQuery caps how many placeholders GetMany puts in a single
// "WHERE hash IN (...)" query. SQLite's default limit on the number of
// host parameters in one statement is 999
// (https://www.sqlite.org/limits.html#max_variable_number); staying under
// that here means GetMany never has to think about the limit itself, at
// the cost of multiple round-trips for very large inputs (comfortably
// larger than a single virtualized-grid page, which is the motivating
// use case).
const maxHashesPerQuery = 500

// GetMany returns saved records for every hash in hashes that has one.
// Hashes with no saved record are simply absent from the returned map
// (not an error) -- callers should treat a missing key the same as
// Get's ok=false. The order of hashes does not matter and duplicates are
// harmless (the result is keyed by hash either way).
//
// Large inputs are chunked into batches of at most maxHashesPerQuery
// placeholders per query rather than truncated, so correctness doesn't
// silently degrade for big inputs -- it just costs more round-trips.
func (s *Store) GetMany(hashes []string) (map[string]Record, error) {
	records := make(map[string]Record, len(hashes))
	if len(hashes) == 0 {
		return records, nil
	}

	for start := 0; start < len(hashes); start += maxHashesPerQuery {
		end := start + maxHashesPerQuery
		if end > len(hashes) {
			end = len(hashes)
		}
		batch := hashes[start:end]

		placeholders := strings.Repeat("?,", len(batch))
		placeholders = placeholders[:len(placeholders)-1] // trim trailing comma

		args := make([]any, len(batch))
		for i, h := range batch {
			args[i] = h
		}

		query := fmt.Sprintf(
			`SELECT hash, current_page, read, last_opened FROM progress WHERE hash IN (%s)`,
			placeholders)
		rows, err := s.sql.Query(query, args...)
		if err != nil {
			return nil, fmt.Errorf("get progress for %d hashes: %w", len(batch), err)
		}
		err = func() error {
			defer rows.Close()
			for rows.Next() {
				var rec Record
				var lastOpened sql.NullInt64
				if err := rows.Scan(&rec.Hash, &rec.CurrentPage, &rec.Read, &lastOpened); err != nil {
					return fmt.Errorf("scan progress row: %w", err)
				}
				rec.LastOpened = lastOpened.Int64
				records[rec.Hash] = rec
			}
			return rows.Err()
		}()
		if err != nil {
			return nil, err
		}
	}

	return records, nil
}

// SetCurrentPage records the page the user is currently on.
func (s *Store) SetCurrentPage(hash string, page int) error {
	_, err := s.sql.Exec(`
		INSERT INTO progress (hash, current_page, read, last_opened)
		VALUES (?, ?, 0, ?)
		ON CONFLICT(hash) DO UPDATE SET current_page = excluded.current_page, last_opened = excluded.last_opened`,
		hash, page, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("set current page for %q: %w", hash, err)
	}
	return nil
}

// SetRead marks a comic read or unread, overriding any automatic state.
func (s *Store) SetRead(hash string, read bool) error {
	_, err := s.sql.Exec(`
		INSERT INTO progress (hash, current_page, read, last_opened)
		VALUES (?, 0, ?, ?)
		ON CONFLICT(hash) DO UPDATE SET read = excluded.read, last_opened = excluded.last_opened`,
		hash, read, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("set read for %q: %w", hash, err)
	}
	return nil
}
