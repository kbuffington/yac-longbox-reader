package library

import (
	"math"

	"fyne.io/fyne/v2"

	"longbox-reader/engine/archive"
)

// sortOrder is the toolbar sort dropdown's selection -- order matches
// sortOptions, so a selected index converts directly. Applies to folders
// and comics alike; unreadFirst still groups comics ahead of it.
type sortOrder int

const (
	sortAZ sortOrder = iota
	sortZA
	sortAddedOldestFirst
	sortAddedNewestFirst
)

var sortOptions = []string{"A-Z", "Z-A", "Date Added (recent last)", "Date Added (recent first)"}

// sortIcon (an up arrow beside a down arrow) labels the sort dropdown for
// every option. Open chevron heads, but drawn as filled thin shapes (one
// path each, so overlaps don't cancel), not strokes: the dropdown's tint
// only recolors fills.
var sortIcon = fyne.NewStaticResource("librarySortArrows.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16"><path fill="#000000" d="M4 2H5V15H4Z"/><path fill="#000000" d="M4.85 1.55L1.15 5.25L0.45 4.55L4.15 0.85Z"/><path fill="#000000" d="M4.15 1.55L7.85 5.25L8.55 4.55L4.85 0.85Z"/><path fill="#000000" d="M11 1H12V14H11Z"/><path fill="#000000" d="M11.85 14.45L8.15 10.75L7.45 11.45L11.15 15.15Z"/><path fill="#000000" d="M11.15 14.45L14.85 10.75L15.55 11.45L11.85 15.15Z"/></svg>`))

func sortIcons() []fyne.Resource {
	icons := make([]fyne.Resource, len(sortOptions))
	for i := range icons {
		icons[i] = sortIcon
	}
	return icons
}

// less orders two items by name and added date under o. Unknown dates
// (0, older schemas) sort as oldest; unindexed items pass math.MaxInt64,
// since they're newer than anything YACReaderLibrary has indexed. Date
// ties fall back to A-Z.
func (o sortOrder) less(nameA, nameB string, addedA, addedB int64) bool {
	switch o {
	case sortZA:
		return archive.NaturalLess(nameB, nameA)
	case sortAddedOldestFirst:
		if addedA != addedB {
			return addedA < addedB
		}
	case sortAddedNewestFirst:
		if addedA != addedB {
			return addedA > addedB
		}
	}
	return archive.NaturalLess(nameA, nameB)
}

func nodeAdded(n *Node) int64 {
	if n.Unindexed {
		return math.MaxInt64
	}
	return n.Added
}

func (e comicEntry) added() int64 {
	if e.real != nil {
		return e.real.Added
	}
	return math.MaxInt64
}
