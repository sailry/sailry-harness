//go:build mygo1

package providerstatusdesktop

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestRegisterAndBindWindowMetrics(t *testing.T) {
	var assembly shell.Assembly
	Register(&assembly)

	if len(assembly.Locales) != 1 || len(assembly.MetricContributions) != 1 || len(assembly.PluginControlReplacements) != 2 {
		t.Fatalf("unexpected Register assembly: locales=%d metrics=%d replacements=%d",
			len(assembly.Locales), len(assembly.MetricContributions), len(assembly.PluginControlReplacements))
	}

	var node protocol.NodeID
	node[0] = 0x42
	provID := protocol.ProviderID(uuid.New())
	credID := protocol.CredentialID(uuid.New())
	woke := make(chan struct{}, 8)
	visible := true

	services := viewapi.Services{
		Node: node,
		Wake: func() { woke <- struct{}{} },
		ProviderAccount: func(id protocol.NodeID, provider protocol.ProviderID) (viewapi.ProviderAccount, bool) {
			return viewapi.ProviderAccount{
				Authentication: protocol.AuthenticationClaudeOAuth, ProviderRevision: 3,
				Credential: credID, CredentialKnown: true, CredentialRevision: 5,
			}, id == node && provider == provID
		},
		PrepareOn: func(_ protocol.NodeID, cmd protocol.Command) (protocol.Request, error) {
			return protocol.Request{Command: cmd}, nil
		},
		ExecuteOn: func(_ context.Context, _ protocol.NodeID, req protocol.Request) (protocol.Output, error) {
			payload, ok := req.Command.Data.(*protocol.CommandReadProviderAccountUsagePayload)
			if !ok || req.Command.Kind != "read_provider_account_usage" || payload.Provider != provID || payload.ExpectedRevision != 3 {
				return protocol.Output{}, errors.New("unexpected command payload")
			}
			return protocol.Output{
				Kind: "provider_account_usage",
				Data: protocol.ProviderAccountUsage{
					Windows: []protocol.ProviderAccountUsageWindow{
						{Key: "five_hour", Used: f64(20)},
						{Key: "seven_day", Used: f64(50)},
					},
				},
			}, nil
		},
	}

	ctx := viewapi.WithServices(t.Context(), services)
	binding := assembly.MetricContributions[0].Bind(shell.WindowContext{
		Context: ctx,
		Visible: func() bool { return visible },
	})
	defer binding.Close()

	cat := i18n.New(Locales)
	var leadResult []conversation.Metric
	var providerResult *settings.ChannelUsage
	updates := ui.NewSignal(struct{}{})
	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ui.Effect(func() {
			updates.Get()
			leadResult = binding.Lead(c, shell.ComposerMetricScope{
				Node:        node.String(),
				Provider:    provID.String(),
				ProviderRev: 3,
				Auth:        protocol.AuthenticationClaudeOAuth,
				Credential:  &protocol.CredentialRef{ID: credID},
				CredRev:     5,
				Connected:   true,
			})
			providerResult = binding.Provider(c, node.String(), provID.String())
		})
	}, 400, 200, 1, "en", ui.TesterOptions{})
	t.Cleanup(tester.Close)
	tester.Frame()
	<-woke
	updates.Notify()
	tester.Frame()

	if len(leadResult) != 1 || leadResult[0].Value != "50%" {
		t.Fatalf("unexpected bound lead metric: %+v", leadResult)
	}
	if providerResult == nil || len(providerResult.Lines) != 2 || providerResult.Lines[0].Value != "80%" || providerResult.Lines[1].Value != "50%" {
		t.Fatalf("unexpected bound provider usage: %+v", providerResult)
	}

	// Demo scope or hidden window suppresses output cleanly.
	visible = false
	binding.Sync()
	updates.Notify()
	tester.Frame()
	if len(leadResult) != 0 || providerResult != nil {
		t.Fatalf("expected hidden window to suppress metrics: lead=%+v provider=%+v", leadResult, providerResult)
	}
}

func TestLeadAndReconcileBeforeCredentialsLoaded(t *testing.T) {
	var assembly shell.Assembly
	Register(&assembly)

	var node protocol.NodeID
	node[0] = 0x55
	provID := protocol.ProviderID(uuid.New())
	credID := protocol.CredentialID(uuid.New())
	woke := make(chan struct{}, 8)

	var fetchCount atomic.Int32
	var revoked atomic.Bool

	services := viewapi.Services{
		Node: node,
		Wake: func() { woke <- struct{}{} },
		ProviderAccount: func(id protocol.NodeID, provider protocol.ProviderID) (viewapi.ProviderAccount, bool) {
			return viewapi.ProviderAccount{
				Authentication: protocol.AuthenticationChatGptOAuth, ProviderRevision: 2, Credential: credID,
			}, id == node && provider == provID && !revoked.Load()
		},
		PrepareOn: func(_ protocol.NodeID, cmd protocol.Command) (protocol.Request, error) {
			return protocol.Request{Command: cmd}, nil
		},
		ExecuteOn: func(_ context.Context, _ protocol.NodeID, _ protocol.Request) (protocol.Output, error) {
			fetchCount.Add(1)
			return protocol.Output{
				Kind: "provider_account_usage",
				Data: protocol.ProviderAccountUsage{
					Windows: []protocol.ProviderAccountUsageWindow{{Key: "five_hour", Used: f64(30)}},
				},
			}, nil
		},
	}

	ctx := viewapi.WithServices(t.Context(), services)
	binding := assembly.MetricContributions[0].Bind(shell.WindowContext{
		Context: ctx,
		Visible: func() bool { return true },
	})
	defer binding.Close()

	cat := i18n.New(Locales)
	scope := shell.ComposerMetricScope{
		Node:        node.String(),
		Provider:    provID.String(),
		ProviderRev: 2,
		Auth:        protocol.AuthenticationChatGptOAuth,
		Credential:  &protocol.CredentialRef{ID: credID},
		CredRev:     4,
		Connected:   true,
	}

	var leadResult []conversation.Metric
	updates := ui.NewSignal(struct{}{})
	tester := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ui.Effect(func() {
			updates.Get()
			leadResult = binding.Lead(c, scope)
		})
	}, 400, 200, 1, "en", ui.TesterOptions{})
	t.Cleanup(tester.Close)

	// Before credential metadata loads, Lead still fetches and displays usage.
	binding.Sync()
	updates.Notify()
	tester.Frame()
	<-woke
	binding.Sync()
	updates.Notify()
	tester.Frame()
	if len(leadResult) != 1 || leadResult[0].Value != "70%" {
		t.Fatalf("expected footer metric before credentials load, got %+v", leadResult)
	}
	if fetchCount.Load() != 1 {
		t.Fatalf("reconcile should keep cached footer entry while credentials are nil, fetches=%d", fetchCount.Load())
	}

	// Once credentials load and report the credential revoked, reconcile evicts it and Lead hides it.
	revoked.Store(true)
	binding.Sync()
	updates.Notify()
	tester.Frame()
	if len(leadResult) != 0 {
		t.Fatalf("revoked credential should hide footer metric, got %+v", leadResult)
	}
}
