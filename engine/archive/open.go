package archive

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Magic numbers at the start of each format. Zip also covers the empty-
// archive and spanned-archive signatures.
var (
	zipMagics     = [][]byte{[]byte("PK\x03\x04"), []byte("PK\x05\x06"), []byte("PK\x07\x08")}
	rarMagic      = []byte("Rar!\x1a\x07") // RAR 4 and 5 share this prefix
	pdfMagic      = []byte("%PDF-")
	sevenZipMagic = []byte("7z\xbc\xaf\x27\x1c")
	// tarMagic sits at tarMagicOffset (ustar header); pre-POSIX v7 tars
	// lack it and fall back to the extension.
	tarMagic = []byte("ustar")
)

const tarMagicOffset = 257

// Open opens a comic archive by its content, not its extension -- comic
// files are sometimes misnamed (a zip saved as .cbr, or vice versa).
// Content it doesn't recognize falls back to the extension's opener, so
// the error still names the expected format.
func Open(path string) (Archive, error) {
	head, err := readHead(path, tarMagicOffset+len(tarMagic))
	if err != nil {
		return nil, fmt.Errorf("open comic archive: %w", err)
	}
	switch {
	case hasAnyPrefix(head, zipMagics):
		return OpenZip(path)
	case bytes.HasPrefix(head, rarMagic):
		return OpenRar(path)
	case bytes.HasPrefix(head, pdfMagic):
		return OpenPdf(path)
	case bytes.HasPrefix(head, sevenZipMagic):
		return Open7z(path)
	case len(head) > tarMagicOffset && bytes.HasPrefix(head[tarMagicOffset:], tarMagic):
		return OpenTar(path)
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf":
		return OpenPdf(path)
	case ".cbr":
		return OpenRar(path)
	case ".cb7":
		return Open7z(path)
	case ".cbt":
		return OpenTar(path)
	}
	return OpenZip(path)
}

func readHead(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, n)
	read, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	return buf[:read], nil
}

func hasAnyPrefix(b []byte, prefixes [][]byte) bool {
	for _, p := range prefixes {
		if bytes.HasPrefix(b, p) {
			return true
		}
	}
	return false
}
