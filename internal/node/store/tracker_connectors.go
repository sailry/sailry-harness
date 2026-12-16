package store

import (
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/sailry/sailry-harness/internal/protocol"
)

type trackerConnector struct {
	id, label, baseURL    string
	digest                int
	header, prefix        string
	customHost, basicUser bool
}

// Each synthetic package digest identifies the same connector across releases.
var trackerConnectors = []trackerConnector{
	{id: "tencentdocs", digest: 13, label: "Tencent Docs Smart Sheet", baseURL: "https://docs.qq.com/openapi/smartbook/v2", header: "Access-Token"},
	{id: "dingtable", digest: 14, label: "DingTalk AI Table", baseURL: "https://api.dingtalk.com/v1.0/notable", header: "x-acs-dingtalk-access-token"},
	{id: "wecomtable", digest: 15, label: "WeCom Smart Sheet", baseURL: "https://qyapi.weixin.qq.com/cgi-bin/wedoc/smartsheet", header: "Access-Token"},
	{id: "bitable", digest: 12, label: "Feishu Bitable", baseURL: "https://open.feishu.cn/open-apis", header: "Authorization", prefix: "Bearer "},
	{id: "gitlab", digest: 6, label: "GitLab", baseURL: "https://gitlab.com", header: "PRIVATE-TOKEN", customHost: true},
	{id: "gitee", digest: 7, label: "Gitee", baseURL: "https://gitee.com/api/v5", header: "Authorization", prefix: "Bearer "},
	{id: "gitea", digest: 8, label: "Gitea / Forgejo", header: "Authorization", prefix: "token ", customHost: true},
	{id: "bitbucket", digest: 9, label: "Bitbucket", baseURL: "https://api.bitbucket.org/2.0", header: "Authorization", prefix: "Bearer ", basicUser: true},
	{id: "linear", digest: 10, label: "Linear", baseURL: "https://api.linear.app/graphql", header: "Authorization"},
	{id: "jira", digest: 11, label: "Jira", header: "Authorization", prefix: "Bearer ", customHost: true, basicUser: true},
}

var trackerInfos = sync.OnceValue(func() map[string]protocol.PluginInfo {
	out := make(map[string]protocol.PluginInfo, len(trackerConnectors))
	for _, spec := range trackerConnectors {
		info := protocol.DefaultPluginInfo()
		version := "1.0.0"
		info.Summary = protocol.DefaultPluginSummary()
		info.Summary.Name, info.Summary.Version = spec.id, &version
		info.Summary.Digest = fmt.Sprintf("%064x", spec.digest)
		info.Summary.Enabled = true
		info.Summary.Compatibility = protocol.PluginCompatibility{Kind: "compatible"}
		decl := protocol.DefaultPluginConnectorDeclaration()
		decl.ID = spec.id
		decl.Display = protocol.PluginDesktopNavigation{Label: spec.label, Icon: nativeConnectorIcon(spec.id)}
		decl.Accounts = protocol.PluginConnectorAccountsSingle
		decl.Auth = []protocol.PluginConnectorAuth{{Kind: string(protocol.PluginConnectorKindSecret), Data: protocol.PluginConnectorAuthSecretPayload{Fields: []string{"token"}}}}
		decl.Fields = []protocol.PluginConnectorField{{Name: "token", Title: "Access token", Secret: true}}
		switch spec.id {
		case "tencentdocs":
			decl.Fields = []protocol.PluginConnectorField{{Name: "client_id", Title: "Client ID"}, {Name: "open_id", Title: "Open ID"}, decl.Fields[0]}
		case "dingtable":
			decl.Fields = []protocol.PluginConnectorField{{Name: "app_id", Title: "App Key"}, {Name: "token", Title: "App Secret", Secret: true}, {Name: "operator_id", Title: "Union ID"}}
		case "wecomtable":
			decl.Fields = []protocol.PluginConnectorField{{Name: "app_id", Title: "Corp ID"}, {Name: "token", Title: "App Secret", Secret: true}}
		case "bitable":
			decl.Fields = []protocol.PluginConnectorField{{Name: "app_id", Title: "App ID"}, {Name: "token", Title: "App Secret", Secret: true}}
		}
		origin := "{host}"
		if spec.baseURL != "" {
			u, _ := url.Parse(spec.baseURL)
			origin = u.Scheme + "://" + u.Host
			decl.Origins = []string{origin}
		}
		if spec.customHost {
			decl.Fields = append(decl.Fields, protocol.PluginConnectorField{Name: "host", Title: "Base URL", Optional: spec.baseURL != ""})
		}
		if spec.basicUser {
			decl.Fields = append(decl.Fields, protocol.PluginConnectorField{Name: "username", Title: "Username or email (Basic authentication)", Optional: true})
		}
		header := spec.header
		decl.Inject = []protocol.PluginConnectorInjection{{Origin: &origin, Header: &header, Prefix: spec.prefix}}
		ext := protocol.DefaultPluginExtension()
		ext.ApiVersion = "v1"
		ext.Connectors = []protocol.PluginConnectorDeclaration{decl}
		info.Extension = &ext
		out[spec.id] = info
	}
	return out
})

// NativeConnectorBaseURL returns the API base on the configured installation,
// preserving reverse proxy prefixes separately from the credential origin.
func NativeConnectorBaseURL(pkg protocol.PluginReference, record ConnectorRecord) string {
	if !IsNativeConnectorReference(pkg) || pkg.Name != record.Connector {
		return ""
	}
	raw := strings.TrimSpace(record.Fields["host"])
	if raw != "" && isBuiltInConnectorHostField(record.Plugin, record.Connector) {
		origin, err := NormalizeConnectorHostOrigin(raw)
		if err != nil {
			return ""
		}
		path := ""
		if strings.Contains(raw, "://") {
			u, _ := url.Parse(raw)
			path = strings.TrimRight(u.EscapedPath(), "/")
		}
		if record.Connector == "github" && path == "" && origin != defaultGitHubAPIOrigin {
			path = "/api/v3"
		}
		return origin + path
	}
	for _, spec := range trackerConnectors {
		if spec.id == record.Connector {
			return spec.baseURL
		}
	}
	switch record.Connector {
	case "github":
		return defaultGitHubAPIOrigin
	case "sentry":
		return defaultSentryOrigin
	}
	return ""
}
