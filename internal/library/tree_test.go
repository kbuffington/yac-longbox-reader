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
