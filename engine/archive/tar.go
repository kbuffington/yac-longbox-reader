package archive

import (
	"archive/tar"
	"fmt"
	"io"
	"os"
	"sort"
)

type tarPageEntry struct {
	name   string
	offset int64 // of the entry's data in the file
	size   int64
}

type tarArchive struct {
	f       *os.File
	entries []tarPageEntry
}

// OpenTar opens a .cbt (tar) archive at path. Tar stores entries
// uncompressed and contiguously, so one header scan records each page's
// data offset and PageBytes is a plain ReadAt (concurrency-safe).
func OpenTar(path string) (Archive, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open cbt: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("open cbt: %w", err)
	}
	var entries []tarPageEntry
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("read cbt index: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg || !isImageName(hdr.Name) {
			continue
		}
		// tar.Reader reads f directly (no buffering), so after Next the
		// file position is the start of this entry's data.
		offset, err := f.Seek(0, io.SeekCurrent)
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("read cbt index: %w", err)
		}
		if hdr.Size < 0 || offset+hdr.Size > st.Size() {
			f.Close()
			return nil, fmt.Errorf("read cbt index: entry %q extends past end of file", hdr.Name)
		}
		entries = append(entries, tarPageEntry{name: hdr.Name, offset: offset, size: hdr.Size})
	}
	sort.Slice(entries, func(i, j int) bool {
		return NaturalLess(entries[i].name, entries[j].name)
	})
	return &tarArchive{f: f, entries: entries}, nil
}

func (a *tarArchive) Pages() []Page {
	pages := make([]Page, len(a.entries))
	for i, e := range a.entries {
		pages[i] = Page{Name: e.name, Size: e.size}
	}
	return pages
}

func (a *tarArchive) PageBytes(i int) ([]byte, error) {
	if i < 0 || i >= len(a.entries) {
		return nil, fmt.Errorf("page index %d out of range", i)
	}
	e := a.entries[i]
	data := make([]byte, e.size)
	if _, err := a.f.ReadAt(data, e.offset); err != nil {
		return nil, fmt.Errorf("read page %q: %w", e.name, err)
	}
	return data, nil
}

func (a *tarArchive) Close() error { return a.f.Close() }
