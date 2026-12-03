package providerstatusdesktop

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Register installs the native provider-status desktop module into assembly.
func Register(assembly *shell.Assembly) {
	assembly.Locales = append(assembly.Locales, Locales)
	assembly.PluginControlReplacements = append(assembly.PluginControlReplacements,
		shell.PluginControlReplacement{
			Package: packageName,
			Slot:    protocol.PluginUiSlotFooter,
			ID:      footerControlID,
		},
		shell.PluginControlReplacement{
			Package: packageName,
			Slot:    protocol.PluginUiSlotProvider,
			ID:      providerControlID,
		},
	)
	assembly.MetricContributions = append(assembly.MetricContributions, shell.MetricContribution{
		Bind: bindProviderStatus,
	})
}

func parseNodeID(value string, fallback protocol.NodeID) (protocol.NodeID, bool) {
	if value == "" {
		if fallback != (protocol.NodeID{}) {
			return fallback, true
		}
		return protocol.NodeID{}, false
	}
	var id protocol.NodeID
	raw, err := hex.DecodeString(value)
	if err != nil || len(raw) != len(id) {
		return protocol.NodeID{}, false
	}
	copy(id[:], raw)
	return id, true
}

func bindProviderStatus(window shell.WindowContext) shell.MetricBinding {
	services, ok := viewapi.WindowServices(window.Context)
	if !ok || services.ProviderAccount == nil {
		return shell.MetricBinding{}
	}

	fetch := func(ctx context.Context, node protocol.NodeID, provider protocol.ProviderID, expectedRev uint64) (protocol.ProviderAccountUsage, error) {
		if services.PrepareOn == nil || services.ExecuteOn == nil {
			return protocol.ProviderAccountUsage{}, errors.New("provider account usage service is unavailable")
		}
		req, err := services.PrepareOn(node, protocol.Command{
			Kind: "read_provider_account_usage",
			Data: &protocol.CommandReadProviderAccountUsagePayload{
				Provider:         provider,
				ExpectedRevision: expectedRev,
			},
		})
		if err != nil {
			return protocol.ProviderAccountUsage{}, err
		}
		out, err := services.ExecuteOn(ctx, node, req)
		if err != nil {
			return protocol.ProviderAccountUsage{}, err
		}
		if out.Kind != "provider_account_usage" {
			return protocol.ProviderAccountUsage{}, errors.New("unexpected provider account usage output")
		}
		switch payload := out.Data.(type) {
		case protocol.ProviderAccountUsage:
			return payload, nil
		case *protocol.ProviderAccountUsage:
			if payload != nil {
				return *payload, nil
			}
		}
		return protocol.ProviderAccountUsage{}, errors.New("invalid provider account usage payload")
	}

	tracker := newAccountUsageTracker(window.Context, trackerDeps{
		fetch: fetch,
		wake:  services.Wake,
	})

	// window.Visible reads UI-thread App fields, so cache it in an atomic.Bool
	// updated only on UI-thread callbacks (Bind, Sync, Lead, Provider) and read
	// safely from background OnChange notifications.
	var visible atomic.Bool
	refreshVisible := func() bool {
		v := window.Visible == nil || window.Visible()
		visible.Store(v)
		return v
	}
	refreshVisible()

	reconcile := func() {
		if !visible.Load() {
			tracker.PauseAll()
			return
		}
		tracker.Reconcile(func(k usageScopeKey) bool {
			account, ok := services.ProviderAccount(k.node, k.provider)
			if !ok || !supportsProviderAccount(account) || account.ProviderRevision != k.providerRev {
				return false
			}
			if isAgyPluginMeta(account.PluginPackage, account.PluginProvider) {
				return true
			}
			return account.Credential == k.credID && (!account.CredentialKnown || account.CredentialRevision == k.credRev)
		})
	}

	unsub := func() {}
	if services.OnChange != nil {
		unsub = services.OnChange(reconcile)
	}

	return shell.MetricBinding{
		Lead: func(c *ui.Context, scope shell.ComposerMetricScope) []conversation.Metric {
			if scope.Demo || !scope.Connected {
				return nil
			}
			if !refreshVisible() {
				return nil
			}
			nodeID, ok := parseNodeID(scope.Node, services.Node)
			if !ok {
				return nil
			}
			targets := scope.TeamProviders
			if len(targets) == 0 && scope.Provider != "" {
				targets = []shell.ComposerProviderTarget{{
					Provider:       scope.Provider,
					ProviderName:   scope.ProviderName,
					ProviderRev:    scope.ProviderRev,
					Model:          scope.Model,
					Auth:           scope.Auth,
					Credential:     scope.Credential,
					CredRev:        scope.CredRev,
					PluginPackage:  scope.PluginPackage,
					PluginProvider: scope.PluginProvider,
					Primary:        true,
				}}
			}
			var metrics []conversation.Metric
			seen := map[protocol.ProviderID]bool{}
			for i, target := range targets {
				provID, err := protocol.ParseProviderID(target.Provider)
				if err != nil || seen[provID] {
					continue
				}
				seen[provID] = true
				account, ok := services.ProviderAccount(nodeID, provID)
				if !ok || !supportsProviderAccount(account) || account.ProviderRevision != target.ProviderRev {
					continue
				}
				var credID protocol.CredentialID
				var credRev uint64
				if !isAgyPluginMeta(account.PluginPackage, account.PluginProvider) {
					if target.Credential == nil || account.Credential != target.Credential.ID {
						continue
					}
					credID = target.Credential.ID
					credRev = target.CredRev
					if account.CredentialKnown {
						credRev = account.CredentialRevision
					}
				}
				snapshot := tracker.Observe(usageScopeKey{
					node:        nodeID,
					provider:    provID,
					providerRev: target.ProviderRev,
					credID:      credID,
					credRev:     credRev,
				}, scope.Connected)
				metric, shown := buildFooterMetric(snapshot, func(key string) string { return i18n.T(c, key) }, time.Local)
				if !shown {
					continue
				}
				metric.ID = packageName + ":" + footerControlID + ":" + provID.String()
				metric.Order = metricOrder + i
				if acct := strings.TrimSpace(account.AccountLabel); acct != "" {
					metric.Label = acct
				} else if name := strings.TrimSpace(target.ProviderName); name != "" {
					metric.Label = name
				}
				if brandIcon := resolveQuotaBrandIcon(account.Brand, target.PluginProvider, target.ProviderName); brandIcon != nil {
					metric.Icon = brandIcon
				}
				if len(target.Roles) > 0 {
					metric.Subtitle = strings.Join(target.Roles, " · ")
				}
				metric.Model = target.Model
				metric.Primary = target.Primary
				metrics = append(metrics, metric)
			}
			return metrics
		},
		Provider: func(c *ui.Context, nodeStr, channelStr string) *settings.ChannelUsage {
			if !refreshVisible() {
				return nil
			}
			nodeID, ok := parseNodeID(nodeStr, services.Node)
			if !ok {
				return nil
			}
			provID, err := protocol.ParseProviderID(channelStr)
			if err != nil {
				return nil
			}
			account, ok := services.ProviderAccount(nodeID, provID)
			if !ok || !supportsProviderAccount(account) {
				return nil
			}
			isAgy := isAgyPluginMeta(account.PluginPackage, account.PluginProvider)
			if !isAgy && !account.CredentialKnown {
				return nil
			}
			var credID protocol.CredentialID
			var credRev uint64
			if !isAgy {
				credID = account.Credential
				credRev = account.CredentialRevision
			}
			usage := tracker.Observe(usageScopeKey{
				node:        nodeID,
				provider:    provID,
				providerRev: account.ProviderRevision,
				credID:      credID,
				credRev:     credRev,
			}, true)
			return buildChannelUsage(usage, func(key string) string { return i18n.T(c, key) }, time.Local)
		},
		Sync: func() {
			if !refreshVisible() {
				tracker.PauseAll()
				return
			}
			tracker.PauseHidden()
			reconcile()
		},
		Close: func() {
			visible.Store(false)
			unsub()
			tracker.Close()
		},
	}
}

func resolveQuotaBrandIcon(candidates ...string) *ui.SVG {
	for _, raw := range candidates {
		s := strings.ToLower(strings.TrimSpace(raw))
		if s == "" {
			continue
		}
		if mark := icons.Brand(s); mark != nil {
			return mark
		}
		switch {
		case strings.Contains(s, "antigravity"), strings.Contains(s, "gemini"):
			if mark := icons.Brand("gemini"); mark != nil {
				return mark
			}
		case strings.Contains(s, "chatgpt"), strings.Contains(s, "openai"), strings.Contains(s, "codex"):
			if mark := icons.Brand("openai"); mark != nil {
				return mark
			}
		case strings.Contains(s, "claude"), strings.Contains(s, "anthropic"):
			if mark := icons.Brand("anthropic"); mark != nil {
				return mark
			}
		case strings.Contains(s, "copilot"):
			if mark := icons.Brand("githubcopilot"); mark != nil {
				return mark
			}
		}
	}
	return nil
}
