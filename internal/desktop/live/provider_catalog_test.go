package live

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	nodeproviders "github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProviderModelLookupUsesChannelCapabilities(t *testing.T) {
	t.Parallel()
	// Inputs come only from a catalog entry of the channel's own namespace; an
	// unlisted gateway keeps the unknown list with its Vision tag.
	for _, test := range []struct {
		endpoint string
		inputs   []string
	}{
		{endpoint: "https://fixture-gateway.invalid/v1"},
		{endpoint: "https://api.deepseek.com", inputs: []string{"text", "image"}},
	} {
		t.Run(test.endpoint, func(t *testing.T) {
			t.Parallel()
			found := lookupProviderModelFixture(t, test.endpoint)
			if found == nil || found.ID != "fixture-vision" || !found.Vision || !found.Tools || !found.Reasoning || len(found.Generates) != 0 || found.CustomCapabilities ||
				(found.Inputs == nil) != (test.inputs == nil) || !slices.Equal(found.Inputs, test.inputs) {
				t.Fatalf("catalog tags = %+v", found)
			}
		})
	}
}

func lookupProviderModelFixture(t *testing.T, endpoint string) *viewmodel.ChannelModel {
	t.Helper()
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	transport := &conversationTestTransport{snapshot: snapshot}
	provider := protocol.DefaultConversationProvider()
	provider.Api, provider.Authentication = protocol.ConversationModelApiResponses, protocol.AuthenticationApiKey
	provider.Endpoint = endpoint
	const id = "fixture-vision"
	transport.handle = func(request protocol.Request) (link.Response, bool) {
		if request.Command.Kind != "read_model_catalog" {
			return link.Response{}, false
		}
		query, ok := detail[protocol.ConversationCatalogQuery](request.Command.Data)
		if !ok || query.Channel == nil || query.Channel.Endpoint != provider.Endpoint || query.Channel.Authentication != provider.Authentication ||
			query.Provider != nil || !slices.Equal(query.IDs, []string{id}) {
			t.Errorf("looked up a model outside the channel: %+v", query)
		}
		page := protocol.DefaultConversationCatalogPage()
		page.Models = []protocol.ConversationCatalogModel{{
			ID: id, Name: id, Inputs: []string{"text", "image"}, Outputs: []string{"text"}, Tools: new(true), Reasoning: new(true),
		}}
		return link.Response{Output: protocol.Output{Kind: "model_catalog", Data: page}}, true
	}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	r := &Runtime{ctx: t.Context(), controller: controller}
	var found *viewmodel.ChannelModel
	r.lookupProviderModel(provider, id, func(model *viewmodel.ChannelModel) { found = model })
	r.workers.Wait()
	for _, post := range r.queue {
		post(nil)
	}
	return found
}

// The editor's inputs reach the draft: an unknown list stays unknown, an
// explicit empty list stays explicit, the user's list is sent with Vision
// as its image entry, and a model that follows the catalog again goes
// without the user's mark, for the Node to complete.
func TestProviderModelInputsDraft(t *testing.T) {
	t.Parallel()
	provider := providerRouteFixture()
	legacy, explicit, custom := protocol.DefaultConversationModel(), protocol.DefaultConversationModel(), protocol.DefaultConversationModel()
	legacy.ID, legacy.Context, legacy.Output, legacy.Vision = "legacy", 128000, 16384, true
	explicit.ID, explicit.Context, explicit.Output, explicit.Inputs = "explicit", 128000, 16384, []string{}
	custom.ID, custom.Context, custom.Output, custom.Inputs, custom.Vision, custom.CustomCapabilities = "custom", 128000, 16384, []string{"text", "image", "pdf"}, true, true
	custom.Generates = []protocol.MediaGeneration{protocol.MediaGenerationSpeech}
	provider.Models, provider.DefaultModel = []protocol.ConversationModel{legacy, explicit, custom}, custom.ID
	projected := []viewmodel.ChannelModel{channelModel(legacy), channelModel(explicit), channelModel(custom)}
	if projected[0].Inputs != nil || !projected[0].AcceptsInput("image") || projected[1].Inputs == nil || len(projected[1].Inputs) != 0 ||
		projected[1].Vision || !slices.Equal(projected[2].Inputs, custom.Inputs) || !projected[2].Vision || !projected[2].CustomCapabilities {
		t.Fatalf("projected inputs = %+v", projected)
	}
	key := provider.ID.String()
	r := &Runtime{providerDraftBases: map[string]protocol.ConversationProvider{key + "/8": provider}}
	channel := viewmodel.Channel{ID: key, API: string(provider.Api), Name: provider.Name, Endpoint: provider.Endpoint, Default: 2, Models: projected}
	draft := r.providerDraft(settings.ProviderDraft{Channel: channel, ExpectedRevision: 8})
	if draft.Models[0].Inputs != nil || !draft.Models[0].Vision || draft.Models[1].Inputs == nil || len(draft.Models[1].Inputs) != 0 ||
		!slices.Equal(draft.Models[2].Inputs, custom.Inputs) || !draft.Models[2].CustomCapabilities || draft.DefaultModel != custom.ID {
		t.Fatalf("unchanged inputs changed in the draft: %+v", draft.Models)
	}
	channel.Models = slices.Clone(projected)
	channel.Models[0].CustomCapabilities, channel.Models[0].Inputs = true, []string{"text", "video"}
	channel.Models[2].CustomCapabilities = false
	draft = r.providerDraft(settings.ProviderDraft{Channel: channel, ExpectedRevision: 8})
	if got := draft.Models[0]; !got.CustomCapabilities || !slices.Equal(got.Inputs, []string{"text", "video"}) || got.Vision {
		t.Fatalf("the user's inputs = %+v", got)
	}
	if got := draft.Models[2]; got.CustomCapabilities || got.ID != custom.ID || draft.DefaultModel != custom.ID {
		t.Fatalf("a model following the catalog kept the user's mark: %+v", got)
	}
}

// A draft on another route keeps none of the previous route's options.
func TestProviderDraftRouteOptions(t *testing.T) {
	provider := providerRouteFixture()
	provider.Api, provider.Endpoint = protocol.ConversationModelApiBedrock, "https://bedrock-runtime.us-east-1.amazonaws.com"
	provider.Options = &protocol.ConversationConnectionOptions{Kind: "bedrock", Data: protocol.ConversationConnectionOptionsBedrockPayload{Region: "us-east-1"}}
	key := provider.ID.String()
	r := &Runtime{providerDraftBases: map[string]protocol.ConversationProvider{key + "/8": provider}}
	channel := viewmodel.Channel{ID: key, API: string(protocol.ConversationModelApiAnthropic), Name: provider.Name, Endpoint: "https://api.example.test", Region: "us-east-1"}
	draft := r.providerDraft(settings.ProviderDraft{Channel: channel, ExpectedRevision: 8})
	if draft.Options != nil {
		t.Errorf("an Anthropic draft kept options %+v", draft.Options)
	}
	if err := nodeproviders.ValidateConfiguration(draft); err != nil {
		t.Errorf("the Node refuses the switched provider: %v", err)
	}
	channel.API, channel.Endpoint, channel.Project, channel.Location = string(protocol.ConversationModelApiVertexAi), "", "proj-123", "global"
	draft = r.providerDraft(settings.ProviderDraft{Channel: channel, ExpectedRevision: 8})
	if options, ok := draft.Options.VertexAi(); !ok || options.Project != "proj-123" || draft.Endpoint != "https://aiplatform.googleapis.com" {
		t.Errorf("a Vertex AI draft has options %+v at %q", draft.Options, draft.Endpoint)
	}
}

func TestProviderDiscoveryCatalogFailureRetainsModels(t *testing.T) {
	for _, test := range []struct {
		name string
		code protocol.ErrorCode
		key  string
	}{
		{"metadata unavailable", protocol.ErrorCodeNotConfigured, "provider_catalog_required"},
		{"catalog read failed", protocol.ErrorCodeUnavailable, "provider_catalog_read_failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := protocol.DefaultSnapshot()
			snapshot.Node = protocol.NodeID{1}
			provider := protocol.DefaultConversationProvider()
			provider.ID, provider.Api = protocol.ProviderID{1}, protocol.ConversationModelApiResponses
			provider.Endpoint, provider.Authentication = "https://gateway.example/v1", protocol.AuthenticationApiKey
			transport := &conversationTestTransport{snapshot: snapshot}
			reads := 0
			transport.handle = func(request protocol.Request) (link.Response, bool) {
				if request.Command.Kind == "read_model_catalog" {
					reads++
					query, ok := detail[protocol.ConversationCatalogQuery](request.Command.Data)
					if !ok || query.Provider != nil || query.Channel == nil || query.Channel.Endpoint != provider.Endpoint || query.Channel.Authentication != provider.Authentication {
						t.Errorf("discovery queried a protocol namespace instead of its channel: %+v", query)
					}
					return link.Response{Fault: &protocol.Fault{Code: test.code, Message: "fixture catalog unavailable"}}, true
				}
				return link.Response{}, false
			}
			controller := client.New(transport)
			if err := controller.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer controller.Close()
			previous := map[string]protocol.ConversationModel{"existing": {ID: "existing", Context: 200000, Output: 32000}}
			r := &Runtime{ctx: t.Context(), controller: controller, providerModels: map[string]providerDiscovery{provider.ID.String(): {models: previous}}}
			var shown string
			tester := mountRuntimeTest(t, func(c *ui.Context) {
				runtimeTestFrame(func() {
					r.mu.Lock()
					queue := r.queue
					r.queue = nil
					r.mu.Unlock()
					for _, post := range queue {
						post(c)
					}
				})
				runtimeTestToasts(c, func(_ ui.Element, toasts []ui.Toast) {
					if len(toasts) > 0 {
						shown = toasts[len(toasts)-1].Title
					}
				})
			}, 800, 500, 1, "en", ui.TesterOptions{})
			pending, completed := true, false
			r.finishDiscovery(provider, 1, []protocol.ConversationDiscoveryModel{{ID: "new"}}, r.providerModels, func(models []viewmodel.ChannelModel) {
				pending, completed = false, true
				if models != nil {
					t.Error("failed metadata lookup exposed incomplete discovered models")
				}
			})
			r.workers.Wait()
			tester.Frame()
			if pending || !completed || reads != 1 || shown != i18n.In("en", test.key) {
				t.Fatalf("catalog failure did not settle discovery with the expected prompt: pending=%v completed=%v reads=%d toast=%q", pending, completed, reads, shown)
			}
			if !reflect.DeepEqual(r.providerModels[provider.ID.String()].models, previous) {
				t.Fatal("failed discovery replaced the provider's existing model metadata")
			}
		})
	}
}

func TestOAuthDiscoveryAcceptsNativeModelsWithoutPublicMetadata(t *testing.T) {
	t.Parallel()
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	provider := protocol.DefaultConversationProvider()
	provider.ID, provider.Api = protocol.ProviderID{1}, protocol.ConversationModelApiResponses
	provider.Endpoint, provider.Authentication = "https://chatgpt.com/backend-api/codex", protocol.AuthenticationChatGptOAuth
	transport := &conversationTestTransport{snapshot: snapshot, handle: func(request protocol.Request) (link.Response, bool) {
		if request.Command.Kind == "read_model_catalog" {
			return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "fixture catalog unavailable"}}, true
		}
		return link.Response{}, false
	}}
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()
	r := &Runtime{ctx: t.Context(), controller: controller, providerModels: map[string]providerDiscovery{}}
	const modelID = "native-only-model"
	var received []viewmodel.ChannelModel
	r.finishDiscovery(provider, 1, []protocol.ConversationDiscoveryModel{{ID: modelID, Context: new(uint32(500000)), Capabilities: &protocol.ConversationDiscoveryCapabilities{Vision: new(true)}}}, r.providerModels, func(models []viewmodel.ChannelModel) {
		received = models
	})
	r.workers.Wait()
	if len(r.providerModels) != 0 || received != nil {
		t.Fatal("worker published discovery outside the UI queue")
	}
	for _, post := range r.queue {
		post(nil)
	}
	known := r.providerModels[provider.ID.String()].models
	if len(received) != 1 || received[0].ID != modelID || !received[0].Vision || received[0].Context != 400_000 || known[modelID].AutoContext != 400_000 {
		t.Fatalf("account catalog model missing: %+v", received)
	}
}

func TestProviderDraftRefreshesAccountSpeed(t *testing.T) {
	provider := providerRouteFixture()
	provider.Revision = 2
	provider.Authentication, provider.Api = protocol.AuthenticationChatGptOAuth, protocol.ConversationModelApiResponses
	provider.Endpoint = "https://chatgpt.com/backend-api/codex"
	model := &provider.Models[1]
	model.Capabilities.Features = []protocol.ConversationFeaturesFeature{{ID: "speed", Options: []protocol.ConversationFeaturesFeatureOption{{ID: "fast"}}}}
	replacement := []protocol.ConversationFeaturesFeature{{ID: "speed", Options: []protocol.ConversationFeaturesFeatureOption{{ID: "ultrafast"}}}}
	newOptions := map[string]json.RawMessage{"adapter": json.RawMessage(`"refreshed"`)}
	fresh := protocol.ConversationModel{ID: model.ID, Capabilities: &protocol.ConversationDiscoveryCapabilities{Features: replacement, Options: newOptions}}
	key := provider.ID.String()
	channel := viewmodel.Channel{ID: key, API: "responses", Name: provider.Name, Endpoint: provider.Endpoint, Default: 1}
	for _, saved := range provider.Models {
		channel.Models = append(channel.Models, channelModel(saved))
	}
	for _, tt := range []struct {
		name                 string
		generation, revision uint64
		endpoint             string
		authentication       protocol.Authentication
		wantFresh            bool
	}{
		{name: "current editor", generation: 2, revision: 2, wantFresh: true},
		{name: "closed editor", generation: 1, revision: 2},
		{name: "old provider revision", generation: 2, revision: 1},
		{name: "different endpoint", generation: 2, revision: 2, endpoint: "https://gateway.example/v1"},
		{name: "different authentication", generation: 2, revision: 2, authentication: protocol.AuthenticationApiKey},
	} {
		t.Run(tt.name, func(t *testing.T) {
			endpoint, authentication := tt.endpoint, tt.authentication
			if endpoint == "" {
				endpoint = provider.Endpoint
			}
			if authentication == "" {
				authentication = provider.Authentication
			}
			r := &Runtime{
				providerDraftBases: map[string]protocol.ConversationProvider{key + "/2": provider},
				providerModels: map[string]providerDiscovery{
					key: {generation: tt.generation, revision: tt.revision, endpoint: endpoint, authentication: authentication,
						api: provider.Api, models: map[string]protocol.ConversationModel{model.ID: fresh}},
				},
			}
			draft := r.providerDraft(settings.ProviderDraft{Channel: channel, ExpectedRevision: 2, EditorGeneration: 2})
			got := draft.Models[1]
			want := *model
			if tt.wantFresh {
				capabilities := *want.Capabilities
				capabilities.Features, capabilities.Options = replacement, newOptions
				want.Capabilities = &capabilities
			}
			if !reflect.DeepEqual(got, want) || draft.DefaultModel != provider.DefaultModel {
				t.Fatalf("model or default changed unexpectedly: %+v", got)
			}
		})
	}
}

func TestSyncProviderModelsAbortsOnCatalogFailureAndToastsOnSuccess(t *testing.T) {
	provider := providerRouteFixture()
	provider.Revision = 1
	provider.Authentication = protocol.AuthenticationApiKey

	runCase := func(t *testing.T, failCatalog bool) (savedCount int, toasts []ui.Toast, discovering bool) {
		t.Helper()
		snap := protocol.DefaultSnapshot()
		snap.Node = protocol.NodeID{1}
		snap.Providers = []protocol.ConversationProvider{provider}
		transport := &conversationTestTransport{snapshot: snap, handle: func(req protocol.Request) (link.Response, bool) {
			switch req.Command.Kind {
			case "discover_models":
				return link.Response{Output: protocol.Output{
					Kind: "models",
					Data: protocol.ConversationDiscoveryCatalog{Models: []protocol.ConversationDiscoveryModel{{ID: "discovered-model"}}},
				}}, true
			case "read_model_catalog":
				if failCatalog {
					return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "catalog down"}}, true
				}
				return link.Response{Output: protocol.Output{
					Kind: "model_catalog",
					Data: protocol.ConversationCatalogPage{Models: []protocol.ConversationCatalogModel{{ID: "discovered-model", Name: "Discovered Model"}}},
				}}, true
			case "save_provider":
				savedCount++
				return link.Response{Output: protocol.Output{Kind: "acknowledged"}}, true
			}
			return link.Response{}, false
		}}
		controller := client.New(transport)
		if err := controller.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer controller.Close()
		r := &Runtime{
			ctx:            t.Context(),
			controller:     controller,
			App:            shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}),
			busy:           map[string]bool{},
			uncertain:      map[string]protocol.Request{},
			providerModels: map[string]providerDiscovery{},
			authorizations: &authorizationState{},
		}
		id := provider.ID.String()
		var shown []ui.Toast
		tester := mountRuntimeTest(t, func(c *ui.Context) {
			runtimeTestFrame(func() {
				r.mu.Lock()
				pending := r.queue
				r.queue = nil
				r.mu.Unlock()
				for _, fn := range pending {
					fn(c)
				}
			})
			runtimeTestToasts(c, func(_ ui.Element, list []ui.Toast) {
				shown = slices.Clone(list)
			})
		}, 320, 240, 1, "en", ui.TesterOptions{})
		r.syncProviderModels(id)
		for range 5 {
			r.workers.Wait()
			tester.Frame()
		}
		return savedCount, shown, r.authorizations.modelDiscovering[id]
	}

	// Failure in finishDiscovery must clear modelDiscovering and NOT save or toast authorization_connected.
	saved, toasts, discovering := runCase(t, true)
	if saved != 0 || discovering {
		t.Fatalf("catalog failure should abort without saving or sticking discovering: saved=%d discovering=%v", saved, discovering)
	}
	if slices.ContainsFunc(toasts, func(toast ui.Toast) bool { return toast.Title == i18n.In("en", "authorization_connected") }) {
		t.Fatalf("catalog failure emitted authorization_connected toast: %+v", toasts)
	}

	// Success must save, clear modelDiscovering, and toast provider_discovered (not authorization_connected).
	saved, toasts, discovering = runCase(t, false)
	if saved != 1 || discovering {
		t.Fatalf("catalog success should save once and clear discovering: saved=%d discovering=%v", saved, discovering)
	}
	if !slices.ContainsFunc(toasts, func(toast ui.Toast) bool { return toast.Title == i18n.In("en", "provider_discovered") }) {
		t.Fatalf("sync success missing provider_discovered toast: %+v", toasts)
	}
	if slices.ContainsFunc(toasts, func(toast ui.Toast) bool { return toast.Title == i18n.In("en", "authorization_connected") }) {
		t.Fatalf("sync success emitted authorization_connected toast: %+v", toasts)
	}
}

func TestModelBadgeProjections(t *testing.T) {
	p := protocol.ConversationProvider{ID: protocol.NewProviderID(), Name: "Fixture", Api: protocol.ConversationModelApiPlugin}
	m := protocol.ConversationModel{ID: "chat", Badge: "0.3×", BadgeTooltip: "Price", BadgeTooltipLocales: map[string]string{"zh-CN": "Local quote"}}
	chat := (&Runtime{}).projectModel(p, m)
	options := settings.ModelOptionsFromChannels([]viewmodel.Channel{{Enabled: true, ID: p.ID.String(), Name: p.Name, Models: []viewmodel.ChannelModel{channelModel(m)}}}, nil)
	if len(options) != 1 || chat.Badge != m.Badge || chat.BadgeTooltip != "Price" || chat.BadgeTooltipLocales["zh-CN"] != "Local quote" || options[0].Badge != m.Badge || options[0].BadgeTooltip != "Price" || options[0].BadgeTooltipLocales["zh-CN"] != "Local quote" {
		t.Fatal("model price badge lost on projection")
	}
}
