package node

import (
	"context"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) pluginRuntime() plugins.Runtime {
	runtime := plugins.Runtime{ProductID: node.productID}
	if runtime.ProductID == "" {
		runtime.ProductID = "harness"
	}
	running := node.runningModuleServices()
	for _, module := range node.registeredModules {
		if module.RuntimeAvailable(running) {
			runtime.Modules = append(runtime.Modules, module.ID())
		}
	}
	return runtime
}

func (node *Node) nativeDispatchNamespaces() []string {
	var namespaces []string
	for _, module := range node.registeredModules {
		if provider, ok := module.Module.(moduleapi.DispatchProvider); ok {
			if name := provider.NativeDispatchNamespace(); name != "" {
				namespaces = append(namespaces, name)
			}
		}
	}
	return namespaces
}

func (node *Node) nativeWakeNamespaces() []string {
	var namespaces []string
	for _, module := range node.registeredModules {
		if provider, ok := module.Module.(moduleapi.WakeProvider); ok {
			if name := provider.WakeNamespace(); name != "" {
				namespaces = append(namespaces, name)
			}
		}
	}
	return namespaces
}

func (node *Node) projectWorkDefaults(ctx context.Context, input protocol.StartProjectTaskInput) (*protocol.RoleModel, *protocol.Permission) {
	var model *protocol.RoleModel
	var perm *protocol.Permission
	for _, module := range node.registeredModules {
		provider, ok := module.Module.(moduleapi.ProjectWorkDefaultsProvider)
		if !ok {
			continue
		}
		m, p := provider.ProjectWorkDefaults(ctx, node.moduleHostFor(module.Module), input)
		if model == nil && m != nil && m.Provider != (protocol.ProviderID{}) && strings.TrimSpace(m.Model) != "" {
			copied := *m
			model = &copied
		}
		if perm == nil && p != nil {
			switch *p {
			case protocol.PermissionAsk, protocol.PermissionSmart, protocol.PermissionProject, protocol.PermissionFull:
				copied := *p
				perm = &copied
			}
		}
		if model != nil && perm != nil {
			break
		}
	}
	return model, perm
}

func (node *Node) pluginContext(ctx context.Context) context.Context {
	ctx = plugins.WithRuntime(ctx, node.pluginRuntime())
	ctx = store.WithDirectoryDiscussions(ctx, node.directoryDiscussions)
	ctx = store.WithConversationHistory(ctx, node.modules.ReadOnlyConversation)
	ctx = store.WithNativeDispatch(ctx, node.nativeDispatchNamespaces())
	return store.WithNativeWakeNamespaces(ctx, node.nativeWakeNamespaces())
}
