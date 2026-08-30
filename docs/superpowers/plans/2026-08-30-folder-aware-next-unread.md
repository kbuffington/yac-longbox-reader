# Folder-Aware "Select Next Unread" Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make "Select next unread in folder" resume wherever reading was most recently active across
nested folders (not just a folder's own direct comics), persisted across app restarts.

**Architecture:** A new `folder_resume` table in `engine/progress`'s existing SQLite store records, per
`(library_dir, folder_path)`, the single child (a comic hash, or a subfolder path) most recently associated
with reading activity anywhere under that folder — always overwritten on touch, so the stored row is
always the most-recently-touched one. `enginestate.State` bumps this pointer up a folder's ancestor chain
whenever `CloseComic` runs. `internal/library`'s existing `nextUnreadComicIndex` (comics-only, position-
based) becomes one tier of a new fallback chain that also consults this pointer and per-folder recursive
read-completion (already computed today for progress bars) to decide whether to resume into a subfolder.

**Tech Stack:** Go, `modernc.org/sqlite`, existing `engine/progress` / `engine/yacreader` / `engine/comic` /
`internal/enginestate` / `internal/library` packages. No new dependencies.

**Spec:** `docs/superpowers/specs/2026-08-30-folder-aware-next-unread-design.md` — read this first for the
full rationale (why paths not IDs, why no timestamp column, the exact fallback-chain reasoning). This plan
implements it task-by-task; refer back to the spec for "why", not just "what".

---

## Task 1: `engine/progress` — `folder_resume` table and Store methods

**Files:**
- Modify: `engine/progress/store.go`
- Test: `engine/progress/store_test.go`

- [ ] **Step 1: Write the failing tests**

Append to `engine/progress/store_test.go`:

```go
func TestFolderResume_RoundTrip(t *testing.T) {
	s := newTestStore(t)

	if _, _, ok, err := s.GetFolderResume("lib1", "/A"); err != nil || ok {
		t.Fatalf("GetFolderResume() on unset row = ok=%v, err=%v, want ok=false, err=nil", ok, err)
	}

	if err := s.SetFolderResume("lib1", "/A", ResumeKindComic, "hash-a2"); err != nil {
		t.Fatalf("SetFolderResume() error = %v", err)
	}
	kind, key, ok, err := s.GetFolderResume("lib1", "/A")
	if err != nil || !ok {
		t.Fatalf("GetFolderResume() = %v, %v, %v, %v", kind, key, ok, err)
	}
	if kind != ResumeKindComic || key != "hash-a2" {
		t.Errorf("GetFolderResume() = (%q, %q), want (comic, hash-a2)", kind, key)
	}
}

func TestFolderResume_OverwritesOnSecondCall(t *testing.T) {
	s := newTestStore(t)

	if err := s.SetFolderResume("lib1", "/A", ResumeKindComic, "hash-a2"); err != nil {
		t.Fatalf("first SetFolderResume() error = %v", err)
	}
	if err := s.SetFolderResume("lib1", "/A", ResumeKindFolder, "/A/B"); err != nil {
		t.Fatalf("second SetFolderResume() error = %v", err)
	}

	kind, key, ok, err := s.GetFolderResume("lib1", "/A")
	if err != nil || !ok {
		t.Fatalf("GetFolderResume() = %v, %v, %v, %v", kind, key, ok, err)
	}
	if kind != ResumeKindFolder || key != "/A/B" {
		t.Errorf("GetFolderResume() after overwrite = (%q, %q), want (folder, /A/B) -- only the latest touch should be remembered", kind, key)
	}
}

func TestFolderResume_NoCrossLibraryCollision(t *testing.T) {
	s := newTestStore(t)

	if err := s.SetFolderResume("lib1", "/A", ResumeKindComic, "hash-lib1-a2"); err != nil {
		t.Fatalf("SetFolderResume(lib1) error = %v", err)
	}
	if err := s.SetFolderResume("lib2", "/A", ResumeKindComic, "hash-lib2-a2"); err != nil {
		t.Fatalf("SetFolderResume(lib2) error = %v", err)
	}

	_, key1, _, _ := s.GetFolderResume("lib1", "/A")
	_, key2, _, _ := s.GetFolderResume("lib2", "/A")
	if key1 != "hash-lib1-a2" || key2 != "hash-lib2-a2" {
		t.Errorf("cross-library collision: lib1 key=%q, lib2 key=%q -- two different libraries with the same folder path must not share a row", key1, key2)
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `.\test.ps1 ./engine/progress/... -run TestFolderResume -v`
Expected: FAIL — `ResumeKind`, `ResumeKindComic`, `ResumeKindFolder`, `SetFolderResume`, `GetFolderResume`
undefined.

- [ ] **Step 3: Implement**

In `engine/progress/store.go`, add after the `schemaSQL` const block:

```go
const folderResumeSchemaSQL = `
CREATE TABLE IF NOT EXISTS folder_resume (
	library_dir TEXT NOT NULL,
	folder_path TEXT NOT NULL,
	child_kind  TEXT NOT NULL,
	child_key   TEXT NOT NULL,
	PRIMARY KEY (library_dir, folder_path)
);`
```

In `Open`, right after the existing `sqlDB.Exec(schemaSQL)` block (before `migrateAddPendingColumn`):

```go
	if _, err := sqlDB.Exec(folderResumeSchemaSQL); err != nil {
		sqlDB.Close()
		return nil, fmt.Errorf("create folder_resume schema: %w", err)
	}
```

After the `Record` type, add:

```go
// ResumeKind distinguishes what a folder_resume row's child_key
// identifies -- a specific comic (by hash) or a specific subfolder (by
// path). See docs/superpowers/specs/2026-08-30-folder-aware-next-unread-design.md.
type ResumeKind string

const (
	ResumeKindComic  ResumeKind = "comic"
	ResumeKindFolder ResumeKind = "folder"
)

// SetFolderResume overwrites (libraryDir, folderPath)'s resume pointer to
// point at the given child. Always overwrites unconditionally: the
// stored row is, by construction, always the single most-recently-
// touched child, so no timestamp comparison is ever needed at read time.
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
```

- [ ] **Step 4: Run to verify it passes**

Run: `.\test.ps1 ./engine/progress/... -run TestFolderResume -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add engine/progress/store.go engine/progress/store_test.go
git commit -m "add folder_resume table for folder-aware next-unread tracking"
```

---

## Task 2: `engine/yacreader` — `FolderAncestors`

**Files:**
- Modify: `engine/yacreader/query.go`
- Test: `engine/yacreader/query_test.go`

- [ ] **Step 1: Write the failing tests**

Append to `engine/yacreader/query_test.go` (reuses `newTestDB`'s existing fixture: folder 1 = root
`parentId=1`/path `/`, folder 2 = Saga `parentId=1`/path `/Saga`; adds folder 4 = Deluxe nested under Saga,
same id/path this file's `TestComicsInFolderSubtree_IncludesNestedDescendants` already uses):

```go
func TestFolderAncestors_LeafReturnsWholeChainToRoot(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	if _, err := db.sql.Exec(`INSERT INTO folder (id, parentId, name, path) VALUES (4, 2, 'Deluxe', '/Saga/Deluxe')`); err != nil {
		t.Fatalf("seed nested folder: %v", err)
	}

	ancestors, err := db.FolderAncestors(4)
	if err != nil {
		t.Fatalf("FolderAncestors() error = %v", err)
	}
	if len(ancestors) != 3 {
		t.Fatalf("len(ancestors) = %d, want 3 (Deluxe, Saga, root)", len(ancestors))
	}
	if ancestors[0].ID != 4 || ancestors[0].Path != "/Saga/Deluxe" {
		t.Errorf("ancestors[0] = %+v, want Deluxe itself first", ancestors[0])
	}
	if ancestors[1].ID != 2 || ancestors[1].Path != "/Saga" {
		t.Errorf("ancestors[1] = %+v, want Saga", ancestors[1])
	}
	if ancestors[2].ID != 1 || ancestors[2].Path != "/" {
		t.Errorf("ancestors[2] = %+v, want root", ancestors[2])
	}
}

func TestFolderAncestors_OneLevel(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	ancestors, err := db.FolderAncestors(2) // Saga, direct child of root
	if err != nil {
		t.Fatalf("FolderAncestors() error = %v", err)
	}
	if len(ancestors) != 2 {
		t.Fatalf("len(ancestors) = %d, want 2 (Saga, root)", len(ancestors))
	}
	if ancestors[0].ID != 2 || ancestors[1].ID != 1 {
		t.Errorf("ancestors = %+v, want [Saga, root]", ancestors)
	}
}

// TestFolderAncestors_RootReturnsJustItself confirms the recursive CTE
// terminates immediately for the self-referential root row (parentId ==
// id) instead of looping forever.
func TestFolderAncestors_RootReturnsJustItself(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()

	ancestors, err := db.FolderAncestors(1)
	if err != nil {
		t.Fatalf("FolderAncestors() error = %v", err)
	}
	if len(ancestors) != 1 || ancestors[0].ID != 1 {
		t.Errorf("FolderAncestors(root) = %+v, want just [root]", ancestors)
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `.\test.ps1 ./engine/yacreader/... -run TestFolderAncestors -v`
Expected: FAIL — `db.FolderAncestors` undefined.

- [ ] **Step 3: Implement**

In `engine/yacreader/query.go`, add after `FolderTree`:

```go
// FolderAncestors returns folderID's own Folder plus every ancestor's,
// walking up to the library root, in that order (folderID's own row
// first). The root folder is self-referential (parentId == id, see
// internal/library/tree.go's BuildTree) rather than a dedicated "is
// root" column -- the recursive step below gates on the *anchor* row's
// own id/parentId, not the newly-joined row's, so root is included
// exactly once and the recursion then stops instead of looping forever.
func (db *DB) FolderAncestors(folderID int64) ([]Folder, error) {
	rows, err := db.sql.Query(`
		WITH RECURSIVE ancestors(id, parentId, name, path, firstChildHash) AS (
			SELECT id, parentId, name, path, firstChildHash FROM folder WHERE id = ?
			UNION ALL
			SELECT f.id, f.parentId, f.name, f.path, f.firstChildHash
			FROM folder f JOIN ancestors a ON f.id = a.parentId
			WHERE a.id != a.parentId
		)
		SELECT id, parentId, name, path, firstChildHash FROM ancestors`, folderID)
	if err != nil {
		return nil, wrapQueryErr("query folder ancestors", err)
	}
	defer rows.Close()

	var folders []Folder
	for rows.Next() {
		var f Folder
		var firstChildHash sql.NullString
		if err := rows.Scan(&f.ID, &f.ParentID, &f.Name, &f.Path, &firstChildHash); err != nil {
			return nil, wrapQueryErr("scan folder ancestor", err)
		}
		if firstChildHash.Valid {
			f.FirstChildHash = firstChildHash.String
		}
		folders = append(folders, f)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("query folder ancestors", err)
	}
	return folders, nil
}
```

- [ ] **Step 4: Run to verify it passes**

Run: `.\test.ps1 ./engine/yacreader/... -run TestFolderAncestors -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add engine/yacreader/query.go engine/yacreader/query_test.go
git commit -m "add FolderAncestors query for the folder-resume write path"
```

---

## Task 3: `internal/enginestate` — bump the resume pointer on comic close

**Files:**
- Modify: `internal/enginestate/state.go`
- Test: `internal/enginestate/state_test.go`

- [ ] **Step 1: Write the failing tests**

`bumpFolderResume` needs a nested folder to prove the ancestor walk actually reaches more than one level.
Add a second test-fixture helper to `internal/enginestate/state_test.go`, right after `newTestLibrary`:

```go
// newTestLibraryWithNestedFolder is newTestLibrary plus a "Deluxe"
// subfolder nested under Saga (id 3, path /Saga/Deluxe, parentId 2) with
// its own comic -- for tests that need to walk more than one ancestor
// level.
func newTestLibraryWithNestedFolder(t *testing.T) string {
	t.Helper()
	dir := newTestLibrary(t)
	dbPath := filepath.Join(dir, "library.ydb")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		INSERT INTO folder (id, parentId, name, path) VALUES (3, 2, 'Deluxe', '/Saga/Deluxe');
		INSERT INTO comic_info (id, title, numPages, hash, currentPage, read) VALUES (2, 'Saga Deluxe 01', 30, 'saga-deluxe-01-hash', 1, 0);
		INSERT INTO comic (id, parentId, comicInfoId, fileName, path) VALUES (2, 3, 2, 'Saga Deluxe 01.cbz', '/Saga/Deluxe/Saga Deluxe 01.cbz');
	`); err != nil {
		t.Fatalf("seed nested folder: %v", err)
	}

	deluxeDir := filepath.Join(filepath.Dir(dir), "Saga", "Deluxe")
	if err := os.MkdirAll(deluxeDir, 0o755); err != nil {
		t.Fatalf("create Deluxe dir: %v", err)
	}
	data, err := os.ReadFile("../../engine/archive/testdata/sample.cbz")
	if err != nil {
		t.Fatalf("read sample.cbz fixture: %v", err)
	}
	if err := os.WriteFile(filepath.Join(deluxeDir, "Saga Deluxe 01.cbz"), data, 0o644); err != nil {
		t.Fatalf("write sample.cbz fixture: %v", err)
	}
	return dir
}
```

Then append the tests themselves:

```go
func TestCloseComic_BumpsFolderResumeUpTheAncestorChain(t *testing.T) {
	dir := newTestLibraryWithNestedFolder(t)
	progressPath := filepath.Join(t.TempDir(), "progress.db")
	s, err := Open(dir, progressPath)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	comics, err := s.ComicsInFolder(3) // Deluxe
	if err != nil || len(comics) != 1 {
		t.Fatalf("ComicsInFolder(Deluxe) = %+v, %v", comics, err)
	}
	if _, err := s.OpenComic(comics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	kind, key, ok, err := s.progress.GetFolderResume(dir, "/Saga/Deluxe")
	if err != nil || !ok || kind != progress.ResumeKindComic || key != "saga-deluxe-01-hash" {
		t.Errorf("Deluxe's own resume pointer = (%v, %v, %v, %v), want (comic, saga-deluxe-01-hash, true, nil)", kind, key, ok, err)
	}
	kind, key, ok, err = s.progress.GetFolderResume(dir, "/Saga")
	if err != nil || !ok || kind != progress.ResumeKindFolder || key != "/Saga/Deluxe" {
		t.Errorf("Saga's resume pointer = (%v, %v, %v, %v), want (folder, /Saga/Deluxe, true, nil)", kind, key, ok, err)
	}
	kind, key, ok, err = s.progress.GetFolderResume(dir, "/")
	if err != nil || !ok || kind != progress.ResumeKindFolder || key != "/Saga" {
		t.Errorf("root's resume pointer = (%v, %v, %v, %v), want (folder, /Saga, true, nil)", kind, key, ok, err)
	}
}

func TestCloseComic_ResumePointerOverwrittenBySecondClose(t *testing.T) {
	dir := newTestLibraryWithNestedFolder(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	sagaComics, _ := s.ComicsInFolder(2)
	if _, err := s.OpenComic(sagaComics[0]); err != nil {
		t.Fatalf("OpenComic(Saga 01) error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}
	// root's pointer now says "Saga" (Saga 01 is directly inside Saga).

	deluxeComics, _ := s.ComicsInFolder(3)
	if _, err := s.OpenComic(deluxeComics[0]); err != nil {
		t.Fatalf("OpenComic(Deluxe 01) error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	// Saga's own pointer must now say "Deluxe" (the more recent touch),
	// not still whatever it was set to (nothing, in this case) before.
	kind, key, ok, err := s.progress.GetFolderResume(dir, "/Saga")
	if err != nil || !ok || kind != progress.ResumeKindFolder || key != "/Saga/Deluxe" {
		t.Errorf("Saga's resume pointer after second close = (%v, %v, %v, %v), want (folder, /Saga/Deluxe, true, nil)", kind, key, ok, err)
	}
}

func TestFolderResumeChild_WrapsProgressStore(t *testing.T) {
	dir := newTestLibraryWithNestedFolder(t)
	s, err := Open(dir, filepath.Join(t.TempDir(), "progress.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer s.Close()

	if _, _, ok, err := s.FolderResumeChild("/Saga"); err != nil || ok {
		t.Fatalf("FolderResumeChild() before any close = ok=%v, err=%v, want ok=false", ok, err)
	}

	deluxeComics, _ := s.ComicsInFolder(3)
	if _, err := s.OpenComic(deluxeComics[0]); err != nil {
		t.Fatalf("OpenComic() error = %v", err)
	}
	if err := s.CloseComic(); err != nil {
		t.Fatalf("CloseComic() error = %v", err)
	}

	isFolder, key, ok, err := s.FolderResumeChild("/Saga")
	if err != nil || !ok || !isFolder || key != "/Saga/Deluxe" {
		t.Errorf("FolderResumeChild(/Saga) = (%v, %v, %v, %v), want (true, /Saga/Deluxe, true, nil)", isFolder, key, ok, err)
	}
}
```

Add `"longbox-reader/engine/progress"` to this test file's imports (needed for `progress.ResumeKindComic`/
`progress.ResumeKindFolder` in the assertions above).

- [ ] **Step 2: Run to verify it fails**

Run: `.\test.ps1 ./internal/enginestate/... -run "TestCloseComic_Bumps|TestCloseComic_ResumePointer|TestFolderResumeChild" -v`
Expected: FAIL — `s.FolderResumeChild` undefined; resume pointers not set (compile error first, since
`FolderResumeChild` doesn't exist yet).

- [ ] **Step 3: Implement**

In `internal/enginestate/state.go`, add two fields to `State`:

```go
type State struct {
	libraryDir string
	db         *yacreader.DB
	writer     *yacreader.Writer
	progress   *progress.Store
	session    *comic.Session
	// sessionFolderID/sessionHash are the currently open comic's folder ID
	// and content hash, remembered from OpenComic since comic.Session's
	// own hash field is unexported and Session doesn't track folder IDs at
	// all -- CloseComic needs both to bump the folder_resume ancestor
	// chain after the session closes.
	sessionFolderID int64
	sessionHash     string
}
```

In `OpenComic`, right after `s.session = sess`:

```go
	s.session = sess
	s.sessionFolderID = c.FolderID
	s.sessionHash = c.Hash
	return img, nil
```

Replace `CloseComic`:

```go
// CloseComic closes the currently open comic (a no-op if none is open),
// pushing a final checkpoint to library.ydb per Session.Close, bumping
// the folder_resume pointer up the closed comic's ancestor chain (see
// bumpFolderResume), and clears the session so OpenComic can be called
// again.
func (s *State) CloseComic() error {
	if s.session == nil {
		return nil
	}
	err := s.session.Close()
	folderID, hash := s.sessionFolderID, s.sessionHash
	s.session = nil
	_ = s.bumpFolderResume(folderID, hash)
	return err
}

// bumpFolderResume overwrites the resume pointer for folderID and every
// ancestor folder up to the library root, marking the branch through
// hash's comic as the most-recently-touched child at every level. Its
// own error is deliberately swallowed by CloseComic -- resume tracking is
// best-effort bookkeeping, the same way Session.Close already swallows
// Checkpoint's own error.
func (s *State) bumpFolderResume(folderID int64, hash string) error {
	chain, err := s.db.FolderAncestors(folderID)
	if err != nil {
		return err
	}
	kind, key := progress.ResumeKindComic, hash
	for _, f := range chain {
		if err := s.progress.SetFolderResume(s.libraryDir, f.Path, kind, key); err != nil {
			return err
		}
		kind, key = progress.ResumeKindFolder, f.Path
	}
	return nil
}

// FolderResumeChild returns folderPath's saved resume pointer -- the
// child (a subfolder's path, or a comic's hash) most recently associated
// with reading activity anywhere under it, if any has been recorded.
func (s *State) FolderResumeChild(folderPath string) (isFolder bool, key string, ok bool, err error) {
	kind, key, ok, err := s.progress.GetFolderResume(s.libraryDir, folderPath)
	if err != nil || !ok {
		return false, "", ok, err
	}
	return kind == progress.ResumeKindFolder, key, true, nil
}
```

- [ ] **Step 4: Run to verify it passes**

Run: `.\test.ps1 ./internal/enginestate/... -v`
Expected: PASS (full package, to confirm nothing existing broke)

- [ ] **Step 5: Commit**

```bash
git add internal/enginestate/state.go internal/enginestate/state_test.go
git commit -m "bump folder_resume pointer up the ancestor chain on comic close"
```

---

## Task 4: `internal/library` — pure selection logic (`nextUnreadComicIndexAfter`, `resumeSelectionIndex`)

This task is pure logic with no SQLite/Fyne dependency, split out from Task 5's UI wiring so it can be
tested in isolation first, same style as the existing `nextUnreadComicIndex` tests.

**Files:**
- Modify: `internal/library/view.go`
- Test: `internal/library/view_test.go`

- [ ] **Step 1: Write the failing tests**

Append to `internal/library/view_test.go`:

```go
// TestNextUnreadComicIndexAfter_AnchorInMiddle mirrors
// TestNextUnreadComicIndex_UnreadGapBeforeLaterReadComics but drives the
// anchor explicitly rather than deriving it by scanning for the last
// Read comic -- the shape resumeSelectionIndex needs when the anchor
// comes from a persisted resume pointer instead.
func TestNextUnreadComicIndexAfter_AnchorInMiddle(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: true},
		{Hash: "h2", Title: "Issue 2", Read: true},
		{Hash: "h3", Title: "Issue 3", Read: false},
	}
	items := buildItems(path, comics, false, false, false)

	got := nextUnreadComicIndexAfter(items, 1) // anchor = h2
	if got < 0 || items[got].comic.Hash != "h3" {
		t.Errorf("nextUnreadComicIndexAfter(items, 1) = %d, want the index of h3", got)
	}
}

// TestNextUnreadComicIndexAfter_AnchorIsLastComic_ReturnsAnchor confirms
// the "nothing unread left" case returns the anchor itself, matching
// nextUnreadComicIndex's own existing EverythingRead behavior.
func TestNextUnreadComicIndexAfter_AnchorIsLastComic_ReturnsAnchor(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Name: "root"}}}
	comics := []yacreader.Comic{
		{Hash: "h1", Title: "Issue 1", Read: true},
		{Hash: "h2", Title: "Issue 2", Read: true},
	}
	items := buildItems(path, comics, false, false, false)

	got := nextUnreadComicIndexAfter(items, 1) // anchor = h2, the last comic
	if got != 1 {
		t.Errorf("nextUnreadComicIndexAfter(items, 1) = %d, want 1 (anchor itself, nothing left unread)", got)
	}
}

func TestResumeSelectionIndex_ComicPointer_SelectsNextAfterIt(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}}}
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: true},
		{Hash: "a2", Title: "A 2", Read: false},
		{Hash: "a3", Title: "A 3", Read: false},
	}
	items := buildItems(path, comics, false, false, false)

	got := resumeSelectionIndex(items, nil, true, false, "a1")
	if got < 0 || items[got].comic.Hash != "a2" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a2", got)
	}
}

func TestResumeSelectionIndex_ComicPointer_HashGone_FallsBackToColdStart(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}}}
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: false},
		{Hash: "a2", Title: "A 2", Read: false},
	}
	items := buildItems(path, comics, false, false, false)

	// "deleted-hash" no longer appears among A's comics.
	got := resumeSelectionIndex(items, nil, true, false, "deleted-hash")
	if got < 0 || items[got].comic.Hash != "a1" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a1 (cold-start fallback)", got)
	}
}

func TestResumeSelectionIndex_FolderPointer_StillUnread_SelectsFolder(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}, Children: []*Node{
		{Folder: yacreader.Folder{ID: 2, Path: "/A/B", Name: "B"}},
	}}}
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: true},
		{Hash: "a2", Title: "A 2", Read: false},
	}
	items := buildItems(path, comics, false, false, false)
	fp := map[int64]folderProgress{2: {complete: 2, total: 5}} // B: 3 issues still unread

	got := resumeSelectionIndex(items, fp, true, true, "/A/B")
	if got < 0 || items[got].folder == nil || items[got].folder.ID != 2 {
		t.Errorf("resumeSelectionIndex() = %d, want the index of folder B", got)
	}
}

func TestResumeSelectionIndex_FolderPointer_NowExhausted_FallsBackToOwnComic(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}, Children: []*Node{
		{Folder: yacreader.Folder{ID: 2, Path: "/A/B", Name: "B"}},
	}}}
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: true},
		{Hash: "a2", Title: "A 2", Read: false},
	}
	items := buildItems(path, comics, false, false, false)
	fp := map[int64]folderProgress{2: {complete: 5, total: 5}} // B: fully read now

	got := resumeSelectionIndex(items, fp, true, true, "/A/B")
	if got < 0 || items[got].comic == nil || items[got].comic.Hash != "a2" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a2 (A's own next unread, B exhausted)", got)
	}
}

func TestResumeSelectionIndex_FolderPointer_PathGone_FallsBackToOwnComic(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}}} // no children at all now
	comics := []yacreader.Comic{
		{Hash: "a1", Title: "A 1", Read: true},
		{Hash: "a2", Title: "A 2", Read: false},
	}
	items := buildItems(path, comics, false, false, false)

	got := resumeSelectionIndex(items, nil, true, true, "/A/B") // B no longer exists
	if got < 0 || items[got].comic == nil || items[got].comic.Hash != "a2" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a2 (B gone, cold-start fallback)", got)
	}
}

// TestResumeSelectionIndex_NoDirectComics_FallsBackToFirstUnreadSubfolder
// is the new final tier: A has no direct comics at all, only subfolders
// -- pick the first (natural order) that still has unread content.
func TestResumeSelectionIndex_NoDirectComics_FallsBackToFirstUnreadSubfolder(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}, Children: []*Node{
		{Folder: yacreader.Folder{ID: 2, Path: "/A/B", Name: "B"}},
		{Folder: yacreader.Folder{ID: 3, Path: "/A/C", Name: "C"}},
	}}}
	items := buildItems(path, nil, false, false, false)
	fp := map[int64]folderProgress{
		2: {complete: 5, total: 5}, // B: fully read
		3: {complete: 1, total: 4}, // C: still has unread issues
	}

	got := resumeSelectionIndex(items, fp, false, false, "")
	if got < 0 || items[got].folder == nil || items[got].folder.ID != 3 {
		t.Errorf("resumeSelectionIndex() = %d, want the index of folder C (first with unread content)", got)
	}
}

func TestResumeSelectionIndex_NothingRecordedAnywhere_MatchesColdStart(t *testing.T) {
	path := []*Node{{Folder: yacreader.Folder{ID: 1, Path: "/A", Name: "A"}}}
	comics := []yacreader.Comic{{Hash: "a1", Title: "A 1", Read: false}}
	items := buildItems(path, comics, false, false, false)

	got := resumeSelectionIndex(items, nil, false, false, "")
	if got < 0 || items[got].comic.Hash != "a1" {
		t.Errorf("resumeSelectionIndex() = %d, want the index of a1 (cold start, no resume pointer at all)", got)
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `.\test.ps1 ./internal/library/... -run "TestNextUnreadComicIndexAfter|TestResumeSelectionIndex" -v`
Expected: FAIL — `nextUnreadComicIndexAfter`, `resumeSelectionIndex` undefined.

- [ ] **Step 3: Implement**

In `internal/library/view.go`, replace `nextUnreadComicIndex`'s body (keep its existing doc comment) with:

```go
func nextUnreadComicIndex(items []gridItem) int {
	firstComic, lastRead := -1, -1
	for i, item := range items {
		if item.comic == nil {
			continue
		}
		if firstComic < 0 {
			firstComic = i
		}
		if item.comic.Read {
			lastRead = i
		}
	}
	if firstComic < 0 {
		return -1
	}
	if lastRead < 0 {
		return firstComic
	}
	return nextUnreadComicIndexAfter(items, lastRead)
}

// nextUnreadComicIndexAfter returns the position to select given anchor
// -- items[anchor+1] if it exists and is unread, otherwise the first
// unread comic anywhere in items, otherwise anchor itself (nothing
// unread left). Returns -1 if items has no comics at all. Shared by
// nextUnreadComicIndex (anchor = the last Read comic, found by scanning)
// and resumeSelectionIndex (anchor = a specific comic named by a
// persisted resume pointer, not necessarily the positionally-last-Read
// one).
func nextUnreadComicIndexAfter(items []gridItem, anchor int) int {
	hasComic := false
	for _, item := range items {
		if item.comic != nil {
			hasComic = true
			break
		}
	}
	if !hasComic {
		return -1
	}
	if next := anchor + 1; next < len(items) && items[next].comic != nil {
		return next
	}
	for i, item := range items {
		if item.comic != nil && !item.comic.Read {
			return i
		}
	}
	return anchor
}

// resumeSelectionIndex computes "Select next unread in folder"'s target
// for the folder items/progressByFolder describe, given that folder's
// persisted resume pointer (resumeOK/resumeIsFolder/resumeKey -- see
// State.FolderResumeChild). items must be built with unreadFirst=false
// (natural order): "resume where reading left off" is about reading
// order, not display grouping. Returns -1 if nothing in the folder --
// directly, or in any subfolder's subtree -- is unread.
//
// progressByFolder is keyed by folder ID and holds every folder's
// recursive read-completion (see computeFolderProgress/View.folderProgress
// in folderprogress.go) -- named distinctly from the package-level
// folderProgress type so this parameter doesn't shadow it.
//
// Priority order (see docs/superpowers/specs/2026-08-30-folder-aware-next-unread-design.md):
//  1. A comic resume pointer: the next unread comic after that position,
//     if the comic still appears in items.
//  2. A folder resume pointer: that subfolder itself, if it still exists
//     and progressByFolder shows it isn't fully read yet.
//  3. Cold-start / exhausted-pointer fallback: the first unread comic
//     among items' direct comics (nextUnreadComicIndex), ignoring
//     subfolders.
//  4. Only reached when items has no direct comics at all: the first
//     direct subfolder, natural order, that still has unread content
//     anywhere in its subtree.
func resumeSelectionIndex(items []gridItem, progressByFolder map[int64]folderProgress, resumeOK, resumeIsFolder bool, resumeKey string) int {
	if resumeOK {
		if resumeIsFolder {
			for i, item := range items {
				if item.folder != nil && item.folder.Path == resumeKey {
					if p := progressByFolder[item.folder.ID]; p.complete < p.total {
						return i
					}
					break
				}
			}
		} else {
			for i, item := range items {
				if item.comic != nil && item.comic.Hash == resumeKey {
					return nextUnreadComicIndexAfter(items, i)
				}
			}
		}
	}

	if idx := nextUnreadComicIndex(items); idx >= 0 {
		return idx
	}
	for i, item := range items {
		if item.folder != nil {
			if p := progressByFolder[item.folder.ID]; p.complete < p.total {
				return i
			}
		}
	}
	return -1
}
```

- [ ] **Step 4: Run to verify it passes**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS (full package -- confirms the `nextUnreadComicIndex` refactor didn't break any of its
existing tests)

- [ ] **Step 5: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "add resumeSelectionIndex: folder-aware next-unread selection logic"
```

---

## Task 5: `internal/library` — wire the resume pointer into folder entry

**Files:**
- Modify: `internal/library/view.go`
- Test: `internal/library/view_test.go`

- [ ] **Step 1: Write the failing tests**

First, extend `fakeEngine` in `internal/library/view_test.go` so tests can seed a resume pointer. Add a
field and method:

```go
type fakeEngine struct {
	folders            []yacreader.Folder
	comics             map[int64][]yacreader.Comic
	comicCounts        map[int64]yacreader.ComicCounts
	setReadCalls       []setReadCall
	clearProgressCalls []string
	setFolderReadCalls []setFolderReadCall
	coverPaths         map[string]string
	folderResume       map[string]fakeResume // folder path -> recorded pointer
}

type fakeResume struct {
	isFolder bool
	key      string
}

func (f *fakeEngine) FolderResumeChild(folderPath string) (isFolder bool, key string, ok bool, err error) {
	r, ok := f.folderResume[folderPath]
	if !ok {
		return false, "", false, nil
	}
	return r.isFolder, r.key, true, nil
}
```

Then append a View-level test reproducing this design's worked example end-to-end through
`refreshComicsAndGrid` (the enginestate-level ancestor-walk bump is already proven by Task 3's tests; this
test proves the View's *selection* reacts correctly to whatever got recorded, by seeding `folderResume`
directly rather than round-tripping through a real comic open/close). This closely follows the existing
`TestView_SelectNextUnreadInFolder_ReflectsMarkUnreadAfterLeavingAndReturning`/
`TestView_SelectNextUnreadInFolder_SubfolderMemoryDoesNotStealSelection` tests' own established shape
(construct at the library root, `test.NewApp()` + `test.NewTempWindow` + `win.SetContent`, two initial
`drainOne` calls for the root load, `SetSelectNextUnreadInFolder(true)` only after that, `drainUntil` —
not `drainOne` — around any dispatch that isn't guaranteed to be the only one in flight, since
`refreshGrid` also drives `GridWrap`'s own cover-decode dispatches on the same channel):

```go
// TestSelectNextUnread_ResumesIntoSubfolder_ThenBackToOwnComic reproduces
// this feature's motivating scenario end-to-end at the View layer: A has
// issues 1-3 and a subfolder B (5 issues); A-1 is already read (so cold-
// start alone would pick A-2); a recorded resume pointer says "B" was the
// most recently touched child, and B still has unread issues -- entering
// A must select B, not A-2. Then the pointer is updated to say "A-2" was
// the more recent touch (matching what a real CloseComic(A-2) would
// record) -- entering A again must now select A-3.
func TestSelectNextUnread_ResumesIntoSubfolder_ThenBackToOwnComic(t *testing.T) {
	_ = test.NewApp()
	engine := &fakeEngine{
		folders: []yacreader.Folder{
			{ID: 1, ParentID: 1, Name: "root", Path: "/"},
			{ID: 2, ParentID: 1, Name: "A", Path: "/A"},
			{ID: 3, ParentID: 2, Name: "B", Path: "/A/B"},
		},
		comics: map[int64][]yacreader.Comic{
			2: {
				{Hash: "a1", Title: "A 1", Read: true},
				{Hash: "a2", Title: "A 2", Read: false},
				{Hash: "a3", Title: "A 3", Read: false},
			},
			3: {
				{Hash: "b1", Title: "B 1", Read: true},
				{Hash: "b2", Title: "B 2", Read: true},
				{Hash: "b3", Title: "B 3", Read: false},
				{Hash: "b4", Title: "B 4", Read: false},
				{Hash: "b5", Title: "B 5", Read: false},
			},
		},
		comicCounts: map[int64]yacreader.ComicCounts{
			2: {Total: 3, Read: 1},
			3: {Total: 5, Read: 2},
		},
		folderResume: map[string]fakeResume{
			"/A": {isFolder: true, key: "/A/B"},
		},
	}
	worker := engineworker.New()
	defer worker.Close()

	win := test.NewTempWindow(t, widget.NewLabel(""))
	v, pending := newTestView(win, worker, engine, func() {}, func(yacreader.Comic) {}, "", func(string) {}, false, false, false, "")
	win.SetContent(v.CanvasObject())
	drainOne(t, pending) // 1/2: folder tree load (root has no comics of its own)
	drainOne(t, pending) // 2/2: comics load for root, populates cachedItems
	v.SetSelectNextUnreadInFolder(true)

	v.NavigateToPath("/A")
	drainUntil(t, pending, func() bool { return len(v.comics) == 3 })

	if v.selected < 0 || v.cachedItems[v.selected].folder == nil || v.cachedItems[v.selected].folder.ID != 3 {
		t.Fatalf("selected = %+v, want folder B selected (resume pointer says B, B still has unread issues)", v.cachedItems[v.selected])
	}

	// Simulate CloseComic(A 2) having just run: A's pointer now says "a2".
	// Forcing v.selected back to -1 and calling refreshComicsAndGrid
	// directly re-exercises the exact "entering folder A" code path
	// without needing to simulate leaving and re-entering through the
	// breadcrumb/folder-tap handlers -- this is an in-package test, and
	// v.selected/v.path are already relied on directly elsewhere in this
	// file (see the comment above drainUntil's other call sites).
	engine.folderResume["/A"] = fakeResume{isFolder: false, key: "a2"}
	v.selected = -1
	v.refreshComicsAndGrid(true, func() {})
	drainUntil(t, pending, func() bool { return v.selected >= 0 })

	if v.cachedItems[v.selected].comic == nil || v.cachedItems[v.selected].comic.Hash != "a3" {
		t.Fatalf("selected = %+v, want a3 (A itself was more recently touched than B)", v.cachedItems[v.selected])
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `.\test.ps1 ./internal/library/... -run TestSelectNextUnread_ResumesIntoSubfolder -v`
Expected: FAIL — `fakeEngine` doesn't implement the `Engine` interface yet (`FolderResumeChild` missing
from the interface itself), and `comicsAndCounts` doesn't carry resume data through to
`selectNextUnreadComic` yet.

- [ ] **Step 3: Implement**

In `internal/library/view.go`, add to the `Engine` interface:

```go
type Engine interface {
	FolderTree() ([]yacreader.Folder, error)
	ComicsInFolder(folderID int64) ([]yacreader.Comic, error)
	FolderComicCounts() (map[int64]yacreader.ComicCounts, error)
	CoverPath(hash string) string
	SetRead(c yacreader.Comic, read bool) error
	ClearProgress(c yacreader.Comic) error
	SetFolderRead(folderID int64, read bool) error
	// FolderResumeChild returns folderPath's saved "Select next unread in
	// folder" resume pointer -- see resumeSelectionIndex and
	// enginestate.State.FolderResumeChild.
	FolderResumeChild(folderPath string) (isFolder bool, key string, ok bool, err error)
}
```

Extend `comicsAndCounts` and `refreshComicsAndGrid`'s background closure (the `FolderResumeChild` call
belongs *inside* `worker.Submit`'s background `do` closure alongside `ComicsInFolder`/`FolderComicCounts` —
not in the `v.dispatch(...)` callback below it, since that callback runs on the Fyne UI goroutine and every
other Engine/SQLite call in this file is deliberately confined to the background closure):

```go
type comicsAndCounts struct {
	comics         []yacreader.Comic
	counts         map[int64]yacreader.ComicCounts
	resumeOK       bool
	resumeIsFolder bool
	resumeKey      string
}
```

```go
func (v *View) refreshComicsAndGrid(enteringFolder bool, then func()) {
	current := v.path[len(v.path)-1]
	v.worker.Submit(func() (any, error) {
		comics, err := v.state.ComicsInFolder(current.ID)
		if err != nil {
			return nil, err
		}
		counts, err := v.state.FolderComicCounts()
		if err != nil {
			return nil, err
		}
		// FolderResumeChild returns (isFolder, key, ok, err) -- note the
		// order: isFolder and ok are both bool, so a wrong destructuring
		// order here would still compile as far as the call itself goes,
		// but fail below when comicsAndCounts{..., resumeIsFolder,
		// resumeKey} tries to use a string where a bool is expected (or
		// vice versa). Bind resumeIsFolder/resumeKey/resumeOK in that
		// exact order to match.
		resumeIsFolder, resumeKey, resumeOK, err := v.state.FolderResumeChild(current.Path)
		if err != nil {
			return nil, err
		}
		return comicsAndCounts{comics, counts, resumeOK, resumeIsFolder, resumeKey}, nil
	}, func(result any, err error) {
		v.dispatch(func() {
			if err != nil {
				dialog.ShowError(err, v.win)
				return
			}
			r := result.(comicsAndCounts)
			v.comics = r.comics
			if v.root != nil {
				v.folderProgress = computeFolderProgress(v.root, r.counts)
			}
			v.refreshGrid()
			// selectNextUnreadComic runs before restoreRememberedChild:
			// a folder previously browsed into a subfolder from would
			// otherwise always re-select that subfolder instead of ever
			// reaching a comic, defeating the whole point of the setting.
			if v.selected < 0 && enteringFolder && v.selectNextUnread {
				v.selectNextUnreadComic(r.resumeOK, r.resumeIsFolder, r.resumeKey)
			}
			if v.selected < 0 {
				v.restoreRememberedChild(current.ID)
			}
			v.refreshBreadcrumb()
			v.refreshBookmarkButton()
			then()
		})
	})
}
```

Replace `selectNextUnreadComic`:

```go
// selectNextUnreadComic selects "Select next unread in folder"'s target
// -- see resumeSelectionIndex -- computed in natural order regardless of
// whether unreadFirst is on -- "next issue after the last one read" is
// about reading order, not display grouping -- then located by identity
// in whatever order v.cachedItems is actually showing.
func (v *View) selectNextUnreadComic(resumeOK, resumeIsFolder bool, resumeKey string) {
	natural := buildItems(v.path, v.comics, false, v.hideDuplicateSeriesNames, v.hideFileExtensions)
	idx := resumeSelectionIndex(natural, v.folderProgress, resumeOK, resumeIsFolder, resumeKey)
	if idx < 0 {
		return
	}
	if i, ok := v.findItemIndex(keyOf(natural[idx])); ok {
		v.selectIndex(i)
	}
}
```

- [ ] **Step 4: Run to verify it passes**

Run: `.\test.ps1 ./internal/library/... -v`
Expected: PASS (full package)

- [ ] **Step 5: Commit**

```bash
git add internal/library/view.go internal/library/view_test.go
git commit -m "wire FolderResumeChild into folder entry's next-unread selection"
```

---

## Task 6: Full verification

**Files:** none (verification only)

- [ ] **Step 1: Run the full CI-equivalent check**

Run: `.\verify.ps1`
Expected: builds clean, `go vet` clean, `gofmt -l .` prints nothing, all tests pass.

- [ ] **Step 2: Run the race detector**

This feature touches `engine/progress` (new table/methods) and `internal/enginestate` (both open a
`*sql.DB`), which per `CLAUDE.md` need a `-race` run, not just the plain suite.

Run: `.\verify.ps1 -Race`
Expected: all tests pass under `-race`, no data races reported.

- [ ] **Step 3: Fix anything the race detector or verify.ps1 surfaces**

If either step fails, treat it as a real bug (per `superpowers:systematic-debugging`) rather than adjusting
the test to make it pass — this is exactly the kind of bug `CLAUDE.md`'s "Concurrency gotchas" section
warns this codebase has a history of.

- [ ] **Step 4: Commit if any fixes were needed**

```bash
git add -A
git commit -m "fix issues surfaced by verify.ps1 -Race"
```
