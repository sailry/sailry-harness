package node

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/netproxy"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	MarketSourceOfficial = "official"
	MarketSourceSkillhub = "skillhub"
	MarketSourceSkillsSh = "skills_sh"
)

func (node *Node) marketSourceRegistry() *moduleapi.MarketSourceRegistry {
	node.marketSourcesOnce.Do(func() {
		reg := moduleapi.NewMarketSourceRegistry()
		// Default built-in plugin source: Official only (broken community source removed).
		reg.Register(moduleapi.MarketSourceSpec{
			Descriptor: protocol.MarketSourceDescriptor{
				ID:    MarketSourceOfficial,
				Kind:  protocol.MarketKindPlugins,
				Label: "Official",
				LabelLocales: map[string]string{
					"zh-CN": "官方",
					"zh-TW": "官方",
				},
				DefaultLocales: []string{"*"},
				Priority:       10,
				BuiltIn:        true,
				Origin:         "official",
			},
			CatalogURL: plugins.OfficialCatalogURL,
		})
		if plugins.SkillsEnabled {
			// Default built-in skill sources: Chinese defaults to SkillHub, other locales default to skills.sh.
			reg.Register(moduleapi.MarketSourceSpec{
				Descriptor: protocol.MarketSourceDescriptor{
					ID:             MarketSourceSkillhub,
					Kind:           protocol.MarketKindSkills,
					Label:          "SkillHub",
					DefaultLocales: []string{"zh"},
					Priority:       10,
					BuiltIn:        true,
					Origin:         "official",
				},
			})
			reg.Register(moduleapi.MarketSourceSpec{
				Descriptor: protocol.MarketSourceDescriptor{
					ID:             MarketSourceSkillsSh,
					Kind:           protocol.MarketKindSkills,
					Label:          "skills.sh",
					DefaultLocales: []string{"*"},
					Priority:       20,
					BuiltIn:        true,
					Origin:         "official",
				},
			})
		}
		// Default built-in bots source: Official only.
		reg.Register(moduleapi.MarketSourceSpec{
			Descriptor: protocol.MarketSourceDescriptor{
				ID:    MarketSourceOfficial,
				Kind:  protocol.MarketKindBots,
				Label: "Official",
				LabelLocales: map[string]string{
					"zh-CN": "官方",
					"zh-TW": "官方",
				},
				DefaultLocales: []string{"*"},
				Priority:       10,
				BuiltIn:        true,
				Origin:         "official",
			},
			CatalogURL: OfficialBotsCatalogURL,
		})
		if node.modules.ConfigureMarketSources != nil {
			node.modules.ConfigureMarketSources(reg)
		}
		node.marketSources = reg
	})
	return node.marketSources
}

func (node *Node) pluginDeclaredMarketSources(ctx context.Context) []moduleapi.MarketSourceSpec {
	if node.profile == nil || node.profile.Store.Node == nil {
		return nil
	}
	var infos []protocol.PluginInfo
	err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		var readErr error
		infos, readErr = store.ReadPluginInfos(ctx, db)
		return readErr
	})
	if err != nil {
		return nil
	}
	var out []moduleapi.MarketSourceSpec
	for _, info := range infos {
		if !info.Summary.Enabled || info.Extension == nil || len(info.Extension.MarketSources) == 0 {
			continue
		}
		for _, decl := range info.Extension.MarketSources {
			if !plugins.SkillsEnabled && decl.Kind == protocol.MarketKindSkills {
				continue
			}
			id := strings.TrimSpace(decl.ID)
			catalogURL := strings.TrimSpace(decl.CatalogURL)
			u, err := url.Parse(catalogURL)
			if !decl.Kind.Valid() || id == "" || err != nil || u.Scheme != "https" || u.Hostname() == "" {
				continue
			}
			rawURL := strings.TrimSpace(decl.RawURL)
			if rawURL != "" {
				ru, rerr := url.Parse(rawURL)
				if rerr != nil || ru.Scheme != "https" || ru.Hostname() == "" {
					continue
				}
			}
			label := strings.TrimSpace(decl.Label)
			if label == "" {
				label = id
			}
			out = append(out, moduleapi.MarketSourceSpec{
				Descriptor: protocol.MarketSourceDescriptor{
					ID:             id,
					Kind:           decl.Kind,
					Label:          label,
					LabelLocales:   decl.LabelLocales,
					DefaultLocales: decl.DefaultLocales,
					Priority:       decl.Priority,
					BuiltIn:        false,
					Origin:         "plugin:" + info.Summary.Name,
				},
				CatalogURL: catalogURL,
				RawURL:     rawURL,
			})
		}
	}
	return out
}

func (node *Node) listMarketSources(ctx context.Context) protocol.MarketSources {
	reg := node.marketSourceRegistry()
	base := reg.All()
	seen := make(map[string]bool, len(base))
	for _, desc := range base {
		seen[string(desc.Kind)+":"+desc.ID] = true
	}
	for _, ps := range node.pluginDeclaredMarketSources(ctx) {
		key := string(ps.Descriptor.Kind) + ":" + ps.Descriptor.ID
		if !seen[key] {
			seen[key] = true
			base = append(base, ps.Descriptor)
		}
	}
	slices.SortStableFunc(base, func(a, b protocol.MarketSourceDescriptor) int {
		if c := cmp.Compare(a.Kind, b.Kind); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Priority, b.Priority); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return protocol.MarketSources{Sources: base}
}

func (node *Node) resolveMarketSource(ctx context.Context, kind protocol.MarketKind, id string) (moduleapi.MarketSourceSpec, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return moduleapi.MarketSourceSpec{}, false
	}
	if spec, ok := node.marketSourceRegistry().Get(kind, id); ok {
		return spec, true
	}
	for _, ps := range node.pluginDeclaredMarketSources(ctx) {
		if ps.Descriptor.Kind == kind && ps.Descriptor.ID == id {
			return ps, true
		}
	}
	return moduleapi.MarketSourceSpec{}, false
}

func (node *Node) searchPluginCatalog(ctx context.Context, input *protocol.CommandSearchPluginCatalogPayload) (protocol.PluginCatalogPage, error) {
	sourceID := strings.TrimSpace(input.SourceID)
	if sourceID != "" {
		spec, ok := node.resolveMarketSource(ctx, protocol.MarketKindPlugins, sourceID)
		if !ok {
			return protocol.PluginCatalogPage{}, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "plugin market source is not registered"}
		}
		if spec.SearchPlugins != nil {
			return spec.SearchPlugins(ctx, input.Query, input.Page, input.Force)
		}
		if spec.Descriptor.BuiltIn && spec.Descriptor.ID == MarketSourceOfficial {
			return node.plugins.manager.Catalog(ctx, protocol.PluginCatalogSourceOfficial, input.Query, input.Page, input.Force)
		}
		if spec.CatalogURL != "" {
			return fetchCustomPluginCatalog(ctx, spec, input.Query, input.Page)
		}
		return protocol.PluginCatalogPage{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "plugin market source has no provider configured"}
	}
	return node.plugins.manager.Catalog(ctx, input.Source, input.Query, input.Page, input.Force)
}

func (node *Node) searchSkillCatalog(ctx context.Context, input *protocol.CommandSearchSkillCatalogPayload) (protocol.PluginSkillcatalogPage, error) {
	if !plugins.SkillsEnabled {
		return protocol.PluginSkillcatalogPage{}, plugins.SkillsUnavailable()
	}
	sourceID := strings.TrimSpace(input.SourceID)
	if sourceID != "" {
		spec, ok := node.resolveMarketSource(ctx, protocol.MarketKindSkills, sourceID)
		if !ok {
			return protocol.PluginSkillcatalogPage{}, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "skill market source is not registered"}
		}
		if spec.SearchSkills != nil {
			return spec.SearchSkills(ctx, input.Query, input.Page, input.Force)
		}
		if spec.Descriptor.BuiltIn {
			switch spec.Descriptor.ID {
			case MarketSourceSkillhub:
				return node.plugins.manager.SkillCatalog(ctx, protocol.PluginSkillcatalogSourceSkillhub, input.Query, input.Page, input.Force)
			case MarketSourceSkillsSh:
				return node.plugins.manager.SkillCatalog(ctx, protocol.PluginSkillcatalogSourceSkillsSh, input.Query, input.Page, input.Force)
			case MarketSourceOfficial:
				return node.plugins.manager.SkillCatalog(ctx, protocol.PluginSkillcatalogSourceOfficial, input.Query, input.Page, input.Force)
			}
		}
		if spec.CatalogURL != "" {
			return fetchCustomSkillCatalog(ctx, spec, input.Query, input.Page)
		}
		return protocol.PluginSkillcatalogPage{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "skill market source has no provider configured"}
	}
	return node.plugins.manager.SkillCatalog(ctx, input.Source, input.Query, input.Page, input.Force)
}

func (node *Node) readBotCatalog(ctx context.Context, input *protocol.ReadBotCatalog) (protocol.BotCatalogListing, error) {
	sourceID := strings.TrimSpace(input.SourceID)
	if sourceID != "" {
		spec, ok := node.resolveMarketSource(ctx, protocol.MarketKindBots, sourceID)
		if !ok {
			return protocol.BotCatalogListing{}, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "bot market source is not registered"}
		}
		if spec.ReadBots != nil {
			return spec.ReadBots(ctx, input.Force)
		}
		if spec.Descriptor.BuiltIn && spec.Descriptor.ID == MarketSourceOfficial {
			return node.marketBots().ReadCatalog(ctx, input.Force)
		}
		if spec.CatalogURL != "" {
			return fetchCustomBotCatalog(ctx, spec)
		}
		return protocol.BotCatalogListing{}, &protocol.Fault{Code: protocol.ErrorCodeNotConfigured, Message: "bot market source has no provider configured"}
	}
	return node.marketBots().ReadCatalog(ctx, input.Force)
}

var (
	marketHTTPClientOnce       sync.Once
	marketHTTPTransport        *http.Transport
	marketHTTPClient           *http.Client
	pluginMarketHTTPClientOnce sync.Once
	pluginMarketHTTPTransport  *http.Transport
	pluginMarketHTTPClient     *http.Client
)

type marketReqPolicyKey struct{}

type marketReqPolicy struct {
	proxyAddr     string
	denyPrivate   bool
	customHeaders bool
	transport     *http.Transport
}

func isDeniedPluginMarketAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return isDeniedConnectorAddr(ip) || ip.IsPrivate()
}

func validatePluginMarketHost(ctx context.Context, host string) ([]netip.Addr, error) {
	addrs, err := validateConnectorTargetHost(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, addr := range addrs {
		if isDeniedPluginMarketAddr(addr) {
			return nil, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "plugin market source destination address is not permitted"}
		}
	}
	return addrs, nil
}

func validateMarketHost(ctx context.Context, host string, denyPrivate bool) ([]netip.Addr, error) {
	if denyPrivate {
		return validatePluginMarketHost(ctx, host)
	}
	return validateConnectorTargetHost(ctx, host)
}

func normalizedProxyAddr(u *url.URL) string {
	if u == nil {
		return ""
	}
	host := u.Hostname()
	if host == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https":
			port = "443"
		case "socks5", "socks5h":
			port = "1080"
		default:
			port = "80"
		}
	}
	return net.JoinHostPort(host, port)
}

func newMarketHTTPTransport(denyPrivate bool) *http.Transport {
	base := netproxy.Transport().Clone()
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	baseDial := base.DialContext
	if baseDial == nil {
		baseDial = dialer.DialContext
	}
	base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if policy, ok := ctx.Value(marketReqPolicyKey{}).(marketReqPolicy); ok &&
			policy.proxyAddr != "" && strings.EqualFold(addr, policy.proxyAddr) {
			return baseDial(ctx, network, addr)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "invalid market source destination"}
		}
		addrs, err := validateMarketHost(ctx, host, denyPrivate)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, ip := range addrs {
			conn, dialErr := baseDial(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "market source dial failed"}
	}
	return base
}

func marketCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return fmt.Errorf("too many redirects")
	}
	policy, _ := req.Context().Value(marketReqPolicyKey{}).(marketReqPolicy)
	if len(via) > 0 {
		if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return fmt.Errorf("refusing redirect downgrade from https to %s", req.URL.Scheme)
		}
		if policy.customHeaders && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
			return fmt.Errorf("refusing cross-origin redirect with custom market headers")
		}
	}
	if policy.transport != nil && policy.transport.Proxy != nil {
		nextProxy, err := policy.transport.Proxy(req)
		if err != nil {
			return err
		}
		if nextProxy != nil {
			if _, err := validateMarketHost(req.Context(), req.URL.Hostname(), policy.denyPrivate); err != nil {
				return err
			}
			if policy.proxyAddr == "" || !strings.EqualFold(normalizedProxyAddr(nextProxy), policy.proxyAddr) {
				return fmt.Errorf("refusing market source redirect across proxy boundaries")
			}
		} else if policy.proxyAddr != "" {
			return fmt.Errorf("refusing market source redirect across proxy boundaries")
		}
	}
	return nil
}

func sharedMarketHTTPClient() (*http.Client, *http.Transport) {
	marketHTTPClientOnce.Do(func() {
		marketHTTPTransport = newMarketHTTPTransport(false)
		marketHTTPClient = &http.Client{
			Transport:     marketHTTPTransport,
			Timeout:       15 * time.Second,
			CheckRedirect: marketCheckRedirect,
		}
	})
	return marketHTTPClient, marketHTTPTransport
}

func pluginSharedMarketHTTPClient() (*http.Client, *http.Transport) {
	pluginMarketHTTPClientOnce.Do(func() {
		pluginMarketHTTPTransport = newMarketHTTPTransport(true)
		pluginMarketHTTPClient = &http.Client{
			Transport:     pluginMarketHTTPTransport,
			Timeout:       15 * time.Second,
			CheckRedirect: marketCheckRedirect,
		}
	})
	return pluginMarketHTTPClient, pluginMarketHTTPTransport
}

func fetchMarketJSON(ctx context.Context, spec moduleapi.MarketSourceSpec, target any) error {
	denyPrivate := strings.HasPrefix(spec.Descriptor.Origin, "plugin:")
	client, tr := sharedMarketHTTPClient()
	if denyPrivate {
		client, tr = pluginSharedMarketHTTPClient()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.CatalogURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if spec.Headers != nil {
		hdrs, err := spec.Headers(ctx)
		if err != nil {
			return err
		}
		for k, vals := range hdrs {
			for _, v := range vals {
				req.Header.Add(k, v)
			}
		}
	}
	policy := marketReqPolicy{
		denyPrivate:   denyPrivate,
		customHeaders: spec.Headers != nil,
		transport:     tr,
	}
	if tr != nil && tr.Proxy != nil {
		proxyURL, err := tr.Proxy(req)
		if err != nil {
			return err
		}
		if proxyURL != nil {
			if _, err := validateMarketHost(ctx, req.URL.Hostname(), denyPrivate); err != nil {
				return err
			}
			policy.proxyAddr = normalizedProxyAddr(proxyURL)
		}
	}
	req = req.WithContext(context.WithValue(ctx, marketReqPolicyKey{}, policy))
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("market source returned HTTP %d", resp.StatusCode)
	}
	const maxCatalogBytes = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil {
		return err
	}
	if len(body) > maxCatalogBytes {
		return fmt.Errorf("market source response exceeds %d bytes", maxCatalogBytes)
	}
	return json.Unmarshal(body, target)
}

func fetchCustomPluginCatalog(ctx context.Context, spec moduleapi.MarketSourceSpec, query string, page uint32) (protocol.PluginCatalogPage, error) {
	if page > 1 {
		return protocol.PluginCatalogPage{Page: page, Pages: 1, Entries: []protocol.PluginCatalogEntry{}}, nil
	}
	var raw struct {
		Plugins []protocol.PluginCatalogEntry `json:"plugins"`
	}
	if err := fetchMarketJSON(ctx, spec, &raw); err != nil {
		return protocol.PluginCatalogPage{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: err.Error()}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	filtered := make([]protocol.PluginCatalogEntry, 0, len(raw.Plugins))
	for _, item := range raw.Plugins {
		if q != "" {
			desc := ""
			if item.Description != nil {
				desc = *item.Description
			}
			hay := strings.ToLower(item.ID + " " + item.Name + " " + desc)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return protocol.PluginCatalogPage{
		Page:    max(page, 1),
		Pages:   1,
		Entries: filtered,
	}, nil
}

func fetchCustomSkillCatalog(ctx context.Context, spec moduleapi.MarketSourceSpec, query string, page uint32) (protocol.PluginSkillcatalogPage, error) {
	if page > 1 {
		zero := uint64(0)
		return protocol.PluginSkillcatalogPage{
			Page:       page,
			Total:      &zero,
			QueryScope: protocol.PluginSkillcatalogQueryScopeCatalog,
			Entries:    []protocol.PluginSkillcatalogEntry{},
		}, nil
	}
	var raw struct {
		Skills []protocol.PluginSkillcatalogEntry `json:"skills"`
	}
	if err := fetchMarketJSON(ctx, spec, &raw); err != nil {
		return protocol.PluginSkillcatalogPage{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: err.Error()}
	}
	q := strings.ToLower(strings.TrimSpace(query))
	filtered := make([]protocol.PluginSkillcatalogEntry, 0, len(raw.Skills))
	for _, item := range raw.Skills {
		if q != "" {
			desc := ""
			if item.Description != nil {
				desc = *item.Description
			}
			hay := strings.ToLower(item.ID + " " + item.Name + " " + desc)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	total := uint64(len(filtered))
	return protocol.PluginSkillcatalogPage{
		Page:       max(page, 1),
		Total:      &total,
		QueryScope: protocol.PluginSkillcatalogQueryScopeCatalog,
		Entries:    filtered,
	}, nil
}

func fetchCustomBotCatalog(ctx context.Context, spec moduleapi.MarketSourceSpec) (protocol.BotCatalogListing, error) {
	var listing protocol.BotCatalogListing
	if err := fetchMarketJSON(ctx, spec, &listing); err != nil {
		return protocol.BotCatalogListing{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: err.Error()}
	}
	if err := ValidateBotCatalog(listing); err != nil {
		return protocol.BotCatalogListing{}, &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: err.Error()}
	}
	return listing, nil
}

var _ moduleapi.MarketSourceHost = nodeModuleHost{}

func (h nodeModuleHost) RegisterMarketSource(spec moduleapi.MarketSourceSpec) {
	if h.node != nil {
		h.node.marketSourceRegistry().Register(spec)
	}
}

func (h nodeModuleHost) UnregisterMarketSource(kind protocol.MarketKind, id string) {
	if h.node != nil {
		h.node.marketSourceRegistry().Remove(kind, id)
	}
}
