// Package enginestate holds the Engine handles a running app needs for its
// whole lifetime -- the read-only yacreader.DB, the write-only
// yacreader.Writer, and the app's own progress.Store -- and exposes the
// small set of calls the UI layer needs, with no GUI dependency.
package enginestate

import (
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"sync"

	"longbox-reader/engine/comic"
	"longbox-reader/engine/localscan"
	"longbox-reader/engine/progress"
	"longbox-reader/engine/yacreader"
)

// State owns the three long-lived Engine handles for one open library,
// plus the currently open comic.Session, if any.
type State struct {
	libraryDir string
	db         *yacreader.DB
	writer     *yacreader.Writer
	progress   *progress.Store
	session    *comic.Session
	// sessionFolderID/sessionHash: the open comic's folder+hash, saved
	// from OpenComic since Session doesn't expose either -- CloseComic
	// needs them to bump the folder_resume chain.
	sessionFolderID int64
	sessionHash     string
	// sessionSkipFolderResume is true for a session from OpenUnindexedComic
	// -- CloseComic skips bumpFolderResume, since its containing folder may
	// have no real library.ydb ID. Progress is still tracked normally.
	sessionSkipFolderResume bool
	// capW/capH: the last display cap pushed, applied to each new session
	// so its first pages aren't decoded uncapped (and, for PDF, rendered
	// twice) before the Reader's own resize-driven push. capMu: the Reader
	// sets it on the UI goroutine, opens read it on the worker.
	capMu      sync.Mutex
	capW, capH int
}

// applyDisplayCap gives a newly opened session the last pushed cap.
func (s *State) applyDisplayCap(sess *comic.Session) {
	s.capMu.Lock()
	w, h := s.capW, s.capH
	s.capMu.Unlock()
	sess.SetDisplayCap(w, h)
}

// Open opens library.ydb (both a read connection and a write connection)
// inside libraryDir (a .yacreaderlibrary directory) and the app's own
// progress store at progressPath.
func Open(libraryDir, progressPath string) (*State, error) {
	dbPath := filepath.Join(libraryDir, "library.ydb")

	db, err := yacreader.Open(dbPath)
	if err != nil {
		return nil, fmt.Errorf("open library: %w", err)
	}
	writer, err := yacreader.OpenWriter(dbPath)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("open library for writing: %w", err)
	}
	store, err := progress.Open(progressPath)
	if err != nil {
		db.Close()
		writer.Close()
		return nil, fmt.Errorf("open progress store: %w", err)
	}

	return &State{libraryDir: libraryDir, db: db, writer: writer, progress: store}, nil
}

// Close closes any open comic session (see CloseComic -- its checkpoint
// push needs writer/progress still open, so it must close first) and all
// three long-lived handles, returning the first error encountered (but
// still attempting to close the rest).
func (s *State) Close() error {
	var firstErr error
	if err := s.CloseComic(); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := s.db.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := s.writer.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := s.progress.Close(); err != nil && firstErr == nil {
		firstErr = err
	}
	return firstErr
}

// FolderTree returns every folder in the library, as a flat list (see
// yacreader.DB.FolderTree).
func (s *State) FolderTree() ([]yacreader.Folder, error) {
	return s.db.FolderTree()
}

// ComicsInFolder returns every comic directly inside folderID, with any
// locally pending progress pushed first (see pushPending).
func (s *State) ComicsInFolder(folderID int64) ([]yacreader.Comic, error) {
	comics, err := s.db.ComicsInFolder(folderID)
	if err != nil {
		return nil, err
	}
	s.pushPending(comics)
	return comics, nil
}

// pushPending checkpoints every comic in comics whose local progress is
// still pending -- e.g. one read or marked read while unindexed, which
// had no comic_info row to push to until now -- and overlays the local
// values onto comics so the grid shows them even if the push fails (the
// row stays pending, retried next load). Best-effort: errors are dropped.
func (s *State) pushPending(comics []yacreader.Comic) {
	hashes := make([]string, len(comics))
	for i, c := range comics {
		hashes[i] = c.Hash
	}
	records, err := s.progress.GetMany(hashes)
	if err != nil {
		return
	}
	for i := range comics {
		rec, ok := records[comics[i].Hash]
		if !ok || !rec.Pending {
			continue
		}
		_ = comic.Checkpoint(s.progress, s.writer, rec.Hash)
		comics[i].CurrentPage, comics[i].Read, comics[i].HasBeenOpened = rec.CurrentPage, rec.Read, true
	}
}

// FolderComicCounts returns every folder's direct comic total/read
// counts, keyed by folder ID.
func (s *State) FolderComicCounts() (map[int64]yacreader.ComicCounts, error) {
	return s.db.FolderComicCounts()
}

// ScanFolder reports subdirectories/comic files on disk directly inside
// folderPath that aren't in knownDirs/knownFiles (see engine/localscan.Scan),
// enriching each found file with its content hash, page count, and any
// existing local progress. A file whose hash or page count can't be
// computed (deleted/locked/corrupt since Scan listed it) is dropped.
func (s *State) ScanFolder(folderPath string, knownDirs, knownFiles map[string]bool) (localscan.Result, error) {
	libraryRoot := filepath.Dir(s.libraryDir)
	dirPath := filepath.Join(libraryRoot, folderPath)
	res, err := localscan.Scan(dirPath, knownDirs, knownFiles)
	if err != nil {
		return localscan.Result{}, err
	}

	files := make([]localscan.ScannedFile, 0, len(res.Files))
	hashes := make([]string, 0, len(res.Files))
	for _, f := range res.Files {
		path := filepath.Join(dirPath, f.Name)
		hash, err := yacreader.ComputeHash(path)
		if err != nil {
			continue
		}
		n, err := comic.PageCount(path)
		if err != nil {
			continue
		}
		f.Hash, f.NumPages = hash, n
		files = append(files, f)
		hashes = append(hashes, hash)
	}

	records, err := s.progress.GetMany(hashes)
	if err != nil {
		return localscan.Result{}, fmt.Errorf("look up progress for scanned files: %w", err)
	}
	for i := range files {
		if rec, ok := records[files[i].Hash]; ok {
			files[i].HasProgress, files[i].CurrentPage, files[i].Read = true, rec.CurrentPage, rec.Read
		}
	}
	res.Files = files
	return res, nil
}

// OpenUnindexedComic opens the comic file fileName directly inside
// folderPath for reading. hash is its already-computed hash (see
// ScanFolder) -- progress is tracked like a real comic (comic.Open,
// local progress.Store, pending/Checkpoint), just with a nil writer,
// since there's no comic_info row to push to yet. Once library.ydb
// indexes the file and it's reopened normally, Open/AdoptIfNotPending's
// existing pending-preservation logic carries this local progress
// forward and the next checkpoint push succeeds.
func (s *State) OpenUnindexedComic(folderPath, fileName, hash string) (image.Image, error) {
	if s.session != nil {
		return nil, fmt.Errorf("a comic is already open (close it first)")
	}
	libraryRoot := filepath.Dir(s.libraryDir)
	return s.openUntracked(filepath.Join(libraryRoot, folderPath, fileName), hash)
}

// OpenExternalComic opens a comic by absolute path -- one outside the
// library, or one in it the Library view couldn't navigate to. Tracked
// like an unindexed comic (see OpenUnindexedComic).
func (s *State) OpenExternalComic(path, hash string) (image.Image, error) {
	if s.session != nil {
		return nil, fmt.Errorf("a comic is already open (close it first)")
	}
	return s.openUntracked(path, hash)
}

// openUntracked opens path with local-only progress: no library.ydb
// writer, no folder-resume bump. Shared by OpenUnindexedComic and
// OpenExternalComic.
func (s *State) openUntracked(path, hash string) (image.Image, error) {
	sess, err := comic.Open(path, hash, 0, false, s.progress, nil)
	if err != nil {
		return nil, err
	}
	s.applyDisplayCap(sess)
	img, err := sess.CurrentPageImage()
	if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
		sess.Close()
		return nil, err
	}
	s.session = sess
	s.sessionSkipFolderResume = true
	s.sessionFolderID, s.sessionHash = 0, "" // stale values from a prior OpenComic must never be read (see CloseComic's guard)
	return img, err
}

// UnindexedComicPath returns fileName's on-disk path inside folderPath --
// mirrors CoverPath, for a caller decoding an unindexed comic's own
// first page as a cover.
func (s *State) UnindexedComicPath(folderPath, fileName string) string {
	libraryRoot := filepath.Dir(s.libraryDir)
	return filepath.Join(libraryRoot, folderPath, fileName)
}

// SetUnindexedRead marks an unindexed comic read locally: read flag plus
// last page, left pending so ComicsInFolder pushes it once indexed.
func (s *State) SetUnindexedRead(hash string, numPages int) error {
	if err := s.progress.SetRead(hash, true); err != nil {
		return err
	}
	if numPages > 0 {
		return s.progress.SetCurrentPage(hash, numPages-1)
	}
	return nil
}

// ClearUnindexedProgress drops an unindexed comic's local progress, back to
// never-opened -- nothing to push, since library.ydb defaults to unread.
func (s *State) ClearUnindexedProgress(hash string) error {
	return s.progress.Delete(hash)
}

// FindComicInFolder looks up a comic by library-relative folder path and
// file name (see yacreader.DB.FindComicInFolder), also returning
// library.ydb's own spelling of its folder path.
func (s *State) FindComicInFolder(folderPath, fileName string) (c yacreader.Comic, realFolderPath string, ok bool, err error) {
	c, ok, err = s.db.FindComicInFolder(folderPath, fileName)
	if err != nil || !ok {
		return c, "", ok, err
	}
	realFolderPath, err = s.db.FolderPath(c.FolderID)
	return c, realFolderPath, err == nil, err
}

// ComicArchivePath returns the on-disk archive path of the indexed comic
// with the given hash. ok is false if library.ydb has no such comic.
func (s *State) ComicArchivePath(hash string) (string, bool, error) {
	folderPath, fileName, ok, err := s.db.ComicArchivePath(hash)
	if err != nil || !ok {
		return "", false, err
	}
	libraryRoot := filepath.Dir(s.libraryDir)
	return filepath.Join(libraryRoot, folderPath, fileName), true, nil
}

// CoverPath returns hash's expected cover thumbnail path. Callers must
// still check the file exists (a rescan may not have generated one yet).
func (s *State) CoverPath(hash string) string {
	return yacreader.CoverPath(s.libraryDir, hash)
}

// SetRead marks c read or unread from the grid, without opening a
// Session: adopts library.ydb's fresh current-page value if nothing local
// is pending, applies the toggle, then pushes the result back to
// library.ydb. Marking read additionally advances the current page to
// c's true last page -- read and page progress are otherwise decoupled
// (SetRead alone never touches current_page), which left a comic marked
// read from the grid still resuming wherever it was last left rather
// than at the end. Marking unread leaves the current page untouched;
// clearing progress there is a separate concern.
func (s *State) SetRead(c yacreader.Comic, read bool) error {
	if err := comic.AdoptIfNotPending(s.progress, c.Hash, c.CurrentPage, c.Read); err != nil {
		return err
	}
	if err := s.progress.SetRead(c.Hash, read); err != nil {
		return err
	}
	if read && c.NumPages > 0 {
		if err := s.progress.SetCurrentPage(c.Hash, c.NumPages-1); err != nil {
			return err
		}
	}
	return comic.Checkpoint(s.progress, s.writer, c.Hash)
}

// ClearProgress resets c's read status and current page back to their
// defaults (unread, page 0). Distinct from SetRead(c, false), which
// leaves the current page untouched: here the point is specifically to clear
// all progress, not just the read flag. Uses comic.CheckpointReset, not
// Checkpoint, so HasBeenOpened is reset too.
func (s *State) ClearProgress(c yacreader.Comic) error {
	if err := comic.AdoptIfNotPending(s.progress, c.Hash, c.CurrentPage, c.Read); err != nil {
		return err
	}
	if err := s.progress.SetRead(c.Hash, false); err != nil {
		return err
	}
	if err := s.progress.SetCurrentPage(c.Hash, 0); err != nil {
		return err
	}
	return comic.CheckpointReset(s.progress, s.writer, c.Hash)
}

// SetFolderRead marks every comic inside folderID or any of its
// descendant folders read or unread, in one bulk statement
// (Writer.MarkFolderRead) rather than looping SetRead/ClearProgress
// (which each cost a separate round trip -- fine for a single grid
// click, but a folder of even a few hundred comics marked that way took
// several seconds and stalled the UI for the duration). Any of those
// comics' local progress rows are then invalidated too
// (progress.Store.ClearPending): the bulk write already made library.ydb
// authoritative for them, so a leftover locally-pending row from an
// earlier interrupted session must not later override it (see
// AdoptIfNotPending, and ClearPending's own doc comment).
func (s *State) SetFolderRead(folderID int64, read bool) error {
	path, err := s.db.FolderPath(folderID)
	if err != nil {
		return err
	}
	if err := s.writer.MarkFolderRead(path, read); err != nil {
		return err
	}

	comics, err := s.db.ComicsInFolderSubtree(folderID)
	if err != nil {
		return err
	}
	hashes := make([]string, len(comics))
	for i, c := range comics {
		hashes[i] = c.Hash
	}
	return s.progress.ClearPending(hashes)
}

// OpenComic opens c's archive for reading and returns its current page's
// decoded pixels. The absolute path is built from c.FolderID's real
// on-disk folder path (via yacreader.DB.FolderPath, not c.Path -- see its
// doc comment for why that column can't be trusted) joined with
// c.FileName, resolved from libraryDir's parent, the directory containing
// the .yacreaderlibrary folder. Only one comic can be open at a time --
// opening a second one without closing the first would leak the first
// Session's archive handle, so it's an error instead.
func (s *State) OpenComic(c yacreader.Comic) (image.Image, error) {
	if s.session != nil {
		return nil, fmt.Errorf("a comic is already open (close it first)")
	}
	folderPath, err := s.db.FolderPath(c.FolderID)
	if err != nil {
		return nil, err
	}
	libraryRoot := filepath.Dir(s.libraryDir)
	path := filepath.Join(libraryRoot, folderPath, c.FileName)
	sess, err := comic.Open(path, c.Hash, c.CurrentPage, c.Read, s.progress, s.writer)
	if err != nil {
		return nil, err
	}
	s.applyDisplayCap(sess)
	// sess commits even if the page fails to decode (ErrPageLoadFailed) --
	// only comic.Open itself failing is fatal. Otherwise s.session would
	// stay nil after a tolerated failure, tripping the "already open"
	// guard above with no way to CloseComic.
	img, err := sess.CurrentPageImage()
	if err != nil && !errors.Is(err, comic.ErrPageLoadFailed) {
		sess.Close()
		return nil, err
	}
	s.session = sess
	s.sessionFolderID = c.FolderID
	s.sessionHash = c.Hash
	return img, err
}

// NextPage/PrevPage/SetCurrentPage/PageCount/CurrentPage/PeekPage/MarkRead
// delegate to the currently open comic.Session (see OpenComic) -- only
// ever called by the Reader view while a comic is open, so there is no
// open-comic guard here, matching Session's own "caller's responsibility"
// contract. PeekPage fetches a page's pixels (a two-page spread's
// companion page) without moving CurrentPage or touching progress.
// MarkRead lets the Reader view force the read flag when a spread's
// visible pages include the comic's true last page but SetCurrentPage's
// own last-page check didn't fire (see internal/reader's turnToSpread).
func (s *State) NextPage() (image.Image, error)            { return s.session.NextPage() }
func (s *State) PrevPage() (image.Image, error)            { return s.session.PrevPage() }
func (s *State) SetCurrentPage(i int) (image.Image, error) { return s.session.SetCurrentPage(i) }
func (s *State) PeekPage(i int) (image.Image, error)       { return s.session.PeekPage(i) }
func (s *State) PageCount() int                            { return s.session.PageCount() }
func (s *State) CurrentPage() int                          { return s.session.CurrentPage() }
func (s *State) MarkRead() error                           { return s.session.MarkRead() }
func (s *State) IsAnimatedPage(i int) bool                 { return s.session.IsAnimatedPage(i) }
func (s *State) AnimatedPageBytes(i int) ([]byte, error)   { return s.session.AnimatedPageBytes(i) }

// HasOpenComic reports whether a comic session is open -- the delegating
// methods above panic without one.
func (s *State) HasOpenComic() bool { return s.session != nil }

// SetDisplayCap forwards to the open session, if any, and remembers the
// cap for the next one (see applyDisplayCap).
func (s *State) SetDisplayCap(w, h int) {
	s.capMu.Lock()
	s.capW, s.capH = w, h
	s.capMu.Unlock()
	if s.session != nil {
		s.session.SetDisplayCap(w, h)
	}
}

// CloseComic closes the currently open comic (no-op if none open),
// checkpoints to library.ydb, bumps folder_resume up the ancestor chain,
// and clears the session.
func (s *State) CloseComic() error {
	if s.session == nil {
		return nil
	}
	err := s.session.Close()
	skipResume := s.sessionSkipFolderResume
	folderID, hash := s.sessionFolderID, s.sessionHash
	s.session, s.sessionSkipFolderResume = nil, false
	if !skipResume {
		_ = s.bumpFolderResume(folderID, hash)
	}
	return err
}

// bumpFolderResume marks hash's comic as the most-recently-touched child
// at folderID and every ancestor up to root. Error swallowed by
// CloseComic -- best-effort, like Session.Close's own Checkpoint call.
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

// FolderResumeChild returns folderPath's saved resume pointer, if any.
func (s *State) FolderResumeChild(folderPath string) (isFolder bool, key string, ok bool, err error) {
	kind, key, ok, err := s.progress.GetFolderResume(s.libraryDir, folderPath)
	if err != nil || !ok {
		return false, "", ok, err
	}
	return kind == progress.ResumeKindFolder, key, true, nil
}

// MangaMode returns hash's effective manga setting (see progress.Store.MangaMode).
func (s *State) MangaMode(hash, folderPath string) (bool, error) {
	return s.progress.MangaMode(hash, s.libraryDir, folderPath)
}

// MangaFolders returns the folder paths whose manga default is on.
func (s *State) MangaFolders() (map[string]bool, error) {
	return s.progress.MangaFolders(s.libraryDir)
}

func (s *State) SetComicMangaMode(hash string, enabled bool) error {
	return s.progress.SetComicMangaMode(hash, enabled)
}

// SetFolderMangaMode sets folderPath's default and clears overrides for hashes.
func (s *State) SetFolderMangaMode(folderPath string, enabled bool, hashes []string) error {
	return s.progress.SetFolderMangaMode(s.libraryDir, folderPath, enabled, hashes)
}
