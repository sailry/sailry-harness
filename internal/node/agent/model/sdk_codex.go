package model

import (
	"context"
	"errors"
	"io"
	"net"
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
	if packed == nil || packed.size == 0 || packed.size >= len(raw) {
		return r, false
	}
	wire := r.Clone(r.Context())
	r.Body.Close()
	wire.Header.Set("Content-Encoding", "zstd")
	wire.ContentLength = int64(packed.size)
	wire.Body = packed.reader()
	// Re-encode only on transport replay. Do not capture an image upload's
	// expanded buffer in GetBody after the compressed request takes over.
	ctx, size := r.Context(), packed.size
	prepared, _ := ctx.Value(preparedRequestObservationKey{}).(preparedRequestObservation)
	upload := prepared.upload
	if upload != nil {
		raw = nil
	}
	wire.GetBody = func() (io.ReadCloser, error) {
		data := raw
		if upload != nil {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			var err error
			if data, err = upload.source.expand(); err != nil {
				return nil, err
			}
		}
		replay := compressCodexRequest(ctx, data)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if replay == nil || replay.size != size {
			return nil, errors.New("could not reproduce compressed Codex request")
		}
		return replay.reader(), nil
	}
	return wire, true
}

var codexWriters sync.Pool

// The encoder reuses its output blocks. Take ownership once, without copying
// earlier blocks each time a large inline attachment expands the request.
type codexBody struct {
	blocks net.Buffers
	size   int
}

func (b *codexBody) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) != 0 {
		i := len(b.blocks) - 1
		if i < 0 || len(b.blocks[i]) == cap(b.blocks[i]) {
			// Start small for text, then bound unused space on image-heavy calls.
			size := min(256<<10, max(4<<10, b.size, len(p)))
			b.blocks = append(b.blocks, make([]byte, 0, size))
			i++
		}
		block := b.blocks[i]
		take := min(len(p), cap(block)-len(block))
		b.blocks[i] = append(block, p[:take]...)
		p = p[take:]
		b.size += take
	}
	return n, nil
}

func (b *codexBody) reader() io.ReadCloser {
	// Buffers.Read consumes the slice headers, not the underlying payload.
	blocks := slices.Clone(b.blocks)
	return io.NopCloser(&blocks)
}

func compressCodexRequest(ctx context.Context, raw []byte) *codexBody {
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
	var packed codexBody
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
	return &packed
}
