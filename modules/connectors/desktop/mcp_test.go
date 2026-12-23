package desktop

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestMCPTransportFields(t *testing.T) {
	t.Run("wide", func(t *testing.T) { checkMCPTransportFields(t, 1160, "en") })
	t.Run("narrow", func(t *testing.T) { checkMCPTransportFields(t, 498, "zh-CN") })
}

func checkMCPTransportFields(t *testing.T, width int, locale string) {
	m := pageFor(settings.NewModel(preview.SettingsData()))
	m.editServer(&preview.Service{ID: "mcp:mcp-example", Name: "example", Servers: []preview.Server{{
		Transport: 1, URL: "https://example.test/mcp", Env: []preview.EnvVar{{Key: "Authorization"}},
	}}}, []string{"Authorization"})
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, testCatalog)
		mcpDialog(c, m)
	}, width, 900, 1, locale, ui.TesterOptions{})
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Advance(time.Second)
	label := func(k string) string { return testCatalog.In(locale, k) }
	control := func(role ui.AccessRole, key string) ui.AccessInfo {
		t.Helper()
		for _, x := range tt.AccessAll() {
			if x.Role == role && x.Name == label(key) && !x.Disabled {
				return x
			}
		}
		t.Fatalf("missing %s", key)
		return ui.AccessInfo{}
	}
	press := func(key string) {
		t.Helper()
		before := len(tt.Remakes())
		button := control(ui.RoleButton, key).Bounds
		if button.W != button.H {
			t.Fatalf("%s should be a square icon button, got %v", key, button)
		}
		tt.ClickAt(button.Center())
		tt.Frame()
		for _, r := range tt.Remakes()[before:] {
			if r.Remade() && strings.Contains(r.At, "mcp.go:") {
				t.Fatalf("adding %s replaced existing fields: %+v", key, r)
			}
		}
	}
	choose := func(key string) {
		t.Helper()
		if err := tt.Click(label(key)); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Advance(time.Second)
	}
	url := control(ui.RoleTextField, "mcp_url").Bounds
	header := control(ui.RoleTextField, "mcp_slot_name").Bounds
	if header.Y < url.Y+url.H || header.X != url.X || !tt.HasText(label("mcp_headers")) || locale == "zh-CN" && !tt.HasText("headers") || tt.HasText(m.mcp.original) {
		t.Fatalf("headers must follow the address in one column: %+v %+v", url, header)
	}
	choose("plugins_sse")
	if len(m.mcp.draft().Keep) != 0 || control(ui.RoleTextField, "mcp_slot_value").Placeholder == label("mcp_secret_saved") {
		t.Fatal("credential would move to another transport")
	}
	choose("plugins_http")
	if len(m.mcp.draft().Keep) != 1 || control(ui.RoleTextField, "mcp_slot_value").Placeholder != label("mcp_secret_saved") {
		t.Fatal("saved binding lost after switching back")
	}
	tt.ClickAt(control(ui.RoleTextField, "mcp_url").Bounds.Center())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://other.test/mcp")
	tt.Frame()
	if len(m.mcp.draft().Keep) != 0 || control(ui.RoleTextField, "mcp_slot_value").Placeholder == label("mcp_secret_saved") {
		t.Fatal("credential would move to another URL")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://example.test/mcp")
	tt.Frame()
	press("mcp_add_header")
	tt.Type("X-Client")
	tt.Frame()
	if len(m.mcp.slots) != 2 || m.mcp.slots[1].Key != "X-Client" {
		t.Fatal("new header did not take focus")
	}
	tt.ClickAt(control(ui.RoleTextField, "mcp_slot_name").Bounds.Center())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("X-Auth")
	tt.Frame()
	if m.mcp.slots[0].Key != "X-Auth" || control(ui.RoleTextField, "mcp_slot_value").Placeholder == label("mcp_secret_saved") || len(m.mcp.draft().Keep) != 0 {
		t.Fatal("editing the first key after append must invalidate the saved credential hint")
	}
	choose("plugins_stdio")
	if !tt.HasText("env") || tt.HasText("headers") || len(m.mcp.draft().Server.Env) != 0 {
		t.Fatal("HTTP headers carried over to a local command")
	}
	press("mcp_add_argument")
	tt.Type("-y")
	tt.Frame()
	press("mcp_add_argument")
	tt.Type("example-server")
	tt.Frame()
	press("mcp_add_environment")
	tt.Type("EXAMPLE_API_KEY")
	tt.Frame()
	tt.ClickAt(control(ui.RoleTextField, "mcp_slot_value").Bounds.Center())
	tt.Type("fixture-secret")
	tt.Frame()
	if !slices.Equal(m.mcp.args, []string{"-y", "example-server"}) || tt.HasText("fixture-secret") {
		t.Fatal("incorrect arguments or unmasked secret")
	}
	choose("plugins_http")
	choose("plugins_sse")
	if d := m.mcp.draft(); d.Server.Transport != 2 || !slices.Equal(d.Server.Env, []preview.EnvVar{{Key: "X-Auth"}, {Key: "X-Client"}}) {
		t.Fatal("local environment leaked into the HTTP draft or header edits were lost")
	}
	choose("plugins_stdio")
	if d := m.mcp.draft(); !slices.Equal(d.Server.Env, []preview.EnvVar{{Key: "EXAMPLE_API_KEY", Value: "fixture-secret"}}) {
		t.Fatal("local draft was lost")
	}
}

func TestInlineMCPProtectedEntry(t *testing.T) {
	m := settings.NewModel(preview.SettingsData())
	m.Live = true
	var draft settings.MCPDraft
	m.ConnectorActions = &settings.ConnectorActions{SaveMCP: func(d settings.MCPDraft, done func(bool)) { draft = d; done(true) }}
	page := Page()
	if !page.OpenEditor(m, "mcp", "mcp-example") {
		t.Fatal("open")
	}
	tt := uitest.New(func(c *ui.Context) { i18n.Bind(c, testCatalog); page.Dialogs(c, m) }, 820, 780, 1, "en", ui.TesterOptions{})
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Advance(time.Second)
	label := func(k string) string { return testCatalog.In("en", k) }
	m.OpenMCPConfiguration(settings.MCPConfiguration{Service: preview.Service{ID: "mcp:mcp-example", Revision: 12, Name: "example", Servers: []preview.Server{{Transport: 1, URL: "https://fixture.test/mcp", Env: []preview.EnvVar{{Key: "Authorization"}}}}}})
	tt.Frame()
	tt.Advance(time.Second)
	field, ok := tt.AccessByRole(ui.RoleTextField, label("mcp_slot_value"))
	if !ok || field.Disabled {
		t.Fatal("missing protected field")
	}
	tt.ClickAt(field.Bounds.Center())
	tt.Type("Bearer private-fixture")
	tt.Frame()
	m.Refresh()
	tt.Frame()
	if tt.HasText("Bearer private-fixture") {
		t.Fatal("credential was visible")
	}
	if err := tt.Click(label("settings_save")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if draft.Service != "mcp:mcp-example" || draft.Revision != 12 || len(draft.Server.Env) != 1 || draft.Server.Env[0].Value != "Bearer private-fixture" || pageFor(m).mcp.open {
		t.Fatal("credential save lost its draft or target")
	}
}
