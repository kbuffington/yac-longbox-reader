package archive

import (
	"fmt"
	"io"
	"os"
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
			// Not *os.File: wazero Stats an *os.File, which fails on a
			// -H=windowsgui build's invalid console handles.
			Stdout: plainWriter{os.Stdout},
			Stderr: plainWriter{os.Stderr},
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

// plainWriter hides an *os.File's type from wazero.
type plainWriter struct{ w io.Writer }

func (p plainWriter) Write(b []byte) (int, error) { return p.w.Write(b) }
