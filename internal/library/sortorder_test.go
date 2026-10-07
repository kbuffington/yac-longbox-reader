package library

import (
	"reflect"
	"testing"

	"longbox-reader/engine/localscan"
	"longbox-reader/engine/yacreader"
)

// sortFixture: folders B (added 20), A (added 10), plus unindexed folder
// U; comics "Issue 2" (added 300, read), "Issue 10" (100), "Issue 1"
// (200), plus unindexed "Issue 5.cbz".
func sortFixture() ([]*Node, []yacreader.Comic, localscan.Result) {
	root := &Node{Folder: yacreader.Folder{ID: 1, Name: "root", Path: "/"}}
	root.Children = []*Node{
		{Folder: yacreader.Folder{ID: 2, Name: "B", Path: "/B", Added: 20}},
		{Folder: yacreader.Folder{ID: 3, Name: "A", Path: "/A", Added: 10}},
	}
	comics := []yacreader.Comic{
		{Hash: "i2", FileName: "Issue 2", Added: 300, Read: true},
		{Hash: "i10", FileName: "Issue 10", Added: 100},
		{Hash: "i1", FileName: "Issue 1", Added: 200},
	}
	scan := localscan.Result{Dirs: []string{"U"}, Files: []localscan.ScannedFile{{Name: "Issue 5.cbz", Hash: "i5"}}}
	return []*Node{root}, comics, scan
}

func itemNames(items []gridItem) []string {
	var names []string
	for _, it := range items {
		switch {
		case it.folder != nil:
			names = append(names, it.folder.Name)
		case it.unindexedComic != nil:
			names = append(names, it.unindexedComic.Name)
		default:
			names = append(names, it.comic.FileName)
		}
	}
	return names
}

func TestBuildSortedItems_Orders(t *testing.T) {
	path, comics, scan := sortFixture()
	cases := []struct {
		order       sortOrder
		unreadFirst bool
		want        []string
	}{
		{sortAZ, false, []string{"A", "B", "U", "Issue 1", "Issue 2", "Issue 5.cbz", "Issue 10"}},
		{sortZA, false, []string{"U", "B", "A", "Issue 10", "Issue 5.cbz", "Issue 2", "Issue 1"}},
		{sortAddedOldestFirst, false, []string{"A", "B", "U", "Issue 10", "Issue 1", "Issue 2", "Issue 5.cbz"}},
		{sortAddedNewestFirst, false, []string{"U", "B", "A", "Issue 5.cbz", "Issue 2", "Issue 1", "Issue 10"}},
		// unreadFirst groups comics before the order applies; folders unaffected.
		{sortZA, true, []string{"U", "B", "A", "Issue 10", "Issue 5.cbz", "Issue 1", "Issue 2"}},
		{sortAddedNewestFirst, true, []string{"U", "B", "A", "Issue 5.cbz", "Issue 1", "Issue 10", "Issue 2"}},
	}
	for _, tc := range cases {
		got := itemNames(buildSortedItems(path, comics, scan, tc.order, tc.unreadFirst, false, false))
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("order %s, unreadFirst %v:\n got  %v\n want %v", sortOptions[tc.order], tc.unreadFirst, got, tc.want)
		}
	}
}

func TestSortOrder_UnknownDatesFallBackToAZ(t *testing.T) {
	if !sortAddedNewestFirst.less("A", "B", 0, 0) || sortAddedNewestFirst.less("B", "A", 0, 0) {
		t.Error("equal added dates should fall back to A-Z")
	}
}
