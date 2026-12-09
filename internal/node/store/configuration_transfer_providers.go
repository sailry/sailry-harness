package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/providers"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// ConfigurationProvider is a provider with its API key. Credential, owner,
// origin and revision are bound to the exporting Node and are left out; the
// ID is kept so that roles, teams, media and sessions still refer to it.
type ConfigurationProvider struct {
	Account  *protocol.RuntimeCredential   `json:"account,omitempty"`
	Provider protocol.ConversationProvider `json:"provider"`
	Key      *protocol.Secret              `json:"key,omitempty"`
}

func exportProviders(ctx context.Context, db *sql.Conn, node protocol.NodeID, document *ConfigurationDocument) error {
	saved, err := providerConfigurations(ctx, db)
	if err != nil {
		return err
	}
	for _, item := range saved {
		if !item.Listed || item.Provider == nil || strings.TrimSpace(item.Provider.ManagedSource) != "" {
			continue
		}
		entry := ConfigurationProvider{Provider: *item.Provider}
		if entry.Provider.Authentication == protocol.AuthenticationApiKey && entry.Provider.Credential != nil && entry.Provider.Credential.Node == node {
			// An expired or missing key is exported as no key.
			key, err := providerConfigurationKey(&item, *entry.Provider.Credential)
			var failure *protocol.Fault
			if err != nil && !errors.As(err, &failure) {
				return err
			}
			entry.Key = key
		}
		if ref := entry.Provider.Credential; document.Mirror && ref != nil && ref.Node == node && entry.Provider.Authentication != protocol.AuthenticationApiKey {
			captured, err := CaptureProvider(ctx, db, entry.Provider)
			var key *protocol.Secret
			if err == nil {
				key, err = ReadProviderAuthorization(ctx, db, node, captured, *ref)
			}
			var unavailable *protocol.Fault
			if err != nil && !errors.As(err, &unavailable) {
				return err
			}
			if err == nil {
				grant, err := providers.DecodeAccount(key, captured.Authentication)
				if err != nil {
					return err
				}
				account, err := providers.RuntimeAccount(captured, grant)
				if err != nil {
					return err
				}
				account.ID, account.Revision = ref.ID.String(), item.Authorizations[ref.ID].Revision
				entry.Account = &account
			}
		}
		entry.Provider.Credential, entry.Provider.Owner, entry.Provider.Source, entry.Provider.Shared, entry.Provider.Revision = nil, nil, nil, false, 0
		document.Providers = append(document.Providers, entry)
	}
	slices.SortFunc(document.Providers, func(a, b ConfigurationProvider) int {
		return strings.Compare(a.Provider.ID.String(), b.Provider.ID.String())
	})
	return nil
}

func importProviders(importer *configurationImporter, document ConfigurationDocument) error {
	for _, entry := range document.Providers {
		if err := importer.entry("providers", entry.Provider.Name, func() (protocol.ConfigurationImportAction, *string, []protocol.Event, error) {
			return importer.provider(entry)
		}); err != nil {
			return err
		}
	}
	return nil
}

// provider saves one provider through save_provider, which mints a local
// credential for an imported key. A credential this Node already holds for
// the provider stays selected when it is still valid and the document brings
// no different key. A paired mirror installs only the selected execution grant.
func (importer *configurationImporter) provider(entry ConfigurationProvider) (protocol.ConfigurationImportAction, *string, []protocol.Event, error) {
	ctx, db := importer.ctx, importer.db
	provider := entry.Provider
	if err := checkProviderWrite(ctx, db, provider.ID); err != nil {
		if isFault(err, protocol.ErrorCodeNotFound) {
			err = fault(protocol.ErrorCodeConflict, "another user on this Node has a provider with this ID")
		}
		return "", nil, nil, err
	}
	saved, err := readProviderConfiguration(ctx, db, provider.ID)
	if err != nil {
		return "", nil, nil, err
	}
	existing := saved != nil && saved.Listed && saved.Provider != nil
	expected := uint64(0)
	provider.Credential, provider.Owner, provider.Source, provider.Shared, provider.Revision = nil, nil, nil, false, 0
	var held *protocol.Secret
	if existing {
		expected = saved.Provider.Revision
		if current := saved.Provider.Credential; current != nil && saved.Provider.Authentication == provider.Authentication && (!importer.mirror || entry.Key != nil) {
			if key, err := providerConfigurationKey(saved, *current); err == nil {
				provider.Credential, held = current, key
			}
		}
	}
	var secret *protocol.Secret
	var reason *string
	if provider.Authentication != protocol.AuthenticationApiKey {
		if provider.Credential == nil {
			reason = reasonText("sign in on this computer to use this provider")
		}
	} else if entry.Key != nil && (held == nil || held.Expose() != entry.Key.Expose()) {
		secret = entry.Key
	} else if entry.Key == nil && provider.Credential == nil {
		reason = reasonText("the export has no API key for this provider; add one in its settings")
	}
	mode := bindSavedPreset
	if importer.mirror {
		mode = bindMirroredPreset
	}
	_, events, err := executeProviderCommand(ctx, db, importer.node, protocol.Request{Command: protocol.Command{Kind: "save_provider", Data: &protocol.CommandSaveProviderPayload{
		Provider: provider, ExpectedRevision: expected, Secret: secret,
	}}}, nil, mode)
	if err != nil || !importer.mirror || provider.Authentication == protocol.AuthenticationApiKey {
		return changedAction(existing), reason, events, err
	}
	current, err := currentProvider(ctx, db, provider.ID, nil)
	if err != nil {
		return "", nil, nil, err
	}
	current.Authorizations = map[protocol.CredentialID]providerAuthorization{}
	if account := entry.Account; account != nil {
		id, err := protocol.ParseCredentialID(account.ID)
		if err != nil || account.Provider == nil || *account.Provider != provider.ID || account.Authentication != provider.Authentication || account.Access.Expose() == "" {
			return "", nil, nil, invalid("invalid mirrored provider account")
		}
		key, err := providers.RuntimeAccountSecret(*account)
		if err != nil {
			return "", nil, nil, err
		}
		if _, _, err = providers.AccountHeaders(*current.Provider, key); err != nil {
			// A token can expire between export and import. The next desktop renewal replaces it.
			if account.ExpiresAtMs == nil || *account.ExpiresAtMs > uint64(time.Now().UnixMilli()) {
				return "", nil, nil, err
			}
		}
		current.Authorizations[id] = providerAuthorization{Authentication: provider.Authentication, Revision: account.Revision, Key: key, ExpiresAtMs: account.ExpiresAtMs}
		current.Provider.Credential = &protocol.CredentialRef{Node: importer.node, ID: id}
		events = append(events, protocol.Event{Kind: "credential_changed", Data: protocol.EventCredentialChangedPayload{Credential: *current.Provider.Credential, Revision: account.Revision}})
	}
	for i := range events {
		if events[i].Kind == "provider_changed" {
			events[i].Data = *current.Provider
		}
	}
	err = saveProviderConfiguration(ctx, db, *current)
	return changedAction(existing), nil, events, err
}
