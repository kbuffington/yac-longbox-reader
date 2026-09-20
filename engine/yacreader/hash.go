package yacreader

import (
	"crypto/sha1"
	"encoding/hex"
	"io"
	"os"
	"strconv"
)

// pseudoHashReadSize is how many leading bytes YACReaderLibrary hashes
// -- 512 KiB, matching library_creator.cpp's pseudoHash.
const pseudoHashReadSize = 512 * 1024

// ComputeHash reproduces YACReaderLibrary's comic-hash algorithm
// (YACReaderLibrary/library_creator.cpp's pseudoHash, unchanged since at
// least 2017): SHA-1 of the file's first 512 KiB (fewer if the file is
// smaller), lowercase hex, followed by the file's total size in decimal
// -- hash then size, no separator. Not a full-file hash -- replicating
// YACReaderLibrary's exact tradeoff, not improving on it, since the
// point is producing the same hash it would for the same file.
func ComputeHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", err
	}

	h := sha1.New()
	if _, err := io.Copy(h, io.LimitReader(f, pseudoHashReadSize)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)) + strconv.FormatInt(info.Size(), 10), nil
}
