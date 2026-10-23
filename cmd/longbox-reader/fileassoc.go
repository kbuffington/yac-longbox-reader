package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"longbox-reader/internal/fileassoc"
)

// registerFileTypes lists this exe under "Open with" for comic archives and .pdf
// on every launch, so a moved exe re-points it (last launched wins). Never
// touches the default app -- that's the user's call. Best-effort; skips
// `go run` temp exes.
func registerFileTypes() {
	if !fileassoc.Supported {
		return
	}
	reg, err := fileassoc.New()
	if err != nil || isTempExe() {
		return
	}
	for _, g := range []fileassoc.Group{fileassoc.Comics, fileassoc.PDF} {
		if st, err := reg.Status(g); err == nil && st == fileassoc.On {
			continue
		}
		if err := reg.Enable(g); err != nil {
			fmt.Fprintln(os.Stderr, "register file types:", err)
		}
	}
}

func isTempExe() bool {
	exe, err := os.Executable()
	if err != nil {
		return true
	}
	rel, err := filepath.Rel(os.TempDir(), exe)
	return err == nil && !strings.HasPrefix(rel, "..")
}
