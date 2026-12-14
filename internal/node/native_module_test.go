package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type nativeServiceFixture struct {
	serviceTestModule
	open  func(context.Context, string) (moduleapi.ModuleService, error)
	call  func(context.Context, protocol.NodeID, protocol.RequestID, protocol.NativeModuleCall) (json.RawMessage, error)
	close func() error
}

func (f *nativeServiceFixture) OpenModuleService(ctx context.Context, path string) (moduleapi.ModuleService, error) {
	return f.open(ctx, path)
}
func (f *nativeServiceFixture) Call(ctx context.Context, caller protocol.NodeID, id protocol.RequestID, call protocol.NativeModuleCall) (json.RawMessage, error) {
	return f.call(ctx, caller, id, call)
}
func (f *nativeServiceFixture) Close() error { return f.close() }

func TestNativeModuleServiceDispatch(t *testing.T) {
	f := &nativeServiceFixture{serviceTestModule: "studio/assets"}
	var root string
	var calls, closes atomic.Int32
	f.open = func(ctx context.Context, path string) (moduleapi.ModuleService, error) {
		host, project, ok := moduleapi.ModuleCallEnvironment(ctx)
		if !ok || host == nil || project != "" || !filepath.IsAbs(path) {
			return nil, errors.New("missing profile environment")
		}
		return f, nil
	}
	f.close = func() error { closes.Add(1); return nil }
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{f}, DisableManagementRoutes: true})
	owner, other := protocol.NodeID{31}, protocol.NodeID{32}
	if err := n.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
		if err := store.PairLinkPeer(t.Context(), db, owner, link.DirectionController); err != nil {
			return err
		}
		return store.PairLinkPeer(t.Context(), db, other, link.DirectionController)
	}); err != nil {
		t.Fatal(err)
	}
	draft := protocol.DefaultProjectsDraft()
	draft.Name = "Private studio"
	draft.Path = t.TempDir()
	draft.Visibility = protocol.ProjectVisibilityPrivate
	draft.Source = protocol.ProjectsSource{Kind: "local"}
	registered := dispatchFixture(t, n, owner, protocol.NewRequest(n.ID(), protocol.Command{Kind: "create_project", Data: draft}))
	if registered.Fault != nil {
		t.Fatal(registered.Fault)
	}
	project := registered.Output.Data.(protocol.Project)
	root = project.Path
	call := protocol.NativeModuleCall{Module: f.ID(), Action: "save", ProjectID: project.ID, Input: json.RawMessage(`{"id":"a","workspace_root":"/caller-supplied"}`)}
	req := protocol.NewRequest(n.ID(), protocol.Command{Kind: protocol.CallNativeModule, Data: call})
	f.call = func(ctx context.Context, caller protocol.NodeID, id protocol.RequestID, input protocol.NativeModuleCall) (json.RawMessage, error) {
		host, path, ok := moduleapi.ModuleCallEnvironment(ctx)
		same, _ := moduleapi.ServiceFor(host, input.Module)
		if !ok || path != root || same != f || caller != owner || id != req.ID || input.Action != "save" {
			return nil, errors.New("incorrect caller environment")
		}
		calls.Add(1)
		return json.RawMessage(`{"ok":true}`), nil
	}
	for _, caller := range []protocol.NodeID{other, protocol.NodeID{99}} {
		if got := dispatchFixture(t, n, caller, req); got.Fault == nil {
			t.Fatal("unauthorized call")
		}
	}
	pluginReq := req
	plugin := protocol.DefaultPluginContext()
	pluginReq.Plugin = &plugin
	if got := dispatchFixture(t, n, owner, pluginReq); got.Fault == nil {
		t.Fatal("scoped plugin called module")
	}
	missing := call
	missing.ProjectID = protocol.NewProjectID()
	if r := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{Kind: protocol.CallNativeModule, Data: missing})); r.Fault == nil {
		t.Fatal("called missing project")
	}
	missing = call
	missing.Module = "absent"
	if r := dispatchFixture(t, n, owner, protocol.NewRequest(n.ID(), protocol.Command{Kind: protocol.CallNativeModule, Data: missing})); r.Fault == nil || r.Fault.Code != protocol.ErrorCodeNotConfigured {
		t.Fatalf("absent module: %+v", r)
	}
	for range 2 {
		admit, err := n.Dispatch(t.Context(), owner, req)
		if err != nil || !admit.Receipt.Durable {
			t.Fatal(err)
		}
		r := <-admit.Completion
		if r.Fault != nil || r.Output.Kind != protocol.NativeModuleResultKind || string(r.Output.Data.(*protocol.NativeModuleResult).Output) != `{"ok":true}` {
			t.Fatalf("result: %+v", r)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d", calls.Load())
	}
	call.Input = json.RawMessage(`{}`)
	req.Command.Data = call
	if r := dispatchFixture(t, n, owner, req); r.Fault == nil || r.Fault.Code != protocol.ErrorCodeConflict {
		t.Fatalf("conflicting replay: %+v", r)
	}
	for _, kind := range []string{"read_hooks", "read_python_settings", "inspect_host"} {
		if r := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{Kind: kind})); r.Fault == nil || r.Fault.Code != protocol.ErrorCodeNotConfigured {
			t.Fatalf("%s: %+v", kind, r)
		}
	}
	for _, kind := range []string{"list_connector_types", "list_connections"} {
		r := dispatchFixture(t, n, n.ID(), protocol.NewRequest(n.ID(), protocol.Command{Kind: kind}))
		if !connectorsCompiled && r.Fault != nil && r.Fault.Code == protocol.ErrorCodeUnavailable {
			continue
		}
		if !connectorsCompiled || r.Fault != nil {
			t.Fatalf("office connector %s: %v", kind, r.Fault)
		}
	}
	for _, caller := range []protocol.NodeID{owner, n.ID()} {
		r := dispatchFixture(t, n, caller, protocol.NewRequest(n.ID(), protocol.Command{Kind: "identity", Data: protocol.IdentityCommand{Kind: "read_host_directory"}}))
		if r.Fault == nil || r.Fault.Code != protocol.ErrorCodeNotConfigured {
			t.Fatalf("host directory: %+v", r)
		}
	}
	if n.turnHooks(t.Context(), nil) != nil {
		t.Fatal("disabled hooks attached")
	}
	if err := n.Stop(t.Context()); err != nil || closes.Load() != 1 {
		t.Fatalf("close: %v, %d", err, closes.Load())
	}
}

func TestNativeModuleOpenRollback(t *testing.T) {
	var closed []string
	var modules []moduleapi.Module
	for _, id := range []string{"first", "second", "fails"} {
		f := &nativeServiceFixture{serviceTestModule: serviceTestModule(id)}
		var lifetime context.Context
		f.open = func(ctx context.Context, _ string) (moduleapi.ModuleService, error) {
			if id == "fails" {
				return nil, errors.New("fixture failure")
			}
			lifetime = ctx
			return f, nil
		}
		f.close = func() error {
			if lifetime.Err() == nil {
				t.Error("open context still active")
			}
			closed = append(closed, id)
			return nil
		}
		modules = append(modules, f)
	}
	_, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{Assembly: moduleapi.Assembly{Modules: modules}, MCP: fixtureMCPOptions()})
	if err == nil || !slices.Equal(closed, []string{"second", "first"}) {
		t.Fatalf("rollback %v %v", err, closed)
	}
}

// The nil embedded contracts deliberately cannot perform inference. Inspecting
// registrations must never run a provider or check the local model inventory.
type registeredProviders struct {
	serviceTestModule
	moduleapi.OCRPageProvider
	moduleapi.TranscriptionProvider
	moduleapi.EmbeddingProvider
	moduleapi.DecisionProvider
}

func TestNativeModuleProviderRoutes(t *testing.T) {
	fixture := registeredProviders{serviceTestModule: "custom"}
	n := &Node{modules: moduleapi.Assembly{Modules: []moduleapi.Module{fixture, serviceTestModule("plain")}}}
	var names []string
	for _, r := range n.moduleRoutes() {
		if r.Kind != "provider" || r.Owner != "custom" {
			t.Fatalf("unexpected route %+v", r)
		}
		names = append(names, r.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"DecisionProvider", "EmbeddingProvider", "OCRPageProvider", "TranscriptionProvider"}) {
		t.Fatal(names)
	}
}
