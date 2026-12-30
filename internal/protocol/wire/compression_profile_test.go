package wire

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestFrameCompressionThresholds(t *testing.T) {
	for _, size := range []int{511, 512, 1023, 1024} {
		value := strings.Repeat("a", size-2) // Include the JSON quotes in the threshold.
		for _, test := range []struct {
			name                    string
			write                   func(io.Writer, any, bool) error
			enabled, wantCompressed bool
		}{
			{"default", Write, true, size >= 1024},
			{"compact", WriteCompact, true, size >= 512},
			{"unnegotiated", WriteCompact, false, false},
		} {
			t.Run(fmt.Sprintf("%s/%d", test.name, size), func(t *testing.T) {
				var frame bytes.Buffer
				if err := test.write(&frame, value, test.enabled); err != nil {
					t.Fatal(err)
				}
				compressed := binary.BigEndian.Uint32(frame.Bytes())&compressedFlag != 0
				if compressed != test.wantCompressed || compressed != (frame.Len() < size+4) {
					t.Fatalf("compressed = %v, frame = %d bytes", compressed, frame.Len())
				}
				var got string
				if err := Read(&frame, &got, test.enabled); err != nil || got != value {
					t.Fatalf("read %d bytes, %v", len(got), err)
				}
			})
		}
	}
}

// Vary the IDs, names and timestamps instead of benchmarking a repeated byte.
func BenchmarkFrameCompressionProfiles(b *testing.B) {
	for _, n := range []int{2, 4, 7, 64} {
		var data bytes.Buffer
		data.WriteString(`{"kind":"update","data":{"kind":"sessions","items":[`)
		for i := range n {
			if i != 0 {
				data.WriteByte(',')
			}
			fmt.Fprintf(&data, `{"id":"%08x","title":"Review internal/link/file%d.go","status":"running","project_id":"%08x","updated_at":%d}`, uint32(i*1234567), i, uint32(i%7), 1780023200+i)
		}
		data.WriteString(`]}}`)
		value := json.RawMessage(data.Bytes())
		for _, profile := range []struct {
			name  string
			write func(io.Writer, any, bool) error
		}{{"default", Write}, {"compact", WriteCompact}} {
			b.Run(fmt.Sprintf("%d/%s", len(value), profile.name), func(b *testing.B) {
				var frame bytes.Buffer
				b.ReportAllocs()
				for b.Loop() {
					frame.Reset()
					if err := profile.write(&frame, value, true); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(float64(frame.Len()), "frame-B")
			})
		}
	}
}
