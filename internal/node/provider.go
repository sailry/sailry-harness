package node

import (
	"context"
	"database/sql"
	"errors"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (node *Node) prepareProvider(ctx context.Context, caller protocol.NodeID, request protocol.Request) (*providers.Prepared, error) {
	if request.Plugin != nil {
		return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "plugin invocation authority is unavailable"}
	}
	var work *providers.Work
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		work, err = store.PrepareProviderCommand(ctx, db, node.ID(), request)
		return err
	})
	if err != nil || work == nil {
		return nil, err
	}
	if work.Provider != nil && model.PluginBound(*work.Provider) {
		binding := model.Binding{Provider: *work.Provider, Secret: work.Secret}
		var catalog protocol.ConversationDiscoveryCatalog
		if agent, bound, err := node.captureAgentModel(ctx, binding); err != nil {
			return nil, err
		} else if bound {
			// Discovery captures no model selection; the agent's session lists them.
			binding.Session = protocol.NewSessionID()
			if catalog, err = model.DiscoverACP(ctx, binding, agent); err != nil {
				return nil, providerDiscoveryFault(err)
			}
		} else {
			capture, err := node.capturePluginModel(ctx, binding)
			if err != nil {
				return nil, err
			}
			if catalog, err = model.DiscoverPlugin(ctx, binding, capture); err != nil {
				return nil, providerDiscoveryFault(err)
			}
		}
		output := protocol.Output{Kind: "discovered_models", Data: catalog}
		return &providers.Prepared{Provider: work.Provider, Output: &output}, nil
	}
	work.Directory = &node.providerDirectory
	work.Client = node.auth.client
	return providers.Run(ctx, *work)
}

func providerDiscoveryFault(err error) error {
	var failure *model.Failure
	if !errors.As(err, &failure) || failure == nil {
		return err
	}
	if failure.Kind == model.Cancelled {
		return &protocol.Fault{Code: protocol.ErrorCodeCancelled, Message: "model discovery cancelled"}
	}
	safe := *failure
	safe.Message = "provider model discovery failed"
	if safe.Kind == model.NotConfigured {
		safe.Message = "provider model discovery is not configured"
	}
	return model.Fault(&safe)
}

func (node *Node) readProvider(ctx context.Context, caller protocol.NodeID, request protocol.Request) link.Response {
	if request.Command.Kind == "preconnect_model" {
		hint, ok := dispatchPayload[protocol.ModelPreconnect](request.Command.Data)
		if request.Plugin != nil || !ok {
			return response(protocol.Output{}, permissionDenied())
		}
		var endpoint string
		err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			endpoint, err = store.ModelPreconnectEndpoint(ctx, db, hint)
			return err
		})
		if err == nil && endpoint != "" && ctx.Err() == nil {
			model.Preconnect(node.ctx, endpoint)
		}
		return response(protocol.Output{Kind: "model_preconnect_ack"}, nil)
	}
	prepared, err := node.prepareProvider(ctx, caller, request)
	if err != nil {
		return response(protocol.Output{}, err)
	}
	if prepared != nil {
		unlock := node.agent.LockPublication()
		defer unlock()
		var output protocol.Output
		var changes []protocol.Event
		err = node.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
			var err error
			output, changes, err = store.ExecuteProviderCommand(ctx, db, node.ID(), request, prepared)
			if err != nil {
				return err
			}
			_, err = store.RecordEvents(ctx, db, node.ID(), changes)
			return err
		})
		if err == nil {
			if request.Command.Kind == "refresh_model_catalog" {
				node.clearProviderResourceCache()
			}
			node.publish()
			node.conversationEvents(changes)
		}
		return response(output, err)
	}
	var output protocol.Output
	err = node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		output, err = store.ReadProviderCommand(ctx, db, node.ID(), request.Command)
		return err
	})
	return response(output, err)
}
