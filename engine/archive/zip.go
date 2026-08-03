package archive

import (
	"archive/zip"
	"fmt"
	"io"
	"sort"
)

type zipArchive struct {
	r     *zip.ReadCloser
	pages []Page
	files []*zip.File
}

// OpenZip opens a .cbz (zip) archive at path.
func OpenZip(path string) (Archive, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open cbz: %w", err)
	}
	var files []*zip.File
	for _, f := range r.File {
		if !isImageName(f.Name) {
			continue
		}
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool {
		return naturalLess(files[i].Name, files[j].Name)
	})
	pages := make([]Page, len(files))
	for i, f := range files {
		pages[i] = Page{Name: f.Name, Size: int64(f.UncompressedSize64)}
	}
	return &zipArchive{r: r, pages: pages, files: files}, nil
}

func (z *zipArchive) Pages() []Page { return z.pages }

func (z *zipArchive) PageBytes(i int) ([]byte, error) {
	if i < 0 || i >= len(z.files) {
		return nil, fmt.Errorf("page index %d out of range", i)
	}
	rc, err := z.files[i].Open()
	if err != nil {
		return nil, fmt.Errorf("open page %d: %w", i, err)
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("read page %d: %w", i, err)
	}
	return data, nil
}

func (z *zipArchive) Close() error { return z.r.Close() }
