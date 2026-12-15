package providers

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDiscoveryPriority(t *testing.T) {
	p := protocol.ConversationProvider{Api: protocol.ConversationModelApiChatCompletions, Authentication: protocol.AuthenticationApiKey, Endpoint: "https://api.openai.com/v1"}
	ref := &protocol.ConversationCatalogModel{ID: "fixture", Inputs: []string{"text", "image"}, Outputs: []string{"image"}, Tools: new(true), Reasoning: new(false)}
	parse := func(body string) protocol.ConversationDiscoveryModel {
		t.Helper()
		rows, _, err := parseDiscovery(p.Api, object([]byte(body)))
		if err != nil || len(rows) != 1 {
			t.Fatalf("invalid discovery response: %v", err)
		}
		return rows[0]
	}
	row := parse(`{"data":[{"id":"fixture","limit":{"context":64000,"output":4096},"capabilities":{"tool_calls":{"supported":false},"modalities":{"output":["text"]}},"reasoning_efforts":["low","high"],"default_reasoning_effort":"high"}]}`)
	m := DiscoveredModel(p, row, ref)
	if m.Tools || !m.Vision || len(m.Generates) != 0 || m.Context != 64000 || m.Output != 4096 || !m.Reasoning || m.DefaultEffort.Kind != "high" {
		t.Fatalf("wrong priorities: %+v", m)
	}
	row = parse(`{"data":[{"id":"fixture","input_modalities":[],"output_modalities":[]}]}`)
	data, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	var restored protocol.ConversationDiscoveryModel
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	m = DiscoveredModel(p, restored, ref)
	if m.Vision || m.Inputs == nil || !m.Tools || len(m.Generates) != 0 || restored.Capabilities.Outputs == nil {
		t.Fatalf("empty modalities lost: %+v", m)
	}
	row = parse(`{"data":[{"id":"fixture"}]}`)
	if m := DiscoveredModel(p, row, nil); m.Tools || m.Vision || len(m.Generates) > 0 {
		t.Fatalf("invented capabilities: %+v", m)
	}
}

func TestDiscoveryRefreshManualImage(t *testing.T) {
	p := protocol.ConversationProvider{Api: protocol.ConversationModelApiPlugin, Authentication: protocol.AuthenticationPlugin}
	row := protocol.ConversationDiscoveryModel{ID: "chat", Capabilities: &protocol.ConversationDiscoveryCapabilities{Tools: new(true)}}
	refresh := func() {
		ApplyDiscovery(&p, protocol.ConversationDiscoveryCatalog{Authoritative: true, Models: []protocol.ConversationDiscoveryModel{row}}, func(f protocol.ConversationDiscoveryModel) protocol.ConversationModel {
			return DiscoveredModel(p, f, nil)
		})
	}
	refresh()
	p.Models[0].CustomCapabilities = true
	p.Models[0].Generates = []protocol.MediaGeneration{protocol.MediaGenerationImage}
	p.Models[0].Context = 96000
	row.Context, row.Output = new(uint32(192000)), new(uint32(8192))
	row.Capabilities = nil
	refresh()
	refresh()
	m := p.Models[0]
	if m.Context != 96000 || m.Output != 8192 || !m.Tools || !m.CustomCapabilities || !slices.Equal(m.Generates, []protocol.MediaGeneration{protocol.MediaGenerationImage}) {
		t.Fatalf("lost manual choices: %+v", m)
	}
}

func TestDiscoveredHostedImageTool(t *testing.T) {
	p := protocol.ConversationProvider{Api: protocol.ConversationModelApiPlugin, Authentication: protocol.AuthenticationPlugin}
	row := protocol.ConversationDiscoveryModel{ID: "chat", Capabilities: &protocol.ConversationDiscoveryCapabilities{ImageTool: true, Outputs: []string{"text"}, Tools: new(true)}}
	ref := &protocol.ConversationCatalogModel{ID: "chat", Outputs: []string{"text"}}
	m := DiscoveredModel(p, row, ref)
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var saved protocol.ConversationModel
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	m = CompleteChannelModel(p, saved, ref)
	if !slices.Equal(m.Generates, []protocol.MediaGeneration{protocol.MediaGenerationImageTool}) || !slices.Equal(m.Outputs, []string{"text"}) {
		t.Fatal("hosted generation lost or treated as native image output")
	}
	row.Capabilities.ImageTool = false
	fresh := DiscoveredModel(p, row, ref)
	if got := MergeDiscoveredModel(p, m, fresh); len(got.Generates) > 0 {
		t.Fatal("hosted generation retained after removal")
	}
}
