package runtime_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/sdk/kernel"
	"github.com/sailry/sailry-harness/sdk/native/node/api"
	"github.com/sailry/sailry-harness/sdk/native/node/runtime"
	"github.com/sailry/sailry-harness/sdk/native/protocol"
	sdkruntime "github.com/sailry/sailry-harness/sdk/runtime"
	"github.com/sailry/sailry-harness/sdk/runtime/loop"
	"github.com/sailry/sailry-harness/sdk/sdktest"
	sdkproto "github.com/sailry/sailry-harness/sdk/sdktest/protocol"
)

type loopBackendModule struct {
	backend api.TurnBackend
}

func (m *loopBackendModule) ID() string                { return "loop-backend" }
func (m *loopBackendModule) ReplacesPlugins() []string { return nil }
func (m *loopBackendModule) Catalog() []api.ToolMeta   { return nil }
func (m *loopBackendModule) ToolsForTurn(context.Context, api.Host, *api.AgentInvocation) ([]api.Tool, error) {
	return nil, nil
}
func (m *loopBackendModule) Match(ctx context.Context, tc api.TurnContext) bool {
	return m.backend.Match(ctx, tc)
}
func (m *loopBackendModule) Execute(ctx context.Context, req api.ExternalTurnRequest, sink api.TurnSink) error {
	return m.backend.Execute(ctx, req, sink)
}
func (m *loopBackendModule) Steer(ctx context.Context, sid protocol.SessionID, turn protocol.TurnID, text string) error {
	return m.backend.Steer(ctx, sid, turn, text)
}

func dispatch(t *testing.T, host *runtime.Node, cmd protocol.Command) protocol.Output {
	t.Helper()
	admitted, err := host.Dispatch(t.Context(), host.ID(), protocol.NewRequest(host.ID(), cmd))
	if err != nil {
		t.Fatalf("dispatch %s failed: %v", cmd.Kind, err)
	}
	select {
	case resp := <-admitted.Completion:
		if resp.Fault != nil {
			t.Fatalf("command %s fault: %v", cmd.Kind, resp.Fault)
		}
		return resp.Output
	case <-time.After(15 * time.Second):
		t.Fatalf("command %s timed out", cmd.Kind)
		return protocol.Output{}
	}
}

func TestAdaptRuntimeAutoDiscoveredModuleRunsWithoutCloudProvider(t *testing.T) {
	mod := kernel.Module{ID: "loop-model", Register: func(s *kernel.Scope) error {
		return kernel.Provide[loop.Model](s, "local-echo", func(_ context.Context, in loop.Input, write func(string) error) (*loop.Call, error) {
			return nil, write("LOOP_REPLY:" + in.Messages[len(in.Messages)-1].Text)
		})
	}}
	k, err := kernel.Start(t.Context(), loop.Module("turn", loop.Options{DefaultModel: "local-echo"}), mod)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = k.Close() })
	rt, ok := sdkruntime.Lookup(k, "turn")
	if !ok {
		t.Fatal("missing loop runtime")
	}

	// Register ONLY via Assembly.Modules (not Assembly.TurnBackends) to verify auto-discovery.
	backendMod := &loopBackendModule{
		backend: api.AdaptRuntime(api.RuntimeAdapterOptions{
			ID:      "loop-backend",
			Resolve: api.StaticRuntime(rt),
		}),
	}
	host, err := runtime.StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), runtime.Options{
		ProductID: "loop-integration",
		Assembly: api.Assembly{
			Modules: []api.Module{backendMod},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Stop(context.Background()) })

	// Register an uncredentialed placeholder provider solely to satisfy session creation;
	// no cloud API key or Model factory is configured, so only AdaptRuntime can execute the turn.
	prov := sdkproto.DefaultConversationProvider()
	prov.ID, prov.Name, prov.Enabled = sdkproto.NewProviderID(), "Placeholder", true
	prov.Api, prov.Authentication = sdkproto.ConversationModelApiChatCompletions, sdkproto.AuthenticationApiKey
	prov.Endpoint, prov.DefaultModel = "https://placeholder.invalid/v1", "local-echo"
	fm := sdkproto.DefaultConversationModel()
	fm.ID, fm.Context, fm.Output, fm.Tools, fm.CustomCapabilities = "local-echo", 32000, 4000, true, true
	prov.Models = []sdkproto.ConversationModel{fm}
	provOut := dispatch(t, host, protocol.Command{
		Kind: "save_provider", Data: sdkproto.CommandSaveProviderPayload{Provider: prov},
	})
	prov, ok = protocol.DataAs[sdkproto.ConversationProvider](provOut.Data)
	if !ok {
		t.Fatalf("unexpected provider output: %T", provOut.Data)
	}
	defCfg := sdkproto.DefaultSessionConfig()
	defCfg.Provider, defCfg.Model, defCfg.Mode = prov.ID, prov.DefaultModel, sdkproto.WorkModeCode
	defCfg.Permission = sdkproto.PermissionAsk
	defCfg.Effort.Kind = "default"
	encodedCfg, _ := json.Marshal(defCfg)
	if err := sdktest.Inspect(host).Store().Node.Write(t.Context(), func(db *sql.Conn) error {
		_, err := db.ExecContext(t.Context(), "INSERT INTO defaults(singleton,revision,config) VALUES(1,1,?1) ON CONFLICT(singleton) DO UPDATE SET config=excluded.config", encodedCfg)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	createOut := dispatch(t, host, protocol.Command{
		Kind: "create_session",
		Data: &sdkproto.CommandCreateSessionPayload{Config: &defCfg},
	})
	sess, ok := protocol.DataAs[protocol.Session](createOut.Data)
	if !ok {
		t.Fatalf("unexpected session output: %T", createOut.Data)
	}
	in := protocol.DefaultConversationInput()
	in.Text = "hello loop"
	dispatch(t, host, protocol.Command{
		Kind: "submit_turn",
		Data: &protocol.CommandSubmitTurnPayload{
			Session:          sess.ID,
			ExpectedRevision: sess.Revision,
			Message:          in,
		},
	})

	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		out := dispatch(t, host, protocol.Command{
			Kind: "read_conversation",
			Data: &protocol.CommandReadConversationPayload{Session: sess.ID, Limit: 20},
		})
		if hist, ok := protocol.DataAs[protocol.ConversationHistory](out.Data); ok {
			for _, e := range hist.Page.Entries {
				if e.Author == "assistant" {
					for _, p := range e.Parts {
						if p.Kind == "text" {
							if txt, ok := protocol.DataAs[string](p.Data); ok && strings.Contains(txt, "LOOP_REPLY:hello loop") {
								return
							}
						}
					}
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timed out waiting for LOOP_REPLY from auto-discovered AdaptRuntime module")
}
