package yacreader

import (
	"database/sql"
	"fmt"
	"path/filepath"
)

type Folder struct {
	ID       int64
	ParentID int64
	Name     string
	Path     string
}

type Comic struct {
	ID       int64
	FolderID int64
	FileName string
	Path     string
	Hash     string
	Title    string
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
	rows, err := db.sql.Query(`SELECT id, parentId, name, path FROM folder`)
	if err != nil {
		return nil, wrapQueryErr("query folders", err)
	}
	defer rows.Close()

	var folders []Folder
	for rows.Next() {
		var f Folder
		if err := rows.Scan(&f.ID, &f.ParentID, &f.Name, &f.Path); err != nil {
			return nil, wrapQueryErr("scan folder", err)
		}
		folders = append(folders, f)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("query folders", err)
	}
	return folders, nil
}

// ComicsInFolder returns every comic directly inside the given folder.
func (db *DB) ComicsInFolder(folderID int64) ([]Comic, error) {
	rows, err := db.sql.Query(`
		SELECT c.id, c.parentId, c.fileName, c.path, ci.hash, ci.title,
		       ci.numPages, ci.currentPage, ci.read, ci.hasBeenOpened
		FROM comic c
		JOIN comic_info ci ON c.comicInfoId = ci.id
		WHERE c.parentId = ?`, folderID)
	if err != nil {
		return nil, wrapQueryErr("query comics", err)
	}
	defer rows.Close()

	var comics []Comic
	for rows.Next() {
		var c Comic
		var path sql.NullString
		var title sql.NullString
		var numPages sql.NullInt64
		var rawCurrentPage sql.NullInt64
		var read sql.NullBool
		var hasBeenOpened sql.NullBool
		if err := rows.Scan(&c.ID, &c.FolderID, &c.FileName, &path, &c.Hash,
			&title, &numPages, &rawCurrentPage, &read, &hasBeenOpened); err != nil {
			return nil, wrapQueryErr("scan comic", err)
		}
		if path.Valid {
			c.Path = path.String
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
		comics = append(comics, c)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapQueryErr("query comics", err)
	}
	return comics, nil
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
