# PDF Support Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Open `.pdf` comics in the Reader like `.cbz`/`.cbr`.

**Architecture:** New `engine/archive` PDF backend implementing `Archive` plus an optional `PageRenderer` interface, rendered by PDFium compiled to WASM under wazero (`klippa-app/go-pdfium`). `comic.decodeArchivePage` prefers `PageRenderer`, so prefetch/cache/covers/backdrop work unchanged. Spec: `docs/superpowers/specs/2026-10-17-pdf-support-design.md`.

**Tech Stack:** Go 1.25, `github.com/klippa-app/go-pdfium` **v1.19.8** (newest supporting Go 1.25 -- v1.20+ needs Go 1.26), wazero (transitive).

**Repo rules (from CLAUDE.md / user memory):**
- Never run bare `go test`/`go build`; use `.\test.ps1`, `.\test-quiet.ps1`, `.\verify.ps1` (PowerShell). Scratch output goes in `scratch\`.
- **Never `git commit` without the user's explicit approval that turn.** Each "Commit" step = stage, show `git status`/diff summary, ask, then commit. Work on `master`, no worktree.
- Keep comments tight; match surrounding style.
- `gofmt -w` new/edited Go files before running `verify.ps1` (it fails on `gofmt -l` output). Plan snippets aren't guaranteed gofmt-aligned.

---

## File Structure

| File | Responsibility |
|---|---|
| `engine/archive/archive.go` (modify) | add `PageRenderer` interface |
| `engine/archive/pdfium.go` (create) | lazy process-wide WASM pool, `getPdfiumInstance` |
| `engine/archive/pdf.go` (create) | `pdfArchive`, `OpenPdf` |
| `engine/archive/pdf_test.go` (create) | PDF backend tests |
| `engine/archive/testdata/genpdf/main.go` (create) | generator for `sample.pdf` (testdata dirs are skipped by `./...`) |
| `engine/archive/testdata/sample.pdf`, `corrupt.pdf` (create) | fixtures |
| `engine/archive/open.go`, `archivetype.go` (+tests) (modify) | `%PDF-` detection, `.pdf` extension |
| `engine/comic/session.go` (modify) | `decodeArchivePage` prefers `PageRenderer` |
| `engine/comic/render_test.go` (create) | `decodeArchivePage` test |
| `internal/library/view.go`, `cmd/longbox-reader/main.go`, `internal/seriesname/seriesname.go` (+tests), `cmd/enginecli/main.go` (modify) | `.pdf` extension handling |
| `CLAUDE.md` (modify) | document the PDF backend |

---

### Task 1: Add go-pdfium dependency

**Files:** `go.mod`, `go.sum`

- [ ] **Step 0:** `.\build-gui.ps1`, then record `(Get-Item bin\longbox-reader.exe).Length` in `scratch\pdf_baseline.txt` (baseline for Task 8's size comparison).
- [ ] **Step 1:** `go get github.com/klippa-app/go-pdfium@v1.19.8` (dependency management -- no wrapper script covers it). Expect go.mod's `go` line to stay `1.25.0`. If `go get` tries to raise it, stop and report.
- [ ] **Step 2:** `.\verify.ps1`. Expected: passes (nothing imports it yet; `go mod tidy` would drop it, so **don't** tidy until Task 3).

### Task 2: `PageRenderer` interface

**Files:** Modify `engine/archive/archive.go`

- [ ] **Step 1:** Append to `archive.go` (add `import "image"`):

```go
// PageRenderer is implemented by archives whose pages are rendered rather
// than stored as encoded images (PDF). comic.decodeArchivePage prefers it
// over PageBytes + image.Decode.
type PageRenderer interface {
	PageImage(i int) (image.Image, error)
}
```

- [ ] **Step 2:** `.\test-quiet.ps1 ./engine/archive/...`. Expected: `ok`.

### Task 3: Test fixtures

**Files:** Create `engine/archive/testdata/genpdf/main.go`, `engine/archive/testdata/sample.pdf`, `engine/archive/testdata/corrupt.pdf`

- [ ] **Step 1:** Create the generator. It writes a valid 3-page PDF with correct xref offsets: page 0 portrait 612x792 filled red, page 1 wide 1224x792 filled blue, page 2 portrait vector-only black diagonal stroke on a white page.

```go
// genpdf writes ../sample.pdf: a 3-page fixture for engine/archive's PDF
// tests. Run from engine/archive/testdata/genpdf: go run .
package main

import (
	"bytes"
	"fmt"
	"os"
)

func main() {
	pages := []struct {
		w, h    int
		content string
	}{
		{612, 792, "0.8 0.1 0.1 rg 0 0 612 792 re f"},
		{1224, 792, "0.1 0.2 0.8 rg 0 0 1224 792 re f"},
		{612, 792, "8 w 0 0 0 RG 72 72 m 540 720 l S"},
	}
	var objs []string
	kids := ""
	for i := range pages {
		kids += fmt.Sprintf("%d 0 R ", 3+2*i)
	}
	objs = append(objs, "<< /Type /Catalog /Pages 2 0 R >>")
	objs = append(objs, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, len(pages)))
	for i, p := range pages {
		objs = append(objs, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Contents %d 0 R >>", p.w, p.h, 4+2*i))
		objs = append(objs, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(p.content), p.content))
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	if err := os.WriteFile("../sample.pdf", b.Bytes(), 0o644); err != nil {
		panic(err)
	}
}
```

- [ ] **Step 2:** Generate it, from PowerShell: `Push-Location engine\archive\testdata\genpdf; go run .; Pop-Location`. Expected: `engine/archive/testdata/sample.pdf` exists and starts with `%PDF-1.4`.
- [ ] **Step 3:** Create `corrupt.pdf` containing exactly `%PDF-1.4\nthis is not a pdf body\n` (the magic matches, the body is garbage).
- [ ] **Step 4:** Add `engine/archive/testdata/*.pdf -text` to `.gitattributes` (create if missing) so CRLF conversion can't break the xref offsets. Check `git check-attr -a engine/archive/testdata/sample.pdf` shows `text: unset`.

### Task 4: PDFium pool + `OpenPdf`

**Files:** Create `engine/archive/pdfium.go`, `engine/archive/pdf.go`, `engine/archive/pdf_test.go`

- [ ] **Step 1: Write failing tests** (`pdf_test.go`):

```go
package archive

import (
	"image"
	"path/filepath"
	"sync"
	"testing"
)

func openSamplePdf(t *testing.T) Archive {
	t.Helper()
	a, err := OpenPdf(filepath.Join("testdata", "sample.pdf"))
	if err != nil {
		t.Fatalf("OpenPdf() error = %v", err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

func TestOpenPdf_PagesInOrder(t *testing.T) {
	pages := openSamplePdf(t).Pages()
	want := []string{"page0001.pdf", "page0002.pdf", "page0003.pdf"}
	if len(pages) != len(want) {
		t.Fatalf("got %d pages, want %d", len(pages), len(want))
	}
	for i, w := range want {
		if pages[i].Name != w {
			t.Errorf("pages[%d].Name = %q, want %q", i, pages[i].Name, w)
		}
	}
}

func TestOpenPdf_PageImageSizeAndPixels(t *testing.T) {
	r := openSamplePdf(t).(PageRenderer)
	cases := []struct {
		page   int
		w, h   int // expected size, +-1 for rounding
		center [3]uint8
	}{
		{0, 1855, 2400, [3]uint8{204, 26, 26}},
		{1, 2400, 1553, [3]uint8{26, 51, 204}},
	}
	for _, c := range cases {
		img, err := r.PageImage(c.page)
		if err != nil {
			t.Fatalf("PageImage(%d) error = %v", c.page, err)
		}
		b := img.Bounds()
		if abs(b.Dx()-c.w) > 1 || abs(b.Dy()-c.h) > 1 {
			t.Errorf("page %d size = %dx%d, want ~%dx%d", c.page, b.Dx(), b.Dy(), c.w, c.h)
		}
		cr, cg, cb, _ := img.At(b.Dx()/2, b.Dy()/2).RGBA()
		got := [3]uint8{uint8(cr >> 8), uint8(cg >> 8), uint8(cb >> 8)}
		for k := range got {
			if abs(int(got[k])-int(c.center[k])) > 3 {
				t.Errorf("page %d center = %v, want ~%v", c.page, got, c.center)
				break
			}
		}
	}
}

func TestOpenPdf_VectorPageRendersOnWhite(t *testing.T) {
	img, err := openSamplePdf(t).(PageRenderer).PageImage(2)
	if err != nil {
		t.Fatal(err)
	}
	// Corner is off the diagonal: opaque white, not transparent.
	r, g, b, a := img.At(5, 5).RGBA()
	if r>>8 != 255 || g>>8 != 255 || b>>8 != 255 || a>>8 != 255 {
		t.Errorf("corner = %d,%d,%d,%d, want opaque white", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestOpenPdf_PageBytesIsPNG(t *testing.T) {
	data, err := openSamplePdf(t).PageBytes(0)
	if err != nil {
		t.Fatal(err)
	}
	if string(data[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Errorf("PageBytes(0) is not PNG")
	}
}

func TestOpenPdf_OutOfRange(t *testing.T) {
	r := openSamplePdf(t).(PageRenderer)
	for _, i := range []int{-1, 3} {
		if _, err := r.PageImage(i); err == nil {
			t.Errorf("PageImage(%d) should error", i)
		}
	}
}

func TestOpenPdf_Corrupt(t *testing.T) {
	if _, err := OpenPdf(filepath.Join("testdata", "corrupt.pdf")); err == nil {
		t.Fatal("OpenPdf() on corrupt file should return an error")
	}
}

func TestOpenPdf_ClosedArchiveErrors(t *testing.T) {
	a, err := OpenPdf(filepath.Join("testdata", "sample.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.(PageRenderer).PageImage(0); err == nil {
		t.Error("PageImage after Close should error")
	}
	if err := a.Close(); err != nil {
		t.Errorf("second Close() = %v, want nil", err)
	}
}

// Two documents (the pool's max) rendered from many goroutines at once;
// run under verify.ps1 -Race.
func TestOpenPdf_ConcurrentRenders(t *testing.T) {
	docs := []Archive{openSamplePdf(t), openSamplePdf(t)}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			var img image.Image
			var err error
			if img, err = docs[g%2].(PageRenderer).PageImage(g % 3); err != nil {
				t.Errorf("goroutine %d: %v", g, err)
				return
			}
			if img.Bounds().Empty() {
				t.Errorf("goroutine %d: empty image", g)
			}
		}(g)
	}
	wg.Wait()
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
```

- [ ] **Step 2:** `.\test-quiet.ps1 ./engine/archive/... -run OpenPdf`. Expected: FAIL (build error: `undefined: OpenPdf`).

- [ ] **Step 3: Write `pdfium.go`:**

```go
package archive

import (
	"fmt"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/webassembly"
)

const (
	// pdfiumMaxInstances bounds concurrently open PDFs (each holds one
	// instance until Close): the Reader's comic plus a cover/backdrop
	// render of another.
	pdfiumMaxInstances = 2
	// pdfiumGetTimeout is how long OpenPdf waits for a free instance.
	pdfiumGetTimeout = 30 * time.Second
)

var (
	pdfiumOnce    sync.Once
	pdfiumPool    pdfium.Pool
	pdfiumInitErr error
)

// getPdfiumInstance checks out a PDFium WASM instance, creating the
// process-wide pool on first use so non-PDF sessions never compile the
// module. Instances must be Closed to return them.
func getPdfiumInstance() (pdfium.Pdfium, error) {
	pdfiumOnce.Do(func() {
		pdfiumPool, pdfiumInitErr = webassembly.Init(webassembly.Config{
			MinIdle:  0,
			MaxIdle:  pdfiumMaxInstances,
			MaxTotal: pdfiumMaxInstances,
		})
	})
	if pdfiumInitErr != nil {
		return nil, fmt.Errorf("init pdfium: %w", pdfiumInitErr)
	}
	inst, err := pdfiumPool.GetInstance(pdfiumGetTimeout)
	if err != nil {
		return nil, fmt.Errorf("get pdfium instance: %w", err)
	}
	return inst, nil
}
```

- [ ] **Step 4: Write `pdf.go`:**

```go
package archive

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"sync"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
)

// pdfRenderLongEdge is the rendered page's long edge in px (~230 DPI on a
// standard comic page). The Prefetcher's displayCap downscales from here.
const pdfRenderLongEdge = 2400

var errPdfClosed = errors.New("pdf archive closed")

// pdfArchive renders pages via PDFium. A document is bound to the
// instance that opened it, so the archive holds that instance until
// Close and serializes renders with mu.
type pdfArchive struct {
	mu    sync.Mutex
	f     *os.File // PDFium reads lazily from it; open until Close
	inst  pdfium.Pdfium
	doc   references.FPDF_DOCUMENT
	pages []Page
}

// OpenPdf opens a .pdf comic at path.
func OpenPdf(path string) (Archive, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open pdf: %w", err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("open pdf: %w", err)
	}
	inst, err := getPdfiumInstance()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("open pdf: %w", err)
	}
	fail := func(err error) (Archive, error) {
		inst.Close() // also closes any document it opened
		f.Close()
		return nil, fmt.Errorf("open pdf: %w", err)
	}
	doc, err := inst.OpenDocument(&requests.OpenDocument{FileReader: f, FileReaderSize: st.Size()})
	if err != nil {
		return fail(err)
	}
	count, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return fail(err)
	}
	pages := make([]Page, count.PageCount)
	for i := range pages {
		pages[i] = Page{Name: fmt.Sprintf("page%04d.pdf", i+1)}
	}
	return &pdfArchive{f: f, inst: inst, doc: doc.Document, pages: pages}, nil
}

func (p *pdfArchive) Pages() []Page { return p.pages }

// PageImage renders page i to fit pdfRenderLongEdge, composited over
// white (transparent pages would otherwise show the Reader background).
func (p *pdfArchive) PageImage(i int) (image.Image, error) {
	if i < 0 || i >= len(p.pages) {
		return nil, fmt.Errorf("page index %d out of range", i)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.inst == nil {
		return nil, errPdfClosed
	}
	res, err := p.inst.RenderPageInPixels(&requests.RenderPageInPixels{
		Page:   requests.Page{ByIndex: &requests.PageByIndex{Document: p.doc, Index: i}},
		Width:  pdfRenderLongEdge,
		Height: pdfRenderLongEdge,
	})
	if err != nil {
		return nil, fmt.Errorf("render page %d: %w", i, err)
	}
	defer res.Cleanup() // WASM pixel buffer is only valid until Cleanup
	src := res.Result.RenderedImage
	out := image.NewRGBA(src.Bounds())
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), src, src.Bounds().Min, draw.Over)
	return out, nil
}

// PageBytes PNG-encodes PageImage, for Archive's contract (enginecli).
func (p *pdfArchive) PageBytes(i int) ([]byte, error) {
	img, err := p.PageImage(i)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("encode page %d: %w", i, err)
	}
	return buf.Bytes(), nil
}

func (p *pdfArchive) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.inst == nil {
		return nil
	}
	// Instance Close also closes the document and returns the instance.
	err := p.inst.Close()
	p.inst = nil
	if ferr := p.f.Close(); err == nil {
		err = ferr
	}
	return err
}
```

- [ ] **Step 5:** `go mod tidy` (the import now exists), then `.\test-quiet.ps1 ./engine/archive/... -run OpenPdf`. Expected: all `ok`. If the center-pixel or size assertions are off, check the actual values with `-v` before changing expectations. A size off by more than 1 means the fit math differs from `calculateRenderImageSize`'s; re-read it in the module cache, don't just loosen the test.
- [ ] **Step 6:** `.\verify.ps1 -Race`. Expected: passes, including `TestOpenPdf_ConcurrentRenders`.
- [ ] **Step 7: Commit** (with approval): `go.mod go.sum .gitattributes engine/archive/` -- "Add PDF archive backend via PDFium WASM".

### Task 5: Detection by content and extension

**Files:** Modify `engine/archive/open.go`, `engine/archive/archivetype.go`, `engine/archive/open_test.go`, `engine/archive/archivetype_test.go`

- [ ] **Step 1: Failing tests.** In `archivetype_test.go`'s table add:

```go
		{"Saga 01.pdf", true},
		{"Saga 01.PDF", true},
```

In `open_test.go` add:

```go
func TestOpen_DetectsPdfByContent(t *testing.T) {
	for _, name := range []string{"right.pdf", "pdf-named.cbz", "pdf-named.cbr"} {
		a, err := Open(copyAs(t, "sample.pdf", name))
		if err != nil {
			t.Errorf("sample.pdf as %s: Open() error = %v", name, err)
			continue
		}
		if _, ok := a.(PageRenderer); !ok {
			t.Errorf("sample.pdf as %s: not opened as PDF", name)
		}
		a.Close()
	}
}
```

- [ ] **Step 2:** `.\test-quiet.ps1 ./engine/archive/...`. Expected: FAIL on both.
- [ ] **Step 3: Implement.** `archivetype.go`: case becomes `case ".cbz", ".cbr", ".pdf":`, and the doc comment's `(.cbz/.cbr)` becomes `(.cbz/.cbr/.pdf)`. `open.go`: add `pdfMagic = []byte("%PDF-")` to the var block, plus a switch case before the extension fallback:

```go
	case bytes.HasPrefix(head, pdfMagic):
		return OpenPdf(path)
```

and in the fallback, before the `.cbr` check:

```go
	if strings.EqualFold(filepath.Ext(path), ".pdf") {
		return OpenPdf(path)
	}
```

- [ ] **Step 4:** `.\test-quiet.ps1 ./engine/archive/... ./engine/localscan/...`. Expected: `ok`.

### Task 6: `decodeArchivePage` prefers `PageRenderer`

**Files:** Modify `engine/comic/session.go:248`. Create `engine/comic/render_test.go`.

- [ ] **Step 1: Failing test:**

```go
package comic

import (
	"errors"
	"image"
	"testing"

	"longbox-reader/engine/archive"
)

// rendererArchive is a PageRenderer whose PageBytes must never be used.
type rendererArchive struct{ img image.Image }

func (r rendererArchive) Pages() []archive.Page { return []archive.Page{{Name: "page0001.pdf"}} }
func (r rendererArchive) PageBytes(int) ([]byte, error) {
	return nil, errors.New("PageBytes should not be called")
}
func (r rendererArchive) Close() error                        { return nil }
func (r rendererArchive) PageImage(int) (image.Image, error) { return r.img, nil }

func TestDecodeArchivePage_PrefersPageRenderer(t *testing.T) {
	want := image.NewRGBA(image.Rect(0, 0, 3, 4))
	got, err := decodeArchivePage(rendererArchive{img: want}, 0)
	if err != nil {
		t.Fatalf("decodeArchivePage() error = %v", err)
	}
	if got != image.Image(want) {
		t.Error("decodeArchivePage didn't return PageImage's image")
	}
}
```

- [ ] **Step 2:** `.\test-quiet.ps1 ./engine/comic/... -run PrefersPageRenderer`. Expected: FAIL ("PageBytes should not be called").
- [ ] **Step 3: Implement:** at the top of `decodeArchivePage`:

```go
	if r, ok := arc.(archive.PageRenderer); ok {
		img, err := r.PageImage(i)
		if err != nil {
			return nil, fmt.Errorf("render page %d: %w", i, err)
		}
		return img, nil
	}
```

Append one sentence to its doc comment: `Archives implementing archive.PageRenderer (PDF) skip the byte round-trip.` Update `openArchive`'s comment `.cbz/.cbr are sometimes swapped` → `.cbz/.cbr/.pdf are sometimes misnamed`.
- [ ] **Step 4:** `.\test-quiet.ps1 ./engine/...`. Expected: all `ok`.
- [ ] **Step 5: Commit** (with approval): "Detect PDFs and render them through PageRenderer".

### Task 7: `.pdf` in display-name handling

**Files:** Modify `internal/library/view.go:374-386`, `cmd/longbox-reader/main.go:663-676`, `internal/seriesname/seriesname.go:22`, `cmd/enginecli/main.go:35`. Tests: `internal/library/view_test.go`, `internal/seriesname/seriesname_test.go`

- [ ] **Step 1: Failing tests.** `TestStripKnownExtension` table: add `{name: "pdf stripped", in: "Saga 01.pdf", want: "Saga 01"},`. `TestStripCommonPrefixes` table: add after the `.cbz` case:

```go
		{
			name:  "pdf-suffixed issue number",
			input: []string{"Saga 01.pdf", "Saga 02.pdf"},
			want:  []string{"01.pdf", "02.pdf"},
		},
```

- [ ] **Step 2:** `.\test-quiet.ps1 ./internal/library/... ./internal/seriesname/... -run "StripKnownExtension|StripCommonPrefixes"`. Expected: FAIL.
- [ ] **Step 3: Implement.** In both `stripKnownExtension`s: `[]string{".cbz", ".cbr", ".pdf"}`, and doc comment `".cbz"/".cbr"` → `".cbz"/".cbr"/".pdf"`. seriesname: `(\.(cbz|cbr|pdf))?`. enginecli usage: `<path-to-comic.cbz-cbr-or-pdf>`.
- [ ] **Step 4:** `.\verify.ps1`. Expected: passes.
- [ ] **Step 5: Commit** (with approval): "Treat .pdf as a comic extension in display names".

### Task 8: Real-library verification and measurements

- [ ] **Step 1:** Ask the user for a real library PDF path (or `.\build-enginecli.ps1` then `.\bin\enginecli.exe list <library.ydb>` and filter for `.pdf`). Run `.\bin\enginecli.exe page "<pdf>" 0 scratch\pdf_p0.png` and view it.
- [ ] **Step 2: Binary size.** `.\build-gui.ps1`, then compare `(Get-Item bin\longbox-reader.exe).Length` against `scratch\pdf_baseline.txt`.
- [ ] **Step 3: Render time.** Add a temporary benchmark only if needed. Otherwise time `enginecli page` on 3 pages of the real PDF (`Measure-Command`). Report the per-page ms. Don't guess.
- [ ] **Step 4: Memory.** `.\build-gui.ps1 -Debug`, `.\run-gui.ps1 -LogPath scratch\gui.log`, `.\debug-snap.ps1 -Label before`. Then open the PDF via the debug server `/open?folder=&hash=` (hash from `/folders` / enginecli list), page through ~10 pages (`send-keys.ps1 -Keys "{RIGHT}"`), `.\debug-snap.ps1 -Label pdf`, `/back`, wait past Fyne's minute, `.\debug-snap.ps1 -Label pdf-settled`. Report live/Go-reserved/Task-Manager for each. If settled memory is well above `before`, check that `pdfArchive.Close` ran (instance returned).
- [ ] **Step 5: Visual.** `.\screenshot.ps1 -Path scratch\pdf_reader.png` while the PDF is open, and inspect it. Also check the Library tile cover and folder backdrop for the PDF's folder.
- [ ] **Step 6:** Report the numbers to the user. If memory or latency is unacceptable, the spec's knobs are `pdfiumMaxInstances` → 1 or `pdfRenderLongEdge` lower -- propose, don't apply unasked.

### Task 9: Docs

**Files:** Modify `CLAUDE.md`

- [ ] **Step 1:** In the `engine/archive` architecture bullet, after the CBR known-limitation sentence, add:

```markdown
`.pdf` (`OpenPdf`) renders via PDFium compiled to WASM under wazero (`klippa-app/go-pdfium`, pinned v1.19.8 -- newer needs Go 1.26), so still no cgo. It implements the optional `PageRenderer` (`PageImage(i) image.Image`), which `comic.decodeArchivePage` prefers over `PageBytes` + decode. Pages render at a fixed 2400px long edge (`pdfRenderLongEdge`), composited over white; displayCap downscales from there. A document is bound to the PDFium instance that opened it, so each open PDF holds one of the process-wide pool's 2 instances (`pdfiumMaxInstances`, created lazily on first PDF) until Close, and serializes its own renders. `pdfArchive.PageBytes` PNG-encodes -- not a hot path. Design doc: `docs/superpowers/specs/2026-10-17-pdf-support-design.md`.
```

Also change the bullet's opening `for both .cbz ... and .cbr` phrasing to include `.pdf`, and the `archive.Open` sentence to mention `%PDF-` magic.
- [ ] **Step 2:** `.\verify.ps1`. Expected: passes.
- [ ] **Step 3: Commit** (with approval): "Document PDF support", plus Task 8 measurements in the commit body if the user wants them recorded.

---

## Revision: render at the display cap

Added after Task 8 measurements (see the spec's revised "Render at the display cap" decision).

### Task 10: Size-aware `PageRenderer`

**Files:** `engine/archive/archive.go`, `engine/archive/pdf.go`, `engine/archive/pdf_test.go`, `engine/archive/open_test.go`, `engine/comic/session.go`, `engine/comic/render_test.go`

- [ ] **Step 1: Failing tests.** In `pdf_test.go`, change `PageImage(i)` calls to `PageImage(i, 0, 0)` and add `TestOpenPdf_PageImageFitsBox`: a (0,0) box → 2400 long edge; (1000,1000) → page 0 ~773x1000 and wide page 1 ~1000x647; (1000,4000) (fit-width shape) → page 0 ~1000x1294. In `render_test.go`, the fake records the box it got. `decodeArchivePage(arc, i, 300, 400)` passes 300,400 through, and `pageDecoder.DecodePage` passes the current `displayCap`.
- [ ] **Step 2:** Run them and confirm they fail (build errors).
- [ ] **Step 3: Implement.** `PageRenderer.PageImage(i, maxW, maxH int)`: a box <= 0 on either axis means the `pdfRenderLongEdge` default. `decodeArchivePage(arc, i, maxW, maxH)`: the size is a hint used only by renderers; byte-decoded pages ignore it (they're downscaled afterward as before). Callers: `pageDecoder.DecodePage` passes `d.cap.get()`, `Session.pageImage` passes `s.displayCap.get()`, `DecodeCoverPage` passes 0,0. `pdfArchive.PageBytes` → `PageImage(i, 0, 0)`.
- [ ] **Step 4:** `.\test-quiet.ps1 ./engine/...` → ok.

### Task 11: Carry the display cap into new sessions

**Files:** `internal/enginestate/state.go` (+ test)

- [ ] **Step 1: Failing test** in `internal/enginestate`: open a comic, `SetDisplayCap(500, 600)`, close it, open another, and the new session's cap is 500x600. That needs a test-only accessor, `comic.Session.DisplayCap()`, exported since enginestate is another package. Keep it as a one-line getter.
- [ ] **Step 2: Implement:** `State` gains `capW, capH int`. `SetDisplayCap` records them (and forwards when a session is open). `OpenComic`/`OpenUnindexedComic` call `sess.SetDisplayCap(s.capW, s.capH)` right after `comic.Open` when nonzero, before `CurrentPageImage`.
- [ ] **Step 3: Pre-open push** (added during implementation: the Reader view is rebuilt per open, so its resize-driven push always lands after the first pages decode). Extract `View.displayCapFor`'s body into an exported pure `reader.DisplayCapFor(size, mode, fit, width)` (test: `TestDisplayCapFor_MatchesView`). In `main.go`, `readerDisplayCap` computes it from `a.win.Canvas().Size()` + saved reader config, and both open paths call `a.state.SetDisplayCap` on the worker before opening. `State.SetDisplayCap` tolerates no open session (test: `TestSetDisplayCap_BeforeAnyOpen_AppliesToFirstSession`). `capW/capH` sit behind `capMu`, since the Reader sets them on the UI goroutine.
- [ ] **Step 4:** `.\verify.ps1 -Race` → passes.

### Task 12: Re-measure

- [ ] Repeat Task 8 Step 4 (memory, the debug build, the same PDF; don't page backward) and Step 3 (render time at the actual window cap). Report next to the 2400px numbers. Update the `CLAUDE.md` PDF paragraph (`pdfRenderLongEdge` becomes the fallback only).
