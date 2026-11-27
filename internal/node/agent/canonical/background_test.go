package canonical

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOnlyAddressedChildRepliesCanBeVisibleBackgroundRecords(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		change func(*Record)
		valid  bool
	}{
		{"addressed foreground reply", func(*Record) {}, true},
		{"ordinary hidden result", func(r *Record) {
			r.Metadata.Presentation = nil
			r.Metadata.Runtime.UserVisible = false
		}, true},
		{"ordinary visible result", func(r *Record) { r.Metadata.Presentation = nil }, false},
		{"initial callback", func(r *Record) { r.Background().Initial = true }, false},
		{"asynchronous callback", func(r *Record) { r.Background().CompactSummary = false }, false},
		{"multiple results", func(r *Record) { b := r.Background(); b.Results = append(b.Results, b.Results[0]) }, false},
		{"wrong author", func(r *Record) { r.Provenance.Author = "assistant" }, false},
		{"not model visible", func(r *Record) { r.Metadata.Runtime.AgentVisible = false }, false},
		{"not an agent", func(r *Record) { r.Background().Results[0].Notice.Kind.Kind = "command" }, false},
		{"failed child", func(r *Record) {
			r.Background().Results[0].Notice.Outcome = protocol.ConversationBackgroundOutcomeFailed
		}, false},
		{"missing response", func(r *Record) { r.Background().Results[0].Response = nil }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			child := protocol.ConversationBackgroundKindAgentPayload{Session: protocol.SessionID{1}, Turn: protocol.TurnID{2}}
			record := NewRecord(protocol.TurnID{3}, "background", &Background{CompactSummary: true, Results: []BackgroundResult{{
				Notice: protocol.ConversationBackgroundNotice{
					ID: "agent:" + child.Turn.String(), Kind: protocol.ConversationBackgroundKind{Kind: "agent", Data: child},
					Outcome: protocol.ConversationBackgroundOutcomeCompleted,
				},
				Response: new("Actual child response"),
			}}}, time.Unix(1, 0))
			record.Provenance.Author = "system"
			record.Metadata.Runtime = &Runtime{UserVisible: true, AgentVisible: true}
			record.Metadata.Presentation = &Presentation{Speaker: "Captured role"}
			test.change(&record)
			if err := record.Validate(); (err == nil) != test.valid {
				t.Fatalf("valid = %v, want %v (%v)", err == nil, test.valid, err)
			}
		})
	}
}

func TestChildResponseMarksTruncation(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name  string
		text  string
		total uint64
		cut   bool
	}{
		{"whole", "short answer", 12, false},
		{"cut at a rune boundary", strings.Repeat("é", 10), 20, true},
		{"already cut by the store", "stored prefix", 4000, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			var result BackgroundResult
			result.ChildResponse(row.text, row.total, 13)
			if result.Response == nil || !utf8.ValidString(*result.Response) || len(*result.Response) > 13 {
				t.Fatalf("response = %v", result.Response)
			}
			if result.ResponseTruncated != row.cut || (result.ResponseBytes != nil) != row.cut || (result.ResponseHint != "") != row.cut {
				t.Fatalf("truncation = %+v", result)
			}
			if row.cut && *result.ResponseBytes != row.total {
				t.Fatalf("response bytes = %d, want %d", *result.ResponseBytes, row.total)
			}
		})
	}
}
