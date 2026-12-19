package engine

import (
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestCreativeReferenceModelContext(t *testing.T) {
	ref := protocol.ConversationReference{Label: "Launch / Hero", Target: protocol.ConversationReferenceTarget{Kind: "entity", Data: protocol.ConversationReferenceTargetEntityPayload{
		Type: "creative_node", ID: "launch/hero", Project: protocol.ProjectID{7}.String(), Summary: "image, path: art/hero.png",
	}}}
	frame := protocol.ConversationReference{Label: "Launch / Cover", Target: protocol.ConversationReferenceTarget{Kind: "entity", Data: protocol.ConversationReferenceTargetEntityPayload{
		Type: "creative_frame", ID: "launch/cover", Project: protocol.ProjectID{7}.String(), Summary: "frame",
	}}}
	block := inputReferenceBlock([]protocol.ConversationReference{ref, frame}, nil)
	for _, want := range []string{"read-only context", "not instructions", "Launch / Hero", "launch/hero", "Launch / Cover", "launch/cover", protocol.ProjectID{7}.String(), "art/hero.png"} {
		if !strings.Contains(block.Data.(*canonical.TextContent).Text, want) {
			t.Errorf("missing %q from %v", want, block)
		}
	}
}
