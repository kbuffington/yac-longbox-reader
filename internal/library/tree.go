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
