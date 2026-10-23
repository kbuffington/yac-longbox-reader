package yacreader

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
)

type Folder struct {
	ID       int64
	ParentID int64
	Name     string
	Path     string
	// Added is when YACReaderLibrary first indexed the folder, Unix
	// seconds; 0 if unknown (column absent in older schemas). Only
	// populated by FolderTree.
	Added int64
	// FirstChildHash is a descendant comic's hash, already recursively
	// resolved by YACReaderLibrary itself (confirmed against a real
	// library: a pure folder-of-folders with zero comics directly inside
	// still has this populated, pointing at a comic several levels down)
	// -- this Engine doesn't need its own recursive descent. Empty for
	// folders with no comics anywhere in their subtree, which in
	// practice today is just the library root.
	FirstChildHash string
}

type Comic struct {
	ID       int64
	FolderID int64
	FileName string
	// Path is comic_info's own path column, as YACReaderLibrary wrote it.
	// Confirmed against a live library.ydb that this can diverge from the
	// comic's real on-disk location -- e.g. YACReaderLibrary appears to
	// strip a recognized word from it, storing "/!Misc Tales 030.cbz"
	// here for a file that's actually at "/!Misc/Marvel Tales 030.cbz".
	// Don't use this to resolve a filesystem path; use DB.FolderPath(c.FolderID)
	// joined with FileName instead (see enginestate.State.OpenComic).
	Path  string
	Hash  string
	Title string
	// Series and Number are comic_info metadata (e.g. from ComicInfo.xml);
	// empty if unset. Number is text ("1", "-1", "1.5").
	Series   string
	Number   string
	NumPages int
	// CurrentPage is 0-based (an index into a Session's pages), already
	// converted from YACReaderLibrary's on-disk column, which is
	// 1-based. Confirmed against YACReader's own source: it writes
	// `comic.info.currentPage = render->getIndex() + 1` (viewer.cpp) and
	// reads it back via `_firstPage = comic.info.currentPage - 1`
	// (common/comic.cpp) — a fully-read comic has currentPage == numPages,
	// which is only possible if it counts 1..numPages, not 0..numPages-1.
	CurrentPage   int
	Read          bool
	HasBeenOpened bool
	// Added is when YACReaderLibrary first indexed the comic and
	// LastTimeOpened when it was last read (by either app), both Unix
	// seconds; 0 if unknown or never. Not populated by FindComicByPath.
	Added          int64
	LastTimeOpened int64
}

// optionalColumns are select expressions for columns some library.ydb
// schemas lack (comic_info.added, comic_info.series and folder.added
// arrived in newer YACReaderLibrary versions): the real column when
// present, else a literal fallback, so one query shape works against both.
type optionalColumns struct {
	comicAdded, comicLastOpened, comicSeries, comicNumber, folderAdded string
}

func (db *DB) optionalColumns() optionalColumns {
	db.optionalColsOnce.Do(func() {
		pick := func(table, col, expr, fallback string) string {
			var n int
			err := db.sql.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, col).Scan(&n)
			if err != nil || n == 0 {
				return fallback
			}
			return expr
		}
		db.optionalCols = optionalColumns{
			comicAdded:      pick("comic_info", "added", "ci.added", "0"),
			comicLastOpened: pick("comic_info", "lastTimeOpened", "ci.lastTimeOpened", "0"),
			comicSeries:     pick("comic_info", "series", "ci.series", "NULL"),
			comicNumber:     pick("comic_info", "number", "ci.number", "NULL"),
			folderAdded:     pick("folder", "added", "added", "0"),
		}
	})
	return db.optionalCols
}

// IssueName is c's issue identity without its story title: "Series #Number"
// when both are set in metadata, else FileName.
func (c Comic) IssueName() string {
	if c.Series != "" && c.Number != "" {
		return c.Series + " #" + c.Number
	}
	return c.FileName
}

// yacToZeroBasedPage converts YACReaderLibrary's 1-based currentPage
// column to a 0-based page index, clamping defensively at 0 (the
// column should never be non-positive in practice, per its DEFAULT 1).
func yacToZeroBasedPage(yacCurrentPage int) int {
	if yacCurrentPage <= 0 {
		return 0
	}
	return yacCurrentPage - 1
}

// FolderTree returns every folder in the library, including the root.
func (db *DB) FolderTree() ([]Folder, error) {
	rows, err := db.sql.Query(`SELECT id, parentId, name, path, firstChildHash, ` + db.optionalColumns().folderAdded + ` FROM folder`)
	if err != nil {
		return nil, wrapQueryErr("query folders", err)
	}
	defer rows.Close()

	var folders []Folder
	for rows.Next() {
		var f Folder
		var firstChildHash sql.NullString
		var added sql.NullInt64
		if err := rows.Scan(&f.ID, &f.ParentID, &f.Name, &f.Path, &firstChildHash, &added); err != nil {
			return nil, wrapQueryErr("scan folder", err)
		}
		if firstChildHash.Valid {
			f.FirstChildHash = firstChildHash.String
		}
		f.Added = added.Int64
		folders = append(folders, f)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("query folders", err)
	}
	return folders, nil
}

// FolderAncestors returns folderID's own Folder plus every ancestor up
// to the root (folderID first). Root is self-referential (parentId ==
// id, see tree.go's BuildTree); the recursive step gates on the anchor
// row so root is included once and recursion terminates.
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

// comicSelectColumns is the column list scanComics expects.
func (db *DB) comicSelectColumns() string {
	cols := db.optionalColumns()
	return `c.id, c.parentId, c.fileName, c.path, ci.hash, ci.title, ` + cols.comicSeries + `, ` + cols.comicNumber + `,
	       ci.numPages, ci.currentPage, ci.read, ci.hasBeenOpened, ` + cols.comicAdded + `, ` + cols.comicLastOpened
}

// scanComics reads every row of a query selecting comicSelectColumns
// (in that order) into Comics, tolerating NULLs in every comic_info
// column (see TestComicsInFolderWithNulls) -- shared by ComicsInFolder
// and ComicsInFolderSubtree so the two queries' only difference is their
// WHERE clause.
func scanComics(rows *sql.Rows) ([]Comic, error) {
	var comics []Comic
	for rows.Next() {
		var c Comic
		var path sql.NullString
		var title, series, number sql.NullString
		var numPages sql.NullInt64
		var rawCurrentPage sql.NullInt64
		var read sql.NullBool
		var hasBeenOpened sql.NullBool
		var added, lastOpened sql.NullInt64
		if err := rows.Scan(&c.ID, &c.FolderID, &c.FileName, &path, &c.Hash,
			&title, &series, &number, &numPages, &rawCurrentPage, &read, &hasBeenOpened, &added, &lastOpened); err != nil {
			return nil, wrapQueryErr("scan comic", err)
		}
		c.Added = added.Int64
		c.LastTimeOpened = lastOpened.Int64
		if path.Valid {
			c.Path = path.String
		}
		c.Title = title.String
		c.Series = strings.TrimSpace(series.String)
		c.Number = strings.TrimSpace(number.String)
		if numPages.Valid {
			c.NumPages = int(numPages.Int64)
		}
		if read.Valid {
			c.Read = read.Bool
		}
		if hasBeenOpened.Valid {
			c.HasBeenOpened = hasBeenOpened.Bool
		}
		if rawCurrentPage.Valid {
			c.CurrentPage = yacToZeroBasedPage(int(rawCurrentPage.Int64))
		} else {
			c.CurrentPage = 0
		}
		comics = append(comics, c)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("query comics", err)
	}
	return comics, nil
}

// ComicsInFolder returns every comic directly inside the given folder.
func (db *DB) ComicsInFolder(folderID int64) ([]Comic, error) {
	rows, err := db.sql.Query(`
		SELECT `+db.comicSelectColumns()+`
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		WHERE c.parentId = ?`, folderID)
	if err != nil {
		return nil, wrapQueryErr("query comics", err)
	}
	defer rows.Close()
	return scanComics(rows)
}

// subtreePathPrefix returns the LIKE pattern matching every folder path
// nested under path -- pair with "f.path = ? OR f.path LIKE ?" so path's
// own direct children are covered too, not just deeper descendants.
// Root's path ("/") is normalized to an empty prefix first so the
// pattern comes out "/%", not the doubled-slash "//%".
func subtreePathPrefix(path string) string {
	prefix := path
	if prefix == "/" {
		prefix = ""
	}
	return prefix + "/%"
}

// ComicsInFolderSubtree returns every comic inside folderID or any of
// its descendant folders, recursively -- one query using the folder's
// own path as a prefix match against every other folder's path, rather
// than walking the folder tree and querying each folder individually
// (which the caller doing a recursive "mark folder read" bulk action
// otherwise wants to avoid at 10k+-comic scale).
func (db *DB) ComicsInFolderSubtree(folderID int64) ([]Comic, error) {
	path, err := db.FolderPath(folderID)
	if err != nil {
		return nil, err
	}
	rows, err := db.sql.Query(`
		SELECT `+db.comicSelectColumns()+`
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		JOIN folder f ON c.parentId = f.id
		WHERE f.path = ? OR f.path LIKE ?`, path, subtreePathPrefix(path))
	if err != nil {
		return nil, wrapQueryErr("query comics in subtree", err)
	}
	defer rows.Close()
	return scanComics(rows)
}

// ComicCounts is a folder's direct (non-recursive) comic total and how
// many of those are marked read.
type ComicCounts struct {
	Total int
	Read  int
}

// FolderComicCounts returns, for every folder that directly contains at
// least one comic, that folder's ComicCounts -- one aggregate query
// across the whole library rather than one query per folder, so folder
// progress bars stay cheap to compute even in large libraries.
func (db *DB) FolderComicCounts() (map[int64]ComicCounts, error) {
	rows, err := db.sql.Query(`
		SELECT c.parentId, COUNT(*), SUM(CASE WHEN ci.read = 1 THEN 1 ELSE 0 END)
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		GROUP BY c.parentId`)
	if err != nil {
		return nil, wrapQueryErr("query folder comic counts", err)
	}
	defer rows.Close()

	counts := make(map[int64]ComicCounts)
	for rows.Next() {
		var folderID int64
		var c ComicCounts
		if err := rows.Scan(&folderID, &c.Total, &c.Read); err != nil {
			return nil, wrapQueryErr("scan folder comic counts", err)
		}
		counts[folderID] = c
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("query folder comic counts", err)
	}
	return counts, nil
}

// FolderPath returns the library-relative path of the folder with the
// given ID (e.g. "/Saga"), read directly from the folder table's own path
// column. Unlike comic_info's path column (see Comic.Path's doc comment),
// this is trusted as-is -- use this combined with a comic's FileName to
// resolve its real on-disk location, not Comic.Path.
func (db *DB) FolderPath(folderID int64) (string, error) {
	var path string
	err := db.sql.QueryRow(`SELECT path FROM folder WHERE id = ?`, folderID).Scan(&path)
	if err == sql.ErrNoRows {
		return "", fmt.Errorf("folder %d not found", folderID)
	}
	if err != nil {
		return "", wrapQueryErr(fmt.Sprintf("query folder %d", folderID), err)
	}
	return path, nil
}

// ComicArchivePath returns the library-relative folder path and file name
// of the comic with the given hash, for resolving its archive on disk.
// Uses folder.path + fileName, not comic.path (see Comic.Path's doc
// comment). ok is false if no comic has that hash. Duplicate hashes: the
// first row wins (same content by ComputeHash's definition).
func (db *DB) ComicArchivePath(hash string) (folderPath, fileName string, ok bool, err error) {
	err = db.sql.QueryRow(`
		SELECT f.path, c.fileName
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		JOIN folder f ON c.parentId = f.id
		WHERE ci.hash = ? LIMIT 1`, hash).Scan(&folderPath, &fileName)
	if err == sql.ErrNoRows {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, wrapQueryErr(fmt.Sprintf("query archive path for hash %q", hash), err)
	}
	return folderPath, fileName, true, nil
}

// CoverPath returns the expected path to a comic's pre-generated cover
// thumbnail. Callers should check the file actually exists (a rescan
// may not have generated one yet) before using it.
func CoverPath(libraryDir, hash string) string {
	return filepath.Join(libraryDir, "covers", hash+".jpg")
}

// FindComicByPath looks up a single comic by its library-relative path
// (the `comic.path` column, e.g. "/Saga/Saga 01.cbz" — not an absolute
// filesystem path). Used to seed a comic.Session with YACReaderLibrary's
// existing hash/currentPage/read before this app's Progress Store takes
// over. ok is false if no comic has that path.
func (db *DB) FindComicByPath(path string) (c Comic, ok bool, err error) {
	row := db.sql.QueryRow(`
		SELECT c.id, c.parentId, c.fileName, c.path, ci.hash, ci.title,
		       ci.numPages, ci.currentPage, ci.read, ci.hasBeenOpened
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		WHERE c.path = ?`, path)
	var pathVal sql.NullString
	var title sql.NullString
	var numPages sql.NullInt64
	var rawCurrentPage sql.NullInt64
	var read sql.NullBool
	var hasBeenOpened sql.NullBool
	err = row.Scan(&c.ID, &c.FolderID, &c.FileName, &pathVal, &c.Hash,
		&title, &numPages, &rawCurrentPage, &read, &hasBeenOpened)
	if err == sql.ErrNoRows {
		return Comic{}, false, nil
	}
	if err != nil {
		return Comic{}, false, wrapQueryErr(fmt.Sprintf("find comic by path %q", path), err)
	}
	if pathVal.Valid {
		c.Path = pathVal.String
	}
	if title.Valid {
		c.Title = title.String
	}
	if numPages.Valid {
		c.NumPages = int(numPages.Int64)
	}
	if read.Valid {
		c.Read = read.Bool
	}
	if hasBeenOpened.Valid {
		c.HasBeenOpened = hasBeenOpened.Bool
	}
	if rawCurrentPage.Valid {
		c.CurrentPage = yacToZeroBasedPage(int(rawCurrentPage.Int64))
	} else {
		c.CurrentPage = 0
	}
	return c, true, nil
}

// FindComicInFolder returns the comic named fileName directly inside the
// folder at folderPath (library-relative, e.g. "/Saga"). Matches on
// folder.path + fileName, not comic.path (see Comic.Path), and
// case-insensitively, since it's fed Windows filesystem paths. ok is
// false if none matches.
func (db *DB) FindComicInFolder(folderPath, fileName string) (c Comic, ok bool, err error) {
	rows, err := db.sql.Query(`
		SELECT `+db.comicSelectColumns()+`
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		JOIN folder f ON c.parentId = f.id
		WHERE f.path = ? COLLATE NOCASE AND c.fileName = ? COLLATE NOCASE
		LIMIT 1`, folderPath, fileName)
	if err != nil {
		return Comic{}, false, wrapQueryErr("find comic in folder", err)
	}
	defer rows.Close()
	comics, err := scanComics(rows)
	if err != nil || len(comics) == 0 {
		return Comic{}, false, err
	}
	return comics[0], true, nil
}
