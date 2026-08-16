package library

import (
	"testing"

	"longbox-reader/engine/yacreader"
)

// node builds a *Node for tests without needing a real yacreader.Folder
// fixture -- only ID and Children matter to computeFolderProgress.
func node(id int64, children ...*Node) *Node {
	return &Node{Folder: yacreader.Folder{ID: id}, Children: children}
}

func TestComputeFolderProgress_FolderA_TenIssuesFiveRead(t *testing.T) {
	root := node(1)
	counts := map[int64]yacreader.ComicCounts{1: {Total: 10, Read: 5}}

	got := computeFolderProgress(root, counts)

	if frac := got[1].fraction(); frac != 0.5 {
		t.Errorf("Folder A fraction = %v, want 0.5", frac)
	}
}

func TestComputeFolderProgress_FolderB_ChildFolderNotFullyRead(t *testing.T) {
	// B has one child folder; that child's issues aren't all read.
	child := node(2)
	root := node(1, child)
	counts := map[int64]yacreader.ComicCounts{2: {Total: 3, Read: 1}}

	got := computeFolderProgress(root, counts)

	if frac := got[1].fraction(); frac != 0 {
		t.Errorf("Folder B fraction = %v, want 0", frac)
	}
	if got[1].visible() {
		t.Error("Folder B visible() = true, want false: a 0% folder shouldn't show a bar at all")
	}
}

func TestComputeFolderProgress_FolderC_MixedFoldersAndIssues(t *testing.T) {
	// C has 2 child folders (first fully read, second not at all) and 2
	// of its own directly-contained issues, both read -- 3 of 4 units
	// complete = 75%.
	fullyRead := node(2)
	notRead := node(3)
	root := node(1, fullyRead, notRead)
	counts := map[int64]yacreader.ComicCounts{
		1: {Total: 2, Read: 2},
		2: {Total: 5, Read: 5},
		3: {Total: 4, Read: 0},
	}

	got := computeFolderProgress(root, counts)

	if frac := got[1].fraction(); frac != 0.75 {
		t.Errorf("Folder C fraction = %v, want 0.75", frac)
	}
}

func TestComputeFolderProgress_PartialIssueProgressDoesNotCount(t *testing.T) {
	// Read only reflects fully-read issues; a comic with in-progress
	// (but not finished) reading isn't reflected in ComicCounts.Read at
	// all, so this is really just confirming the fraction only ever
	// looks at Read vs Total, not any notion of partial credit.
	root := node(1)
	counts := map[int64]yacreader.ComicCounts{1: {Total: 4, Read: 0}}

	got := computeFolderProgress(root, counts)

	if frac := got[1].fraction(); frac != 0 {
		t.Errorf("fraction = %v, want 0 (no fully-read issues)", frac)
	}
}

func TestComputeFolderProgress_EmptyFolder_ZeroFractionNotVisible(t *testing.T) {
	root := node(1)
	counts := map[int64]yacreader.ComicCounts{}

	got := computeFolderProgress(root, counts)

	p := got[1]
	if p.fraction() != 0 {
		t.Errorf("fraction = %v, want 0", p.fraction())
	}
	if p.visible() {
		t.Error("visible = true, want false for an empty folder")
	}
}

func TestComputeFolderProgress_NestedThreeLevelsDeep(t *testing.T) {
	// grandchild fully read -> child (1 folder unit) is 100% -> root (1
	// folder unit) is 100%.
	grandchild := node(3)
	child := node(2, grandchild)
	root := node(1, child)
	counts := map[int64]yacreader.ComicCounts{3: {Total: 2, Read: 2}}

	got := computeFolderProgress(root, counts)

	if frac := got[1].fraction(); frac != 1 {
		t.Errorf("root fraction = %v, want 1", frac)
	}
	if frac := got[2].fraction(); frac != 1 {
		t.Errorf("child fraction = %v, want 1", frac)
	}
}

func TestComputeFolderProgress_ResultCoversEveryNodeInTree(t *testing.T) {
	child := node(2)
	root := node(1, child)

	got := computeFolderProgress(root, map[int64]yacreader.ComicCounts{})

	if _, ok := got[1]; !ok {
		t.Error("result missing root")
	}
	if _, ok := got[2]; !ok {
		t.Error("result missing child")
	}
}
