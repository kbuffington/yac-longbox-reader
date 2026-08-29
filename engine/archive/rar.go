package archive

import (
	"fmt"
	"io"
	"sort"

	"github.com/nwaples/rardecode/v2"
)

type rarPageEntry struct {
	name string
	size int64
}

type rarArchive struct {
	path    string
	entries []rarPageEntry
}

// OpenRar opens a .cbr (rar) archive at path.
func OpenRar(path string) (Archive, error) {
	r, err := rardecode.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open cbr: %w", err)
	}
	defer r.Close()

	var entries []rarPageEntry
	for {
		hdr, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read cbr index: %w", err)
		}
		if hdr.IsDir || !isImageName(hdr.Name) {
			continue
		}
		entries = append(entries, rarPageEntry{name: hdr.Name, size: hdr.UnPackedSize})
	}
	sort.Slice(entries, func(i, j int) bool {
		return NaturalLess(entries[i].name, entries[j].name)
	})
	return &rarArchive{path: path, entries: entries}, nil
}

func (a *rarArchive) Pages() []Page {
	pages := make([]Page, len(a.entries))
	for i, e := range a.entries {
		pages[i] = Page{Name: e.name, Size: e.size}
	}
	return pages
}

func (a *rarArchive) PageBytes(i int) ([]byte, error) {
	if i < 0 || i >= len(a.entries) {
		return nil, fmt.Errorf("page index %d out of range", i)
	}
	target := a.entries[i].name
	r, err := rardecode.OpenReader(a.path)
	if err != nil {
		return nil, fmt.Errorf("reopen cbr: %w", err)
	}
	defer r.Close()
	for {
		hdr, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("scan cbr: %w", err)
		}
		if hdr.Name != target {
			continue
		}
		data, err := io.ReadAll(r)
		if err != nil {
			return nil, fmt.Errorf("read page %q: %w", target, err)
		}
		return data, nil
	}
	return nil, fmt.Errorf("page %q not found", target)
}

func (a *rarArchive) Close() error { return nil }
