package model

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/klauspost/compress/zstd"
	"github.com/sailry/sailry-harness/internal/node/agent/clock"
)

func imageHistoryCall(size int) fantasy.Call {
	var call fantasy.Call
	for range 96 {
		call.Prompt = append(call.Prompt, fantasy.Message{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.TextPart{Text: strings.Repeat("history ", 256)}}})
	}
	for i, id := range []string{"first", "second", "third"} {
		data := make([]byte, size)
		for j := range data {
			data[j] = byte(i + j*31)
		}
		call.Prompt = append(call.Prompt, fantasy.Message{Role: fantasy.MessageRoleTool, Content: []fantasy.MessagePart{
			fantasy.ToolResultPart{ToolCallID: id, Output: fantasy.ToolResultOutputContentText{Text: "capture"}},
			fantasy.FilePart{MediaType: "image/png", Data: data},
		}})
	}
	return call
}

func TestResponsesImageStreamMemory(t *testing.T) {
	if os.Getenv("SAILRY_MEMORY_STRESS") == "" {
		t.Skip("run the memory stress suite")
	}
	const wire = "data: " + `{"type":"response.output_text.delta","item_id":"msg_fixture","delta":"word "}` + "\n\n" +
		"data: " + `{"type":"response.completed","response":{"status":"completed","output":[]}}` + "\n\n"
	call := imageHistoryCall(4 << 20)
	var sent int64
	var retained *http.Request
	sdk := responsesEventFixture(wire, func(req *http.Request) {
		retained = req
		n, err := io.Copy(io.Discard, req.Body)
		if err != nil || n != req.ContentLength || n < 16<<20 {
			t.Fatalf("upload: %d of %d: %v", n, req.ContentLength, err)
		}
		sent = n
	})
	sdk.client.Transport = responseTransport{base: sdk.client.Transport, stall: time.Minute}
	var before, during runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	stream, err := sdk.Stream(t.Context(), call)
	if err != nil {
		t.Fatal(err)
	}
	var seen bool
	for part := range stream {
		if part.Type == fantasy.StreamPartTypeError {
			t.Fatal(part.Error)
		}
		if part.Type == fantasy.StreamPartTypeTextDelta {
			seen = true
			runtime.GC()
			runtime.ReadMemStats(&during)
		}
	}
	runtime.KeepAlive(retained)
	runtime.KeepAlive(call)
	runtime.KeepAlive(stream)
	if !seen {
		t.Fatal("missing stream delta")
	}
	live := int64(during.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("wire=%d KiB allocated=%d KiB live above source=%d KiB", sent>>10, (during.TotalAlloc-before.TotalAlloc)>>10, live>>10)
	if live > 4<<20 {
		t.Fatal("stream retained the encoded images")
	}
}

func TestResponsesImageUploadReplay(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		name := "ordinary"
		if compressed {
			name = "compressed"
		}
		t.Run(name, func(t *testing.T) {
			call := imageHistoryCall(65537)
			call.Prompt = append(call.Prompt, fantasy.Message{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{
				fantasy.TextPart{Text: "end of history"}, fantasy.FilePart{MediaType: "image/png", Data: bytes.Repeat([]byte{1, 2, 3}, 32769)},
			}})
			const done = "data: " + `{"type":"response.completed","response":{"status":"completed","output":[]}}` + "\n\n"
			var want []byte
			requests := 0
			sdk := responsesEventFixture(done, func(req *http.Request) {
				requests++
				prepared, _ := req.Context().Value(preparedRequestObservationKey{}).(preparedRequestObservation)
				if prepared.upload == nil || req.GetBody == nil {
					t.Fatal("missing replayable image upload")
				}
				// A replay can begin while the first reader is partway through.
				initial := make([]byte, 16)
				if _, err := io.ReadFull(req.Body, initial); err != nil {
					t.Fatal(err)
				}
				replay, err := req.GetBody()
				if err != nil {
					t.Fatal(err)
				}
				defer replay.Close()
				tail, err := io.ReadAll(req.Body)
				if err != nil {
					t.Fatal(err)
				}
				sent := append(initial, tail...)
				if prepared.upload.snapshot() != nil {
					t.Fatal("request retained expanded images after upload")
				}
				again, err := io.ReadAll(replay)
				if err != nil || req.ContentLength != int64(len(sent)) || !bytes.Equal(again, sent) {
					t.Fatalf("replay differs from upload: %v", err)
				}
				if compressed {
					if req.Header.Get("Content-Encoding") != "zstd" {
						t.Fatal("missing compression")
					}
					decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
					if err != nil {
						t.Fatal(err)
					}
					defer decoder.Close()
					sent, err = decoder.DecodeAll(sent, nil)
					if err != nil {
						t.Fatal(err)
					}
				}
				if !bytes.Equal(sent, want) {
					t.Fatal("upload changed image contents or request layout")
				}
			})
			if compressed {
				sdk.config.Endpoint = strings.TrimSuffix(codexResponsesURL, "/responses")
				sdk.config.codex = new(codexCompression)
			}
			sdk.client.Transport = responseTransport{base: sdk.client.Transport, stall: time.Minute}
			body, err := requestJSON(sdk.config, call)
			if err != nil {
				t.Fatal(err)
			}
			want, err = sourceRequestBytes(sdk.config, call, body)
			if err != nil {
				t.Fatal(err)
			}
			ctx, capture := captureAttempt(t.Context(), call, clock.System{}, time.Now())
			stream, err := sdk.Stream(ctx, call)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				for part := range stream {
					if part.Type == fantasy.StreamPartTypeError {
						t.Fatal(part.Error)
					}
				}
				if capture.requestBytes == nil || *capture.requestBytes != uint64(len(want)) {
					t.Fatal("request accounting lost the original JSON size")
				}
			}
			if requests != 2 {
				t.Fatalf("requests = %d", requests)
			}
		})
	}
}

func TestInterruptedImageUpload(t *testing.T) {
	source := imageRequest{template: []byte(`[""]`), images: responseImages{{offset: 2, data: []byte("abcd")}}}
	first, err := source.open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(first, make([]byte, 3)); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil || first.snapshot() != nil {
		t.Fatal("partial upload was retained")
	}
	second, err := source.open()
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if got, err := io.ReadAll(second); err != nil || string(got) != `["YWJjZA=="]` {
		t.Fatalf("replay after close: %q, %v", got, err)
	}
}
