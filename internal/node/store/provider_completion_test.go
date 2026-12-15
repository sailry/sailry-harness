package store

import (
	"database/sql"
	"fmt"
	"reflect"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProviderInputsFollowCatalogWithoutReplacingOverrides(t *testing.T) {
	t.Parallel()
	_, node, storage := schemaFixture(t)
	ctx := t.Context()
	provider := providerFixture()
	provider.Api, provider.Endpoint = protocol.ConversationModelApiGemini, "https://generativelanguage.googleapis.com/v1beta"
	provider.DefaultModel = "automatic"
	auto := provider.Models[0]
	auto.ID, auto.CompactionTokens = provider.DefaultModel, new(uint32(6144))
	auto.CustomEfforts, auto.Efforts = true, []protocol.Effort{{Kind: "low"}}
	auto.DefaultEffort = auto.Efforts[0]
	manual := auto
	manual.ID, manual.CustomCapabilities, manual.Tools, manual.Reasoning = "manual", true, true, true
	manual.Inputs = []string{"text", "audio"}
	manual.Generates = []protocol.MediaGeneration{protocol.MediaGenerationVideo}
	clear := manual
	clear.ID, clear.Tools, clear.Inputs, clear.Generates = "clear", false, []string{}, []protocol.MediaGeneration{}
	clear.Efforts, clear.DefaultEffort = []protocol.Effort{}, protocol.Effort{Kind: "default"}
	provider.Models = []protocol.ConversationModel{auto, manual, clear}

	refresh := func(automatic string) []protocol.Event {
		t.Helper()
		models := `"manual":{"id":"manual","modalities":{"input":["text","image","pdf"]},"tool_call":false,"reasoning":false},
			"clear":{"id":"clear","modalities":{"input":["text","image","pdf"]},"tool_call":true,"reasoning":true,
				"reasoning_options":[{"type":"effort","values":["high"]}]}`
		if automatic != "" {
			models += `,"automatic":{"id":"automatic","modalities":{"input":` + automatic + `,"output":["text"]},
				"tool_call":false,"reasoning":true,"reasoning_options":[{"type":"effort","values":["high"]}],"limit":{"context":999999,"output":99999}}`
		}
		download, err := providers.ParseCatalog([]byte(`{"google":{"models":{` + models + `}},
			"other":{"models":{"automatic":{"id":"automatic","modalities":{"input":["text","image","pdf"]}}}}}`))
		if err != nil {
			t.Fatal(err)
		}
		var events []protocol.Event
		err = storage.Node.Write(ctx, func(db *sql.Conn) error {
			var err error
			_, events, err = ExecuteProviderCommand(ctx, db, node, protocol.Request{Command: protocol.Command{Kind: "refresh_model_catalog"}}, &providers.Prepared{Catalog: download})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return events
	}

	refresh(`["text","image","video","audio","pdf"]`)
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		// A configured list is a v1 modality list, not a list of MIME types.
		invalid := provider
		invalid.Models = []protocol.ConversationModel{auto}
		invalid.Models[0].Inputs = []string{"application/pdf"}
		command := protocol.Command{Kind: "put_provider", Data: protocol.CommandPutProviderPayload{Provider: invalid}}
		if _, _, err := ExecuteProviderCommand(ctx, db, node, protocol.Request{Command: command}, nil); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
			return fmt.Errorf("unsupported input was not refused: %v", err)
		}
		command.Data = protocol.CommandPutProviderPayload{Provider: provider}
		_, _, err := ExecuteProviderCommand(ctx, db, node, protocol.Request{Command: command}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	assertSaved := func(revision uint64, inputs []string, vision bool) {
		t.Helper()
		if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
			stored, err := readProviderConfiguration(ctx, db, provider.ID)
			if err != nil {
				return err
			}
			if stored == nil || stored.Provider == nil || stored.Provider.Revision != revision || len(stored.Provider.Models) != 3 {
				return fmt.Errorf("expected three saved models at revision %d, got %+v", revision, stored)
			}
			models := stored.Provider.Models
			var outputs []string
			if inputs != nil {
				outputs = []string{"text"}
			}
			if model := models[0]; model.Vision != vision || !reflect.DeepEqual(model.Inputs, inputs) ||
				!reflect.DeepEqual(model.Outputs, outputs) ||
				model.Context != auto.Context || model.Output != auto.Output || !reflect.DeepEqual(model.CompactionTokens, auto.CompactionTokens) ||
				!model.CustomEfforts || !reflect.DeepEqual(model.Efforts, auto.Efforts) || !reflect.DeepEqual(model.DefaultEffort, auto.DefaultEffort) {
				return fmt.Errorf("automatic model should follow inputs %#v without changing its limits or efforts: %+v", inputs, model)
			}
			if !reflect.DeepEqual(models[1], manual) || !reflect.DeepEqual(models[2], clear) {
				return fmt.Errorf("manual tags or explicit clear changed: %+v", models[1:])
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	assertSaved(1, []string{"text", "image", "video", "audio", "pdf"}, true)
	for _, step := range []struct {
		catalog string
		inputs  []string
		vision  bool
	}{
		{catalog: `["text","pdf"]`, inputs: []string{"text", "pdf"}},
		{catalog: `[]`, inputs: []string{}},
		{}, // Same ID remains in another namespace only; no previous input list survives.
	} {
		events := refresh(step.catalog)
		if len(events) != 2 || events[0].Kind != "provider_changed" || events[1].Kind != "model_catalog_changed" {
			t.Fatalf("catalog update did not publish the changed provider: %+v", events)
		}
		revision := events[0].Data.(protocol.ConversationProvider).Revision
		assertSaved(revision, step.inputs, step.vision)
		if events := refresh(step.catalog); len(events) != 1 || events[0].Kind != "model_catalog_changed" {
			t.Fatalf("identical metadata republished providers: %+v", events)
		}
		assertSaved(revision, step.inputs, step.vision)
	}
}

func TestManagedProviderPreservesMediaCapabilitiesAcrossCatalogRefresh(t *testing.T) {
	t.Parallel()
	_, _, storage := schemaFixture(t)
	ctx := t.Context()

	imgModel := protocol.DefaultConversationModel()
	imgModel.ID = "image-fast"
	imgModel.Context, imgModel.Output = 128_000, 16_384
	imgModel.Inputs = []string{"text", "image"}
	imgModel.Outputs = []string{"image"}
	imgModel.Generates = []protocol.MediaGeneration{protocol.MediaGenerationImage}

	vidModel := protocol.DefaultConversationModel()
	vidModel.ID = "video-fast"
	vidModel.Context, vidModel.Output = 128_000, 16_384
	vidModel.Inputs = []string{"text"}
	vidModel.Outputs = []string{"video"}
	vidModel.Generates = []protocol.MediaGeneration{protocol.MediaGenerationVideo}

	provider := protocol.DefaultConversationProvider()
	provider.ManagedSource = "managed-cloud"
	provider.Name = "Managed Cloud"
	provider.Api = protocol.ConversationModelApiChatCompletions
	provider.Authentication = protocol.AuthenticationApiKey
	provider.Endpoint = "https://cloud.example.com/v1"
	provider.Enabled = true
	provider.Models = []protocol.ConversationModel{imgModel, vidModel}
	provider.DefaultModel = "image-fast"

	var synced protocol.ConversationProvider
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		synced, _, err = SyncManagedProvider(ctx, db, provider)
		return err
	}); err != nil {
		t.Fatalf("SyncManagedProvider: %v", err)
	}

	// Simulate a public models.dev catalog refresh that does not know about
	// the managed cloud provider's custom model IDs.
	var refreshEvents []protocol.Event
	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		refreshEvents, err = refreshProviderMetadata(ctx, db)
		return err
	}); err != nil {
		t.Fatalf("refreshProviderMetadata: %v", err)
	}
	if len(refreshEvents) != 0 {
		t.Fatalf("managed provider must not be rewritten by catalog refresh, got events: %+v", refreshEvents)
	}

	if err := storage.Node.Read(ctx, func(db *sql.Conn) error {
		saved, err := readProviderConfiguration(ctx, db, synced.ID)
		if err != nil {
			return err
		}
		if saved == nil || saved.Provider == nil || saved.Provider.Revision != synced.Revision {
			return fmt.Errorf("unexpected managed provider after refresh: %+v", saved)
		}
		if got := saved.Provider.Models[0]; !reflect.DeepEqual(got.Inputs, []string{"text", "image"}) ||
			!reflect.DeepEqual(got.Outputs, []string{"image"}) ||
			!reflect.DeepEqual(got.Generates, []protocol.MediaGeneration{protocol.MediaGenerationImage}) {
			return fmt.Errorf("image model capabilities wiped: %+v", got)
		}
		if got := saved.Provider.Models[1]; !reflect.DeepEqual(got.Outputs, []string{"video"}) ||
			!reflect.DeepEqual(got.Generates, []protocol.MediaGeneration{protocol.MediaGenerationVideo}) {
			return fmt.Errorf("video model capabilities wiped: %+v", got)
		}
		mp, present, err := MediaProvider(ctx, db, protocol.MediaKindImage, protocol.MediaBinding{Provider: synced.ID, Model: "image-fast"})
		if err != nil || !present || mp == nil {
			return fmt.Errorf("MediaProvider(image-fast) failed after refresh: mp=%v present=%v err=%v", mp != nil, present, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoveredCompactionBudget(t *testing.T) {
	policy := CompactionPolicy{Percent: protocol.DefaultConversationCompactionSettings().Percent, UseDefault: true}
	for _, tc := range []struct {
		output  uint32
		trigger uint64
	}{{128_000, 272_000}, {64_000, 320_000}} {
		m := providers.DiscoveredModel(protocol.ConversationProvider{}, protocol.ConversationDiscoveryModel{ID: "large", Context: new(uint32(1_050_000)), Output: &tc.output}, nil)
		b := AgentCompactionBudget(m, policy)
		if b == nil || b.ContextLimit != 400_000 || b.TriggerTokens != tc.trigger || b.OutputReserve != tc.output {
			t.Fatalf("budget with output %d = %+v", tc.output, b)
		}
	}
}
