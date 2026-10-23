package archive

import (
	"fmt"
	"io"
	"sort"

	"github.com/bodgit/sevenzip"
)

type sevenZipArchive struct {
	r     *sevenzip.ReadCloser
	pages []Page
	files []*sevenzip.File
}

// Open7z opens a .cb7 (7z) archive at path. Solid archives (7z's default)
// decompress one stream for all pages: sevenzip pools a reader per stream
// at its last offset, so reading forward is cheap but a backward jump
// re-decompresses from the stream's start.
func Open7z(path string) (Archive, error) {
	r, err := sevenzip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("open cb7: %w", err)
	}
	var files []*sevenzip.File
	for _, f := range r.File {
		if f.FileInfo().IsDir() || !isImageName(f.Name) {
			continue
		}
		files = append(files, f)
	}
	sort.Slice(files, func(i, j int) bool {
		return NaturalLess(files[i].Name, files[j].Name)
	})
	pages := make([]Page, len(files))
	for i, f := range files {
		pages[i] = Page{Name: f.Name, Size: int64(f.UncompressedSize)}
	}
	return &sevenZipArchive{r: r, pages: pages, files: files}, nil
}

func (a *sevenZipArchive) Pages() []Page { return a.pages }

// PageBytes is safe for concurrent use (sevenzip.File.Open is).
func (a *sevenZipArchive) PageBytes(i int) ([]byte, error) {
	if i < 0 || i >= len(a.files) {
		return nil, fmt.Errorf("page index %d out of range", i)
	}
	rc, err := a.files[i].Open()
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

func (a *sevenZipArchive) Close() error { return a.r.Close() }
