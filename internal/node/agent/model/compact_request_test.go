package model

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func compactImageFixture(images int) map[string]any {
	url := "data:image/png;base64," + strings.Repeat("A", 256<<10)
	input := []any{
		map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": "Check <html> & \n\u2028\xff"}}},
		map[string]any{"type": "function_call", "name": "capture", "arguments": `{"depth":2}`},
		map[string]any{"type": "reasoning", "encrypted_content": "opaque", "summary": []any{}},
	}
	for range images {
		input = append(input, map[string]any{"type": "function_call_output", "output": []any{
			map[string]any{"type": "input_text", "text": "result"},
			map[string]any{"type": "input_image", "image_url": url},
		}})
	}
	return map[string]any{"model": "test", "input": input, "instructions": "Hello", "prompt_cache_key": "cache"}
}

func TestCompactRequestBytes(t *testing.T) {
	for _, request := range []map[string]any{
		compactImageFixture(0),
		compactImageFixture(3),
		{"input": []any{map[string]any{"output": strings.Repeat("<&>", 30000), "extra": json.RawMessage(`{"z":2, "a":1}`)}}},
		{"input": nil, "instructions": strings.Repeat("a", 1<<17), "extra": json.Number("12345.00")},
	} {
		want, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := compactRequestBytes(request); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("changed compact request encoding, length %d, want %d, error %v", len(got), len(want), err)
		}
	}
	bad := compactImageFixture(1)
	bad["extra"] = json.RawMessage(`{"bad"`)
	if partial, err := compactRequestBytes(bad); err == nil || partial != nil {
		t.Fatal("invalid extension produced a partial request")
	}
}

func BenchmarkCompactRequestBytes(b *testing.B) {
	request := compactImageFixture(32)
	for _, tc := range []struct {
		name   string
		encode func(map[string]any) ([]byte, error)
	}{
		{"Marshal", func(request map[string]any) ([]byte, error) { return json.Marshal(request) }},
		{"Presized", compactRequestBytes},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(32 * (256 << 10))
			for b.Loop() {
				if _, err := tc.encode(request); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
