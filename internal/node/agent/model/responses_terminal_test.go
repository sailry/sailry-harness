package model

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"charm.land/fantasy"
)

func TestResponsesTerminalReconciliation(t *testing.T) {
	t.Parallel()
	const first = "data: " + `{"type":"response.output_text.delta","item_id":"message","content_index":0,"delta":"Read "}` + "\n\n"
	const second = "data: " + `{"type":"response.output_text.delta","item_id":"message","content_index":1,"delta":"com"}` + "\n\n"
	const terminal = "data: " + `{"type":"response.completed","response":{"status":"completed","output":[{"type":"message","id":"message","content":[{"type":"output_text","text":"Read "},{"type":"output_text","text":"complete"}]}],"usage":{"output_tokens":3}}}` + "\n\n"
	for _, tc := range []struct {
		name, wire, text string
		failure          FailureKind
	}{
		{"terminal only", terminal, "Read complete", ""},
		{"partial second part", first + second + terminal, "Read complete", ""},
		{"all streamed", first + strings.Replace(second, `"com"`, `"complete"`, 1) + terminal, "Read complete", ""},
		{"same text twice", first + strings.Replace(terminal, `"complete"`, `"Read "`, 1), "Read Read ", ""},
		{"invalid text", strings.Replace(terminal, `"complete"`, `null`, 1), "", InvalidResponse},
		{"conflicting text", first + second + strings.Replace(terminal, `"complete"`, `"other"`, 1), "Read com", InvalidResponse},
		{"explicit failure at EOF", "data: " + `{"type":"response.failed","response":{"status":"failed","error":{"code":"invalid_api_key","message":"fixture-key"}}}`, "", Authentication},
		{"explicit error at EOF", "data: " + `{"type":"error","code":"invalid_api_key","message":"fixture-key"}`, "", Authentication},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			language, call := requestObservationModel(t, "responses", func(req *http.Request) (*http.Response, error) {
				defer req.Body.Close()
				requests++
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(tc.wire))}, nil
			})
			var text strings.Builder
			finishes := 0
			var attempts []Attempt
			err := Run(t.Context(), language, call, Main, &policyClock{}, func(a Attempt) error {
				attempts = append(attempts, a)
				return nil
			}, func(part fantasy.StreamPart) bool {
				switch part.Type {
				case fantasy.StreamPartTypeTextDelta:
					text.WriteString(part.Delta)
				case fantasy.StreamPartTypeFinish:
					finishes++
				}
				return true
			}, func() { t.Error("unexpected replay") })
			if requests != 1 || len(attempts) != 1 || text.String() != tc.text {
				t.Fatalf("requests=%d attempts=%d text=%q error=%v", requests, len(attempts), text.String(), err)
			}
			if tc.failure != "" {
				failure := Classify(err)
				if failure == nil || failure.Kind != tc.failure || failure.Retryable() || finishes != 0 || strings.Contains(failure.Message, "fixture-key") {
					t.Fatalf("failure=%v finishes=%d", failure, finishes)
				}
				return
			}
			if err != nil || finishes != 1 || attempts[0].Usage.Output == nil || *attempts[0].Usage.Output != 3 {
				t.Fatalf("error=%v finishes=%d usage=%+v", err, finishes, attempts[0].Usage)
			}
		})
	}
}
