package node

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	loginModelDiscoveryTimeout    = 35 * time.Second
	loginModelDiscoveryRetryDelay = 1500 * time.Millisecond
)

// discoverProviderLoginModels runs on the execution Node so every controller sees
// the same saved models, even if the controller that signed in disconnects.
func (node *Node) discoverProviderLoginModels(ctx context.Context, caller protocol.NodeID, provider protocol.ConversationProvider) error {
	discCtx, cancel := context.WithTimeout(ctx, loginModelDiscoveryTimeout)
	defer cancel()

	// Align with manual discover_models commands by ensuring the credential is
	// renewed/exchanged before querying the upstream model endpoint.
	if err := node.renewProvider(discCtx, provider.ID); err != nil {
		return err
	}

	var prepared *providers.Prepared
	var err error
	expectedRevision := provider.Revision
	retriedTransient := false
	retriedRevision := false
	for {
		request := protocol.NewRequest(node.ID(), protocol.Command{Kind: "discover_models", Data: protocol.ConversationDiscoverySource{Kind: "saved", Data: protocol.ConversationDiscoverySourceSavedPayload{
			Provider: provider.ID, ExpectedRevision: expectedRevision,
		}}})
		prepared, err = node.prepareProvider(discCtx, caller, request)
		if err == nil {
			break
		}
		if !retriedRevision && isRevisionConflict(err) {
			retriedRevision = true
			var latest protocol.ConversationProvider
			readErr := node.profile.Store.Node.Read(discCtx, func(db *sql.Conn) error {
				var rerr error
				latest, rerr = store.CaptureProviderAuthorization(discCtx, db, provider.ID)
				return rerr
			})
			if readErr == nil && sameDiscoveryIdentity(provider, latest) && latest.Revision != expectedRevision {
				expectedRevision = latest.Revision
				continue
			}
		}
		if !retriedTransient && isTransientModelDiscoveryErr(err) {
			retriedTransient = true
			select {
			case <-discCtx.Done():
				return discCtx.Err()
			case <-time.After(loginModelDiscoveryRetryDelay):
			}
			continue
		}
		return err
	}
	if prepared == nil || prepared.Output == nil || prepared.Provider == nil {
		return &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "account model discovery result is missing"}
	}
	catalog, ok := dispatchPayload[protocol.ConversationDiscoveryCatalog](prepared.Output.Data)
	if !ok || prepared.Output.Kind != "discovered_models" {
		return &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "account model discovery result is invalid"}
	}

	save := func(target protocol.ConversationProvider) ([]protocol.Event, error) {
		var changes []protocol.Event
		writeErr := node.profile.Store.Node.Write(discCtx, func(db *sql.Conn) error {
			var err error
			changes, err = store.CompleteProviderModelDiscovery(discCtx, db, node.ID(), target, catalog)
			if err == nil {
				_, err = store.RecordEvents(discCtx, db, node.ID(), changes)
			}
			return err
		})
		return changes, writeErr
	}

	changes, err := save(*prepared.Provider)
	if isRevisionConflict(err) {
		// If the user renamed or toggled the channel while discovery was in
		// flight (without changing auth/credential/endpoint), merge safely
		// onto the latest revision instead of discarding discovered models.
		var latest protocol.ConversationProvider
		readErr := node.profile.Store.Node.Read(discCtx, func(db *sql.Conn) error {
			var err error
			latest, err = store.CaptureProviderAuthorization(discCtx, db, provider.ID)
			return err
		})
		if readErr == nil && sameDiscoveryIdentity(*prepared.Provider, latest) {
			changes, err = save(latest)
		}
	}
	if err == nil {
		node.pluginCommitted(changes, discCtx, false)
	}
	return err
}

func isTransientModelDiscoveryErr(err error) bool {
	var fault *protocol.Fault
	if errors.As(err, &fault) && fault != nil {
		return fault.Code == protocol.ErrorCodeUnavailable
	}
	return false
}

func isRevisionConflict(err error) bool {
	var fault *protocol.Fault
	return errors.As(err, &fault) && fault != nil && fault.Code == protocol.ErrorCodeRevisionConflict
}

func sameDiscoveryIdentity(a, b protocol.ConversationProvider) bool {
	if a.ID != b.ID || a.Authentication != b.Authentication || a.Endpoint != b.Endpoint || a.Api != b.Api {
		return false
	}
	if (a.Credential == nil) != (b.Credential == nil) {
		return false
	}
	return a.Credential == nil || *a.Credential == *b.Credential
}
