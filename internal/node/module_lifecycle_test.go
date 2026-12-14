package node

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/kernel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/engine"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type lifecycleFixture struct {
	serviceTestModule
	deps  []string
	calls *[]string
}

func (m lifecycleFixture) Depends() []string { return m.deps }
func (m lifecycleFixture) RegisterModule(s *kernel.Scope) error {
	*m.calls = append(*m.calls, "register "+m.ID())
	s.Defer(func() error { *m.calls = append(*m.calls, "close "+m.ID()); return nil })
	return kernel.On(s, "fixture", func(_ context.Context, value string) error {
		*m.calls = append(*m.calls, value+" "+m.ID())
		return nil
	})
}
func (m lifecycleFixture) BootModule(s *kernel.Scope) error {
	*m.calls = append(*m.calls, "boot "+s.ID())
	return nil
}

func TestNativeModuleScopedEvents(t *testing.T) {
	var calls []string
	a, b := lifecycleFixture{"a", []string{"b"}, &calls}, lifecycleFixture{"b", nil, &calls}
	if _, err := orderNativeModules([]moduleapi.Module{a}); err == nil || len(calls) != 0 {
		t.Fatal("missing dependency reached startup")
	}
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{a, b}})
	bus := n.moduleHostByID("a").Events()
	if bus == nil || bus != n.domainEvents {
		t.Fatal("different event bus")
	}
	if err := bus.Emit(t.Context(), "fixture", "event"); err != nil {
		t.Fatal(err)
	}
	if err := n.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := bus.Emit(t.Context(), "fixture", "late"); err != nil {
		t.Fatal(err)
	}
	want := []string{"register b", "register a", "boot b", "boot a", "event b", "event a", "close a", "close b"}
	if !slices.Equal(calls, want) {
		t.Fatal(calls)
	}
}

type topicFixture struct{ serviceTestModule }

func (m topicFixture) OpenModuleService(ctx context.Context, _ string) (moduleapi.ModuleService, error) {
	return newServiceTestTerminal(protocol.NodeID{}), nil
}
func TestNativeModuleDuplicateTopic(t *testing.T) {
	asm := moduleapi.Assembly{Modules: []moduleapi.Module{topicFixture{"first"}, topicFixture{"second"}}}
	n, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), Options{Assembly: asm, MCP: fixtureMCPOptions()})
	if err == nil {
		n.Stop(t.Context())
		t.Fatal("accepted duplicate topic")
	}
	if !strings.Contains(err.Error(), "duplicate subscription topic") {
		t.Fatal(err)
	}
}
func TestIndependentManagementRoutes(t *testing.T) {
	for _, tc := range []struct {
		a        moduleapi.Assembly
		disabled string
	}{
		{moduleapi.Assembly{}, ""},
		{moduleapi.Assembly{DisableManagementRoutes: true}, "all"},
		{moduleapi.Assembly{DisableHooks: true}, "hooks"},
		{moduleapi.Assembly{DisableConnectionManagement: true}, "connections"},
		{moduleapi.Assembly{DisableRuntimeManagement: true}, "runtime"},
		{moduleapi.Assembly{DisableDeviceManagement: true}, "device"},
	} {
		n := &Node{modules: tc.a}
		for kind, group := range map[string]string{"read_hooks": "hooks", "read_network_settings": "connections", "read_python_settings": "runtime", "identity": "connections"} {
			c := protocol.Command{Kind: kind}
			if kind == "identity" {
				c.Data = &protocol.IdentityCommand{Kind: "read_host_directory"}
			}
			disabled := tc.disabled == "all" || tc.disabled == group || group == "hooks" && !hooksAvailable || group == "connections" && !link.RemoteAvailable
			if err := n.checkCommandModule(c); (err != nil) != disabled {
				t.Fatalf("disabled=%q, %s: %v", tc.disabled, kind, err)
			}
		}
	}
}

type eventOnlyFixture struct {
	serviceTestModule
	received *int
}

func (m eventOnlyFixture) RegisterModule(s *kernel.Scope) error {
	return kernel.On(s, moduleapi.EventTurnCompleted, func(_ context.Context, ev moduleapi.TurnCompletionEvent) error {
		*m.received++
		return nil
	})
}
func TestNativeModuleEventWithoutLegacyObserver(t *testing.T) {
	received := 0
	n := serviceTestNode(t, moduleapi.Assembly{Modules: []moduleapi.Module{eventOnlyFixture{"listener", &received}}})
	inv := &store.AgentInvocation{}
	completion := n.turnCompletion(t.Context(), inv)
	if completion.Observe == nil {
		t.Fatal("no observer for registered event")
	}
	completion.Observe(t.Context(), protocol.ConversationRun{Status: protocol.ConversationStatusCompleted}, engine.TurnObservation{})
	if received != 1 {
		t.Fatal(received)
	}
	inv.Session.Association = &protocol.ConversationAssociation{Kind: protocol.GroupChatAssociationKind}
	if obs := n.turnCompletion(t.Context(), inv).Observe; obs != nil {
		t.Fatal("private discussion exposed to general listeners")
	}
}
