package model

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"charm.land/fantasy"
	"github.com/openai/openai-go/v3/packages/ssestream"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func New(ctx context.Context, binding Binding) (fantasy.LanguageModel, error) {
	config, err := transportBinding(binding)
	if err != nil {
		return nil, err
	}
	if binding.Provider.Api == protocol.ConversationModelApiAzureAi {
		config, err = foundryBinding(ctx, binding, config)
		if err != nil {
			return nil, err
		}
	}
	discoverContext(ctx, binding, config)
	return newSDK(ctx, config)
}

func newSDK(_ context.Context, config transportConfig) (fantasy.LanguageModel, error) {
	// GenAI fills an empty key from the process environment even with a custom
	// endpoint. Only the captured provider's explicit credential may leave Node.
	if config.Kind == "google" && config.Key == "" {
		return nil, &Failure{Kind: NotConfigured, Message: "Gemini requires an explicitly configured API key"}
	}
	var transport http.RoundTripper = responseTransport{base: modelTransport(), http1: modelHTTP1Transport(), stall: stallTimeout}
	if config.Kind == "anthropic" && config.OAuth {
		transport = claudeTransport{base: transport}
	}
	if config.vertex != nil {
		transport = vertexTransport{base: transport, account: config.vertex}
	}
	return &sdkModel{config: config, client: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (model *sdkModel) Stream(ctx context.Context, call fantasy.Call) (fantasy.StreamResponse, error) {
	body, err := streamRequest(model.config, call)
	if err != nil {
		return nil, err
	}
	if persistent := persistentOptions(call); persistent != nil && persistent.Deadline != "" {
		deadline, err := time.Parse(time.RFC3339, persistent.Deadline)
		if err != nil || !time.Now().Before(deadline) {
			return nil, persistentDeadlineExceeded()
		}
	}
	// `/responses/compact` takes a few members of the body as they are; the
	// ordered main-request encoding would be discarded.
	compactWindow := model.config.Kind == "responses" && nativeRequest(call) != nil
	var raw []byte
	var images responseImages
	streamEnabled := body["stream"] == true
	if !compactWindow {
		var deferred *responseImages
		if model.config.Kind == "responses" && streamEnabled {
			deferred = &images
		}
		if raw, err = prepareSourceRequest(model.config, call, body, deferred); err != nil {
			return nil, err
		}
	}
	if model.config.Kind != "google" && !compactWindow && persistentOptions(call) == nil {
		// The other transports consume only the encoded request.
		body = nil
	}
	return func(yield func(fantasy.StreamPart) bool) {
		owner, cancel := context.WithCancel(ctx)
		defer cancel()
		facts := &responseFacts{family: model.config.Kind}
		defer func() {
			if facts.observer != nil {
				facts.observer.Close()
			}
		}()
		owner = context.WithValue(owner, factsKey{}, facts)
		emitter := &sdkEmitter{ctx: owner, config: model.config, facts: facts, yield: yield}
		if persistent := persistentOptions(call); persistent != nil {
			emitter.persistent = persistent.capture(body)
		}
		switch model.config.Kind {
		case "anthropic":
			model.streamAnthropic(owner, raw, call, emitter)
		case "google":
			model.streamGoogle(context.WithValue(owner, sourceBodyKey{}, raw), body, call, emitter)
		case "responses":
			if compactWindow {
				model.compactResponses(owner, body, call, emitter)
				return
			}
			model.streamResponses(owner, raw, images, streamEnabled, call, emitter)
		default:
			model.streamChat(owner, raw, call, emitter)
		}
	}, nil
}

func (emitter *sdkEmitter) fail(cause error) {
	if emitter.ctx.Err() == nil && emitter.facts.status == 0 {
		if failure := certificateVerificationFailure(cause); failure != nil {
			emitter.emit(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: failure})
			return
		}
		// No HTTP response reached this transport, so a completion event was not yet expected.
		if errors.Is(cause, io.EOF) || errors.Is(cause, io.ErrUnexpectedEOF) {
			emitter.emit(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: &Failure{Kind: Network, Message: "Model connection ended before response headers"}})
			return
		}
	}
	message := "model stream failed"
	if errors.Is(cause, context.Canceled) || errors.Is(emitter.ctx.Err(), context.Canceled) {
		message = "model request cancelled"
	} else if emitter.facts.status >= 400 {
		message = fmt.Sprintf("model request failed (HTTP %d)", emitter.facts.status)
	}
	headers := map[string]string{}
	for key, values := range emitter.facts.headers {
		if len(values) > 0 {
			headers[key] = values[0]
		}
	}
	if len(emitter.facts.body) == 0 {
		var raw interface{ RawJSON() string }
		if errors.As(cause, &raw) {
			emitter.facts.body = []byte(raw.RawJSON())
		}
	}
	if len(emitter.facts.body) == 0 {
		var streamError *ssestream.StreamError
		if errors.As(cause, &streamError) {
			emitter.facts.body = append([]byte(nil), streamError.Event.Data...)
		}
	}
	failure := &fantasy.ProviderError{Message: message, Cause: cause, StatusCode: emitter.facts.status, ResponseHeaders: headers, ResponseBody: emitter.facts.body}
	emitter.emit(fantasy.StreamPart{Type: fantasy.StreamPartTypeError, Error: withResponseHints(failure, emitter.facts.status, emitter.facts.headers)})
}
