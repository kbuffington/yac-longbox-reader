package library

import (
	"testing"

	"longbox-reader/engine/yacreader"
)

func TestBuildTree_LinksChildrenAndFindsRoot(t *testing.T) {
	folders := []yacreader.Folder{
		{ID: 1, ParentID: 1, Name: "root", Path: "/"},
		{ID: 2, ParentID: 1, Name: "Image", Path: "/Image"},
		{ID: 3, ParentID: 2, Name: "Saga", Path: "/Image/Saga"},
	}
	root, err := BuildTree(folders)
	if err != nil {
		t.Fatalf("BuildTree() error = %v", err)
	}
	if root.ID != 1 {
		t.Fatalf("root.ID = %d, want 1", root.ID)
	}
	if len(root.Children) != 1 || root.Children[0].ID != 2 {
		t.Fatalf("root.Children = %+v, want one child with ID 2", root.Children)
	}
	image := root.Children[0]
	if len(image.Children) != 1 || image.Children[0].ID != 3 {
		t.Fatalf("Image's children = %+v, want one child with ID 3", image.Children)
	}
}

func TestBuildTree_NoRoot_ReturnsError(t *testing.T) {
	folders := []yacreader.Folder{
		{ID: 1, ParentID: 2, Name: "a", Path: "/a"},
		{ID: 2, ParentID: 1, Name: "b", Path: "/b"},
	}
	if _, err := BuildTree(folders); err == nil {
		t.Fatal("BuildTree() error = nil, want non-nil (no self-referential root)")
	}
}

func TestBuildTree_OrphanFolder_ReturnsError(t *testing.T) {
	folders := []yacreader.Folder{
		{ID: 1, ParentID: 1, Name: "root", Path: "/"},
		{ID: 2, ParentID: 99, Name: "orphan", Path: "/orphan"},
	}
	if _, err := BuildTree(folders); err == nil {
		t.Fatal("BuildTree() error = nil, want non-nil (parent 99 doesn't exist)")
	}
}

func TestBuildTree_EmptyInput_ReturnsError(t *testing.T) {
	if _, err := BuildTree(nil); err == nil {
		t.Fatal("BuildTree(nil) error = nil, want non-nil")
	}
}

func TestFindPathChain_ResolvesNestedFolder(t *testing.T) {
	folders := []yacreader.Folder{
		{ID: 1, ParentID: 1, Name: "root", Path: "/"},
		{ID: 2, ParentID: 1, Name: "Image", Path: "/Image"},
		{ID: 3, ParentID: 2, Name: "Saga", Path: "/Image/Saga"},
	}
	root, err := BuildTree(folders)
	if err != nil {
		t.Fatalf("BuildTree() error = %v", err)
	}
	chain := FindPathChain(root, "/Image/Saga")
	if len(chain) != 3 {
		t.Fatalf("len(chain) = %d, want 3 (root, Image, Saga)", len(chain))
	}
	if chain[0].ID != 1 || chain[1].ID != 2 || chain[2].ID != 3 {
		t.Errorf("chain IDs = [%d %d %d], want [1 2 3]", chain[0].ID, chain[1].ID, chain[2].ID)
	}
}

func TestFindPathChain_ResolvesRootItself(t *testing.T) {
	folders := []yacreader.Folder{{ID: 1, ParentID: 1, Name: "root", Path: "/"}}
	root, err := BuildTree(folders)
	if err != nil {
		t.Fatalf("BuildTree() error = %v", err)
	}
	chain := FindPathChain(root, "/")
	if len(chain) != 1 || chain[0].ID != 1 {
		t.Fatalf("chain = %+v, want just the root", chain)
	}
}

func TestFindPathChain_UnknownPath_ReturnsNil(t *testing.T) {
	folders := []yacreader.Folder{
		{ID: 1, ParentID: 1, Name: "root", Path: "/"},
		{ID: 2, ParentID: 1, Name: "Image", Path: "/Image"},
	}
	root, err := BuildTree(folders)
	if err != nil {
		t.Fatalf("BuildTree() error = %v", err)
	}
	if chain := FindPathChain(root, "/does-not-exist"); chain != nil {
		t.Errorf("FindPathChain() = %+v, want nil for an unknown path", chain)
	}
}

func TestChildFolderPath(t *testing.T) {
	cases := []struct {
		parentPath, name, want string
	}{
		{"/", "Saga", "/Saga"},
		{"/Saga", "Deluxe", "/Saga/Deluxe"},
		{"/Saga/Deluxe", "Annuals", "/Saga/Deluxe/Annuals"},
	}
	for _, c := range cases {
		if got := childFolderPath(c.parentPath, c.name); got != c.want {
			t.Errorf("childFolderPath(%q, %q) = %q, want %q", c.parentPath, c.name, got, c.want)
		}
	}
}
