package library

import "time"

// libraryFilter is the toolbar filter dropdown's selection -- order
// matches filterOptions, so a selected index converts directly.
type libraryFilter int

const (
	filterEverything libraryFilter = iota
	filterUnread
	filterRead
	filterCurrentlyReading
	filterRecentlyAdded
	filterRecentlyRead
)

var filterOptions = []string{"Everything", "Unread", "Read", "Currently Reading", "Recently Added", "Recently Read"}

// recentWindow is how far back Recently Added/Recently Read reach.
const recentWindow = 30 * 24 * time.Hour

// itemFilter decides which grid items a libraryFilter keeps. progress is
// View.folderProgress (recursive read counts by folder ID); cutoff is the
// Unix time before which a date isn't "recent".
type itemFilter struct {
	filter   libraryFilter
	progress map[int64]folderProgress
	cutoff   int64
}

func newItemFilter(f libraryFilter, progress map[int64]folderProgress, now time.Time) itemFilter {
	return itemFilter{filter: f, progress: progress, cutoff: now.Add(-recentWindow).Unix()}
}

func (f itemFilter) passes(item gridItem) bool {
	switch {
	case f.filter == filterEverything:
		return true
	case item.folder != nil:
		return f.folderPasses(item.folder)
	case item.unindexedComic != nil:
		return f.unindexedPasses(item.unindexedComic)
	default:
		return f.comicPasses(item)
	}
}

// folderPasses: Unread/Read go by the folder's whole subtree; Currently
// Reading and Recently Read always keep folders; Recently Added uses the
// folder's own added date when known. An unindexed folder has no counts
// or date, so it's kept by everything but Read.
func (f itemFilter) folderPasses(n *Node) bool {
	if n.Unindexed {
		return f.filter != filterRead
	}
	p := f.progress[n.ID]
	switch f.filter {
	case filterUnread:
		return p.complete < p.total
	case filterRead:
		return p.total > 0 && p.complete == p.total
	case filterRecentlyAdded:
		return n.Added == 0 || n.Added >= f.cutoff
	default:
		return true
	}
}

func (f itemFilter) comicPasses(item gridItem) bool {
	c := item.comic
	switch f.filter {
	case filterUnread:
		return !c.Read
	case filterRead:
		return c.Read
	case filterCurrentlyReading:
		return c.HasBeenOpened && !c.Read
	case filterRecentlyAdded:
		return c.Added >= f.cutoff
	case filterRecentlyRead:
		return c.LastTimeOpened >= f.cutoff
	}
	return true
}

// unindexedPasses: an unindexed comic is newer than anything indexed, so
// it counts as recently added; it has no read date.
func (f itemFilter) unindexedPasses(c *UnindexedComic) bool {
	switch f.filter {
	case filterUnread:
		return !c.Read
	case filterRead:
		return c.Read
	case filterCurrentlyReading:
		return c.HasProgress && !c.Read
	case filterRecentlyAdded:
		return true
	case filterRecentlyRead:
		return false
	}
	return true
}

// apply returns the items f keeps, in order.
func (f itemFilter) apply(items []gridItem) []gridItem {
	if f.filter == filterEverything {
		return items
	}
	kept := make([]gridItem, 0, len(items))
	for _, item := range items {
		if f.passes(item) {
			kept = append(kept, item)
		}
	}
	return kept
}
