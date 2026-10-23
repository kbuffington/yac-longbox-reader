// genarchives writes ../sample.cbt, ../sample.cb7 and their corrupt.*
// counterparts from sample.cbz's pages (plus a ComicInfo.xml and a
// directory, which openers must skip). No 7z tool needed: the .cb7 is
// hand-assembled with the uncompressed Copy coder, all files in one
// folder (one stream, like a solid archive). Run from
// engine/archive/testdata/genarchives: go run .
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
	"log"
	"math/rand"
	"os"
	"unicode/utf16"
)

type entry struct {
	name string
	data []byte
}

func main() {
	entries := readZip("../sample.cbz")
	entries = append(entries, entry{"ComicInfo.xml", []byte("<ComicInfo></ComicInfo>")})

	write("../sample.cbt", buildTar(entries))
	write("../sample.cb7", build7z(entries))

	rng := rand.New(rand.NewSource(7))
	garbage := make([]byte, 600)
	rng.Read(garbage)
	write("../corrupt.cbt", garbage)
	write("../corrupt.cb7", append([]byte("7z\xbc\xaf\x27\x1c"), garbage[:200]...))
}

func readZip(path string) []entry {
	r, err := zip.OpenReader(path)
	if err != nil {
		log.Fatal(err)
	}
	defer r.Close()
	var out []entry
	for _, f := range r.File { // stored out of natural order on purpose
		rc, err := f.Open()
		if err != nil {
			log.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			log.Fatal(err)
		}
		out = append(out, entry{f.Name, data})
	}
	return out
}

func buildTar(entries []entry) []byte {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	must(tw.WriteHeader(&tar.Header{Name: "extras/", Typeflag: tar.TypeDir, Mode: 0o755, Format: tar.FormatUSTAR}))
	for _, e := range entries {
		must(tw.WriteHeader(&tar.Header{Name: e.name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(e.data)), Format: tar.FormatUSTAR}))
		_, err := tw.Write(e.data)
		must(err)
	}
	must(tw.Close())
	return buf.Bytes()
}

// build7z lays out: 32-byte signature header, packed data (the files
// concatenated -- Copy coder), then the plain (unencoded) header.
func build7z(entries []entry) []byte {
	var packed []byte
	for _, e := range entries {
		packed = append(packed, e.data...)
	}

	var h bytes.Buffer
	h.WriteByte(0x01) // kHeader
	h.WriteByte(0x04) // kMainStreamsInfo

	h.WriteByte(0x06) // kPackInfo
	h.Write(num(0))   // packPos
	h.Write(num(1))   // numPackStreams
	h.WriteByte(0x09) // kSize
	h.Write(num(uint64(len(packed))))
	h.WriteByte(0x00) // kEnd

	h.WriteByte(0x07) // kUnPackInfo
	h.WriteByte(0x0B) // kFolder
	h.Write(num(1))   // numFolders
	h.WriteByte(0x00) // not external
	h.Write(num(1))   // numCoders
	h.WriteByte(0x01) // simple coder, 1-byte codec id
	h.WriteByte(0x00) // Copy
	h.WriteByte(0x0C) // kCodersUnPackSize
	h.Write(num(uint64(len(packed))))
	h.WriteByte(0x00) // kEnd

	h.WriteByte(0x08) // kSubStreamsInfo
	h.WriteByte(0x0D) // kNumUnPackStream
	h.Write(num(uint64(len(entries))))
	h.WriteByte(0x09) // kSize: all but the last (implied)
	for _, e := range entries[:len(entries)-1] {
		h.Write(num(uint64(len(e.data))))
	}
	h.WriteByte(0x0A) // kCRC
	h.WriteByte(0x01) // all defined
	for _, e := range entries {
		binary.Write(&h, binary.LittleEndian, crc32.ChecksumIEEE(e.data))
	}
	h.WriteByte(0x00) // kEnd (SubStreamsInfo)
	h.WriteByte(0x00) // kEnd (MainStreamsInfo)

	h.WriteByte(0x05) // kFilesInfo
	h.Write(num(uint64(len(entries))))
	var names bytes.Buffer
	names.WriteByte(0x00) // not external
	for _, e := range entries {
		for _, u := range utf16.Encode([]rune(e.name)) {
			binary.Write(&names, binary.LittleEndian, u)
		}
		binary.Write(&names, binary.LittleEndian, uint16(0))
	}
	h.WriteByte(0x11) // kName
	h.Write(num(uint64(names.Len())))
	h.Write(names.Bytes())
	h.WriteByte(0x00) // kEnd (FilesInfo)
	h.WriteByte(0x00) // kEnd (Header)

	header := h.Bytes()
	var start [20]byte
	binary.LittleEndian.PutUint64(start[0:], uint64(len(packed))) // next header offset, after packed data
	binary.LittleEndian.PutUint64(start[8:], uint64(len(header)))
	binary.LittleEndian.PutUint32(start[16:], crc32.ChecksumIEEE(header))

	var out bytes.Buffer
	out.WriteString("7z\xbc\xaf\x27\x1c")
	out.Write([]byte{0x00, 0x04}) // format version
	binary.Write(&out, binary.LittleEndian, crc32.ChecksumIEEE(start[:]))
	out.Write(start[:])
	out.Write(packed)
	out.Write(header)
	return out.Bytes()
}

// num encodes 7z's variable-length NUMBER: single byte below 0x80,
// otherwise 0xFF plus 8 little-endian bytes (always valid).
func num(v uint64) []byte {
	if v < 0x80 {
		return []byte{byte(v)}
	}
	b := make([]byte, 9)
	b[0] = 0xFF
	binary.LittleEndian.PutUint64(b[1:], v)
	return b
}

func write(path string, data []byte) {
	must(os.WriteFile(path, data, 0o644))
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
