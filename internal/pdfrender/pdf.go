// Package pdfrender rasterizes PDF pages for display and text extraction.
package pdfrender

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"runtime"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// ErrPageSize reports a PDF page without a finite, positive size.
var ErrPageSize = errors.New("PDF page dimensions are invalid")

const rendererIdleTimeout = time.Minute

var renderer pdfRenderer

// The lock stays held from acquisition through document and instance cleanup.
// Pool.Close also closes outstanding instances, so it must take the same lock.
type pdfRenderer struct {
	mu   sync.Mutex
	pool pdfium.Pool
	idle *time.Timer
}

// PDF is an open document whose pages can be rasterized for recognition.
// It holds the renderer until Close.
type PDF struct {
	mu       sync.Mutex
	owner    *pdfRenderer
	instance pdfium.Pdfium
	document references.FPDF_DOCUMENT
	pages    int
}

// OpenPDF parses a document for rasterization. The caller must Close it.
func OpenPDF(ctx context.Context, data []byte) (*PDF, error) {
	return renderer.open(ctx, data)
}

func (r *pdfRenderer) open(ctx context.Context, data []byte) (*PDF, error) {
	r.mu.Lock()
	if r.idle != nil {
		r.idle.Stop()
		r.idle = nil
	}
	doc, err := r.openLocked(ctx, data)
	if err != nil {
		r.release()
	}
	return doc, err
}

func (r *pdfRenderer) release() {
	defer r.mu.Unlock()
	if r.pool == nil {
		return
	}
	// Stop cannot retract a callback already waiting for the lock. Only the
	// timer for the latest idle period may close the compiled runtime.
	var timer *time.Timer
	timer = time.AfterFunc(rendererIdleTimeout, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.idle == timer {
			_ = r.pool.Close()
			r.pool = nil
			r.idle = nil
		}
	})
	r.idle = timer
}

func (r *pdfRenderer) openLocked(ctx context.Context, data []byte) (*PDF, error) {
	if r.pool == nil {
		config := webassembly.Config{MinIdle: 1, MaxIdle: 1, MaxTotal: 1}
		if runtime.GOOS == "darwin" {
			// Hardened Runtime rejects wazero's generated executable pages.
			// The bundled PDFium module requires Wasm exception handling.
			config.RuntimeConfig = wazero.NewRuntimeConfigInterpreter().WithCoreFeatures(
				api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling)
		}
		// The pool outlives the request that creates it.
		pool, err := webassembly.Init(config)
		if err != nil {
			return nil, fmt.Errorf("PDF renderer could not start: %w", err)
		}
		r.pool = pool
	}
	instance, err := r.pool.GetInstanceWithContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("PDF renderer could not start: %w", err)
	}
	document, err := instance.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		instance.Close()
		return nil, err
	}
	count, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: document.Document})
	if err != nil {
		instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: document.Document})
		instance.Close()
		return nil, err
	}
	return &PDF{owner: r, instance: instance, document: document.Document, pages: count.PageCount}, nil
}

// Pages is the number of pages.
func (p *PDF) Pages() int { return p.pages }

// RenderImage returns independent pixels for a display preview.
func (p *PDF) RenderImage(index, edge int) (image.Image, error) {
	var result *image.RGBA
	err := p.WithPage(index, edge, func(source image.Image) {
		bounds := source.Bounds()
		result = image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
		draw.Draw(result, result.Bounds(), source, bounds.Min, draw.Src)
	})
	return result, err
}

// WithPage calls consume with borrowed pixels that expire on return.
func (p *PDF) WithPage(index, edge int, consume func(image.Image)) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.instance == nil {
		return errors.New("PDF is closed")
	}
	page := requests.Page{ByIndex: &requests.PageByIndex{Document: p.document, Index: index}}
	size, err := p.instance.GetPageSize(&requests.GetPageSize{Page: page})
	if err != nil {
		return err
	}
	if math.IsNaN(size.Width+size.Height) || math.IsInf(size.Width+size.Height, 0) || size.Width <= 0 || size.Height <= 0 {
		return ErrPageSize
	}
	scale := min(float64(edge)/max(size.Width, size.Height), 2)
	width, height := int(size.Width*scale), int(size.Height*scale)
	if width == 0 || height == 0 {
		return ErrPageSize
	}
	rendered, err := p.instance.RenderPageInPixels(&requests.RenderPageInPixels{Page: page, Width: width, Height: height})
	if err != nil {
		return err
	}
	// The pixel buffer belongs to the renderer until Cleanup.
	defer rendered.Cleanup()
	consume(rendered.Result.Image)
	return nil
}

// Close releases the document and the renderer.
func (p *PDF) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.instance == nil {
		return
	}
	p.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: p.document})
	p.instance.Close()
	p.instance = nil
	p.owner.release()
}
