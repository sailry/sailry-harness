package node

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Serialize logout with both scheduled and on-demand rotation. A refresh
// already in flight commits its new token before we read it. New callers
// wait until the transaction removing that account has completed.
func (node *Node) lockProviderSignOut(ctx context.Context, id protocol.CredentialID) (func(), error) {
	for {
		node.auth.mu.Lock()
		current := node.auth.renewals[id]
		if current == nil {
			current = &authRenewal{done: make(chan struct{})}
			node.auth.renewals[id] = current
			node.auth.mu.Unlock()
			return func() {
				node.auth.mu.Lock()
				delete(node.auth.renewals, id)
				close(current.done)
				node.auth.mu.Unlock()
			}, nil
		}
		node.auth.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-current.done:
		}
	}
}

func (node *Node) prepareProviderSignOut(ctx context.Context, job commandJob, input protocol.CommandPutProviderPayload) (func(), error) {
	captured, _ := ctx.Value(capturedDispatchKey{}).(bool)
	if job.request.Plugin != nil || job.caller != node.ID() || captured || !job.user.Local {
		return nil, permissionDenied()
	}
	release, err := node.lockProviderSignOut(ctx, *input.DisconnectCredential)
	if err != nil {
		return nil, err
	}
	var target *store.ProviderRevocation
	err = node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var err error
		target, err = store.CaptureProviderRevocation(ctx, db, node.ID(), input)
		return err
	})
	if err != nil || target == nil {
		return release, err
	}
	return release, node.revokeProviderToken(ctx, *target)
}

func (node *Node) revokeProviderToken(ctx context.Context, target store.ProviderRevocation) error {
	operation, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client := *node.providerClient(node.auth.client, target.Package, protocol.TurnID{})
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	form := url.Values{"client_id": {target.ClientID}, "token": {target.Token.Expose()}}
	req, err := http.NewRequestWithContext(operation, http.MethodPost, target.Endpoint, strings.NewReader(form.Encode()))
	if err != nil || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil {
		return permissionDenied()
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.Do(req)
	if err == nil {
		response.Body.Close()
		if response.StatusCode == http.StatusOK {
			return nil
		}
	}
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "provider revocation was not confirmed"}
}
