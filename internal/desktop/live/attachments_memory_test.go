package live

import (
	"bytes"
	"runtime"
	"testing"
	"weak"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestImageDownloadSinkAllocatesOnceOnFirstChunk(t *testing.T) {
	const size = 3*protocol.FILE_TRANSFER_CHUNK_BYTES + 17
	var sink = imageDownloadSink{limit: size}
	if _, err := sink.Write(nil); err != nil || sink.data != nil {
		t.Fatal("empty write allocated a buffer")
	}
	data := bytes.Repeat([]byte("a"), size+1)
	if n, err := sink.Write(data); n != 0 || err == nil || sink.data != nil {
		t.Fatal("oversized write should fail before allocation")
	}
	if _, err := sink.Write(data[:1]); err != nil || cap(sink.data) != size {
		t.Fatalf("first chunk: capacity %d, error %v", cap(sink.data), err)
	}
	first := &sink.data[0]
	for start := 1; start < size; start += protocol.FILE_TRANSFER_CHUNK_BYTES {
		end := min(start+protocol.FILE_TRANSFER_CHUNK_BYTES, size)
		if n, err := sink.Write(data[start:end]); err != nil || n != end-start || &sink.data[0] != first {
			t.Fatalf("chunk at %d: wrote %d, error %v", start, n, err)
		}
	}
	if n, err := sink.Write(data[:1]); n != 0 || err == nil || !bytes.Equal(sink.data, data[:size]) {
		t.Fatal("overflow corrupted the received image")
	}
}

func BenchmarkImageDownloadSink(b *testing.B) {
	const size = 8 << 20
	chunk := make([]byte, protocol.FILE_TRANSFER_CHUNK_BYTES)
	b.SetBytes(size)
	b.ReportAllocs()
	for b.Loop() {
		sink := imageDownloadSink{limit: size}
		for len(sink.data) < size {
			if _, err := sink.Write(chunk[:min(len(chunk), size-len(sink.data))]); err != nil {
				b.Fatal(err)
			}
		}
		runtime.KeepAlive(sink.data)
	}
}

func TestViewerBitmapReleasesEncodedImage(t *testing.T) {
	for name, decode := range map[string]func([]byte) (*ui.Bitmap, error){
		"attachment": func(data []byte) (*ui.Bitmap, error) { return decodeAttachmentBitmap(data) },
		"remote":     decodeRemoteBitmap,
	} {
		t.Run(name, func(t *testing.T) {
			data := cardPNG(t, 800, 400)
			encoded := weak.Make(&data[0])
			bitmap, err := decode(data)
			if err != nil {
				t.Fatal(err)
			}
			defer releaseAttachmentBitmap(bitmap)
			data = nil
			runtime.GC()
			runtime.GC()
			if encoded.Value() != nil {
				t.Error("viewer bitmap retained encoded bytes")
			}
			if w, h := bitmap.Size(); w != 800 || h != 400 {
				t.Fatalf("viewer size %dx%d", w, h)
			}
		})
	}
}
