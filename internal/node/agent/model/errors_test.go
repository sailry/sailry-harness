package model

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestFailureRetryHints(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		status     int
		code       string
		kind       FailureKind
		overloaded bool
	}{
		{"rate limit", 429, "", RateLimited, true},
		{"stream rate limit", 200, "rate_limit_error", RateLimited, true},
		{"service unavailable", 503, "", Unavailable, false},
		{"service overloaded", 503, "overloaded_error", Unavailable, true},
		{"overload status", 529, "", Unavailable, true},
		{"overload code", 200, "overloaded_error", Unavailable, true},
		{"busy code", 200, "server_busy", Unavailable, true},
		{"timeout", 408, "", Unavailable, false},
		{"server error", 500, "", Unavailable, false},
		{"bad gateway", 502, "", Unavailable, false},
		{"gateway timeout", 504, "", Unavailable, false},
		{"quota before rate limit", 429, "insufficient_quota", Quota, false},
		{"quota before overload status", 529, "insufficient_quota", Quota, false},
		{"forbidden before overload code", 403, "overloaded_error", Authentication, false},
		{"authentication before overload code", 401, "overloaded_error", Authentication, false},
		{"context before overload status", 529, "context_length_exceeded", ContextOverflow, false},
		{"invalid request", 400, "invalid_request", InvalidRequest, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{"error": map[string]any{"code": test.code, "message": "request failed"}})
			if err != nil {
				t.Fatal(err)
			}
			failure := Classify(&fantasy.ProviderError{StatusCode: test.status, ResponseBody: body,
				ResponseHeaders: map[string]string{"rEtRy-AfTeR": "7", "Retry-After": "Wed, 21 Oct 2037 07:28:00 GMT", "X-Private": "not retry advice"}})
			if failure.Kind != test.kind || failure.overloaded != test.overloaded {
				t.Fatalf("classification: kind=%s overloaded=%t", failure.Kind, failure.overloaded)
			}
			if !slices.Equal(failure.retryAfter, []string{"Wed, 21 Oct 2037 07:28:00 GMT", "7"}) {
				t.Fatal("case-insensitive raw retry advice was lost or unrelated headers were retained")
			}
			if !failure.Retryable() && failure.overloaded {
				t.Fatal("retry advice made a permanent failure overloaded")
			}
		})
	}
	for _, status := range []int{200, 500, 503} {
		t.Run(fmt.Sprintf("overload type alongside a generic error code HTTP%d", status), func(t *testing.T) {
			failure := Classify(&fantasy.ProviderError{StatusCode: status, ResponseBody: []byte(`{"error":{"code":"api_error","type":"overloaded_error","message":"busy"}}`)})
			if failure.Kind != Unavailable || !failure.overloaded {
				t.Fatal("the primary error code hid explicit overload advice")
			}
		})
	}
}

func TestExhaustedProviderAccountPoolRetries(t *testing.T) {
	t.Parallel()
	failure := Classify(&fantasy.ProviderError{
		StatusCode:   502,
		ResponseBody: []byte(`{"error":{"code":"server_error","message":"All available accounts exhausted"}}`),
	})
	if failure.Kind != Quota || !failure.Retryable() || failure.overloaded {
		t.Fatalf("exhausted provider pool classification: kind=%s retryable=%t", failure.Kind, failure.Retryable())
	}
}

func TestBalanceAndPermissionClassification(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		status    int
		body      string
		kind      FailureKind
		retryable bool
		reason    protocol.ModelFailure
	}{
		{"403 insufficient balance message", 403, `{"error":{"message":"insufficient balance"}}`, Authentication, true, protocol.ModelFailureRequest},
		{"403 insufficient balance code", 403, `{"error":{"code":"insufficient_balance","message":"request denied"}}`, Quota, true, protocol.ModelFailureQuota},
		{"403 localized message", 403, `{"error":{"message":"账户余额不足"}}`, Authentication, true, protocol.ModelFailureRequest},
		{"402 payment required", 402, `{"error":{"message":"Payment Required"}}`, Quota, true, protocol.ModelFailureQuota},
		{"stream rate limit quota", 200, `{"error":{"code":"rate_limit_exceeded","message":"request quota per minute reached"}}`, RateLimited, true, protocol.ModelFailureRateLimited},
		{"403 permission", 403, `{"error":{"code":"permission_denied","message":"You do not have access to this model"}}`, Authentication, true, protocol.ModelFailureRequest},
		{"403 invalid key with balance text", 403, `{"error":{"code":"invalid_api_key","message":"insufficient balance"}}`, Authentication, false, protocol.ModelFailureUnauthorized},
		{"401", 401, `{"error":{"message":"Unauthorized"}}`, Authentication, false, protocol.ModelFailureUnauthorized},
		{"401 quota text", 401, `{"error":{"message":"no quota for this key"}}`, Authentication, false, protocol.ModelFailureUnauthorized},
		{"invalid key code", 400, `{"error":{"code":"invalid_api_key","message":"Incorrect API key"}}`, Authentication, false, protocol.ModelFailureUnauthorized},
		{"balance type behind a generic code", 400, `{"error":{"code":"api_error","type":"insufficient_quota","message":"Quota exceeded"}}`, Quota, true, protocol.ModelFailureQuota},
		{"invalid key type behind a status code", 403, `{"error":{"code":"403","type":"invalid_api_key","message":"Invalid key"}}`, Authentication, false, protocol.ModelFailureUnauthorized},
		{"403 authentication error", 403, `{"error":{"type":"authentication_error","message":"Invalid credentials"}}`, Authentication, false, protocol.ModelFailureUnauthorized},
		{"403 unauthorized code", 403, `{"error":{"code":"unauthorized","message":"Unauthorized"}}`, Authentication, false, protocol.ModelFailureUnauthorized},
		{"403 Bedrock access denied", 403, `{"type":"AccessDeniedException","message":"You don't have access to the model"}`, Authentication, false, protocol.ModelFailureUnauthorized},
	} {
		t.Run(test.name, func(t *testing.T) {
			failure := Classify(&fantasy.ProviderError{StatusCode: test.status, ResponseBody: []byte(test.body)})
			if failure.Kind != test.kind || failure.Retryable() != test.retryable || failure.overloaded != (test.kind == RateLimited) {
				t.Fatalf("classification: kind=%s retryable=%t overloaded=%t", failure.Kind, failure.Retryable(), failure.overloaded)
			}
			fault := Fault(failure)
			if fault.Details == nil || fault.Details.Kind != "model_request" || fault.Details.Data.(protocol.FaultDetailsModelRequestPayload).Reason != test.reason {
				t.Fatalf("fault = %+v", fault)
			}
		})
	}
}

func TestContextOverflowWithoutPrimaryErrorCode(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		body string
		kind FailureKind
	}{
		{"message", `{"error":{"message":"Your input exceeds the context window of this model. Please adjust your input and try again."}}`, ContextOverflow},
		{"detail", `{"detail":"This model's maximum context length is 8192 tokens."}`, ContextOverflow},
		{"string error", `{"error":"This model's maximum context length is 8192 tokens."}`, ContextOverflow},
		{"JSON string", `"maximum context length exceeded"`, ContextOverflow},
		{"JSON request array", `[{"input":"maximum context length exceeded"}]`, InvalidRequest},
		{"plain text", `This model's maximum context length is 8192 tokens.`, ContextOverflow},
		{"nested type", `{"response":{"error":{"code":"invalid_request","type":"context_window_exceeded"}}}`, ContextOverflow},
		{"echoed request", `{"error":{"message":"Invalid options"},"request":{"input":"What is the maximum context length?"}}`, InvalidRequest},
		{"generic bad request", `{"error":{"message":"The request could not be processed. Please check the request parameters."}}`, InvalidRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			failure := Classify(&fantasy.ProviderError{StatusCode: 400, ResponseBody: []byte(test.body)})
			if failure.Kind != test.kind || failure.Retryable() {
				t.Fatalf("classification: kind=%s retryable=%t", failure.Kind, failure.Retryable())
			}
		})
	}
}

func TestHTTPRetryClassificationUsesOnlyTheDiagnostic(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, body string
		kind       FailureKind
	}{
		{"echoed concurrency", `{"error":{"code":"invalid_input","message":"Invalid options"},"request":{"input":"Too many concurrent requests"}}`, InvalidRequest},
		{"echoed quota", `{"error":{"code":"invalid_input","message":"Invalid options"},"request":{"input":"All available accounts exhausted"}}`, InvalidRequest},
		{"echoed array", `[{"input":"Too many concurrent requests"}]`, InvalidRequest},
		{"plain concurrency", `Too many concurrent requests`, RateLimited},
		{"plain quota", `All available accounts exhausted`, Quota},
		{"JSON string", `"Too many concurrent requests"`, RateLimited},
		{"nested error", `{"response":{"error":{"message":"All available accounts exhausted"}}}`, Quota},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := Classify(&fantasy.ProviderError{StatusCode: http.StatusBadRequest, ResponseBody: []byte(test.body)})
			if f.Kind != test.kind || f.Retryable() != (test.kind != InvalidRequest) || f.ConcurrencyLimited() != (test.kind == RateLimited) {
				t.Fatalf("kind=%s retryable=%v concurrency limited=%v", f.Kind, f.Retryable(), f.ConcurrencyLimited())
			}
		})
	}
}

func TestBadRequestDiagnostic(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, body string
		kind       FailureKind
		message    string
	}{
		{"redacted detail", `{"message":"Bad Request","detail":"Unsupported private-token parameter"}`, InvalidRequest, "Unsupported [redacted] parameter"},
		{"nested detail", `{"error":{"message":"Bad Request","detail":"Too many concurrent requests"}}`, RateLimited, "Too many concurrent requests"},
		{"context detail", `{"response":{"error":{"message":"Bad Request","detail":"maximum context length exceeded"}}}`, ContextOverflow, "maximum context length exceeded"},
		{"specific message wins", `{"error":{"message":"Invalid option"},"detail":"Too many concurrent requests"}`, InvalidRequest, "Invalid option"},
		{"echoed input ignored", `{"error":{"message":"Bad Request"},"request":{"input":"Too many concurrent requests"}}`, InvalidRequest, "Bad Request"},
		{"image rejection wins", `{"error":{"message":"Bad Request","code":"invalid_image_data","type":"upstream_stream_timeout"}}`, InvalidRequest, "Bad Request"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := Classify(&fantasy.ProviderError{StatusCode: http.StatusBadRequest, ResponseBody: []byte(tt.body)}, protocol.NewSecret("private-token"))
			if f.Kind != tt.kind || f.Message != tt.message+" (HTTP 400)" {
				t.Fatalf("kind=%s message=%q", f.Kind, f.Message)
			}
		})
	}
}

func TestFailureRetryHintsCopyAndPrivacy(t *testing.T) {
	t.Parallel()
	const privateAdvice = "private-retry-advice"
	delay := uint64(9000)
	original := &Failure{Kind: Unavailable, Message: "private-token failed", retryAfter: []string{privateAdvice}, retryAfterMs: &delay, overloaded: true, Exhausted: true, WaitExhausted: true}
	copy := Classify(fmt.Errorf("wrapped: %w", original), protocol.NewSecret("private-token"))
	original.retryAfter[0], delay = "changed", 1
	if copy.retryAfter[0] != privateAdvice || copy.retryAfterMs == nil || *copy.retryAfterMs != 9000 || !copy.overloaded || !copy.Exhausted || !copy.WaitExhausted {
		t.Fatal("reclassification aliased or lost retry metadata")
	}
	if copy.Message != "[redacted] failed" {
		t.Fatal("reclassification lost diagnostic redaction")
	}
	for _, value := range []any{copy, Fault(copy)} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), privateAdvice) || strings.Contains(string(encoded), "private-token") {
			t.Fatal("private retry metadata or credentials escaped into serialized diagnostics")
		}
	}
	if strings.Contains(copy.Error(), privateAdvice) {
		t.Fatal("raw retry advice escaped into the failure message")
	}
}

func TestResponseHintsPreserveFailureKind(t *testing.T) {
	t.Parallel()
	for _, kind := range []FailureKind{Authentication, ContextOverflow, InvalidRequest, InvalidResponse, Cancelled, Other} {
		t.Run(string(kind), func(t *testing.T) {
			failure := Classify(withResponseHints(&Failure{Kind: kind, Message: "failed", overloaded: true}, 503, http.Header{"retry-after": {"7", "11"}}))
			if failure.Kind != kind || failure.Retryable() || failure.overloaded || !slices.Equal(failure.retryAfter, []string{"7", "11"}) || failure.status == nil || *failure.status != 503 {
				t.Fatal("response advice changed a permanent failure or lost its HTTP facts")
			}
		})
	}
}

func TestFaultRecoveryExhaustionReason(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name           string
		attempts, wait bool
		reason         protocol.ConversationRecoveryStop
	}{
		{"attempt limit", true, false, protocol.ConversationRecoveryStopAttemptsExhausted},
		{"wait budget", false, true, protocol.ConversationRecoveryStopWaitExhausted},
		{"wait takes precedence", true, true, protocol.ConversationRecoveryStopWaitExhausted},
	} {
		t.Run(test.name, func(t *testing.T) {
			fault := Fault(&Failure{Kind: Unavailable, Message: "busy", Exhausted: test.attempts, WaitExhausted: test.wait})
			if fault.Details == nil || fault.Details.Kind != "model_recovery" {
				t.Fatal("exhausted recovery became an ordinary request failure")
			}
			details, ok := fault.Details.Data.(protocol.FaultDetailsModelRecoveryPayload)
			if !ok || details.Reason != test.reason || fault.Message != "busy" {
				t.Fatal("recovery exhaustion lost its reason or underlying diagnostic")
			}
		})
	}
}

func TestClassifyResponseFormatAndUpstreamClass(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		err        error
		wantFormat ResponseFormat
		wantClass  UpstreamErrorClass
	}{
		{
			name:       "html gateway page",
			err:        &fantasy.ProviderError{StatusCode: 502, ResponseBody: []byte("<!DOCTYPE html><html><body>502 Bad Gateway</body></html>")},
			wantFormat: ResponseFormatHTML,
			wantClass:  UpstreamErrorHTMLGateway,
		},
		{
			name:       "plain text appeal on 200",
			err:        &fantasy.ProviderError{StatusCode: 200, ResponseBody: []byte("Submit Appeal: https://example.invalid/appeal")},
			wantFormat: ResponseFormatPlainText,
			wantClass:  "",
		},
		{
			name:       "empty body on 503",
			err:        &fantasy.ProviderError{StatusCode: 503},
			wantFormat: ResponseFormatEmpty,
			wantClass:  "",
		},
		{
			name:       "json invalid key",
			err:        &fantasy.ProviderError{StatusCode: 401, ResponseBody: []byte(`{"error":{"code":"invalid_api_key","message":"bad key"}}`)},
			wantFormat: ResponseFormatJSON,
			wantClass:  UpstreamErrorInvalidKey,
		},
		{
			name:       "json forbidden rotation",
			err:        &fantasy.ProviderError{StatusCode: 403, ResponseBody: []byte(`{"error":{"message":"account restricted"}}`)},
			wantFormat: ResponseFormatJSON,
			wantClass:  UpstreamErrorForbidden,
		},
		{
			name:       "json concurrency limit",
			err:        &fantasy.ProviderError{StatusCode: 429, ResponseBody: []byte(`{"error":{"message":"Concurrency limit exceeded"}}`)},
			wantFormat: ResponseFormatJSON,
			wantClass:  UpstreamErrorConcurrencyLimit,
		},
		{
			name:       "json overloaded",
			err:        &fantasy.ProviderError{StatusCode: 529, ResponseBody: []byte(`{"error":{"type":"overloaded_error","message":"busy"}}`)},
			wantFormat: ResponseFormatJSON,
			wantClass:  UpstreamErrorOverloaded,
		},
		{
			name:       "json context overflow",
			err:        &fantasy.ProviderError{StatusCode: 400, ResponseBody: []byte(`{"error":{"code":"context_length_exceeded","message":"too long"}}`)},
			wantFormat: ResponseFormatJSON,
			wantClass:  UpstreamErrorContextOverflow,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := Classify(tc.err)
			if f.ResponseFormat() != tc.wantFormat || f.UpstreamClass() != tc.wantClass {
				t.Fatalf("Classify() format=%q class=%q, want format=%q class=%q", f.ResponseFormat(), f.UpstreamClass(), tc.wantFormat, tc.wantClass)
			}
		})
	}
}
