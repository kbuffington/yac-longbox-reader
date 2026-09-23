package library

import (
	"testing"
	"time"

	"longbox-reader/engine/yacreader"
)

func TestItemFilter(t *testing.T) {
	now := time.Unix(2_000_000_000, 0)
	recent := now.Add(-24 * time.Hour).Unix()
	old := now.Add(-60 * 24 * time.Hour).Unix()

	comic := func(read, opened bool, added, lastOpened int64) gridItem {
		return gridItem{comic: &yacreader.Comic{Read: read, HasBeenOpened: opened, Added: added, LastTimeOpened: lastOpened}}
	}
	folder := func(id int64, added int64) gridItem {
		return gridItem{folder: &Node{Folder: yacreader.Folder{ID: id, Added: added}}}
	}
	unindexed := func(read, progress bool) gridItem {
		return gridItem{unindexedComic: &UnindexedComic{Read: read, HasProgress: progress}}
	}
	progress := map[int64]folderProgress{
		1: {complete: 0, total: 3}, // unread
		2: {complete: 3, total: 3}, // read
		3: {complete: 1, total: 3}, // partial
		4: {complete: 0, total: 0}, // empty
	}

	cases := []struct {
		name   string
		filter libraryFilter
		item   gridItem
		want   bool
	}{
		{"everything keeps read comic", filterEverything, comic(true, true, old, old), true},
		{"unread keeps unread comic", filterUnread, comic(false, false, old, 0), true},
		{"unread drops read comic", filterUnread, comic(true, true, old, old), false},
		{"read keeps read comic", filterRead, comic(true, true, old, old), true},
		{"read drops in-progress comic", filterRead, comic(false, true, old, old), false},
		{"reading keeps in-progress comic", filterCurrentlyReading, comic(false, true, old, old), true},
		{"reading drops finished comic", filterCurrentlyReading, comic(true, true, old, old), false},
		{"reading drops unopened comic", filterCurrentlyReading, comic(false, false, old, 0), false},
		{"recently added keeps new comic", filterRecentlyAdded, comic(false, false, recent, 0), true},
		{"recently added drops old comic", filterRecentlyAdded, comic(false, false, old, 0), false},
		{"recently added drops undated comic", filterRecentlyAdded, comic(false, false, 0, 0), false},
		{"recently read keeps recent comic", filterRecentlyRead, comic(true, true, old, recent), true},
		{"recently read drops old read", filterRecentlyRead, comic(true, true, old, old), false},

		{"unread keeps unread folder", filterUnread, folder(1, 0), true},
		{"unread keeps partial folder", filterUnread, folder(3, 0), true},
		{"unread drops read folder", filterUnread, folder(2, 0), false},
		{"unread drops empty folder", filterUnread, folder(4, 0), false},
		{"read keeps read folder", filterRead, folder(2, 0), true},
		{"read drops partial folder", filterRead, folder(3, 0), false},
		{"read drops empty folder", filterRead, folder(4, 0), false},
		{"reading keeps any folder", filterCurrentlyReading, folder(2, 0), true},
		{"recently read keeps any folder", filterRecentlyRead, folder(1, old), true},
		{"recently added keeps new folder", filterRecentlyAdded, folder(1, recent), true},
		{"recently added drops old folder", filterRecentlyAdded, folder(1, old), false},
		{"recently added keeps undated folder", filterRecentlyAdded, folder(1, 0), true},

		{"unindexed folder kept by unread", filterUnread, gridItem{folder: &Node{Unindexed: true}}, true},
		{"unindexed folder dropped by read", filterRead, gridItem{folder: &Node{Unindexed: true}}, false},
		{"unindexed comic is recently added", filterRecentlyAdded, unindexed(false, false), true},
		{"unindexed comic never recently read", filterRecentlyRead, unindexed(true, true), false},
		{"unindexed in-progress is reading", filterCurrentlyReading, unindexed(false, true), true},
		{"unindexed read passes read", filterRead, unindexed(true, true), true},
	}
	for _, c := range cases {
		f := newItemFilter(c.filter, progress, now)
		if got := f.passes(c.item); got != c.want {
			t.Errorf("%s: passes = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestItemFilter_ApplyKeepsOrder(t *testing.T) {
	items := []gridItem{
		{comic: &yacreader.Comic{Hash: "a", Read: false}},
		{comic: &yacreader.Comic{Hash: "b", Read: true}},
		{comic: &yacreader.Comic{Hash: "c", Read: false}},
	}
	got := newItemFilter(filterUnread, nil, time.Now()).apply(items)
	if len(got) != 2 || got[0].comic.Hash != "a" || got[1].comic.Hash != "c" {
		t.Errorf("apply(unread) kept %d items, want a, c in order", len(got))
	}
}
