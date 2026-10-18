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

// pdfRenderLongEdge is the long edge in px (~230 DPI on a standard comic
// page) for renders with no box: covers, backdrops, and decodes before
// the Reader has pushed a display cap.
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

// PageImage renders page i to fit maxW x maxH (pdfRenderLongEdge square
// if either is <= 0), composited over white (transparent pages would
// otherwise show the Reader background).
func (p *pdfArchive) PageImage(i, maxW, maxH int) (image.Image, error) {
	if i < 0 || i >= len(p.pages) {
		return nil, fmt.Errorf("page index %d out of range", i)
	}
	if maxW <= 0 || maxH <= 0 {
		maxW, maxH = pdfRenderLongEdge, pdfRenderLongEdge
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.inst == nil {
		return nil, errPdfClosed
	}
	res, err := p.inst.RenderPageInPixels(&requests.RenderPageInPixels{
		Page:   requests.Page{ByIndex: &requests.PageByIndex{Document: p.doc, Index: i}},
		Width:  maxW,
		Height: maxH,
	})
	if err != nil {
		return nil, fmt.Errorf("render page %d: %w", i, err)
	}
	defer res.Cleanup() // WASM pixel buffer is only valid until Cleanup
	src := res.Result.RenderedImage
	if rgba, ok := src.(*image.RGBA); ok && res.Result.HasTransparency {
		// Transparent pages come back straight-alpha (on transparent
		// black) despite the RGBA type; draw.Over needs to know.
		src = &image.NRGBA{Pix: rgba.Pix, Stride: rgba.Stride, Rect: rgba.Rect}
	}
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), src, b.Min, draw.Over)
	return out, nil
}

// PageBytes PNG-encodes PageImage, for Archive's contract (enginecli).
func (p *pdfArchive) PageBytes(i int) ([]byte, error) {
	img, err := p.PageImage(i, 0, 0)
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
