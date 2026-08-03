# Progress Sync Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.
>
> **Do NOT create a git worktree for this work.** Work directly in the current checkout on `master`.

**Goal:** Make `library.ydb`'s `comic_info` progress columns (`currentPage`/`read`/`hasBeenOpened`/`lastTimeOpened`) stay in sync with this app's own Progress Store, so YACReaderLibrary's own app and its mobile/server sync keep seeing accurate reading progress, per `docs/superpowers/specs/2026-08-03-progress-sync-design.md`.

**Architecture:** A `pending` flag added to `engine/progress`'s local store tracks whether a comic's local state has been pushed to `library.ydb` yet. `engine/yacreader` gains a write-capable `Writer` type (separate from the existing read-only `DB`) with a single targeted `WriteProgress` method. `engine/comic.Session` gains a `writer` field and an exported `Checkpoint` helper that pushes local progress through it at defined checkpoints (comic close, manual read/unread toggle, auto-mark-read on the last page) — `writer` may be `nil` for callers with no `library.ydb` to sync with. `Session.Open`'s old "seed once, then trust local forever" logic is replaced with "trust `library.ydb`'s fresh value unless a local change is still pending."

**Tech Stack:** Go, `database/sql`, `modernc.org/sqlite` (pure Go, no cgo) — matches the rest of the Engine.

---

## Before You Start

Read `docs/superpowers/specs/2026-08-03-progress-sync-design.md` in full — this plan implements it exactly, and several steps below reference specific sections of it by name. Also skim `CLAUDE.md`'s "Concurrency gotchas" section; this work touches `*sql.DB` handles in two packages, and that section documents bugs already found and fixed once in this exact area (busy_timeout pooling, extended result codes) — don't re-introduce them.

Every task below ends with the relevant package-scoped `go test` passing before moving on (each task's steps say exactly which). **Whole-repo `go build ./...` is only expected to succeed again starting at Task 6** — `Open`'s signature changes in Task 4, and `cmd/enginecli`'s call site (the only other caller) isn't updated to match until Task 6, so a repo-wide build genuinely fails in between. Don't treat that as something to fix out of order; it's expected. Task-scoped `go vet ./engine/...` and `gofmt -l .` are safe to run after any task, since neither cares whether unrelated packages currently build.

---

### Task 1: `engine/progress` — pending flag, `IsPending`, `SetSynced`

**Files:**
- Modify: `engine/progress/store.go`
- Test: `engine/progress/store_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `engine/progress/store_test.go`:

```go
func TestSetCurrentPage_MarksPending(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetSynced("hash-pending", 0, false); err != nil {
		t.Fatalf("SetSynced() error = %v", err)
	}
	pending, err := s.IsPending("hash-pending")
	if err != nil || pending {
		t.Fatalf("IsPending() after SetSynced = %v, %v; want false, nil", pending, err)
	}

	if err := s.SetCurrentPage("hash-pending", 5); err != nil {
		t.Fatalf("SetCurrentPage() error = %v", err)
	}
	pending, err = s.IsPending("hash-pending")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if !pending {
		t.Error("IsPending() = false after SetCurrentPage(), want true")
	}
}

func TestSetRead_MarksPending(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetSynced("hash-pending-2", 0, false); err != nil {
		t.Fatalf("SetSynced() error = %v", err)
	}
	if err := s.SetRead("hash-pending-2", true); err != nil {
		t.Fatalf("SetRead() error = %v", err)
	}
	pending, err := s.IsPending("hash-pending-2")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if !pending {
		t.Error("IsPending() = false after SetRead(), want true")
	}
}

func TestSetSynced_ClearsPending(t *testing.T) {
	s := newTestStore(t)
	if err := s.SetCurrentPage("hash-sync", 3); err != nil {
		t.Fatalf("SetCurrentPage() error = %v", err)
	}
	pending, err := s.IsPending("hash-sync")
	if err != nil || !pending {
		t.Fatalf("IsPending() after SetCurrentPage = %v, %v; want true, nil", pending, err)
	}

	if err := s.SetSynced("hash-sync", 3, false); err != nil {
		t.Fatalf("SetSynced() error = %v", err)
	}
	pending, err = s.IsPending("hash-sync")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if pending {
		t.Error("IsPending() = true after SetSynced(), want false")
	}
	rec, ok, err := s.Get("hash-sync")
	if err != nil || !ok {
		t.Fatalf("Get() = %+v, %v, %v", rec, ok, err)
	}
	if rec.CurrentPage != 3 || rec.Read {
		t.Errorf("Get() = %+v, want CurrentPage=3, Read=false", rec)
	}
}

func TestIsPending_NoRecord(t *testing.T) {
	s := newTestStore(t)
	pending, err := s.IsPending("never-written-pending")
	if err != nil {
		t.Fatalf("IsPending() error = %v, want nil", err)
	}
	if pending {
		t.Error("IsPending() = true for a hash with no record, want false")
	}
}

func TestMigrateAddPendingColumn_Idempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress.db")
	s1, err := Open(path)
	if err != nil {
		t.Fatalf("first Open() error = %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	s2, err := Open(path)
	if err != nil {
		t.Fatalf("second Open() error = %v, want nil (migration must be idempotent)", err)
	}
	defer s2.Close()
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./engine/progress/... -run 'TestSetCurrentPage_MarksPending|TestSetRead_MarksPending|TestSetSynced_ClearsPending|TestIsPending_NoRecord|TestMigrateAddPendingColumn_Idempotent' -v`

Expected: compile error (`IsPending`/`SetSynced` undefined) — that's the correct "fails" signal here since the methods don't exist yet.

- [ ] **Step 3: Add the schema migration**

In `engine/progress/store.go`, add this function after `schemaSQL`'s declaration:

```go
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
```

In `Open`, call it right after the existing `schemaSQL` exec:

```go
	if _, err := sqlDB.Exec(schemaSQL); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("create schema: %w", err)
	}
	if err := migrateAddPendingColumn(sqlDB); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("migrate progress store: %w", err)
	}
	return &Store{sql: sqlDB}, nil
```

- [ ] **Step 4: Update `SetCurrentPage` and `SetRead` to set `pending = 1`**

Replace `SetCurrentPage`:

```go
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
```

Replace `SetRead`:

```go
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
```

- [ ] **Step 5: Add `IsPending` and `SetSynced`**

Add after `SetRead`:

```go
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
```

- [ ] **Step 6: Run tests to verify they pass**

Run: `go test ./engine/progress/... -v`
Expected: PASS for all tests, including the pre-existing ones (they don't touch `pending` and must be unaffected).

- [ ] **Step 7: Commit**

```bash
git add engine/progress/store.go engine/progress/store_test.go
git commit -m "Add pending flag to progress store for library.ydb sync tracking"
```

---

### Task 2: `engine/yacreader` — add `lastTimeOpened` to the test schema fixture

**Files:**
- Modify: `engine/yacreader/schema.go`

Confirmed against the real `library.ydb` (`F:\Comics\Image\.yacreaderlibrary\library.ydb`): `lastTimeOpened` is `INTEGER`, storing a Unix timestamp in seconds (a sample row showed `1785724716`, which decodes to a recent date) — the same convention `progress.Store`'s own `last_opened` already uses. No further verification needed before implementing.

- [ ] **Step 1: Add the column to the trimmed fixture**

In `engine/yacreader/schema.go`, update `comic_info`:

```go
const schemaSQL = `
CREATE TABLE comic_info (
	id INTEGER PRIMARY KEY,
	title TEXT,
	numPages INTEGER,
	hash TEXT UNIQUE NOT NULL,
	currentPage INTEGER DEFAULT 1,
	read BOOLEAN DEFAULT 0,
	hasBeenOpened BOOLEAN DEFAULT 0,
	lastTimeOpened INTEGER DEFAULT 0
);
CREATE TABLE folder (
	id INTEGER PRIMARY KEY,
	parentId INTEGER NOT NULL,
	name TEXT NOT NULL,
	path TEXT NOT NULL,
	FOREIGN KEY(parentId) REFERENCES folder(id)
);
CREATE TABLE comic (
	id INTEGER PRIMARY KEY,
	parentId INTEGER NOT NULL,
	comicInfoId INTEGER NOT NULL,
	fileName TEXT NOT NULL,
	path TEXT,
	FOREIGN KEY(parentId) REFERENCES folder(id),
	FOREIGN KEY(comicInfoId) REFERENCES comic_info(id)
);
`
```

- [ ] **Step 2: Run the existing yacreader test suite to confirm nothing broke**

Run: `go test ./engine/yacreader/... -v`
Expected: PASS (adding a column with a default doesn't change any existing query's behavior — nothing currently selects `lastTimeOpened`).

- [ ] **Step 3: Commit**

```bash
git add engine/yacreader/schema.go
git commit -m "Add lastTimeOpened to yacreader test schema fixture"
```

---

### Task 3: `engine/yacreader` — writable connection (`Writer`, `OpenWriter`, `WriteProgress`)

**Files:**
- Modify: `engine/yacreader/db.go`
- Test: `engine/yacreader/db_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `engine/yacreader/db_test.go` (needs `"errors"`, already imported):

```go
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
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./engine/yacreader/... -run 'TestOpenWriter_CanWrite|TestWriteProgress' -v`
Expected: compile error (`OpenWriter`/`Writer`/`ErrComicNotFound` undefined).

- [ ] **Step 3: Implement `Writer`/`OpenWriter`/`WriteProgress`**

In `engine/yacreader/db.go`, add `"time"` to the import block, then add after `ErrLibraryBusy`'s declaration:

```go
// ErrComicNotFound indicates a write-back targeted a hash with no matching
// comic_info row -- e.g. the comic was removed from library.ydb (by a
// rescan after the file was deleted) since this app last saw it.
var ErrComicNotFound = errors.New("comic not found in library.ydb")
```

Add at the end of the file (after `wrapQueryErr`):

```go
// Writer provides write access to library.ydb's progress-related
// comic_info columns (currentPage, read, hasBeenOpened, lastTimeOpened)
// only -- it never touches any other column or table. Scanning, indexing,
// and cover generation remain YACReaderLibrary's job. A distinct type from
// DB (which is opened read-only via mode=ro at the driver level and is
// physically incapable of writing), not a mode flag on it, so read and
// write access stay visibly separate at the type level.
type Writer struct {
	sql *sql.DB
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
	return &Writer{sql: sqlDB}, nil
}

func (w *Writer) Close() error { return w.sql.Close() }

// WriteProgress pushes currentPage/read back to hash's comic_info row,
// converting currentPage from this Engine's 0-based convention to
// YACReaderLibrary's 1-based on-disk convention (the inverse of
// yacToZeroBasedPage), and also sets hasBeenOpened=1 and lastTimeOpened=now.
// Only these four columns are ever touched. Returns ErrComicNotFound
// (errors.Is-checkable) if no row matches hash, distinct from lock
// contention (errors.Is(err, ErrLibraryBusy), via the same detection the
// read path already uses).
func (w *Writer) WriteProgress(hash string, currentPage int, read bool) error {
	yacCurrentPage := currentPage + 1
	result, err := w.sql.Exec(`
		UPDATE comic_info
		SET currentPage = ?, read = ?, hasBeenOpened = 1, lastTimeOpened = ?
		WHERE hash = ?`,
		yacCurrentPage, read, time.Now().Unix(), hash)
	if err != nil {
		return wrapQueryErr(fmt.Sprintf("write progress for hash %q", hash), err)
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
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./engine/yacreader/... -v`
Expected: PASS for all tests, including pre-existing ones.

- [ ] **Step 5: Commit**

```bash
git add engine/yacreader/db.go engine/yacreader/db_test.go
git commit -m "Add writable connection to engine/yacreader for progress write-back"
```

---

### Task 4: `engine/comic` — `Session.writer` field, sync-aware `Open`

**Files:**
- Modify: `engine/comic/session.go`
- Modify: `engine/comic/session_test.go` (update existing call sites to compile)

- [ ] **Step 1: Update the 7 existing `Open(...)` calls in `session_test.go`**

`Open`'s signature is about to gain a 6th parameter. Add `, nil` to each of these 7 call sites (all currently 5 arguments, ending in `store`):

- Line ~25 (`TestSession_NavigationAndAutoRead`): `Open("../archive/testdata/sample.cbz", "testhash", 0, false, store, nil)`
- Line ~75 (`TestSession_ImportsYACReaderProgressOnFirstOpen`): `Open("../archive/testdata/sample.cbz", "imported-hash", 2, true, store, nil)`
- Line ~95 (`TestSession_PrevPage`): `Open("../archive/testdata/sample.cbz", "prevpage-hash", 0, false, store, nil)`
- Line ~124 (`TestSession_SetCurrentPage_OutOfRange`): `Open("../archive/testdata/sample.cbz", "outofrange-hash", 0, false, store, nil)`
- Line ~172 (`TestOpen_ZeroRecognizedPages`): `Open(zipPath, "no-pages-hash", 0, false, store, nil)`
- Line ~195 (`TestOpen_FailedArchiveOpen_NoOrphanedProgressRow`): `Open("../archive/testdata/corrupt.cbz", "corrupt-hash", 0, false, store, nil)`
- Line ~212 (`TestSession_MarkRead_Direct`): `Open("../archive/testdata/sample.cbz", "markread-hash", 0, false, store, nil)`

Also update two comments that reference the mechanism being replaced, so they stay accurate:
- In `TestSession_ImportsYACReaderProgressOnFirstOpen`'s doc comment: change "if Open() stopped calling ImportIfMissing, this would fail" to "if Open() stopped adopting library.ydb's fresh value when nothing is pending, this would fail".
- In `TestOpen_ZeroRecognizedPages`'s inline comment: change "ImportIfMissing must not run before the zero-pages check" to "the pending check/adopt logic must not run before the zero-pages check".

- [ ] **Step 2: Write the new failing tests**

Add to `session_test.go`:

```go
func TestSession_Open_NotPending_AdoptsFreshYACReaderValue(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "adopt-hash", 3, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if s.CurrentPage() != 3 {
		t.Fatalf("CurrentPage() = %d, want 3 (adopted from fresh yac value)", s.CurrentPage())
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	// Local row is now synced (pending=false, set by SetSynced during the
	// first Open). A second Open with a *different* fresh yac value should
	// adopt it, simulating YACReaderLibrary having advanced the page since.
	s2, err := Open("../archive/testdata/sample.cbz", "adopt-hash", 4, false, store, nil)
	if err != nil {
		t.Fatalf("second Open() error = %v", err)
	}
	defer s2.Close()
	if s2.CurrentPage() != 4 {
		t.Errorf("CurrentPage() = %d, want 4 (should adopt the newer library.ydb value, not the stale local one)", s2.CurrentPage())
	}
}

func TestSession_Open_Pending_KeepsLocalValue(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "pending-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()
	if _, err := s.NextPage(); err != nil {
		t.Fatalf("NextPage() error = %v", err)
	}
	if s.CurrentPage() != 1 {
		t.Fatalf("CurrentPage() = %d, want 1", s.CurrentPage())
	}
	// Local row is now pending=true (page 1, unsynced -- nil writer means
	// nothing will ever push it). A second Open with an older-looking fresh
	// yac value must NOT override it.
	s2, err := Open("../archive/testdata/sample.cbz", "pending-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("second Open() error = %v", err)
	}
	defer s2.Close()
	if s2.CurrentPage() != 1 {
		t.Errorf("CurrentPage() = %d, want 1 (pending local value must win over a fresh-but-older yac value)", s2.CurrentPage())
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `go test ./engine/comic/... -v`
Expected: compile error (`Open` called with 5 args where 6 are required, once the signature changes below — but before Step 4, it's currently the reverse: the test file now expects 6 args but `Open` only takes 5. Either way, expect a compile error until Step 4 lands).

- [ ] **Step 4: Add the `writer` field and update `Open`**

In `engine/comic/session.go`, add `"longbox-reader/engine/yacreader"` to the imports.

Update the `Session` struct:

```go
type Session struct {
	hash     string
	arc      archive.Archive
	progress *progress.Store
	writer   *yacreader.Writer
	cache    *cache.LRU
	prefetch *cache.Prefetcher
	current  int
}
```

Replace `Open`'s signature and body:

```go
// Open opens the comic archive at path (identified by hash, the same
// content hash YACReaderLibrary computes). writer, if non-nil, is used to
// push progress back to library.ydb at checkpoints (see Checkpoint) -- pass
// nil if this session has no library.ydb to sync with.
//
// yacCurrentPage/yacRead are the comic's current values as of this call
// (from yacreader.Comic, already 0-based). If this app has no pending local
// change for hash, these fresh values are adopted as the starting point --
// this is what lets a comic read further in YACReaderLibrary since this app
// last touched it show up correctly here. If a local change hasn't yet been
// pushed to library.ydb, the local value wins instead, so in-app progress
// is never silently overwritten by a value that hasn't caught up yet.
// yacCurrentPage must already be 0-based -- callers get this from
// yacreader.Comic.CurrentPage, which has already converted it from
// YACReaderLibrary's 1-based on-disk column; do not pass the raw
// library.ydb value directly.
func Open(path, hash string, yacCurrentPage int, yacRead bool, store *progress.Store, writer *yacreader.Writer) (*Session, error) {
	arc, err := openArchive(path)
	if err != nil {
		return nil, err
	}
	if len(arc.Pages()) == 0 {
		arc.Close()
		return nil, fmt.Errorf("no readable pages in archive: %s", path)
	}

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

	current := 0
	rec, ok, err := store.Get(hash)
	if err != nil {
		arc.Close()
		return nil, fmt.Errorf("get progress for %q: %w", hash, err)
	}
	if ok {
		current = rec.CurrentPage
	}
	if current < 0 || current >= len(arc.Pages()) {
		current = 0
	}

	c := cache.NewLRU(lookahead + lookbehind + 1)
	pf := cache.NewPrefetcher(pageDecoder{arc}, c, 2)

	s := &Session{hash: hash, arc: arc, progress: store, writer: writer, cache: c, prefetch: pf, current: current}
	s.prefetchForward(current)
	return s, nil
}
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `go test ./engine/comic/... -v`
Expected: PASS for all tests, including the pre-existing ones now passing `nil` for `writer`.

- [ ] **Step 6: Commit**

```bash
git add engine/comic/session.go engine/comic/session_test.go
git commit -m "Make Session.Open sync-aware: adopt library.ydb's value unless a local change is pending"
```

---

### Task 5: `engine/comic` — exported `Checkpoint`, wire into `Close`/`MarkRead`/`MarkUnread`/auto-mark-read

**Files:**
- Modify: `engine/comic/session.go`
- Modify: `engine/comic/session_test.go`

- [ ] **Step 1: Write the failing tests**

Add to `session_test.go` (needs `"database/sql"` and `_ "modernc.org/sqlite"` and `"longbox-reader/engine/yacreader"` added to imports):

```go
// newTestWriter creates a temp library.ydb-shaped file with a single
// comic_info row for hash, and returns a *yacreader.Writer opened against
// it, plus the file's path (for tests that need to verify the written
// values directly).
func newTestWriter(t *testing.T, hash string, currentPage int, read bool) (*yacreader.Writer, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "library.ydb")
	setupDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open() (setup) error = %v", err)
	}
	if _, err := setupDB.Exec(`
		CREATE TABLE comic_info (
			id INTEGER PRIMARY KEY,
			title TEXT,
			numPages INTEGER,
			hash TEXT UNIQUE NOT NULL,
			currentPage INTEGER DEFAULT 1,
			read BOOLEAN DEFAULT 0,
			hasBeenOpened BOOLEAN DEFAULT 0,
			lastTimeOpened INTEGER DEFAULT 0
		);
	`); err != nil {
		setupDB.Close()
		t.Fatalf("create schema: %v", err)
	}
	if _, err := setupDB.Exec(`INSERT INTO comic_info (hash, currentPage, read) VALUES (?, ?, ?)`, hash, currentPage, read); err != nil {
		setupDB.Close()
		t.Fatalf("seed comic_info: %v", err)
	}
	if err := setupDB.Close(); err != nil {
		t.Fatalf("close setup db: %v", err)
	}

	w, err := yacreader.OpenWriter(path)
	if err != nil {
		t.Fatalf("yacreader.OpenWriter() error = %v", err)
	}
	t.Cleanup(func() { w.Close() })
	return w, path
}

func TestSession_Close_ChecksPointsToWriter(t *testing.T) {
	store := newTestStore(t)
	writer, libPath := newTestWriter(t, "checkpoint-hash", 1, false)

	s, err := Open("../archive/testdata/sample.cbz", "checkpoint-hash", 0, false, store, writer)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if _, err := s.NextPage(); err != nil { // now at page 1 locally
		t.Fatalf("NextPage() error = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	pending, err := store.IsPending("checkpoint-hash")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if pending {
		t.Error("IsPending() = true after Close(), want false (checkpoint should have synced it)")
	}

	verifyDB, err := sql.Open("sqlite", libPath)
	if err != nil {
		t.Fatalf("sql.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	var currentPage int
	var hasBeenOpened bool
	if err := verifyDB.QueryRow(`SELECT currentPage, hasBeenOpened FROM comic_info WHERE hash = ?`, "checkpoint-hash").
		Scan(&currentPage, &hasBeenOpened); err != nil {
		t.Fatalf("query comic_info: %v", err)
	}
	if currentPage != 2 { // 0-based page 1 -> 1-based 2
		t.Errorf("comic_info.currentPage = %d, want 2 (1-based page 1)", currentPage)
	}
	if !hasBeenOpened {
		t.Error("comic_info.hasBeenOpened = false, want true after checkpoint")
	}
}

func TestSession_Close_NilWriter_NoCheckpoint(t *testing.T) {
	store := newTestStore(t)
	s, err := Open("../archive/testdata/sample.cbz", "nilwriter-hash", 0, false, store, nil)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if _, err := s.NextPage(); err != nil {
		t.Fatalf("NextPage() error = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	pending, err := store.IsPending("nilwriter-hash")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if !pending {
		t.Error("IsPending() = false after Close() with nil writer, want true (nothing to push, still locally pending)")
	}
}

func TestSession_MarkRead_ChecksPointsToWriter_PropagatesFailure(t *testing.T) {
	store := newTestStore(t)
	// A writer backed by a library.ydb with NO row for the hash this
	// session will use, so the checkpoint push fails with ErrComicNotFound.
	writer, _ := newTestWriter(t, "other-hash", 0, false)

	s, err := Open("../archive/testdata/sample.cbz", "markread-checkpoint-hash", 0, false, store, writer)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	err = s.MarkRead()
	if err == nil {
		t.Fatal("MarkRead() error = nil, want non-nil (checkpoint push should fail: no matching comic_info row)")
	}

	rec, ok, getErr := store.Get("markread-checkpoint-hash")
	if getErr != nil || !ok {
		t.Fatalf("store.Get() = %+v, %v, %v", rec, ok, getErr)
	}
	if !rec.Read {
		t.Error("local Read state should still be true even though the checkpoint push failed")
	}
}

func TestCheckpoint_DirectCall_NoOpenSession(t *testing.T) {
	store := newTestStore(t)
	writer, libPath := newTestWriter(t, "direct-hash", 0, false)

	if err := store.SetRead("direct-hash", true); err != nil {
		t.Fatalf("store.SetRead() error = %v", err)
	}

	if err := Checkpoint(store, writer, "direct-hash"); err != nil {
		t.Fatalf("Checkpoint() error = %v", err)
	}

	pending, err := store.IsPending("direct-hash")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if pending {
		t.Error("IsPending() = true after Checkpoint(), want false")
	}

	verifyDB, err := sql.Open("sqlite", libPath)
	if err != nil {
		t.Fatalf("sql.Open() (verify) error = %v", err)
	}
	defer verifyDB.Close()
	var read bool
	if err := verifyDB.QueryRow(`SELECT read FROM comic_info WHERE hash = ?`, "direct-hash").Scan(&read); err != nil {
		t.Fatalf("query comic_info: %v", err)
	}
	if !read {
		t.Error("comic_info.read = false, want true")
	}
}

func TestCheckpoint_NilWriter_ReturnsNil(t *testing.T) {
	store := newTestStore(t)
	if err := store.SetRead("nilcheckpoint-hash", true); err != nil {
		t.Fatalf("store.SetRead() error = %v", err)
	}
	if err := Checkpoint(store, nil, "nilcheckpoint-hash"); err != nil {
		t.Fatalf("Checkpoint() with nil writer error = %v, want nil", err)
	}
	pending, err := store.IsPending("nilcheckpoint-hash")
	if err != nil {
		t.Fatalf("IsPending() error = %v", err)
	}
	if !pending {
		t.Error("IsPending() = false after Checkpoint() with nil writer, want true (no push happened)")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./engine/comic/... -v`
Expected: compile error (`Checkpoint` undefined).

- [ ] **Step 3: Implement `Checkpoint` and wire it in**

In `engine/comic/session.go`, add `"errors"` and `"time"` to the imports.

Add near the top of the file, after the existing `const` block:

```go
const (
	checkpointRetries    = 2
	checkpointRetryDelay = 250 * time.Millisecond
)
```

Add after `Open` (or anywhere at package scope):

```go
// Checkpoint pushes hash's current local progress to library.ydb via
// writer, and on success marks it synced. writer may be nil, meaning this
// session has no library.ydb to sync with (e.g. Open's caller passed no
// library path, or an archive-only enginecli invocation) -- Checkpoint is
// then a silent no-op, not an error. Exported so a caller that already
// wrote local progress without an open Session (e.g. a UI's grid
// context-menu read/unread toggle, which writes via progress.Store.SetRead
// directly to avoid opening the archive) can push the same way Close/
// MarkRead/MarkUnread do internally. Retries a bounded number of times on
// lock contention (errors.Is(err, yacreader.ErrLibraryBusy)) -- any other
// failure (e.g. ErrComicNotFound) is not retried.
func Checkpoint(store *progress.Store, writer *yacreader.Writer, hash string) error {
	if writer == nil {
		return nil
	}
	rec, ok, err := store.Get(hash)
	if err != nil {
		return fmt.Errorf("checkpoint %q: get local progress: %w", hash, err)
	}
	if !ok {
		return nil
	}

	var writeErr error
	for attempt := 0; attempt <= checkpointRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(checkpointRetryDelay)
		}
		writeErr = writer.WriteProgress(hash, rec.CurrentPage, rec.Read)
		if writeErr == nil || !errors.Is(writeErr, yacreader.ErrLibraryBusy) {
			break
		}
	}
	if writeErr != nil {
		return fmt.Errorf("checkpoint %q: write progress: %w", hash, writeErr)
	}

	if err := store.SetSynced(hash, rec.CurrentPage, rec.Read); err != nil {
		return fmt.Errorf("checkpoint %q: mark synced: %w", hash, err)
	}
	return nil
}
```

Replace `Close`:

```go
// Close closes the underlying archive and attempts a checkpoint push of
// this comic's progress to library.ydb (a no-op if writer is nil). A
// failed checkpoint is never returned as Close's error -- Close's error
// reflects only the archive close -- it just leaves the row pending, to be
// retried at this comic's next checkpoint. Known limitation, accepted for
// v1 (like the RAR solid-compression note above): in-flight prefetch
// goroutines from Prefetcher.Ahead aren't cancelled or waited on here, so a
// decode already in progress may still touch the archive briefly after
// Close returns. Low real risk (Go's I/O surfaces this as an error rather
// than corrupting anything, and prefetch errors are silently dropped), so
// this is left as-is unless real usage shows otherwise.
func (s *Session) Close() error {
	err := s.arc.Close()
	_ = Checkpoint(s.progress, s.writer, s.hash)
	return err
}
```

Replace `MarkRead`/`MarkUnread`:

```go
// MarkRead/MarkUnread let the user override read status regardless of
// current page position, then attempt a checkpoint push to library.ydb
// (unlike Close, a failed checkpoint here IS returned as an error -- but
// the local state change is never rolled back).
func (s *Session) MarkRead() error {
	if err := s.progress.SetRead(s.hash, true); err != nil {
		return err
	}
	return Checkpoint(s.progress, s.writer, s.hash)
}

func (s *Session) MarkUnread() error {
	if err := s.progress.SetRead(s.hash, false); err != nil {
		return err
	}
	return Checkpoint(s.progress, s.writer, s.hash)
}
```

Update `SetCurrentPage`'s auto-mark-read branch:

```go
func (s *Session) SetCurrentPage(i int) ([]byte, error) {
	if i < 0 || i >= s.PageCount() {
		return nil, fmt.Errorf("page index %d out of range (0-%d)", i, s.PageCount()-1)
	}
	data, err := s.pageImage(i)
	if err != nil {
		return nil, err
	}
	if err := s.progress.SetCurrentPage(s.hash, i); err != nil {
		return nil, fmt.Errorf("persist current page %d: %w", i, err)
	}
	s.current = i
	if i == s.PageCount()-1 {
		if err := s.progress.SetRead(s.hash, true); err != nil {
			s.prefetchForward(i)
			return data, fmt.Errorf("mark comic read: %w", err)
		}
		if err := Checkpoint(s.progress, s.writer, s.hash); err != nil {
			s.prefetchForward(i)
			return data, fmt.Errorf("checkpoint after auto mark read: %w", err)
		}
	}
	s.prefetchForward(i)
	return data, nil
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./engine/comic/... -v`
Expected: PASS for all tests.

- [ ] **Step 5: Run the full test suite with the race detector**

Per `CLAUDE.md`'s race-detector instructions:

```bash
export PATH="/c/ProgramData/mingw64/mingw64/bin:$PATH"
export CGO_ENABLED=1
go test ./... -race -count=1
```

Expected: PASS, no data races reported. Then unset `CGO_ENABLED` and remove the `PATH` addition (the shipping build is `CGO_ENABLED=0`) before continuing.

- [ ] **Step 6: Commit**

```bash
git add engine/comic/session.go engine/comic/session_test.go
git commit -m "Add Checkpoint helper, wire progress write-back into Close/MarkRead/MarkUnread"
```

---

### Task 6: `cmd/enginecli` — pass a real or nil `Writer`

**Files:**
- Modify: `cmd/enginecli/main.go`

- [ ] **Step 1: Update `runPage`'s doc comment**

Replace the comment above `runPage` (currently referencing `ImportIfMissing`):

```go
// runPage has two modes:
//   - a bare archive path: opens it directly, with no YACReader-sourced
//     progress to import and no library.ydb to write back to (hash is a
//     fixed placeholder, writer is nil).
//   - "--library <ydb> <relative-path>": looks the comic up in
//     library.ydb first, so its real hash/currentPage/read get passed to
//     comic.Open and exercised through Session.Open's sync-aware progress
//     adoption, and opens a real *yacreader.Writer so Close's checkpoint
//     push is also exercised end-to-end -- this is the mode that proves
//     both the YACReader -> Progress Store and Progress Store ->
//     library.ydb directions of the sync work.
```

- [ ] **Step 2: Update `runPage`'s body**

Replace the section from `comicPath := comicArg` through the `comic.Open` call:

```go
	comicPath := comicArg
	hash := "enginecli-no-library"
	var yacCurrentPage int
	var yacRead bool
	var writer *yacreader.Writer

	if *library != "" {
		db, err := yacreader.Open(*library)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		defer db.Close()

		c, ok, err := db.FindComicByPath(comicArg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		if !ok {
			fmt.Fprintf(os.Stderr, "no comic found with path %q (use the path 'list' prints after \"->\")\n", comicArg)
			os.Exit(1)
		}
		libraryRoot := filepath.Dir(filepath.Dir(*library)) // parent of the .yacreaderlibrary folder
		comicPath = filepath.Join(libraryRoot, c.Path)
		hash = c.Hash
		yacCurrentPage = c.CurrentPage
		yacRead = c.Read

		w, err := yacreader.OpenWriter(*library)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		defer w.Close()
		writer = w
	}

	sess, err := comic.Open(comicPath, hash, yacCurrentPage, yacRead, store, writer)
```

- [ ] **Step 3: Build and smoke-test**

Run: `go build -o bin/enginecli.exe ./cmd/enginecli`
Expected: builds cleanly.

Run against the sample fixture (no `--library`, so `writer` stays `nil` — proves the bare-path mode still works unchanged):
```bash
./bin/enginecli.exe page engine/archive/testdata/sample.cbz 0 /tmp/out.png
```
Expected: succeeds, same as before this change.

- [ ] **Step 4: Commit**

```bash
git add cmd/enginecli/main.go
git commit -m "Wire enginecli's --library mode through to Session's write-back path"
```

---

### Task 7: Update `CLAUDE.md`

**Files:**
- Modify: `CLAUDE.md`

- [ ] **Step 1: Update the `engine/yacreader` bullet**

Find the sentence: `**`engine/yacreader`** — read-only access to a third-party YACReaderLibrary \`library.ydb\` SQLite file.` Add, right after the existing paragraph about `ErrLibraryBusy`:

```markdown
  A separate `Writer` type (`OpenWriter`) provides write access to exactly
  four `comic_info` columns (`currentPage`, `read`, `hasBeenOpened`,
  `lastTimeOpened`) for pushing this app's progress back to `library.ydb` —
  see `docs/superpowers/specs/2026-08-03-progress-sync-design.md`. `DB`
  itself (from `Open`) remains read-only; `Writer` is a distinct connection,
  not a mode flag.
```

- [ ] **Step 2: Update the `engine/comic` bullet**

Replace "imports YACReader progress on first encounter" with:

```markdown
  `Open` rejects archives with zero recognized pages, adopts `library.ydb`'s
  current progress unless a local change is still pending write-back (see
  the progress-sync design doc), restores the last-read page, and kicks off
  prefetch. `Close`, `MarkRead`/`MarkUnread`, and reaching the last page all
  trigger a checkpoint push of progress back to `library.ydb` via the
  exported `Checkpoint` helper (a no-op if the session has no `library.ydb`
  to sync with).
```

Keep the rest of that bullet (the `SetCurrentPage`/`NextPage`/`PrevPage` sentence and the concurrency-safety sentence) unchanged.

- [ ] **Step 3: Commit**

```bash
git add CLAUDE.md
git commit -m "Update CLAUDE.md for the progress-sync design"
```

---

### Task 8: Final verification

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

- [ ] **Step 3: Manual smoke test against a copy of the real library**

Do **not** run this against the live `F:\Comics\Image\.yacreaderlibrary\library.ydb` directly — copy it first, so a bug can't touch real reading-progress data:

```bash
cp -r "/f/Comics/Image/.yacreaderlibrary" /tmp/yacreaderlibrary-smoketest
```

Then, using `enginecli list` against the copy to find a real library-relative comic path (e.g. `/Saga/Saga 01.cbz`):

```bash
./bin/enginecli.exe list "/tmp/yacreaderlibrary-smoketest/library.ydb" | head -20
./bin/enginecli.exe page --library "/tmp/yacreaderlibrary-smoketest/library.ydb" "<a-path-from-the-list-above>" 5 /tmp/out.png
```

Confirm the printed `imported currentPage=`/`read=` line matches what `list` showed for that comic, then verify the write-back actually landed by re-running `list` and confirming the comic's `currentPage` now shows `6` (page index 5, 1-based) — proving the full round trip (`library.ydb` → `Session.Open` → `Session.SetCurrentPage` → `Session.Close`'s checkpoint → back into `library.ydb`) works end-to-end against real data shaped like the user's actual library.

Clean up the copy afterward: `rm -rf /tmp/yacreaderlibrary-smoketest`.

- [ ] **Step 4: Final commit (if any cleanup was needed)**

If Steps 1–3 required any fixes, commit them now with a clear message. Otherwise, this task is done once Steps 1–3 all pass.
