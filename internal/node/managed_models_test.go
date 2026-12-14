package node

import (
	"context"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestManagedModelProviderSyncResolveAndRemove(t *testing.T) {
	var capturedHost moduleapi.ManagedModelHost
	n := serviceTestNode(t, moduleapi.Assembly{
		DisableManagementRoutes: true,
		ConfigureManagedModels: func(h moduleapi.ManagedModelHost) {
			capturedHost = h
		},
	})
	if capturedHost == nil {
		t.Fatal("expected ConfigureManagedModels to be called on startup")
	}

	resolvedToken := ""
	capturedHost.RegisterManagedModelRuntime("workbuddy-cloud", moduleapi.ManagedModelRuntimeFunc(
		func(_ context.Context, req moduleapi.ManagedModelRequest) (moduleapi.ManagedModelExecution, error) {
			resolvedToken = "live-ephemeral-token-" + req.Model
			return moduleapi.ManagedModelExecution{
				Endpoint:    "https://api.example.com/v1",
				AccessToken: resolvedToken,
				Headers:     map[string]string{"X-Tenant": "acme"},
			}, nil
		},
	))

	err := capturedHost.SyncManagedProvider(t.Context(), moduleapi.ManagedProviderSpec{
		SourceID: "workbuddy-cloud",
		Name:     "WorkBuddy Cloud",
		Endpoint: "https://api.example.com/v1",
		Priority: 100,
		Models: []moduleapi.ManagedModelSpec{
			{ID: "wb-pro", Name: "WorkBuddy Pro", Badge: "Pro", Priority: 100, Reasoning: true},
			{ID: "wb-enterprise", Name: "WorkBuddy Max", Badge: "Max", Locked: true},
		},
	})
	if err != nil {
		t.Fatalf("SyncManagedProvider: %v", err)
	}

	snap := commandFixture(t, n, protocol.Command{Kind: "snapshot"}).Data.(protocol.Snapshot)
	var managed *protocol.ConversationProvider
	for i := range snap.Providers {
		if snap.Providers[i].ManagedSource == "workbuddy-cloud" {
			managed = &snap.Providers[i]
			break
		}
	}
	if managed == nil {
		t.Fatalf("expected managed provider in snapshot, got %d providers", len(snap.Providers))
	}
	if len(managed.Models) != 2 || managed.Models[0].Badge != "Pro" || !managed.Models[0].Tools || !managed.Models[0].Reasoning || !managed.Models[1].Locked {
		t.Fatalf("unexpected managed models: %+v", managed.Models)
	}

	// Verify locked model is rejected at runtime.
	lockedCfg := protocol.DefaultSessionConfig()
	lockedCfg.Provider = managed.ID
	lockedCfg.Model = "wb-enterprise"
	lockedCfg.Mode = protocol.WorkModeCode
	lockedCfg.Permission = protocol.PermissionAsk
	lockedBinding, err := model.Capture(*managed, lockedCfg, nil, protocol.NewSessionID())
	if err != nil {
		t.Fatalf("model.Capture(locked): %v", err)
	}
	if _, err := n.newModel(t.Context(), lockedBinding); err == nil {
		t.Fatal("expected locked managed model to be rejected")
	}

	// Verify spoofed provider ID with ManagedSource is rejected.
	spoofed := *managed
	spoofed.ID = protocol.NewProviderID()
	spoofCfg := lockedCfg
	spoofCfg.Provider = spoofed.ID
	spoofCfg.Model = "wb-pro"
	spoofBinding, err := model.Capture(spoofed, spoofCfg, nil, protocol.NewSessionID())
	if err != nil {
		t.Fatalf("model.Capture(spoofed): %v", err)
	}
	if _, err := n.newModel(t.Context(), spoofBinding); err == nil {
		t.Fatal("expected spoofed ManagedSource provider ID to be rejected")
	}

	// Verify newModel resolves dynamic credentials at runtime.
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider = managed.ID
	cfg.Model = "wb-pro"
	cfg.Mode = protocol.WorkModeCode
	cfg.Permission = protocol.PermissionAsk
	binding, err := model.Capture(*managed, cfg, nil, protocol.NewSessionID())
	if err != nil {
		t.Fatalf("model.Capture: %v", err)
	}
	lm, err := n.newModel(t.Context(), binding)
	if err != nil {
		t.Fatalf("newModel: %v", err)
	}
	if lm == nil || resolvedToken != "live-ephemeral-token-wb-pro" {
		t.Fatalf("expected dynamic runtime token resolution, got lm=%v token=%q", lm != nil, resolvedToken)
	}

	// Verify logout removes the managed provider cleanly.
	if err := capturedHost.RemoveManagedProvider(t.Context(), "workbuddy-cloud"); err != nil {
		t.Fatalf("RemoveManagedProvider: %v", err)
	}
	snapAfter := commandFixture(t, n, protocol.Command{Kind: "snapshot"}).Data.(protocol.Snapshot)
	for _, p := range snapAfter.Providers {
		if p.ManagedSource == "workbuddy-cloud" {
			t.Fatal("expected managed provider to be removed after logout")
		}
	}
}

func TestManagedMediaModelResolvesCapabilities(t *testing.T) {
	var capturedHost moduleapi.ManagedModelHost
	n := serviceTestNode(t, moduleapi.Assembly{
		DisableManagementRoutes: true,
		ConfigureManagedModels: func(h moduleapi.ManagedModelHost) {
			capturedHost = h
		},
	})
	capturedHost.RegisterManagedModelRuntime("managed-cloud", moduleapi.ManagedModelRuntimeFunc(
		func(_ context.Context, _ moduleapi.ManagedModelRequest) (moduleapi.ManagedModelExecution, error) {
			return moduleapi.ManagedModelExecution{
				Endpoint:    "https://cloud.example.com/v1",
				AccessToken: "ephemeral-jwt",
			}, nil
		},
	))
	if err := capturedHost.SyncManagedProvider(t.Context(), moduleapi.ManagedProviderSpec{
		SourceID: "managed-cloud",
		Name:     "Managed Cloud",
		Endpoint: "https://cloud.example.com/v1",
		Models: []moduleapi.ManagedModelSpec{
			{ID: "image-fast", Name: "image fast", Inputs: []string{"text", "image"}, Outputs: []string{"image"}},
			{ID: "video-fast", Name: "video fast", Inputs: []string{"text"}, Outputs: []string{"video"}},
			{ID: "music-top", Name: "music top", Priority: 200, Inputs: []string{"text"}, Outputs: []string{"audio", "music"}},
			{ID: "tts-voice", Name: "tts voice", Priority: 100, Inputs: []string{"text"}, Outputs: []string{"audio"}},
		},
	}); err != nil {
		t.Fatalf("SyncManagedProvider: %v", err)
	}

	snap := commandFixture(t, n, protocol.Command{Kind: "snapshot"}).Data.(protocol.Snapshot)
	var managed *protocol.ConversationProvider
	for i := range snap.Providers {
		if snap.Providers[i].ManagedSource == "managed-cloud" {
			managed = &snap.Providers[i]
			break
		}
	}
	if managed == nil || len(managed.Models) != 4 {
		t.Fatalf("expected 4 managed media models, got %+v", managed)
	}
	for _, m := range managed.Models {
		if !m.CustomCapabilities {
			t.Fatalf("expected managed model %q to set CustomCapabilities=true", m.ID)
		}
	}

	host := nodeModuleHost{node: n}
	imgRef := managed.ID.String() + "/image-fast"
	for _, capName := range []string{"image.generate", "image.reference", "image.edit", "image.inpaint"} {
		if resolved, err := host.ResolveMediaCapability(t.Context(), capName, imgRef); err != nil || resolved != imgRef {
			t.Fatalf("ResolveMediaCapability(%s): resolved=%q err=%v", capName, resolved, err)
		}
	}
	for _, productCap := range []string{"image.cutout", "image.tryon", "image.upscale"} {
		if _, err := host.ResolveMediaCapability(t.Context(), productCap, imgRef); err == nil {
			t.Fatalf("expected product-specific capability %q to be rejected by Harness", productCap)
		}
	}
	vidRef := managed.ID.String() + "/video-fast"
	for _, capName := range []string{"video.text", "video.start_frame", "video.start_end_frames"} {
		if resolved, err := host.ResolveMediaCapability(t.Context(), capName, vidRef); err != nil || resolved != vidRef {
			t.Fatalf("ResolveMediaCapability(%s): resolved=%q err=%v", capName, resolved, err)
		}
	}
	// Non-managed Sora must not advertise dual-frame video support.
	nonManagedSora := mediaRoute{
		provider: protocol.ConversationProvider{},
		model:    "sora-2",
		channel:  model.MediaVideos,
	}
	if !moduleMediaSupports(nonManagedSora, "video.start_frame") {
		t.Fatal("expected non-managed sora-2 to support video.start_frame")
	}
	if moduleMediaSupports(nonManagedSora, "video.start_end_frames") {
		t.Fatal("expected non-managed sora-2 to reject video.start_end_frames")
	}

	// Higher-priority music-only model must not be picked as default TTS speech model,
	// while empty music route must select the music model.
	speechRoute, err := host.moduleMediaRoute(t.Context(), protocol.MediaKindSpeech, "")
	if err != nil || speechRoute.model != "tts-voice" {
		t.Fatalf("default speech route = (%q, %v), want tts-voice", speechRoute.model, err)
	}
	musicRoute, err := host.moduleMusicRoute(t.Context(), "")
	if err != nil || musicRoute.model != "music-top" {
		t.Fatalf("default music route = (%q, %v), want music-top", musicRoute.model, err)
	}
	if _, err := host.moduleMediaRoute(t.Context(), protocol.MediaKindSpeech, managed.ID.String()+"/music-top"); err == nil {
		t.Fatal("music-only model accepted for spoken synthesis")
	}
	if musicRoute.channel != model.MediaMusic {
		t.Fatalf("wrong music channel %q", musicRoute.channel)
	}
	// Explicit TTS-only ref must be rejected for music routing.
	if _, err := host.moduleMusicRoute(t.Context(), managed.ID.String()+"/tts-voice"); err == nil {
		t.Fatal("expected TTS-only model ref to be rejected by moduleMusicRoute")
	}
}
