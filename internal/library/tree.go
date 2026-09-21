// Package library implements the Fyne UI's library-browsing screen:
// turning the Engine's flat folder list into a navigable tree, and the
// grid/tile widgets that render it.
package library

import (
	"fmt"

	"longbox-reader/engine/yacreader"
)

// Node is one folder in the library tree, with its children already
// linked -- built once from the flat list yacreader.DB.FolderTree()
// returns, since the Engine doesn't expose a tree structure directly.
type Node struct {
	yacreader.Folder
	Children []*Node
	// Unindexed marks a folder engine/localscan found on disk with no
	// matching row in library.ydb's folder table -- Folder.ID/ParentID
	// are always zero here and must never be used for a DB lookup
	// (FolderComicCounts, ComicsInFolder, FolderResumeChild, etc.). Node
	// identity for selection/child-memory purposes uses Path instead of
	// ID for exactly this reason -- see view.go's keyOf/folderChildMemory.
	Unindexed bool
}

// BuildTree links folders (as returned by yacreader.DB.FolderTree()) into
// a tree and returns its root. The root is identified by the
// self-referential parentId == id convention library.ydb uses (there is
// no dedicated "is root" column) -- see
// docs/superpowers/specs/2026-08-03-fyne-ui-design.md's Data flow section.
func BuildTree(folders []yacreader.Folder) (*Node, error) {
	nodes := make(map[int64]*Node, len(folders))
	for _, f := range folders {
		nodes[f.ID] = &Node{Folder: f}
	}

	var root *Node
	for _, f := range folders {
		n := nodes[f.ID]
		if f.ParentID == f.ID {
			root = n
			continue
		}
		parent, ok := nodes[f.ParentID]
		if !ok {
			return nil, fmt.Errorf("folder %d (%q) has parentId %d, which is not in the folder list", f.ID, f.Name, f.ParentID)
		}
		parent.Children = append(parent.Children, n)
	}
	if root == nil {
		return nil, fmt.Errorf("no root folder found (no folder with parentId == id) among %d folders", len(folders))
	}
	return root, nil
}

// childFolderPath builds a synthetic (Unindexed) child folder's Path from
// its parent's Path and its own name -- mirrors the "/" root-normalization
// query.go's subtreePathPrefix already does for the same reason (root's
// own Path is "/", not ""), so a synthetic child of the root doesn't end
// up double-slashed.
func childFolderPath(parentPath, name string) string {
	if parentPath == "/" {
		return "/" + name
	}
	return parentPath + "/" + name
}

// FindPathChain returns the chain of nodes from root down to (and
// including) the folder whose Path equals target, or nil if no folder in
// the tree has that path -- the caller's cue to fall back to a default
// (e.g. the root) rather than treat this as an error, since the target
// folder having been deleted, moved, or renamed since it was last
// recorded is an expected, non-exceptional case.
func FindPathChain(root *Node, target string) []*Node {
	if root.Path == target {
		return []*Node{root}
	}
	for _, c := range root.Children {
		if chain := FindPathChain(c, target); chain != nil {
			return append([]*Node{root}, chain...)
		}
	}
	return nil
}

// findNode returns the node at path within root's tree, or nil if none
// matches -- FindPathChain's last element, for a caller that only needs
// the target node itself, not the whole ancestor chain.
func findNode(root *Node, path string) *Node {
	chain := FindPathChain(root, path)
	if chain == nil {
		return nil
	}
	return chain[len(chain)-1]
}

// remapPath rebuilds oldPath's *Node chain against newRoot, a freshly
// rebuilt tree, so a folder-tree refetch doesn't leave v.path holding
// stale Node objects. Trailing synthetic (Unindexed) segments aren't in
// library.ydb's folder table, so they're kept as-is after the real
// prefix. Falls back to newRoot alone if the deepest real folder no
// longer exists (renamed/moved/deleted since it was entered).
func remapPath(newRoot *Node, oldPath []*Node) []*Node {
	realEnd := len(oldPath)
	for i, n := range oldPath {
		if n.Unindexed {
			realEnd = i
			break
		}
	}
	if realEnd == 0 {
		return oldPath
	}
	chain := FindPathChain(newRoot, oldPath[realEnd-1].Path)
	if chain == nil {
		return []*Node{newRoot}
	}
	return append(chain, oldPath[realEnd:]...)
}
