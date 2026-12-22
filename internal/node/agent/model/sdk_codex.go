package model

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/klauspost/compress/zstd"
)

// Enable request compression only on the official Codex OAuth backend.
// Share its rejection across HTTP versions of the same captured binding.
type codexCompression struct{ rejected atomic.Bool }

const codexResponsesURL = "https://chatgpt.com/backend-api/codex/responses"

func (c *codexCompression) prepare(r *http.Request, raw []byte) (*http.Request, bool) {
	if len(raw) < 256<<10 || c.rejected.Load() || r.URL.String() != codexResponsesURL ||
		r.Host != "" && r.Host != r.URL.Host || r.Header.Get("Content-Type") != "application/json" ||
		len(r.TransferEncoding) != 0 || r.Trailer != nil {
		return r, false
	}
	for _, name := range []string{"Content-Encoding", "Content-Length", "Content-Digest", "Content-MD5", "Digest", "Signature", "Signature-Input"} {
		if r.Header.Values(name) != nil {
			return r, false
		}
	}
	packed := compressCodexRequest(r.Context(), raw)
	if len(packed) == 0 || len(packed) >= len(raw) {
		return r, false
	}
	wire := r.Clone(r.Context())
	r.Body.Close()
	wire.Header.Set("Content-Encoding", "zstd")
	wire.ContentLength = int64(len(packed))
	wire.Body = io.NopCloser(bytes.NewReader(packed))
	wire.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(packed)), nil }
	return wire, true
}

var codexWriters sync.Pool

func compressCodexRequest(ctx context.Context, raw []byte) []byte {
	if ctx.Err() != nil {
		return nil
	}
	writer, _ := codexWriters.Get().(*zstd.Encoder)
	if writer == nil {
		var err error
		// Base64 often has no repeated runs but uses a small literal alphabet.
		writer, err = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedFastest), zstd.WithAllLitEntropyCompression(true),
			zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(1<<20), zstd.WithLowerEncoderMem(true))
		if err != nil {
			return nil
		}
	}
	var packed bytes.Buffer
	// Bound the initial allocation while avoiding repeated growth on attachments.
	packed.Grow(min(len(raw)/5, 1<<20))
	writer.ResetContentSize(&packed, int64(len(raw)))
	defer func() {
		writer.Reset(io.Discard)
		codexWriters.Put(writer)
	}()
	// Large prompts can include inline files. Check cancellation between blocks.
	for block := range slices.Chunk(raw, 128<<10) {
		if ctx.Err() != nil {
			return nil
		}
		if _, err := writer.Write(block); err != nil {
			return nil
		}
	}
	if writer.Close() != nil {
		return nil
	}
	return packed.Bytes()
}
