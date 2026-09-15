// Package comic ties together archive access, decoded-page caching,
// and persisted reading progress behind a single facade type.
package comic

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // decoders for the page formats archive.isImageName recognizes that Go's stdlib supports directly
	_ "image/png"
	"path/filepath"
	"strings"
	"time"

	"longbox-reader/engine/archive"
	"longbox-reader/engine/cache"
	"longbox-reader/engine/progress"
	"longbox-reader/engine/yacreader"
)

const (
	lookahead  = 4
	lookbehind = 2

	checkpointRetries    = 2
	checkpointRetryDelay = 250 * time.Millisecond
)

// ErrPageLoadFailed wraps a page decode/archive-read failure. Callers use
// errors.Is against it to tell "this page's pixels couldn't be produced"
// apart from SetCurrentPage/PeekPage's other failure modes (progress
// persistence, checkpoint push), which a UI needs to handle differently.
var ErrPageLoadFailed = errors.New("page failed to load")

// Session represents one open comic: its pages, current position, and
// the prefetch cache backing fast navigation. Session methods are not
// safe for concurrent use — call them from a single goroutine (e.g. a
// UI's event/main thread).
type Session struct {
	hash     string
	arc      archive.Archive
	progress *progress.Store
	writer   *yacreader.Writer
	cache    *cache.LRU
	prefetch *cache.Prefetcher
	current  int
	read     bool // mirrors the Progress Store's row; see SetCurrentPage's auto-unmark
}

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

	if err := AdoptIfNotPending(store, hash, yacCurrentPage, yacRead); err != nil {
		arc.Close()
		return nil, err
	}

	current := 0
	read := false
	rec, ok, err := store.Get(hash)
	if err != nil {
		arc.Close()
		return nil, fmt.Errorf("get progress for %q: %w", hash, err)
	}
	if ok {
		current = rec.CurrentPage
		read = rec.Read
	}
	if current < 0 || current >= len(arc.Pages()) {
		current = 0
	}

	c := cache.NewLRU(lookahead + lookbehind + 1)
	pf := cache.NewPrefetcher(pageDecoder{arc}, c, 2)

	s := &Session{hash: hash, arc: arc, progress: store, writer: writer, cache: c, prefetch: pf, current: current, read: read}
	s.prefetchForward(current)
	return s, nil
}

// AdoptIfNotPending checks whether hash has a local change that hasn't yet
// been pushed to library.ydb (see progress.Store.IsPending). If not, it
// adopts yacCurrentPage/yacRead as hash's new local state via SetSynced --
// this is the same "trust library.ydb's fresh value unless something local
// is still pending" rule Open applies when opening a comic, extracted so a
// caller that needs the identical guarantee without opening a Session (a
// UI's grid read/unread toggle, which writes progress without opening the
// archive) can reuse it instead of re-deriving the logic.
func AdoptIfNotPending(store *progress.Store, hash string, yacCurrentPage int, yacRead bool) error {
	pending, err := store.IsPending(hash)
	if err != nil {
		return fmt.Errorf("check pending progress for %q: %w", hash, err)
	}
	if !pending {
		if err := store.SetSynced(hash, yacCurrentPage, yacRead); err != nil {
			return fmt.Errorf("sync progress for %q: %w", hash, err)
		}
	}
	return nil
}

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

	if err := retryOnBusy(func() error { return writer.WriteProgress(hash, rec.CurrentPage, rec.Read) }); err != nil {
		return fmt.Errorf("checkpoint %q: write progress: %w", hash, err)
	}
	if err := store.SetSynced(hash, rec.CurrentPage, rec.Read); err != nil {
		return fmt.Errorf("checkpoint %q: mark synced: %w", hash, err)
	}
	return nil
}

// CheckpointReset pushes hash's progress back to library.ydb as fully
// reset (first page, unread, not-yet-opened) rather than whatever the
// local Progress Store currently holds, and marks the local record
// synced to match -- for the grid's "Mark as unread" clear-progress
// action (enginestate.State.ClearProgress).
func CheckpointReset(store *progress.Store, writer *yacreader.Writer, hash string) error {
	if writer == nil {
		return nil
	}

	if err := retryOnBusy(func() error { return writer.ResetProgress(hash) }); err != nil {
		return fmt.Errorf("checkpoint reset %q: write progress: %w", hash, err)
	}
	if err := store.SetSynced(hash, 0, false); err != nil {
		return fmt.Errorf("checkpoint reset %q: mark synced: %w", hash, err)
	}
	return nil
}

// retryOnBusy calls write, retrying up to checkpointRetries additional
// times (waiting checkpointRetryDelay between attempts) if it fails with
// errors.Is(err, yacreader.ErrLibraryBusy) -- any other failure (e.g.
// ErrComicNotFound) is not retried. Shared by Checkpoint/CheckpointReset,
// which differ only in what they write.
func retryOnBusy(write func() error) error {
	var writeErr error
	for attempt := 0; attempt <= checkpointRetries; attempt++ {
		if attempt > 0 {
			time.Sleep(checkpointRetryDelay)
		}
		writeErr = write()
		if writeErr == nil || !errors.Is(writeErr, yacreader.ErrLibraryBusy) {
			break
		}
	}
	return writeErr
}

func openArchive(path string) (archive.Archive, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".cbz":
		return archive.OpenZip(path)
	case ".cbr":
		return archive.OpenRar(path)
	default:
		return nil, fmt.Errorf("unsupported comic archive type: %s", path)
	}
}

// decodeArchivePage fetches page i's raw bytes from arc and decodes them
// into pixels. This is the one place archive I/O and image decoding are
// combined -- both pageDecoder (the Prefetcher's background path) and
// Session.pageImage's synchronous on-demand fallback go through it, so
// a cache hit and a cache miss both end up with identically-decoded
// pixels.
func decodeArchivePage(arc archive.Archive, i int) (image.Image, error) {
	data, err := arc.PageBytes(i)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode page %d: %w", i, err)
	}
	return img, nil
}

type pageDecoder struct{ arc archive.Archive }

func (d pageDecoder) PageCount() int                        { return len(d.arc.Pages()) }
func (d pageDecoder) DecodePage(i int) (image.Image, error) { return decodeArchivePage(d.arc, i) }

func (s *Session) PageCount() int   { return len(s.arc.Pages()) }
func (s *Session) CurrentPage() int { return s.current }

// CurrentPageImage returns the decoded pixels of the current page,
// serving from cache when available.
func (s *Session) CurrentPageImage() (image.Image, error) {
	return s.pageImage(s.current)
}

// pageImage returns page i's decoded pixels, serving from cache when the
// prefetcher has already gotten to it. A cache miss (e.g. a random seek
// via the progress bar, ahead of where forward-only prefetch has
// reached) decodes synchronously and populates the cache for next time.
func (s *Session) pageImage(i int) (image.Image, error) {
	if img, ok := s.cache.Get(i); ok {
		return img, nil
	}
	img, err := decodeArchivePage(s.arc, i)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	s.cache.Put(i, img)
	return img, nil
}

// prefetchForward kicks off background decoding of the pages ahead of i.
// It never prefetches backward -- "warmth" behind the current page comes
// entirely from the LRU cache's capacity, not from active prefetching.
func (s *Session) prefetchForward(i int) {
	var pages []int
	for p := i + 1; p <= i+lookahead; p++ {
		pages = append(pages, p)
	}
	s.prefetch.Ahead(pages)
}

// SetCurrentPage moves to page i, returning its decoded pixels. s.current
// never advances ahead of what's durably persisted in the Progress Store:
// it is only updated after the current-page write has been committed --
// regardless of whether the page's image itself decoded successfully (a
// decode failure is reported via the returned error, wrapping
// ErrPageLoadFailed, but does not block position tracking; see that
// sentinel's doc comment). Reaching the last page automatically marks the
// comic read; navigating away from it (to any other page, having
// previously reached it) automatically clears that flag again -- the read
// status always reflects whether the last page is the one actually on
// screen, independent of whether that page's pixels rendered. If marking/
// unmarking the comic read fails, that's a best-effort step reported via
// the returned error, but the already-successfully-decoded page data (if
// any) is still returned rather than discarded.
//
// s.read mirrors the Store's own value so ordinary navigation through
// the bulk of an unread comic never issues a redundant SetRead/
// Checkpoint round trip -- only an actual read->unread or unread->read
// transition does.
func (s *Session) SetCurrentPage(i int) (image.Image, error) {
	if i < 0 || i >= s.PageCount() {
		return nil, fmt.Errorf("page index %d out of range (0-%d)", i, s.PageCount()-1)
	}
	data, loadErr := s.pageImage(i)
	if err := s.progress.SetCurrentPage(s.hash, i); err != nil {
		return nil, fmt.Errorf("persist current page %d: %w", i, err)
	}
	s.current = i
	switch {
	case i == s.PageCount()-1:
		if err := s.progress.SetRead(s.hash, true); err != nil {
			s.prefetchForward(i)
			return data, fmt.Errorf("mark comic read: %w", err)
		}
		s.read = true
		if err := Checkpoint(s.progress, s.writer, s.hash); err != nil {
			s.prefetchForward(i)
			return data, fmt.Errorf("checkpoint after auto mark read: %w", err)
		}
	case s.read:
		if err := s.progress.SetRead(s.hash, false); err != nil {
			s.prefetchForward(i)
			return data, fmt.Errorf("mark comic unread: %w", err)
		}
		s.read = false
		if err := Checkpoint(s.progress, s.writer, s.hash); err != nil {
			s.prefetchForward(i)
			return data, fmt.Errorf("checkpoint after auto mark unread: %w", err)
		}
	}
	s.prefetchForward(i)
	return data, loadErr
}

// PeekPage returns page i's decoded pixels without changing the session's
// current page or persisted progress -- unlike SetCurrentPage/NextPage/
// PrevPage, which all move s.current and persist it. Used to fetch a
// two-page spread's companion page for display only (see
// internal/reader's turnToSpread).
func (s *Session) PeekPage(i int) (image.Image, error) {
	if i < 0 || i >= s.PageCount() {
		return nil, fmt.Errorf("page index %d out of range (0-%d)", i, s.PageCount()-1)
	}
	return s.pageImage(i)
}

func (s *Session) NextPage() (image.Image, error) { return s.SetCurrentPage(s.current + 1) }
func (s *Session) PrevPage() (image.Image, error) { return s.SetCurrentPage(s.current - 1) }

// MarkRead/MarkUnread let the user override read status regardless of
// current page position, then attempt a checkpoint push to library.ydb
// (unlike Close, a failed checkpoint here IS returned as an error -- but
// the local state change is never rolled back). Both keep s.read in sync
// with the override so a subsequent SetCurrentPage's own auto-mark/
// auto-unmark logic keeps working from an accurate starting point.
func (s *Session) MarkRead() error {
	if err := s.progress.SetRead(s.hash, true); err != nil {
		return err
	}
	s.read = true
	return Checkpoint(s.progress, s.writer, s.hash)
}

func (s *Session) MarkUnread() error {
	if err := s.progress.SetRead(s.hash, false); err != nil {
		return err
	}
	s.read = false
	return Checkpoint(s.progress, s.writer, s.hash)
}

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
