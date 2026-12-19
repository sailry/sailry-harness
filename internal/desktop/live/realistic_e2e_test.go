package live

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"charm.land/fantasy"
	hostassembly "github.com/sailry/sailry-harness/internal/assembly/host"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type staticReplyModel struct {
	reply string
}

func (m staticReplyModel) Provider() string { return "fixture" }
func (m staticReplyModel) Model() string    { return "fixture-model" }
func (m staticReplyModel) Generate(context.Context, fantasy.Call) (*fantasy.Response, error) {
	return &fantasy.Response{Content: fantasy.ResponseContent{fantasy.TextContent{Text: m.reply}}, FinishReason: fantasy.FinishReasonStop}, nil
}
func (m staticReplyModel) Stream(context.Context, fantasy.Call) (fantasy.StreamResponse, error) {
	return func(yield func(fantasy.StreamPart) bool) {
		if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextStart, ID: "t1"}) {
			return
		}
		if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextDelta, ID: "t1", Delta: m.reply}) {
			return
		}
		if !yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeTextEnd, ID: "t1"}) {
			return
		}
		yield(fantasy.StreamPart{Type: fantasy.StreamPartTypeFinish, FinishReason: fantasy.FinishReasonStop})
	}, nil
}
func (m staticReplyModel) GenerateObject(context.Context, fantasy.ObjectCall) (*fantasy.ObjectResponse, error) {
	return nil, nil
}
func (m staticReplyModel) StreamObject(context.Context, fantasy.ObjectCall) (fantasy.ObjectStreamResponse, error) {
	return nil, nil
}

// TestLiveRealNodeColdRestartPreservesTranscript verifies that stopping and
// cold-restarting a real Node on the same profile directory preserves both
// persisted session history and live UI transcript projection.
func TestLiveRealNodeColdRestartPreservesTranscript(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	profile := filepath.Join(t.TempDir(), "profile")
	env := process.NewEnvironment([]string{"PATH=/usr/bin:/bin", "HOME=" + t.TempDir()})
	modelFactory := func(context.Context, model.Binding) (fantasy.LanguageModel, error) {
		return staticReplyModel{reply: "Persisted across cold restart."}, nil
	}

	startNode := func() (*node.Node, *client.Client, *Runtime) {
		t.Helper()
		owner, err := node.StartWithOptions(ctx, profile, node.Options{
			Environment: &env,
			Assembly:    hostassembly.Harness(),
			Model:       modelFactory,
		})
		if err != nil {
			t.Fatalf("node.StartWithOptions: %v", err)
		}
		ctrl := client.New(link.NewLocal(owner.ID(), owner.ID(), owner))
		if err := ctrl.Start(ctx); err != nil {
			_ = owner.Stop(context.Background())
			t.Fatalf("client.Start: %v", err)
		}
		rt, err := NewWithPreferences(ctx, ctrl, preferences.ForStartup(profile))
		if err != nil {
			ctrl.Close()
			_ = owner.Stop(context.Background())
			t.Fatalf("NewWithPreferences: %v", err)
		}
		return owner, ctrl, rt
	}

	// Boot 1: save provider, create session, submit a real turn, wait for reply.
	owner1, ctrl1, rt1 := startNode()
	cfg := saveRealisticProvider(t, ctx, ctrl1)
	out, err := ctrl1.Do(ctx, protocol.Command{Kind: "create_session", Data: protocol.CommandCreateSessionPayload{Config: &cfg}})
	if err != nil {
		t.Fatalf("create_session: %v", err)
	}
	sess, ok := detail[protocol.Session](out.Data)
	if !ok {
		t.Fatalf("create_session returned %T", out.Data)
	}
	if _, err := ctrl1.Do(ctx, protocol.Command{Kind: "submit_turn", Data: protocol.CommandSubmitTurnPayload{
		Session: sess.ID, ExpectedRevision: sess.Revision, Message: protocol.ConversationInput{Text: "Remember this before restart"},
	}}); err != nil {
		t.Fatalf("submit_turn: %v", err)
	}

	tester1 := uitest.Fast(rt1.App.View, 1280, 820, "en")
	closeLiveTester(t, tester1)
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if rt1.App.FocusedConversation() != sess.ID.String() {
			rt1.OpenSession(sess.ID.String())
			notifyWindow(rt1.App)
		} else {
			notifyWorkspaceSession(rt1.App, sess.ID.String())
		}
		rt1.workers.Wait()
		tester1.Frame()
		if tester1.HasText("Persisted across cold restart.") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !tester1.HasText("Persisted across cold restart.") {
		t.Fatalf("initial turn reply did not render; texts=%q", tester1.Texts())
	}

	// Cold shutdown of Runtime + Client + Node.
	rt1.Close()
	ctrl1.Close()
	if err := owner1.Stop(context.Background()); err != nil {
		t.Fatalf("owner1.Stop: %v", err)
	}

	// Boot 2: cold restart on the exact same profile directory and verify UI reload.
	owner2, ctrl2, rt2 := startNode()
	defer func() {
		rt2.Close()
		ctrl2.Close()
		_ = owner2.Stop(context.Background())
	}()
	tester2 := uitest.Fast(rt2.App.View, 1280, 820, "en")
	closeLiveTester(t, tester2)
	deadline = time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if rt2.App.FocusedConversation() != sess.ID.String() {
			rt2.OpenSession(sess.ID.String())
			notifyWindow(rt2.App)
		} else {
			notifyWorkspaceSession(rt2.App, sess.ID.String())
		}
		rt2.workers.Wait()
		tester2.Frame()
		if tester2.HasText("Remember this before restart") && tester2.HasText("Persisted across cold restart.") {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !tester2.HasText("Remember this before restart") || !tester2.HasText("Persisted across cold restart.") {
		t.Fatalf("cold restart did not restore transcript in live UI; texts=%q", tester2.Texts())
	}
}

func saveRealisticProvider(t *testing.T, ctx context.Context, ctrl *client.Client) protocol.SessionConfig {
	t.Helper()
	provider := protocol.DefaultConversationProvider()
	provider.ID, provider.Revision, provider.Enabled, provider.Name = protocol.NewProviderID(), 1, true, "Restart fixture"
	provider.Api, provider.Authentication = protocol.ConversationModelApiChatCompletions, protocol.AuthenticationApiKey
	provider.Endpoint = "https://example.invalid/v1"
	mdl := protocol.DefaultConversationModel()
	mdl.ID, mdl.Context, mdl.Output = "fixture", 200000, 8192
	mdl.Reasoning, mdl.DefaultEffort = true, protocol.Effort{Kind: "none"}
	mdl.Efforts = []protocol.Effort{mdl.DefaultEffort}
	provider.DefaultModel, provider.Models = mdl.ID, []protocol.ConversationModel{mdl}
	secret := protocol.NewSecret("fixture-key")
	savedOut, err := ctrl.Do(ctx, protocol.Command{Kind: "save_provider", Data: protocol.CommandSaveProviderPayload{
		Provider: provider, Secret: &secret,
	}})
	if err != nil {
		t.Fatalf("save_provider: %v", err)
	}
	if saved, ok := detail[protocol.ConversationProvider](savedOut.Data); ok {
		provider = saved
	}
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider, cfg.Model, cfg.Effort, cfg.Credential = provider.ID, mdl.ID, mdl.DefaultEffort, provider.Credential
	cfg.Mode, cfg.Permission = protocol.WorkModeCode, protocol.PermissionFull
	return cfg
}
