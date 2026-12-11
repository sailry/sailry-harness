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
	capturedHost.RegisterManagedModelRuntime("sailry-cloud", moduleapi.ManagedModelRuntimeFunc(
		func(_ context.Context, _ moduleapi.ManagedModelRequest) (moduleapi.ManagedModelExecution, error) {
			return moduleapi.ManagedModelExecution{
				Endpoint:    "https://cloud.example.com/v1",
				AccessToken: "ephemeral-jwt",
			}, nil
		},
	))
	if err := capturedHost.SyncManagedProvider(t.Context(), moduleapi.ManagedProviderSpec{
		SourceID: "sailry-cloud",
		Name:     "Sailry Cloud",
		Endpoint: "https://cloud.example.com/v1",
		Models: []moduleapi.ManagedModelSpec{
			{ID: "image-fast", Name: "image fast", Inputs: []string{"text", "image"}, Outputs: []string{"image"}},
			{ID: "video-fast", Name: "video fast", Inputs: []string{"text"}, Outputs: []string{"video"}},
		},
	}); err != nil {
		t.Fatalf("SyncManagedProvider: %v", err)
	}

	snap := commandFixture(t, n, protocol.Command{Kind: "snapshot"}).Data.(protocol.Snapshot)
	var managed *protocol.ConversationProvider
	for i := range snap.Providers {
		if snap.Providers[i].ManagedSource == "sailry-cloud" {
			managed = &snap.Providers[i]
			break
		}
	}
	if managed == nil || len(managed.Models) != 2 {
		t.Fatalf("expected 2 managed media models, got %+v", managed)
	}
	for _, m := range managed.Models {
		if !m.CustomCapabilities {
			t.Fatalf("expected managed model %q to set CustomCapabilities=true", m.ID)
		}
	}

	host := nodeModuleHost{node: n}
	imgRef := managed.ID.String() + "/image-fast"
	if resolved, err := host.ResolveMediaCapability(t.Context(), "image.generate", imgRef); err != nil || resolved != imgRef {
		t.Fatalf("ResolveMediaCapability(image.generate): resolved=%q err=%v", resolved, err)
	}
	vidRef := managed.ID.String() + "/video-fast"
	if resolved, err := host.ResolveMediaCapability(t.Context(), "video.text", vidRef); err != nil || resolved != vidRef {
		t.Fatalf("ResolveMediaCapability(video.text): resolved=%q err=%v", resolved, err)
	}
}
