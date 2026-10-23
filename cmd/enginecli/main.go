package main

import (
	"flag"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strconv"

	"longbox-reader/engine/comic"
	"longbox-reader/engine/progress"
	"longbox-reader/engine/yacreader"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}
	switch os.Args[1] {
	case "list":
		runList(os.Args[2:])
	case "page":
		runPage(os.Args[2:])
	default:
		usage()
		os.Exit(1)
	}
}

func usage() {
	fmt.Println("usage:")
	fmt.Println("  enginecli list <path-to-library.ydb>")
	fmt.Println("  enginecli page <path-to-comic.cbz-cbr-cb7-cbt-or-pdf> <page-index> <output-file.png>")
	fmt.Println("  enginecli page --library <path-to-library.ydb> <library-relative-comic-path> <page-index> <output-file.png>")
	fmt.Println(`    (the relative path is the one 'list' prints, e.g. "/Saga/Saga 01.cbz")`)
	fmt.Println("    (output is always PNG-encoded, regardless of the source page's original format)")
}

func runList(args []string) {
	fs := flag.NewFlagSet("list", flag.ExitOnError)
	fs.Parse(args)
	if fs.NArg() < 1 {
		usage()
		os.Exit(1)
	}
	db, err := yacreader.Open(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	defer db.Close()

	folders, err := db.FolderTree()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	for _, f := range folders {
		comics, err := db.ComicsInFolder(f.ID)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error listing", f.Path, ":", err)
			continue
		}
		fmt.Printf("%s (%d comics)\n", f.Path, len(comics))
		for _, c := range comics {
			fmt.Printf("  %s -> %s [hash=%s pages=%d currentPage=%d read=%v]\n",
				c.FileName, c.Path, c.Hash, c.NumPages, c.CurrentPage, c.Read)
		}
	}
}

// runPage has two modes:
//   - a bare archive path: opens it directly, with no YACReader-sourced
//     progress to import and no library.ydb to write back to (hash is a
//     fixed placeholder, writer is nil).
//   - "--library <ydb> <relative-path>": looks the comic up in
//     library.ydb first, so its real hash/currentPage/read get passed to
//     comic.Open and exercised through Session.Open's sync-aware progress
//     adoption, and opens a real *yacreader.Writer so Close's checkpoint
//     push is also exercised end-to-end — this is the mode that proves
//     both the YACReader -> Progress Store and Progress Store ->
//     library.ydb directions of the sync work.
func runPage(args []string) {
	fs := flag.NewFlagSet("page", flag.ExitOnError)
	library := fs.String("library", "", "path to library.ydb; look up hash/progress for the comic instead of using a placeholder")
	fs.Parse(args)
	if fs.NArg() < 3 {
		usage()
		os.Exit(1)
	}
	comicArg := fs.Arg(0)
	pageIndex, err := strconv.Atoi(fs.Arg(1))
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: invalid page index %q: %v\n", fs.Arg(1), err)
		os.Exit(1)
	}
	outPath := fs.Arg(2)

	store, err := progress.Open(filepath.Join(os.TempDir(), "enginecli-progress.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	defer store.Close()

	comicPath := comicArg
	hash := "enginecli-no-library"
	var yacCurrentPage int
	var yacRead bool
	var writer *yacreader.Writer

	if *library != "" {
		db, err := yacreader.Open(*library)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		defer db.Close()

		c, ok, err := db.FindComicByPath(comicArg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		if !ok {
			fmt.Fprintf(os.Stderr, "no comic found with path %q (use the path 'list' prints after \"->\")\n", comicArg)
			os.Exit(1)
		}
		libraryRoot := filepath.Dir(filepath.Dir(*library)) // parent of the .yacreaderlibrary folder
		comicPath = filepath.Join(libraryRoot, c.Path)
		hash = c.Hash
		yacCurrentPage = c.CurrentPage
		yacRead = c.Read

		w, err := yacreader.OpenWriter(*library)
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		defer w.Close()
		writer = w
	}

	sess, err := comic.Open(comicPath, hash, yacCurrentPage, yacRead, store, writer)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	defer sess.Close()

	img, err := sess.SetCurrentPage(pageIndex)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	out, err := os.Create(outPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error creating output file:", err)
		os.Exit(1)
	}
	defer out.Close()
	if err := png.Encode(out, img); err != nil {
		fmt.Fprintln(os.Stderr, "error writing output:", err)
		os.Exit(1)
	}
	bounds := img.Bounds()
	fmt.Printf("wrote page %d of %d to %s (%dx%d); hash=%s imported currentPage=%d read=%v\n",
		pageIndex, sess.PageCount(), outPath, bounds.Dx(), bounds.Dy(), hash, yacCurrentPage, yacRead)
}
