<p align="center"><img src="cmd/longbox-reader/icon/icon-128.png" alt="Longbox Reader icon" width="96"></p>

# Longbox Reader

A fast, native desktop comic reader for very large libraries (10,000+ issues), built as a frontend on top of [YACReaderLibrary](https://www.yacreader.com/).

## Download

Get the latest Windows build from [Releases](https://github.com/kbuffington/yac-longbox-reader/releases/latest). Setup guide and docs: [kbuffington.github.io/yac-longbox-reader](https://kbuffington.github.io/yac-longbox-reader/).

## Why

YACReaderLibrary is great at what it does: scanning folders of comics, indexing them, generating covers, and syncing reading progress to its mobile apps. Longbox Reader doesn't replace any of that. It reads the library YACReaderLibrary already maintains, and focuses on the parts you spend the most time in: browsing the collection and reading.

## Overarching design philosophy

**Speed** and **Image quality** are _always_ more important than memory usage. This app is more memory intensive than many others (although _extensive and exhaustive_ memory optimization has also gone into its development). Expect it to stay ~100MB in library mode and between 300-500MB when reading an issue (dependent on image resolution and screen-size). There are no plans for low-quality or non-cached modes, because it would defeat what makes `longbox-reader` so great.

## Goals

- **Fast at all stages** - Browsing a huge library should feel instant, and opening an issue or turning a page should never make you wait. Cover images come straight from YACReaderLibrary's thumbnails, and upcoming pages are decoded in the background and aggressively cached before you get to them.
- **Highest display quality** - Images are decoded at full display size (fit to window dimensions based on settings) from your individual comic archives and stored in memory that way for display. This ensures no artificial softening of images.
- **Stable** - Reading progress is saved locally first and written back safely, so a crash or a busy library never loses your place.
- **Plays well with YACReaderLibrary** - Your reading progress (current page, read/unread) is written back to the library, so YACReaderLibrary and its mobile sync see what you read here. Longbox Reader only ever touches those progress fields. Scanning and indexing stay YACReaderLibrary's job.
- **Native** A real desktop app built in Go using [Fyne](https://fyne.io/), with no Electron or embedded browser. Important to keep file-size down and the user-experience lightning fast.

## Features

- Handles all standard comic formats (detected by content, so misnamed files still open)
- Library grid with folder backdrops, filters (unread, read, currently reading, recently added/read), bookmarks and multiple libraries
- Detects and handles comics YACReaderLibrary hasn't indexed yet (and will save reading progress until it has indexed them)
- Single page, two-page spreads (with automatic spread detection) or continuous scrolling
- Manga mode for Right-to-left reading formats, applicable to individual files or whole folders
- Optional page border cropping with two strengths to remove empty white space on focus on just the art
- Ability to continue straight into the next issue when you finish one

## Requirements

- An existing YACReaderLibrary library (the `.yacreaderlibrary` folder inside your comics folder)
- Windows 10 or later

## Building

You need [Go](https://go.dev/) 1.25+ and a C compiler (MinGW-w64): Fyne's desktop driver uses cgo. The scripts in `scripts/` set up the build environment, so use them rather than bare `go` commands:

```powershell
.\scripts\build-gui.ps1            # dev build, console attached -> bin\longbox-reader.exe
.\scripts\build-gui.ps1 -Release   # no console window
.\scripts\verify.ps1               # build, vet, gofmt and tests
```

The scripts expect MinGW at `C:\ProgramData\mingw64\mingw64\bin`; set `LONGBOX_MINGW_BIN` to point them elsewhere. `.\scripts\package-release.ps1 -Version vX.Y.Z` builds a release zip; pushing a `vX.Y.Z` tag does the same in CI and publishes it to Releases.

## Status

Under active development. Thoroughly tested, but expect rough edges. Bugs and ideas: [Issues](https://github.com/kbuffington/yac-longbox-reader/issues).

## License

Longbox Reader is free software, licensed under the [GNU General Public License v3.0](LICENSE). Third-party components and their licenses are listed in `THIRD_PARTY_LICENSES` in each release download.
