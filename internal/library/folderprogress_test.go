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

func TestComputeFolderProgress_LeafFolder_FractionIsOwnReadOverTotal(t *testing.T) {
	root := node(1)
	counts := map[int64]yacreader.ComicCounts{1: {Total: 10, Read: 5}}

	got := computeFolderProgress(root, counts)

	if frac := got[1].fraction(); frac != 0.5 {
		t.Errorf("fraction = %v, want 0.5", frac)
	}
}

// TestComputeFolderProgress_RecursiveSumAcrossNestedFolders is the
// primary acceptance test, built from the exact worked example given for
// this behavior: A contains child folders B and C; B has 10 issues (5
// read); C has 3 of its own issues (1 read) plus a nested folder D with
// 2 issues (both read). Every folder's fraction is its whole subtree's
// read-issue count over its whole subtree's total-issue count -- a
// subfolder is never just one all-or-nothing unit.
func TestComputeFolderProgress_RecursiveSumAcrossNestedFolders(t *testing.T) {
	d := node(4)
	c := node(3, d)
	b := node(2)
	a := node(1, b, c)
	counts := map[int64]yacreader.ComicCounts{
		2: {Total: 10, Read: 5},
		3: {Total: 3, Read: 1},
		4: {Total: 2, Read: 2},
	}

	got := computeFolderProgress(a, counts)

	cases := []struct {
		name                    string
		id                      int64
		wantComplete, wantTotal int
	}{
		{"D", 4, 2, 2},
		{"C", 3, 3, 5}, // C's own (1/3) + D's (2/2) = 3/5
		{"B", 2, 5, 10},
		{"A", 1, 8, 15}, // B's (5/10) + C's (3/5) = 8/15
	}
	for _, c := range cases {
		p := got[c.id]
		if p.complete != c.wantComplete || p.total != c.wantTotal {
			t.Errorf("%s = %d/%d, want %d/%d", c.name, p.complete, p.total, c.wantComplete, c.wantTotal)
		}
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
	// grandchild's issue counts bubble all the way up through child to
	// root, since neither child nor root has any issues of its own.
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
