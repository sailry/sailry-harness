package store

import (
	"context"
	"database/sql"
	"reflect"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type ProviderResourceCapture struct {
	Provider   protocol.ConversationProvider
	Endpoint   protocol.PluginModelAuthEndpoint
	Secret     protocol.Secret
	Credential protocol.Credential
}

func CaptureProviderResource(ctx context.Context, db *sql.Conn, node protocol.NodeID, caller protocol.PluginReference, id protocol.ProviderID, revision uint64, name string, mutation bool) (ProviderResourceCapture, error) {
	var capture ProviderResourceCapture
	if err := checkProviderWrite(ctx, db, id); err != nil {
		return capture, err
	}
	saved, err := currentProvider(ctx, db, id, &revision)
	if err != nil {
		return capture, err
	}
	provider, err := CaptureProvider(ctx, db, *saved.Provider)
	if err != nil {
		return capture, err
	}
	if !provider.Enabled || provider.Credential == nil {
		return capture, fault(protocol.ErrorCodeNotConfigured, "provider authorization is unavailable")
	}
	info, err := ReadPlugin(ctx, db, caller.Name)
	if err != nil {
		return capture, err
	}
	if info == nil || !info.Summary.Enabled || plugins.PackageReference(*info) != caller || info.Extension == nil {
		return capture, fault(protocol.ErrorCodePermissionDenied, "provider resource does not match the calling plugin")
	}
	var endpoint protocol.PluginModelAuthEndpoint
	found := false
	if provider.Authentication == protocol.AuthenticationPlugin {
		if provider.Binding == nil || *provider.Binding == nil || (**provider.Binding).Package == nil || *(**provider.Binding).Package != caller {
			return capture, fault(protocol.ErrorCodePermissionDenied, "provider resource does not match its captured package")
		}
		_, declaration, err := providerAuthDeclaration(ctx, db, provider)
		if err != nil {
			return capture, err
		}
		requests := declaration.Requests
		if mutation {
			requests = declaration.Mutations
		}
		endpoint, found = requests[name]
	} else {
		if mutation || provider.Authentication == protocol.AuthenticationApiKey {
			return capture, fault(protocol.ErrorCodePermissionDenied, "native provider resources permit declared account reads only")
		}
		for _, resource := range info.Extension.ModelResources {
			if resource.Authentication == provider.Authentication {
				endpoint, found = resource.Requests[name]
			}
		}
		if found && !providers.AccountResourceEndpoint(provider.Authentication, endpoint.Url) {
			return capture, fault(protocol.ErrorCodePermissionDenied, "provider resource origin is not authorized")
		}
	}
	if !found {
		return capture, fault(protocol.ErrorCodeNotConfigured, "provider resource is not declared")
	}
	secret, err := resolveProviderKey(ctx, db, node, *provider.Credential, provider.ID)
	if err != nil {
		return capture, err
	}
	capture = ProviderResourceCapture{Provider: provider, Endpoint: endpoint, Secret: *secret,
		Credential: providerCredentialMetadata(provider.ID, provider.Credential.ID, saved.Authorizations[provider.Credential.ID])}
	return capture, nil
}

// CapturePluginProviderForUsage reads an enabled plugin-backed provider at the
// expected revision for native CLI/account usage inspection (such as agy,
// whose manifest declares auth.kind="none" so Authentication defaults to api_key).
func CapturePluginProviderForUsage(ctx context.Context, db *sql.Conn, id protocol.ProviderID, revision uint64) (ProviderResourceCapture, bool, error) {
	var capture ProviderResourceCapture
	if err := checkProviderWrite(ctx, db, id); err != nil {
		return capture, false, err
	}
	saved, err := currentProvider(ctx, db, id, &revision)
	if err != nil {
		return capture, false, err
	}
	provider, err := CaptureProvider(ctx, db, *saved.Provider)
	if err != nil {
		return capture, false, err
	}
	if !provider.Enabled || provider.Binding == nil || *provider.Binding == nil {
		return capture, false, nil
	}
	capture.Provider = provider
	if provider.Credential != nil {
		capture.Credential = providerCredentialMetadata(provider.ID, provider.Credential.ID, saved.Authorizations[provider.Credential.ID])
	}
	return capture, true, nil
}

// CaptureNativeProviderResource resolves one fixed account-read endpoint on an
// OAuth provider for a compile-time native module without requiring a plugin
// package capture.
func CaptureNativeProviderResource(ctx context.Context, db *sql.Conn, node protocol.NodeID, id protocol.ProviderID, revision uint64, resolve func(protocol.Authentication) (protocol.PluginModelAuthEndpoint, bool)) (ProviderResourceCapture, error) {
	var capture ProviderResourceCapture
	if err := checkProviderWrite(ctx, db, id); err != nil {
		return capture, err
	}
	saved, err := currentProvider(ctx, db, id, &revision)
	if err != nil {
		return capture, err
	}
	provider, err := CaptureProvider(ctx, db, *saved.Provider)
	if err != nil {
		return capture, err
	}
	if !provider.Enabled || provider.Credential == nil {
		return capture, fault(protocol.ErrorCodeNotConfigured, "provider authorization is unavailable")
	}
	if provider.Authentication == protocol.AuthenticationPlugin || provider.Authentication == protocol.AuthenticationApiKey {
		return capture, fault(protocol.ErrorCodePermissionDenied, "native provider resources permit declared account reads only")
	}
	endpoint, found := resolve(provider.Authentication)
	if !found {
		return capture, fault(protocol.ErrorCodeNotConfigured, "provider resource is not declared")
	}
	if !providers.AccountResourceEndpoint(provider.Authentication, endpoint.Url) {
		return capture, fault(protocol.ErrorCodePermissionDenied, "provider resource origin is not authorized")
	}
	secret, err := resolveProviderKey(ctx, db, node, *provider.Credential, provider.ID)
	if err != nil {
		return capture, err
	}
	capture = ProviderResourceCapture{Provider: provider, Endpoint: endpoint, Secret: *secret,
		Credential: providerCredentialMetadata(provider.ID, provider.Credential.ID, saved.Authorizations[provider.Credential.ID])}
	return capture, nil
}

func CheckProviderResource(ctx context.Context, db *sql.Conn, capture ProviderResourceCapture) error {
	if err := checkProviderWrite(ctx, db, capture.Provider.ID); err != nil {
		return err
	}
	saved, err := currentProvider(ctx, db, capture.Provider.ID, &capture.Provider.Revision)
	if err != nil {
		return err
	}
	provider, err := CaptureProvider(ctx, db, *saved.Provider)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(provider, capture.Provider) {
		return fault(protocol.ErrorCodeRevisionConflict, "provider resource configuration changed")
	}
	if capture.Provider.Credential != nil {
		current := providerCredentialMetadata(provider.ID, capture.Credential.ID, saved.Authorizations[capture.Credential.ID])
		if current.Revision != capture.Credential.Revision || current.Revoked {
			return fault(protocol.ErrorCodeRevisionConflict, "provider resource authorization changed")
		}
	}
	return nil
}
