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

// ErrPageLoadFailed wraps a page decode/archive-read failure -- distinct
// from SetCurrentPage/PeekPage's other failure modes (progress
// persistence, checkpoint push).
var ErrPageLoadFailed = errors.New("page failed to load")

// Session represents one open comic: its pages, current position, and
// the prefetch cache backing fast navigation. Session methods are not
// safe for concurrent use — call them from a single goroutine (e.g. a
// UI's event/main thread).
type Session struct {
	hash       string
	arc        archive.Archive
	progress   *progress.Store
	writer     *yacreader.Writer
	cache      *cache.LRU
	prefetch   *cache.Prefetcher
	displayCap *displayCap
	current    int
	read       bool // mirrors the Progress Store's row; see SetCurrentPage's auto-unmark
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
	dc := &displayCap{}
	pf := cache.NewPrefetcher(pageDecoder{arc: arc, cap: dc}, c, 2)

	s := &Session{hash: hash, arc: arc, progress: store, writer: writer, cache: c, prefetch: pf, displayCap: dc, current: current, read: read}
	s.prefetchForward(current)
	return s, nil
}

// PageCount opens path just long enough to report its page count, then
// closes it -- cheaper than a full Session since listing entries never
// decodes page data. Errors on zero readable pages, like Open.
func PageCount(path string) (int, error) {
	arc, err := openArchive(path)
	if err != nil {
		return 0, err
	}
	defer arc.Close()
	n := len(arc.Pages())
	if n == 0 {
		return 0, fmt.Errorf("no readable pages in archive: %s", path)
	}
	return n, nil
}

// DecodeCoverPage opens path, decodes its first page as a cover
// thumbnail, and closes it again -- for a comic library.ydb hasn't
// indexed yet, so has no covers/<hash>.jpg. Uses decodeArchivePage, same
// as Session, so pixels match what actually opening it would show.
func DecodeCoverPage(path string) (image.Image, error) {
	arc, err := openArchive(path)
	if err != nil {
		return nil, err
	}
	defer arc.Close()
	if len(arc.Pages()) == 0 {
		return nil, fmt.Errorf("no readable pages in archive: %s", path)
	}
	img, err := decodeArchivePage(arc, 0, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	return img, nil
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
	if !archive.IsComicArchive(path) {
		return nil, fmt.Errorf("unsupported comic archive type: %s", path)
	}
	return archive.Open(path) // by content: .cbz/.cbr/.pdf are sometimes misnamed
}

// decodeArchivePage fetches page i's raw bytes from arc and decodes them
// into pixels, at full native resolution. This is the one place archive
// I/O and image decoding are combined -- both pageDecoder.DecodePage
// (the Prefetcher's background path, which additionally downscales to
// the current displayCap afterward -- see SetDisplayCap) and
// Session.pageImage's synchronous on-demand fallback go through it. A
// prefetch-sourced cache hit is therefore NOT always pixel-identical to
// an on-demand decode of the same page: prefetch-sourced entries may be
// downscaled to fit the reader window, while on-demand decodes never
// are. Archives implementing archive.PageRenderer (PDF) skip the byte
// round-trip and render straight into the maxW x maxH box (0,0 = their
// default); byte-decoded pages ignore the box.
func decodeArchivePage(arc archive.Archive, i, maxW, maxH int) (image.Image, error) {
	if r, ok := arc.(archive.PageRenderer); ok {
		img, err := r.PageImage(i, maxW, maxH)
		if err != nil {
			return nil, fmt.Errorf("render page %d: %w", i, err)
		}
		return img, nil
	}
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

type pageDecoder struct {
	arc archive.Archive
	cap *displayCap
}

func (d pageDecoder) PageCount() int { return len(d.arc.Pages()) }

func (d pageDecoder) DecodePage(i int) (image.Image, error) {
	w, h := d.cap.get()
	img, err := decodeArchivePage(d.arc, i, w, h)
	if err != nil {
		return nil, err
	}
	if w > 0 && h > 0 {
		img = downscaleToFit(img, w, h)
	}
	return img, nil
}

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
	if isAnimatedPageName(s.arc.Pages()[i].Name) {
		return s.animatedPagePlaceholder(i)
	}
	if img, ok := s.cache.Get(i); ok {
		return img, nil
	}
	w, h := s.displayCap.get()
	img, err := decodeArchivePage(s.arc, i, w, h)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrPageLoadFailed, err)
	}
	s.cache.Put(i, img)
	return img, nil
}

// prefetchForward kicks off background decoding of the pages ahead of i.
// It never prefetches backward -- "warmth" behind the current page comes
// entirely from the LRU cache's capacity, not from active prefetching.
// GIF-classified pages are excluded: they're never decoded into the
// cache at all (see pageImage), so asking the Prefetcher to attempt one
// would just waste an archive read every navigation for nothing.
func (s *Session) prefetchForward(i int) {
	total := len(s.arc.Pages())
	var pages []int
	for p := i + 1; p <= i+lookahead; p++ {
		if p < 0 || p >= total {
			continue
		}
		if isAnimatedPageName(s.arc.Pages()[p].Name) {
			continue
		}
		pages = append(pages, p)
	}
	s.prefetch.Ahead(pages)
}

// SetCurrentPage moves to page i, returning its decoded pixels. s.current
// only advances once the position is durably persisted -- regardless of
// whether the page decoded (a decode failure returns ErrPageLoadFailed
// but still advances position). Reaching the last page auto-marks read;
// navigating away auto-unmarks. s.read mirrors the Store to skip
// redundant SetRead/Checkpoint calls.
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
