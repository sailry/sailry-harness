package model

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"charm.land/fantasy"
	"github.com/klauspost/compress/zstd"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Mix repeatable prose with high-entropy base64, as in inline attachments.
func codexLargePrompt() string {
	data := make([]byte, 3_725_000)
	rand.NewChaCha8([32]byte{}).Read(data)
	return strings.Repeat("Read the project history and compare these tool results. ", 7900) + base64.StdEncoding.EncodeToString(data)
}

func TestCodexLargeRequestCompression(t *testing.T) {
	t.Parallel()
	t.Run("same account", func(t *testing.T) { checkCodexCompression(t, false) })
	t.Run("renewed credential", func(t *testing.T) { checkCodexCompression(t, true) })
}

func checkCodexCompression(t *testing.T, renew bool) {
	t.Helper()
	binding := persistentBinding(t, protocol.AuthenticationChatGptOAuth)
	config, err := transportBinding(binding)
	if err != nil {
		t.Fatal(err)
	}
	call, err := BuildVisibleProjectedCall(binding, Request{System: codexLargePrompt()})
	if err != nil {
		t.Fatal(err)
	}
	body, err := streamRequest(config, call)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sourceRequestBytes(config, call, body)
	if err != nil {
		t.Fatal(err)
	}
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer decoder.Close()
	var attempts []Attempt
	hits := 0
	wire := sdkFixtureRoundTripper(func(req *http.Request) (*http.Response, error) {
		hits++
		defer req.Body.Close()
		if req.Header.Get("Content-Type") != "application/json" || req.Header.Get("Originator") != "codex_cli_rs" ||
			req.Header.Get("Session-Id") != binding.Session.String() || req.Header.Get("ChatGPT-Account-ID") != "fixture" {
			t.Fatal("Codex authentication or routing changed")
		}
		data, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		if req.ContentLength != int64(len(data)) || req.GetBody == nil {
			t.Fatal("wire body must have a matching length and be replayable")
		}
		replay, err := req.GetBody()
		if err != nil {
			t.Fatal(err)
		}
		defer replay.Close()
		replayed, err := io.ReadAll(replay)
		if err != nil || !bytes.Equal(data, replayed) {
			t.Fatal("GetBody changed the wire request")
		}
		if hits == 1 {
			if req.Header.Get("Content-Encoding") != "zstd" || len(data) > len(raw)*3/4 {
				t.Fatalf("first request encoding = %q, sent %d of %d bytes", req.Header.Get("Content-Encoding"), len(data), len(raw))
			}
			decoded, err := decoder.DecodeAll(data, nil)
			if err != nil || !bytes.Equal(decoded, raw) {
				t.Fatalf("compressed request changed the Responses JSON: %v", err)
			}
			t.Logf("synthetic history: %d bytes to %d bytes", len(raw), len(data))
			return &http.Response{StatusCode: http.StatusUnsupportedMediaType, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"Unsupported encoding"}}`))}, nil
		}
		if hits != 2 || len(attempts) != 1 || req.Header.Get("Content-Encoding") != "" || !bytes.Equal(data, raw) {
			t.Fatal("415 must let the retry policy resend the original JSON once")
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(bytes.NewReader(fixture(t, "responses-text.sse")))}, nil
	})
	language, err := newSDK(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	client := language.(*sdkModel).client
	transport := client.Transport.(responseTransport)
	transport.base, transport.http1 = wire, wire
	client.Transport = transport
	ctx := t.Context()
	rebuilds := 0
	if renew {
		ctx = WithAccountRefresh(ctx, binding, func(context.Context) (Binding, error) {
			fresh := binding
			secret := protocol.NewSecret(strings.Replace(binding.Secret.Expose(), "fixture", "renewed", 1))
			fresh.Secret = &secret
			return fresh, nil
		}, func(ctx context.Context, b Binding) (fantasy.LanguageModel, error) {
			c, err := transportBinding(b)
			if err != nil {
				return nil, err
			}
			rebuilds++
			return &sdkModel{config: c, client: client}, nil
		})
	}
	timer := &policyClock{}
	err = Run(ctx, language, call, Main, timer, func(a Attempt) error {
		attempts = append(attempts, a)
		if a.RequestBytes == nil || *a.RequestBytes != uint64(len(raw)) || a.DispatchUs == nil {
			t.Fatal("request observations must describe the original JSON")
		}
		return nil
	}, nil, nil)
	if renew && rebuilds != 1 {
		t.Fatalf("credential renewals = %d, want 1", rebuilds)
	}
	if err != nil || hits != 2 || len(attempts) != 2 || len(timer.delays) != 1 {
		t.Fatalf("requests=%d, attempts=%d, waits=%v: %v", hits, len(attempts), timer.delays, err)
	}
	if attempts[0].Status == nil || *attempts[0].Status != 415 || attempts[0].RetryDelay == nil || attempts[1].Failure != nil ||
		attempts[0].RequestID != attempts[1].RequestID || !reflect.DeepEqual(attempts[0].Categories, attempts[1].Categories) {
		t.Fatal("fallback changed request identity, observations or retry eligibility")
	}
}

func TestCodexCompressionScope(t *testing.T) {
	t.Parallel()
	const endpoint = "https://chatgpt.com/backend-api/codex"
	for _, tc := range []struct {
		name, endpoint, header string
		apiKey, small, custom  bool
	}{
		{name: "API key on same URL", endpoint: endpoint, apiKey: true},
		{name: "gateway", endpoint: "https://chatgpt.com.example.test/backend-api/codex"},
		{name: "different path", endpoint: "https://chatgpt.com/v1"},
		{name: "plain HTTP", endpoint: "http://chatgpt.com/backend-api/codex"},
		{name: "small", endpoint: endpoint, small: true},
		{name: "provider header", endpoint: endpoint, custom: true},
		{name: "request override", endpoint: endpoint, header: "X-Custom"},
		{name: "encoding override", endpoint: endpoint, header: "Content-Encoding"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := protocol.AuthenticationChatGptOAuth
			if tc.apiKey {
				auth = protocol.AuthenticationApiKey
			}
			binding := persistentBinding(t, auth)
			if tc.custom {
				binding.Provider.Headers = map[string]string{"X-Fixture": "custom"}
			}
			config, err := transportBinding(binding)
			if err != nil {
				t.Fatal(err)
			}
			config.Endpoint = tc.endpoint
			text := "short"
			if !tc.small {
				text = strings.Repeat(text, 70000)
			}
			call := fantasy.Call{Prompt: fantasy.Prompt{{Role: fantasy.MessageRoleUser, Content: []fantasy.MessagePart{fantasy.TextPart{Text: text}}}}}
			if tc.header != "" {
				call.Headers = map[string]string{tc.header: "identity"}
			}
			hits := 0
			wire := sdkFixtureRoundTripper(func(req *http.Request) (*http.Response, error) {
				hits++
				defer req.Body.Close()
				payload, err := io.ReadAll(req.Body)
				if err != nil || !bytes.Contains(payload, []byte(text)) || req.Header.Get("Content-Encoding") != call.Headers["Content-Encoding"] {
					t.Fatal("request or encoding changed outside the eligible Codex route")
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(bytes.NewReader(fixture(t, "responses-text.sse")))}, nil
			})
			collect(t, &sdkModel{config: config, client: &http.Client{Transport: responseTransport{base: wire, stall: stallTimeout}}}, call)
			if hits != 1 {
				t.Fatalf("got %d requests", hits)
			}
		})
	}
}

func TestCodexCompressionRespectsPreparedBodyAndCancellation(t *testing.T) {
	t.Parallel()
	raw := responsesLongHistoryFixture(t)
	for _, mode := range []string{"cancelled", "authority", "signed", "changed body", "encoding"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ctx = context.WithValue(ctx, factsKey{}, &responseFacts{family: "responses", codex: &codexCompression{}})
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, codexResponsesURL, bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			req = withPreparedRequestObservation(req, raw)
			expected := raw
			switch mode {
			case "cancelled":
				cancel()
			case "authority":
				req.Host = "proxy.example.test"
			case "signed":
				req.Header.Set("Signature", "captured")
			case "encoding":
				req.Header.Set("Content-Encoding", "")
			case "changed body":
				expected = bytes.Repeat([]byte(" "), len(raw))
				req.Body = io.NopCloser(bytes.NewReader(expected))
				req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(expected)), nil }
			}
			sent := false
			wire := sdkFixtureRoundTripper(func(r *http.Request) (*http.Response, error) {
				sent = true
				defer r.Body.Close()
				actual, err := io.ReadAll(r.Body)
				if err != nil || !bytes.Equal(actual, expected) || r.Header.Get("Content-Encoding") != "" {
					t.Fatal("altered protected request")
				}
				return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
			})
			res, err := (responseTransport{base: wire, stall: stallTimeout}).RoundTrip(req)
			if res != nil {
				res.Body.Close()
			}
			if mode == "cancelled" {
				if sent || !errors.Is(err, context.Canceled) {
					t.Fatalf("canceled request sent=%v err=%v", sent, err)
				}
			} else if !sent || err != nil {
				t.Fatalf("sent=%v err=%v", sent, err)
			}
		})
	}
}

func BenchmarkCodexCompression(b *testing.B) {
	raw := []byte(codexLargePrompt())
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		if packed := compressCodexRequest(b.Context(), raw); packed == nil || packed.size == 0 {
			b.Fatal("empty compressed body")
		}
	}
}

func BenchmarkCodexTextBody(b *testing.B) {
	raw := bytes.Repeat([]byte("Read the project history and compare these tool results. "), 32768)
	c := new(codexCompression)
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		request, err := http.NewRequestWithContext(b.Context(), http.MethodPost, codexResponsesURL, bytes.NewReader(raw))
		if err != nil {
			b.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		wire, ok := c.prepare(request, raw)
		if !ok {
			b.Fatal("request not compressed")
		}
		n, err := io.Copy(io.Discard, wire.Body)
		wire.Body.Close()
		if err != nil || n != wire.ContentLength {
			b.Fatalf("copied %d of %d bytes: %v", n, wire.ContentLength, err)
		}
	}
}

func TestCodexBodyReadersAreIndependent(t *testing.T) {
	var body codexBody
	scratch := []byte("one")
	body.Write(scratch)
	copy(scratch, "two")
	body.Write(scratch)
	clear(scratch)

	first := body.reader()
	defer first.Close()
	if _, err := io.ReadFull(first, make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	second := body.reader()
	defer second.Close()
	if all, err := io.ReadAll(second); err != nil || string(all) != "onetwo" || len(all) != body.size {
		t.Fatalf("replay = %q, %v", all, err)
	}
	if tail, err := io.ReadAll(first); err != nil || string(tail) != "wo" {
		t.Fatalf("interrupted upload = %q, %v", tail, err)
	}
}

func TestCodexReplayDuringInterruptedUpload(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	raw := []byte(codexLargePrompt())
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, codexResponsesURL, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	wire, ok := new(codexCompression).prepare(request, raw)
	if !ok {
		t.Fatal("request not compressed")
	}
	defer wire.Body.Close()
	var original bytes.Buffer
	if _, err := io.CopyN(&original, wire.Body, 300<<10); err != nil {
		t.Fatal(err)
	}
	replay, err := wire.GetBody()
	if err != nil {
		t.Fatal(err)
	}
	defer replay.Close()
	if _, err := original.ReadFrom(wire.Body); err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(replay); err != nil || !bytes.Equal(data, original.Bytes()) {
		t.Fatalf("replay differs from interrupted upload: %v", err)
	}
	cancel()
	if _, err := wire.GetBody(); !errors.Is(err, context.Canceled) {
		t.Fatalf("replay after cancellation: %v", err)
	}
}
