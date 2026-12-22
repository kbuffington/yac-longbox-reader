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

const folderResumeSchemaSQL = `
CREATE TABLE IF NOT EXISTS folder_resume (
	library_dir TEXT NOT NULL,
	folder_path TEXT NOT NULL,
	child_kind  TEXT NOT NULL,
	child_key   TEXT NOT NULL,
	PRIMARY KEY (library_dir, folder_path)
);`

const mangaSchemaSQL = `
CREATE TABLE IF NOT EXISTS manga_comic (
	hash    TEXT PRIMARY KEY,
	enabled INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS manga_folder (
	library_dir TEXT NOT NULL,
	folder_path TEXT NOT NULL,
	enabled     INTEGER NOT NULL,
	PRIMARY KEY (library_dir, folder_path)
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
	if _, err := sqlDB.Exec(folderResumeSchemaSQL); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("create folder_resume schema: %w", err)
	}
	if _, err := sqlDB.Exec(mangaSchemaSQL); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("create manga schema: %w", err)
	}
	if err := migrateAddPendingColumn(sqlDB); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("migrate progress store: %w", err)
	}
	return &Store{sql: sqlDB}, nil
}

// migrateAddPendingColumn adds the pending column to an existing progress
// table if it isn't already there. Idempotent: safe to call on every
// Open(), whether the table was just created by schemaSQL (which doesn't
// include this column -- CREATE TABLE IF NOT EXISTS doesn't retrofit
// columns onto an existing table) or already existed from a prior version
// of this app.
func migrateAddPendingColumn(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(progress)`)
	if err != nil {
		return fmt.Errorf("check progress table schema: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return fmt.Errorf("scan progress table schema: %w", err)
		}
		if name == "pending" {
			return nil // already migrated
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("check progress table schema: %w", err)
	}

	if _, err := db.Exec(`ALTER TABLE progress ADD COLUMN pending INTEGER NOT NULL DEFAULT 1`); err != nil {
		return fmt.Errorf("add pending column: %w", err)
	}
	return nil
}

func (s *Store) Close() error { return s.sql.Close() }

// Record is one comic's saved reading progress.
type Record struct {
	Hash        string
	CurrentPage int
	Read        bool
	LastOpened  int64
	Pending     bool // not yet pushed to library.ydb
}

// Get returns the saved record for hash, or ok=false if none exists yet.
func (s *Store) Get(hash string) (rec Record, ok bool, err error) {
	row := s.sql.QueryRow(`SELECT hash, current_page, read, last_opened, pending FROM progress WHERE hash = ?`, hash)
	var lastOpened sql.NullInt64
	err = row.Scan(&rec.Hash, &rec.CurrentPage, &rec.Read, &lastOpened, &rec.Pending)
	if err == sql.ErrNoRows {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, fmt.Errorf("get progress for %q: %w", hash, err)
	}
	rec.LastOpened = lastOpened.Int64
	return rec, true, nil
}

// ResumeKind is what a folder_resume row's child_key identifies: a comic
// hash or a subfolder path.
type ResumeKind string

const (
	ResumeKindComic  ResumeKind = "comic"
	ResumeKindFolder ResumeKind = "folder"
)

// SetFolderResume overwrites the resume pointer, unconditionally --
// always the last-touched child, so no timestamp compare is needed.
func (s *Store) SetFolderResume(libraryDir, folderPath string, kind ResumeKind, key string) error {
	_, err := s.sql.Exec(`
		INSERT INTO folder_resume (library_dir, folder_path, child_kind, child_key)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(library_dir, folder_path) DO UPDATE SET child_kind = excluded.child_kind, child_key = excluded.child_key`,
		libraryDir, folderPath, string(kind), key)
	if err != nil {
		return fmt.Errorf("set folder resume for %q %q: %w", libraryDir, folderPath, err)
	}
	return nil
}

// GetFolderResume returns (libraryDir, folderPath)'s saved resume
// pointer, or ok=false if none has been recorded yet.
func (s *Store) GetFolderResume(libraryDir, folderPath string) (kind ResumeKind, key string, ok bool, err error) {
	var rawKind string
	row := s.sql.QueryRow(`SELECT child_kind, child_key FROM folder_resume WHERE library_dir = ? AND folder_path = ?`, libraryDir, folderPath)
	err = row.Scan(&rawKind, &key)
	if err == sql.ErrNoRows {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("get folder resume for %q %q: %w", libraryDir, folderPath, err)
	}
	return ResumeKind(rawKind), key, true, nil
}

// MangaMode resolves hash's effective manga setting: its own override,
// else its folder's, else false.
func (s *Store) MangaMode(hash, libraryDir, folderPath string) (bool, error) {
	var enabled bool
	err := s.sql.QueryRow(`SELECT enabled FROM manga_comic WHERE hash = ?`, hash).Scan(&enabled)
	if err == nil {
		return enabled, nil
	}
	if err != sql.ErrNoRows {
		return false, fmt.Errorf("get comic manga mode for %q: %w", hash, err)
	}
	err = s.sql.QueryRow(`SELECT enabled FROM manga_folder WHERE library_dir = ? AND folder_path = ?`, libraryDir, folderPath).Scan(&enabled)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get folder manga mode for %q %q: %w", libraryDir, folderPath, err)
	}
	return enabled, nil
}

// MangaFolders returns libraryDir's folder paths whose manga default is on.
func (s *Store) MangaFolders(libraryDir string) (map[string]bool, error) {
	rows, err := s.sql.Query(`SELECT folder_path FROM manga_folder WHERE library_dir = ? AND enabled = 1`, libraryDir)
	if err != nil {
		return nil, fmt.Errorf("list manga folders for %q: %w", libraryDir, err)
	}
	defer rows.Close()
	folders := map[string]bool{}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, fmt.Errorf("list manga folders for %q: %w", libraryDir, err)
		}
		folders[path] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list manga folders for %q: %w", libraryDir, err)
	}
	return folders, nil
}

// SetComicMangaMode upserts hash's per-comic override.
func (s *Store) SetComicMangaMode(hash string, enabled bool) error {
	_, err := s.sql.Exec(`
		INSERT INTO manga_comic (hash, enabled) VALUES (?, ?)
		ON CONFLICT(hash) DO UPDATE SET enabled = excluded.enabled`, hash, enabled)
	if err != nil {
		return fmt.Errorf("set comic manga mode for %q: %w", hash, err)
	}
	return nil
}

// SetFolderMangaMode upserts the folder default and drops per-comic
// overrides for hashes (the folder's comics), in one transaction.
func (s *Store) SetFolderMangaMode(libraryDir, folderPath string, enabled bool, hashes []string) error {
	tx, err := s.sql.Begin()
	if err != nil {
		return fmt.Errorf("set folder manga mode: begin: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
		INSERT INTO manga_folder (library_dir, folder_path, enabled) VALUES (?, ?, ?)
		ON CONFLICT(library_dir, folder_path) DO UPDATE SET enabled = excluded.enabled`,
		libraryDir, folderPath, enabled); err != nil {
		return fmt.Errorf("set folder manga mode for %q %q: %w", libraryDir, folderPath, err)
	}
	for _, h := range hashes {
		if _, err := tx.Exec(`DELETE FROM manga_comic WHERE hash = ?`, h); err != nil {
			return fmt.Errorf("clear comic manga mode for %q: %w", h, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("set folder manga mode: commit: %w", err)
	}
	return nil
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
			`SELECT hash, current_page, read, last_opened, pending FROM progress WHERE hash IN (%s)`,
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
				if err := rows.Scan(&rec.Hash, &rec.CurrentPage, &rec.Read, &lastOpened, &rec.Pending); err != nil {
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

// SetCurrentPage records the page the user is currently on, and marks the
// row pending (not yet pushed to library.ydb).
func (s *Store) SetCurrentPage(hash string, page int) error {
	_, err := s.sql.Exec(`
		INSERT INTO progress (hash, current_page, read, last_opened, pending)
		VALUES (?, ?, 0, ?, 1)
		ON CONFLICT(hash) DO UPDATE SET current_page = excluded.current_page, last_opened = excluded.last_opened, pending = 1`,
		hash, page, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("set current page for %q: %w", hash, err)
	}
	return nil
}

// SetRead marks a comic read or unread, overriding any automatic state,
// and marks the row pending (not yet pushed to library.ydb).
func (s *Store) SetRead(hash string, read bool) error {
	_, err := s.sql.Exec(`
		INSERT INTO progress (hash, current_page, read, last_opened, pending)
		VALUES (?, 0, ?, ?, 1)
		ON CONFLICT(hash) DO UPDATE SET read = excluded.read, last_opened = excluded.last_opened, pending = 1`,
		hash, read, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("set read for %q: %w", hash, err)
	}
	return nil
}

// Delete removes hash's progress row, if any -- back to never-opened.
func (s *Store) Delete(hash string) error {
	if _, err := s.sql.Exec(`DELETE FROM progress WHERE hash = ?`, hash); err != nil {
		return fmt.Errorf("delete progress for %q: %w", hash, err)
	}
	return nil
}

// IsPending reports whether hash has a local change that hasn't yet been
// successfully pushed to library.ydb. A hash with no saved record at all is
// reported as not pending -- there's nothing local to protect, so the
// caller should trust library.ydb's value.
func (s *Store) IsPending(hash string) (bool, error) {
	var pending bool
	err := s.sql.QueryRow(`SELECT pending FROM progress WHERE hash = ?`, hash).Scan(&pending)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check pending for %q: %w", hash, err)
	}
	return pending, nil
}

// ClearPending clears the pending flag for every hash in hashes that has
// a local row, in batches of at most maxHashesPerQuery placeholders
// (mirrors GetMany's own chunking). Hashes with no local row are simply
// unaffected, not an error. Used after a bulk write elsewhere (e.g. a
// "mark folder read" pass against library.ydb, which bypasses the
// per-comic adopt-then-checkpoint dance entirely for speed) makes these
// hashes' local rows, if any, stale: AdoptIfNotPending only re-syncs
// from a fresh value when a hash isn't pending, so a leftover pending
// row from an earlier interrupted session could otherwise silently
// override the bulk write the next time that comic is opened.
func (s *Store) ClearPending(hashes []string) error {
	for start := 0; start < len(hashes); start += maxHashesPerQuery {
		end := start + maxHashesPerQuery
		if end > len(hashes) {
			end = len(hashes)
		}
		batch := hashes[start:end]

		placeholders := strings.Repeat("?,", len(batch))
		placeholders = placeholders[:len(placeholders)-1]

		args := make([]any, len(batch))
		for i, h := range batch {
			args[i] = h
		}

		query := fmt.Sprintf(`UPDATE progress SET pending = 0 WHERE hash IN (%s)`, placeholders)
		if _, err := s.sql.Exec(query, args...); err != nil {
			return fmt.Errorf("clear pending for %d hashes: %w", len(batch), err)
		}
	}
	return nil
}

// SetSynced unconditionally writes currentPage/read for hash and clears
// pending. Used both when comic.Session.Open adopts library.ydb's fresh
// value (already in sync by definition) and after a checkpoint push to
// library.ydb succeeds (writing back the same value just pushed, so the
// local row and library.ydb agree).
func (s *Store) SetSynced(hash string, currentPage int, read bool) error {
	_, err := s.sql.Exec(`
		INSERT INTO progress (hash, current_page, read, last_opened, pending)
		VALUES (?, ?, ?, ?, 0)
		ON CONFLICT(hash) DO UPDATE SET current_page = excluded.current_page, read = excluded.read, last_opened = excluded.last_opened, pending = 0`,
		hash, currentPage, read, time.Now().Unix())
	if err != nil {
		return fmt.Errorf("set synced for %q: %w", hash, err)
	}
	return nil
}
