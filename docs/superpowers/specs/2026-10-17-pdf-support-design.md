# PDF Support Design

## Goal

Open `.pdf` comics in the Reader like `.cbz`/`.cbr`. YACReaderLibrary already indexes PDFs into `library.ydb`; today `comic.openArchive` rejects them (`IsComicArchive` is `.cbz`/`.cbr` only).

## Decisions

- **Renderer: PDFium compiled to WASM, run under wazero** (`github.com/klippa-app/go-pdfium`, `webassembly` mode). Correct for any PDF (vector art, text, mixed pages), pure Go, so `engine/` stays cgo-free and ships no DLL. Rejected: embedded-image extraction (pdfcpu) -- fast but breaks on vector/tiled/JBIG2 pages; hybrid -- most code, still ships PDFium; native pdfium.dll via cgo -- faster but adds cgo to `engine/` and a DLL to distribute.
- **Render at the display cap** (revised after measuring): `PageImage(i, maxW, maxH)` renders straight into the current `displayCap` box. That box already follows window size, fit mode, and continuous width. A fixed 2400px long edge was too large for a ~1400px window (16MB RGBA pages, an extra compositing copy, and a downscale pass) and too small for fit-width/continuous on a wide window, where it got upscaled and looked soft. Re-rendering on resize costs nothing extra: `SetDisplayCap` already clears the cache and CBZ pages re-decode then too. No cap set (0,0: covers, backdrop, the first decode before the Reader pushes a cap) falls back to a 2400px long edge.
- **Carry the cap across sessions**: each `comic.Session` starts uncapped, and the Reader only pushes a cap on a size/mode change. So `enginestate.State` remembers the last cap and applies it to each newly opened session. Otherwise every PDF open would render its first pages twice.
- **Bypass encode/decode**: PDF pages hand back an `image.Image` directly instead of going through `PageBytes` → `image.Decode`.

## Engine

### `engine/archive/pdf.go`

- `OpenPdf(path string) (Archive, error)`: opens the document via the shared instance pool and reads its page count. Encrypted, corrupt and zero-page PDFs return an error, so `Session.Open`'s existing zero-page rejection and error path handle them.
- `Pages()`: synthesized names `page0001.pdf`, `page0002.pdf`, ... (zero-padded so natural and lexical order agree). The suffix is `.pdf`, so `isAnimatedPageName` (`.gif`) never matches. `Size` is 0.
- `PageImage(i)`: renders page i at the fixed target size, returning `*image.RGBA`.
- `PageBytes(i)`: `PageImage` then PNG-encode. It exists only to satisfy `Archive` (enginecli `page`, `AnimatedPageBytes` -- never reached for PDF pages). It is not a hot path.
- `Close()`: closes the document handle and returns the instance to the pool.

### Optional interface (`engine/archive/archive.go`)

```go
// PageRenderer is implemented by archives whose pages are rendered rather
// than stored as encoded images (PDF). decodeArchivePage prefers it.
type PageRenderer interface {
	PageImage(i int) (image.Image, error)
}
```

`comic.decodeArchivePage` type-asserts for `PageRenderer` first and otherwise falls back to the existing `PageBytes` + `image.Decode`. Prefetch, on-demand decode, `Session` cover decode, and `engine/backdrop` page-0 renders all funnel through it, so none of them change.

### Instance pool (`engine/archive/pdfium.go`)

- A PDFium WASM instance is single-threaded. One process-wide pool of **2** instances, created lazily on the first `OpenPdf`, so a session with no PDFs pays nothing (no WASM compile, no instance memory).
- The wazero module compiles once per process. Instances live for the process lifetime (no shutdown hook needed; the process exit frees them).
- go-pdfium document handles are bound to the instance that opened them. So `OpenPdf` checks out one instance (`GetInstance` with a timeout) and holds it until `Close`, and the archive serializes its own renders with a mutex. Prefetch workers on one PDF therefore render one page at a time. That's acceptable because a cache hit costs nothing and lookahead hides latency. A pool of 2 lets the Reader's document coexist with a concurrent cover/backdrop render of another PDF. A third concurrent open waits up to the timeout, then errors.

### Detection (`engine/archive/open.go`, `archivetype.go`)

- `Open`: a `%PDF-` magic prefix → `OpenPdf`. Content-based like zip/rar. The extension fallback adds `.pdf` → `OpenPdf`.
- `IsComicArchive`: add `.pdf`. This also makes `engine/localscan` surface unindexed PDFs.
- `yacreader.ComputeHash` needs no change: it hashes raw file bytes, the same as YACReaderLibrary does for PDFs.

## Elsewhere

- `.pdf` added to both `stripKnownExtension` copies (`cmd/longbox-reader/main.go`, `internal/library/view.go`) and `seriesname`'s `numericRe` extension group.
- enginecli usage text mentions `.pdf`.
- No Reader/UI changes: PDF pages arrive as ordinary `image.Image`s. Border detection, spreads, fit modes, continuous, and manga all apply unchanged.

## Errors

- Open failure (encrypted/corrupt/empty): same as an unopenable CBZ today.
- Per-page render failure: wrapped in `ErrPageLoadFailed` by the existing `Session.pageImage` path → the existing page-load error indicator.

## Testing

- `engine/archive/testdata/`: a small generated multi-page PDF (mixed page sizes, at least one vector-only page). Tests cover page count, name ordering, rendered long edge == 2400, aspect preserved, `%PDF-` detection through `Open` (including a PDF misnamed `.cbz`), and that a closed archive errors.
- Concurrency test: several goroutines rendering pages of 2 open documents at once, run under `verify.ps1 -Race`.
- `comic` test: `decodeArchivePage` uses `PageRenderer` when present (fake archive).
- Manual: open a real library PDF in the GUI, page through it, and check prefetch smoothness and covers/backdrop.

## Costs to measure (not estimate)

- Binary size delta (expected several MB from the embedded WASM).
- Per-page render time at 2400px vs. today's ~200ms JPEG decode.
- Memory: each WASM instance has its own linear memory. `debug-snap.ps1` before/after opening a PDF, against the 400MB `SetMemoryLimit`. If this is too high, drop the pool to 1 or lower the render size.
