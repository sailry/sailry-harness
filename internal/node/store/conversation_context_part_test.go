package store

import (
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestCanonicalEntryHidesContextPartFromTranscript(t *testing.T) {
	turn := protocol.NewTurnID()
	textPart := uint64(0)
	contextPart := uint64(1)
	source := canonical.InputUser
	record := canonical.NewRecord(
		turn,
		"message",
		canonical.NewMessage(
			canonical.User,
			canonical.Text(textPart, "给我讲一个赚钱的故事"),
			canonical.Text(contextPart, "当前工作台设置（以发送时为准）：\n写作模式"),
		),
		time.Now(),
	)
	record.Provenance.Author = "user"
	record.Metadata.Input = &canonical.Input{
		Turn:        &turn,
		Source:      &source,
		TextPart:    &textPart,
		ContextPart: &contextPart,
	}

	entry, err := canonicalEntry(record, 1, nil)
	if err != nil {
		t.Fatalf("canonicalEntry failed: %v", err)
	}
	if len(entry.Parts) != 1 {
		t.Fatalf("expected only 1 visible part (user text), got %d: %+v", len(entry.Parts), entry.Parts)
	}
	if got, _ := entry.Parts[0].Data.(string); got != "给我讲一个赚钱的故事" {
		t.Fatalf("unexpected visible user text: %q", got)
	}
}
