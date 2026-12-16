package model

import (
	"bytes"
	"os"
	"runtime"
	"strings"
	"testing"

	"charm.land/fantasy"
)

func TestResponseMessageWireParity(t *testing.T) {
	message := func(parts ...any) any { return map[string]any{"type": "message", "role": "user", "content": parts} }
	text := "<x> & \"quoted\"\t\n\u2028\u2029\x00世界"
	input := []any{
		message(map[string]any{"type": "input_text", "text": text}),
		message(map[string]any{"type": "output_text", "text": ""}),
		message(map[string]any{"type": "input_image", "detail": "auto", "image_url": "data:image/png;base64,+/8="}),
		message(map[string]any{"type": "input_file", "filename": text, "file_data": "data:application/pdf;base64,+/8="}),
		message(map[string]any{"type": "input_text", "text": "\xff"}),
		message(map[string]any{"type": "input_text", "text": text, "prompt_cache_breakpoint": map[string]any{"mode": "explicit"}}),
		message(map[string]any{"type": "output_text", "text": text, "annotations": []any{map[string]any{"text": "<x>"}}}),
		message(map[string]any{"type": "input_text", "text": text}, map[string]any{"type": "input_text", "text": "more"}),
		map[string]any{"type": "message", "role": "assistant", "content": text, "id": "x", "status": "completed"},
	}
	image := "data:image/png;base64," + strings.Repeat("x", 128<<10)
	large := message(map[string]any{"type": "input_image", "detail": "auto", "image_url": image})
	for _, items := range [][]any{input[:1], input, input[:0], nil, {large}, append(input, large)} {
		var original []sourceResponseItem
		if err := decodeSource(items, &original); err != nil {
			t.Fatal(err)
		}
		want := append([]byte(`{"input":`), claudeJSON(original)...)
		want = append(want, '}')
		got, err := encodeSourceFields("responses", map[string]any{"input": items}, []string{"input"}, fantasy.Call{})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("wire mismatch for %d messages, got %d bytes, want %d", len(items), len(got), len(want))
		}
	}
}

func TestResponseContentEscaping(t *testing.T) {
	text := "<x> & \"quoted\"\t\n\u2028\u2029\x00world"
	const quoted = `"<x> & \"quoted\"\t\n\u2028\u2029\u0000world"`
	for _, tc := range []struct {
		content sourceResponseContent
		want    string
	}{
		{sourceResponseContent{Text: &text}, quoted},
		{sourceResponseContent{Parts: []sourceResponsePart{{Type: "input_text", Text: &text}}}, `[{"type":"input_text","text":` + quoted + `}]`},
	} {
		if got := string(claudeJSON(tc.content)); got != tc.want {
			t.Fatalf("encoded %s, want %s", got, tc.want)
		}
	}
}

func BenchmarkResponseMessageWire(b *testing.B) {
	for _, kind := range []string{"text", "mixed"} {
		b.Run(kind, func(b *testing.B) {
			var input []any
			text := strings.Repeat("A line of conversation with <code> and \"quotes\".\n", 32)
			for range 96 {
				input = append(input, map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": text}}})
			}
			if kind == "mixed" {
				image := map[string]any{"type": "input_image", "detail": "auto", "image_url": "data:image/png;base64," + strings.Repeat("x", 1<<20)}
				input = append(input, map[string]any{"type": "function_call_output", "call_id": "id", "output": []any{image}})
			}
			body := map[string]any{"input": input, "stream": true}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := encodeSourceFields("responses", body, []string{"input", "stream"}, fantasy.Call{}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// Exercise the complete request and stream on a fixed history. Budget total
// allocations separately from retained heap so transient copies are visible.
func TestResponsesMemoryStress(t *testing.T) {
	if os.Getenv("SAILRY_MEMORY_STRESS") == "" {
		t.Skip("run the memory stress suite")
	}
	const delta = `data: {"type":"response.output_text.delta","item_id":"msg_fixture","delta":"word "}` + "\n\n"
	const done = `data: {"type":"response.completed","response":{"status":"completed","output":[]}}` + "\n\n"
	model := responsesEventFixture(strings.Repeat(delta, 128)+done, nil)
	var call fantasy.Call
	for range 96 {
		call.Prompt = append(call.Prompt, fantasy.Message{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.TextPart{Text: strings.Repeat("history ", 256)}}})
	}
	call.Prompt = append(call.Prompt, fantasy.Message{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.FilePart{MediaType: "image/png", Data: make([]byte, 1<<20)}}})
	var baseline uint64
	for round := range 17 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		stream, err := model.Stream(t.Context(), call)
		if err != nil {
			t.Fatal(err)
		}
		deltas, finishes := 0, 0
		for part := range stream {
			switch part.Type {
			case fantasy.StreamPartTypeTextDelta:
				deltas++
			case fantasy.StreamPartTypeFinish:
				finishes++
			case fantasy.StreamPartTypeError:
				t.Fatal(part.Error)
			}
		}
		if deltas != 128 || finishes != 1 {
			t.Fatalf("received %d deltas and %d finishes", deltas, finishes)
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		runtime.KeepAlive(call)
		if round == 0 {
			baseline = after.HeapAlloc
			continue
		}
		allocated := after.TotalAlloc - before.TotalAlloc
		t.Logf("round=%d allocated=%d KiB live=%d KiB growth=%d KiB", round, allocated>>10, after.HeapAlloc>>10, (int64(after.HeapAlloc)-int64(baseline))/1024)
		if allocated > 7<<20 || after.HeapAlloc > baseline+4<<20 {
			t.Fatalf("request exceeded memory budget in round %d", round)
		}
	}
}
