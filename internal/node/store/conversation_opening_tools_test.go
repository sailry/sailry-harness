package store

import (
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOpeningToolPayloadMatchesDetail(t *testing.T) {
	storage, _, session, turn, now := agentHistoryFixture(t, protocol.WorkModeCode)
	ctx := t.Context()
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		request := canonical.Block{Kind: "tool_request", Data: &canonical.ToolRequest{ID: "paired", Name: "read_file", Arguments: []byte(`{"path":"sample"}`)}}
		m := canonical.NewMessage(canonical.Assistant, request)
		r := canonical.NewRecord(turn, "message", &m, now)
		r.Provenance.Author = "assistant"
		entry, _, err := AppendCanonical(ctx, db, session.ID, r)
		if err != nil {
			return err
		}
		payload, err := CaptureCanonicalPayload(ctx, db, []byte(`{"images":[{"mime":"image/png","data":"AQID","bytes":[0,1,255]}],"size":9007199254740993}`))
		if err != nil {
			return err
		}
		if len(payload.Assets) != 2 {
			return errors.New("expected two binary slots")
		}
		for _, id := range []string{"paired", "unpaired"} {
			block := canonical.Block{Kind: "tool_response", Data: &canonical.ToolResponse{ID: id, Name: "read_file", Status: canonical.ToolSuccess, Result: payload}}
			msg := canonical.NewMessage(canonical.User, block)
			response := canonical.NewRecord(turn, "message", &msg, now)
			response.Provenance.Author = "tool"
			page := toolRequests{}
			page.include(response)
			raw, err := storedAgentTool(ctx, db, response, entry.Sequence+1, block, page)
			if err != nil {
				return err
			}
			if raw.parsedFrom != raw.Result || !reflect.DeepEqual(raw.parsed, toolResultJSON(*raw.Result)) {
				return errors.New("hydrated tree differs from detail JSON")
			}
			got, err := raw.summary()
			if err != nil {
				return err
			}
			raw.parsedFrom = nil
			want, err := raw.summary()
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(got, want) || (got.Path != nil) != (id == "paired") {
				return errors.New("hydration changed tool summary or pairing")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkOpeningConversationTools(b *testing.B) {
	for _, tc := range []struct{ name, data string }{
		{"base64", `{"data":"` + strings.Repeat("AQID", 512<<10) + `","mime_type":"image/png"}`},
		{"bytes", `{"data":[` + strings.Repeat(`255,`, 256<<10) + `0],"mime_type":"image/png"}`},
	} {
		b.Run(tc.name, func(b *testing.B) {
			storage, _, session, turn, now := agentHistoryFixture(b, protocol.WorkModeCode)
			ctx := b.Context()
			if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				_, err := appendActivityFixtureToolResult(ctx, db, session.ID, turn, []byte(tc.data), now)
				return err
			}); err != nil {
				b.Fatal(err)
			}
			path := storage.Node.Path()
			if err := storage.Node.Close(); err != nil {
				b.Fatal(err)
			}
			// Measure the first read after reopening, not setup or teardown.
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				h, err := OpenHandle(ctx, path)
				if err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
				err = h.Read(ctx, func(db *sql.Conn) error {
					s, err := ReadOpeningConversationSnapshot(ctx, db, session.ID, nil)
					if err == nil && len(s.Page.Entries) != 1 {
						return errors.New("expected one tool result")
					}
					return err
				})
				b.StopTimer()
				if err = errors.Join(err, h.Close()); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}
