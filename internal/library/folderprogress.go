package library

import "longbox-reader/engine/yacreader"

// folderProgress is a folder's recursive read-completion: complete and
// total are the read and total issue counts across the folder's entire
// subtree (its own direct comics plus every descendant folder's,
// transitively) -- a subfolder contributes its actual issue counts, not
// a single all-or-nothing unit, and partial progress on a comic never
// contributes partial credit (only ComicCounts.Read, fully-read comics,
// counts).
type folderProgress struct {
	complete, total int
}

func (p folderProgress) fraction() float64 {
	if p.total == 0 {
		return 0
	}
	return float64(p.complete) / float64(p.total)
}

// visible mirrors progressFraction's HasBeenOpened check for comics: a
// folder with nothing inside, or nothing yet complete, has no progress
// worth showing a bar for.
func (p folderProgress) visible() bool {
	return p.complete > 0
}

// computeFolderProgress walks root's subtree once, returning every
// folder's progress keyed by ID -- a single traversal of the in-memory
// tree combined with one aggregate query's worth of counts, rather than
// a query per folder, so this stays cheap even for large libraries.
func computeFolderProgress(root *Node, counts map[int64]yacreader.ComicCounts) map[int64]folderProgress {
	result := make(map[int64]folderProgress)
	var walk func(n *Node) folderProgress
	walk = func(n *Node) folderProgress {
		c := counts[n.ID]
		p := folderProgress{complete: c.Read, total: c.Total}
		for _, child := range n.Children {
			childProgress := walk(child)
			p.complete += childProgress.complete
			p.total += childProgress.total
		}
		result[n.ID] = p
		return p
	}
	walk(root)
	return result
}
