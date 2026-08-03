// Package comic ties together archive access, decoded-page caching,
// and persisted reading progress behind a single facade type.
package comic

import (
	"fmt"
	"path/filepath"
	"strings"

	"longbox-reader/engine/archive"
	"longbox-reader/engine/cache"
	"longbox-reader/engine/progress"
)

const (
	lookahead  = 3
	lookbehind = 2
)

// Session represents one open comic: its pages, current position, and
// the prefetch cache backing fast navigation.
type Session struct {
	hash     string
	arc      archive.Archive
	progress *progress.Store
	cache    *cache.LRU
	prefetch *cache.Prefetcher
	current  int
}

// Open opens the comic archive at path (identified by hash, the same
// content hash YACReaderLibrary computes). If this app has never seen
// this hash before, yacCurrentPage/yacRead seed the initial progress;
// after that, the app's own Progress Store is authoritative and this
// seed is ignored on subsequent opens. This is what fulfills the spec's
// "on first encounter, import YACReader's existing currentPage/read"
// requirement. yacCurrentPage must already be 0-based — callers get
// this from yacreader.Comic.CurrentPage, which has already converted it
// from YACReaderLibrary's 1-based on-disk column; do not pass the raw
// library.ydb value directly.
func Open(path, hash string, yacCurrentPage int, yacRead bool, store *progress.Store) (*Session, error) {
	if err := store.ImportIfMissing(hash, yacCurrentPage, yacRead); err != nil {
		return nil, fmt.Errorf("import progress for %q: %w", hash, err)
	}

	arc, err := openArchive(path)
	if err != nil {
		return nil, err
	}

	current := 0
	if rec, ok, err := store.Get(hash); err == nil && ok {
		current = rec.CurrentPage
	}
	if current < 0 || current >= len(arc.Pages()) {
		current = 0
	}

	c := cache.NewLRU(lookahead + lookbehind + 1)
	pf := cache.NewPrefetcher(pageDecoder{arc}, c, 2)

	s := &Session{hash: hash, arc: arc, progress: store, cache: c, prefetch: pf, current: current}
	s.prefetchAround(current)
	return s, nil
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

type pageDecoder struct{ arc archive.Archive }

func (d pageDecoder) PageCount() int                  { return len(d.arc.Pages()) }
func (d pageDecoder) PageBytes(i int) ([]byte, error) { return d.arc.PageBytes(i) }

func (s *Session) PageCount() int   { return len(s.arc.Pages()) }
func (s *Session) CurrentPage() int { return s.current }

// CurrentPageImage returns the decoded bytes of the current page,
// serving from cache when available.
func (s *Session) CurrentPageImage() ([]byte, error) {
	return s.pageImage(s.current)
}

func (s *Session) pageImage(i int) ([]byte, error) {
	if data, ok := s.cache.Get(i); ok {
		return data, nil
	}
	data, err := s.arc.PageBytes(i)
	if err != nil {
		return nil, err
	}
	s.cache.Put(i, data)
	return data, nil
}

func (s *Session) prefetchAround(i int) {
	var pages []int
	for p := i + 1; p <= i+lookahead; p++ {
		pages = append(pages, p)
	}
	s.prefetch.Ahead(pages)
}

// SetCurrentPage moves to page i, returning its decoded bytes. Reaching
// the last page automatically marks the comic read. s.current is only
// updated once the page has actually decoded successfully, so a failed
// decode can't leave in-memory state (CurrentPage()) ahead of what's
// persisted in the Progress Store.
func (s *Session) SetCurrentPage(i int) ([]byte, error) {
	if i < 0 || i >= s.PageCount() {
		return nil, fmt.Errorf("page index %d out of range (0-%d)", i, s.PageCount()-1)
	}
	data, err := s.pageImage(i)
	if err != nil {
		return nil, err
	}
	s.current = i
	if err := s.progress.SetCurrentPage(s.hash, i); err != nil {
		return nil, err
	}
	if i == s.PageCount()-1 {
		if err := s.progress.SetRead(s.hash, true); err != nil {
			return nil, err
		}
	}
	s.prefetchAround(i)
	return data, nil
}

func (s *Session) NextPage() ([]byte, error) { return s.SetCurrentPage(s.current + 1) }
func (s *Session) PrevPage() ([]byte, error) { return s.SetCurrentPage(s.current - 1) }

// MarkRead/MarkUnread let the user override read status regardless of
// current page position.
func (s *Session) MarkRead() error   { return s.progress.SetRead(s.hash, true) }
func (s *Session) MarkUnread() error { return s.progress.SetRead(s.hash, false) }

// Close closes the underlying archive. Known limitation, accepted for
// v1 (like the RAR solid-compression note above): in-flight prefetch
// goroutines from Prefetcher.Ahead aren't cancelled or waited on here,
// so a decode already in progress may still touch the archive briefly
// after Close returns. Low real risk (Go's I/O surfaces this as an
// error rather than corrupting anything, and prefetch errors are
// silently dropped), so this is left as-is unless real usage shows
// otherwise.
func (s *Session) Close() error { return s.arc.Close() }
