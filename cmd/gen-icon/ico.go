package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"

	"github.com/fogleman/gg"
)

// icoImage is one size's already-PNG-encoded image data, ready to pack
// into a .ico's image data section.
type icoImage struct {
	size int
	png  []byte
}

func encodePNG(dc *gg.Context) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, dc.Image()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeICO packs images into a single Windows .ico file at path. Modern
// ICO directory entries can reference PNG-compressed image data
// directly (rather than the classic uncompressed BMP/DIB format), which
// every version of Windows this app targets (Vista+) accepts -- so no
// separate BMP encoder is needed here. See
// https://en.wikipedia.org/wiki/ICO_(file_format) for the ICONDIR /
// ICONDIRENTRY layout this follows.
func writeICO(path string, images []icoImage) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	var header bytes.Buffer
	// ICONDIR: reserved(2)=0, type(2)=1 (icon), count(2)=N
	binary.Write(&header, binary.LittleEndian, uint16(0))
	binary.Write(&header, binary.LittleEndian, uint16(1))
	binary.Write(&header, binary.LittleEndian, uint16(len(images)))

	dataOffset := uint32(6 + 16*len(images)) // ICONDIR + all ICONDIRENTRYs
	var entries bytes.Buffer
	for _, img := range images {
		dim := byte(img.size)
		if img.size >= 256 {
			dim = 0 // 0 means 256 in the ICONDIRENTRY width/height byte fields
		}
		binary.Write(&entries, binary.LittleEndian, dim)                  // width
		binary.Write(&entries, binary.LittleEndian, dim)                  // height
		binary.Write(&entries, binary.LittleEndian, byte(0))              // color count (0 = no palette)
		binary.Write(&entries, binary.LittleEndian, byte(0))              // reserved
		binary.Write(&entries, binary.LittleEndian, uint16(1))            // color planes
		binary.Write(&entries, binary.LittleEndian, uint16(32))           // bits per pixel
		binary.Write(&entries, binary.LittleEndian, uint32(len(img.png))) // image data size
		binary.Write(&entries, binary.LittleEndian, dataOffset)           // offset from file start
		dataOffset += uint32(len(img.png))
	}

	if _, err := header.WriteTo(f); err != nil {
		return err
	}
	if _, err := entries.WriteTo(f); err != nil {
		return err
	}
	for _, img := range images {
		if _, err := f.Write(img.png); err != nil {
			return err
		}
	}
	return nil
}
