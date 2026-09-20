package yacreader

import (
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestComputeHash_KnownVector(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	got, err := ComputeHash(path)
	if err != nil {
		t.Fatalf("ComputeHash() error = %v", err)
	}
	want := "aaf4c61ddcc5e8a2dabede0f3b482cd9aea9434d5" // sha1("hello") + len("hello")
	if got != want {
		t.Errorf("ComputeHash() = %q, want %q", got, want)
	}
}

// TestComputeHash_LargerThanReadWindow_HashesOnlyFirstWindowButFullSize
// locks in the easiest part of this to get backwards: only the first
// pseudoHashReadSize bytes feed the hash, but the FULL file size (not
// the truncated read length) is what gets appended.
func TestComputeHash_LargerThanReadWindow_HashesOnlyFirstWindowButFullSize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.bin")

	data := make([]byte, pseudoHashReadSize+100)
	for i := range data {
		data[i] = byte(i)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	got, err := ComputeHash(path)
	if err != nil {
		t.Fatalf("ComputeHash() error = %v", err)
	}

	sum := sha1.Sum(data[:pseudoHashReadSize])
	want := hex.EncodeToString(sum[:]) + strconv.Itoa(len(data))
	if got != want {
		t.Errorf("ComputeHash() = %q, want %q (hash of only the first %d bytes, full file size appended)", got, want, pseudoHashReadSize)
	}
}

func TestComputeHash_EmptyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.bin")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	got, err := ComputeHash(path)
	if err != nil {
		t.Fatalf("ComputeHash() error = %v", err)
	}
	sum := sha1.Sum(nil)
	want := hex.EncodeToString(sum[:]) + "0"
	if got != want {
		t.Errorf("ComputeHash() = %q, want %q", got, want)
	}
}

func TestComputeHash_MissingFile_ReturnsError(t *testing.T) {
	if _, err := ComputeHash(filepath.Join(t.TempDir(), "does-not-exist.cbz")); err == nil {
		t.Error("ComputeHash() error = nil, want non-nil for a missing file")
	}
}
