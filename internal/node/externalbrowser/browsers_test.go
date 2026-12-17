package externalbrowser

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestCallsWithoutBrowser(t *testing.T) {
	refused := func(t *testing.T, err error, code protocol.ErrorCode, message string) {
		t.Helper()
		var got *protocol.Fault
		if !errors.As(err, &got) || got.Code != code || !strings.Contains(got.Message, message) {
			t.Fatalf("fault = %v, want %s: %s", err, code, message)
		}
	}

	t.Run("arguments", func(t *testing.T) {
		for _, test := range []struct {
			action    protocol.ExternalBrowserAction
			arguments string
			message   string
		}{
			{protocol.ExternalBrowserActionClick, `"#submit"`, "browser arguments must be an object of at most 64 KiB"},
			{protocol.ExternalBrowserActionClick, `{"selector":`, "browser arguments must be an object of at most 64 KiB"},
			{protocol.ExternalBrowserActionType, `{"text":"` + strings.Repeat("a", argumentBytes) + `"}`, "browser arguments must be an object of at most 64 KiB"},
			{protocol.ExternalBrowserActionNavigate, `{"url":"file:///etc/passwd"}`, "external browser URLs must use HTTP or HTTPS without credentials"},
			{protocol.ExternalBrowserActionNavigate, `{"url":"chrome://settings"}`, "external browser URLs must use HTTP or HTTPS without credentials"},
			{protocol.ExternalBrowserActionNewTab, `{"url":"https://user:secret@example.com/"}`, "external browser URLs must use HTTP or HTTPS without credentials"},
			{protocol.ExternalBrowserActionWait, `{"seconds":-1}`, "browser wait seconds must be a non-negative representable duration"},
			{protocol.ExternalBrowserActionWait, `{"seconds":1e300}`, "browser wait seconds must be a non-negative representable duration"},
		} {
			_, err := Validate(test.action, json.RawMessage(test.arguments))
			refused(t, err, protocol.ErrorCodeInvalidRequest, test.message)
		}
		for action, arguments := range map[protocol.ExternalBrowserAction]string{
			protocol.ExternalBrowserActionNavigate: `{"url":"https://example.com/a?b=c"}`,
			protocol.ExternalBrowserActionWait:     `{"seconds":0.5}`,
			protocol.ExternalBrowserActionPageInfo: `{}`,
			protocol.ExternalBrowserActionSnapshot: `{"viewport_only":true,"max_elements":50}`,
		} {
			if _, err := Validate(action, json.RawMessage(arguments)); err != nil {
				t.Fatalf("%s %s was refused: %v", action, arguments, err)
			}
		}
		if !protocol.ExternalBrowserActionSnapshot.ReadOnly() {
			t.Fatal("snapshot action must be read-only")
		}
	})

	t.Run("result bounds", func(t *testing.T) {
		entries := make([]any, resultEntries+5)
		for index := range entries {
			entries[index] = "entry"
		}
		remaining := resultBytes
		value, truncated := bound(map[string]any{"links": entries, "title": "Title"}, &remaining)
		if kept := value.(map[string]any)["links"].([]any); !truncated || len(kept) != resultEntries {
			t.Fatalf("long list kept %d entries, truncated %v", len(kept), truncated)
		}
		remaining = resultBytes
		value, truncated = bound(map[string]any{"html": strings.Repeat("é", resultBytes)}, &remaining)
		text := value.(map[string]any)["html"].(string)
		if !truncated || len(text) > resultBytes || len(text) < resultBytes-8 || !strings.HasSuffix(text, "é") {
			t.Fatalf("long text kept %d bytes, truncated %v", len(text), truncated)
		}
		remaining = resultBytes
		if _, truncated = bound(map[string]any{"success": true, "count": 3.0, "title": "Title"}, &remaining); truncated {
			t.Fatal("a small result was truncated")
		}
	})

}
