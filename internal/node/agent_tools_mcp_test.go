package node

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestManageMCPTransportAndCredentialEdits(t *testing.T) {
	t.Parallel()
	n := nodeFixture(t)
	inv := &store.AgentInvocation{Caller: n.ID()}
	tool := n.mcpManager(inv)
	const name = "mcp-change"
	const secret = "private-fixture-value"
	install := protocol.CommandInstallMcpPayload{Name: name,
		Definition: protocol.PluginMcpDefinition{Kind: "stdio", Data: &protocol.PluginMcpDefinitionStdioPayload{Command: "npx", Args: []string{"-y", "fixture"}, Env: []string{"TOKEN", "OLD"}}},
		Secrets:    map[string]protocol.PluginSettingsSecretUpdate{"TOKEN": {Kind: "replace", Data: protocol.NewSecret(secret)}, "OLD": {Kind: "replace", Data: protocol.NewSecret(secret)}}}
	info := commandFixture(t, n, protocol.Command{Kind: "install_mcp", Data: install}).Data.(protocol.PluginInfo)
	run := func(args string) {
		t.Helper()
		command, err := tool.prepare(t.Context(), json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		output, err := n.agentCommand(t.Context(), inv, command, mcpInventoryLost)
		if err != nil {
			t.Fatal(err)
		}
		result, err := tool.project(t.Context(), output)
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(result)
		if err != nil || strings.Contains(string(body), secret) {
			t.Fatal("unsafe tool result")
		}
		info, _ = dispatchPayload[protocol.PluginInfo](output.Data)
	}
	inspect := `{"action":"inspect","name":"mcp-change"}`
	update := func(def string) string {
		return fmt.Sprintf(`{"action":"update","name":"mcp-change","expected_revision":%d,"definition":%s}`, info.Summary.Revision, def)
	}
	check := func(kind string, want ...string) {
		t.Helper()
		run(inspect)
		if info.McpSource == nil || info.McpSource.Kind != kind {
			t.Fatalf("wrong transport: %v", info.McpSource)
		}
		ref := protocol.PluginReference{Name: name, Digest: info.Summary.Digest, SettingsRevision: info.Summary.SettingsRevision}
		settings := commandFixture(t, n, protocol.Command{Kind: "read_plugin_settings", Data: protocol.CommandReadPluginSettingsPayload{Package: ref}}).Data.(protocol.PluginSettingsState)
		if len(settings.Configured) != len(want) {
			t.Fatalf("unexpected configured slots: %v", settings.Configured)
		}
		for i, field := range settings.Configured {
			if *info.Settings.Properties[field].Title != want[i] {
				t.Fatal("credential moved to another field")
			}
		}
	}
	stale := update(`{"type":"stdio","command":"npx","args":["-y","fixture"],"env":["NEW","TOKEN"]}`)
	run(stale)
	check("stdio", "TOKEN")
	if _, err := tool.prepare(t.Context(), json.RawMessage(stale)); err == nil {
		t.Fatal("accepted stale update")
	}
	run(update(`{"type":"streamable-http","url":"https://fixture.test/mcp","headers":["TOKEN","Authorization"]}`))
	check("streamable-http")
	run(update(`{"type":"streamable-http","url":"https://fixture.test/next","headers":["Authorization"]}`))
	check("streamable-http")
	run(update(`{"type":"sse","url":"https://fixture.test/events","headers":["X-Key"]}`))
	check("sse")
	run(update(`{"type":"stdio","command":"npx","args":["-y","@meshy-ai/meshy-mcp-server"],"env":["MESHY_API_KEY"]}`))
	check("stdio")
	run(update(`{"type":"stdio","command":"npx","args":["-y","fixture","--port","8080"],"env":[]}`))
	check("stdio")
	local := info.McpSource.Data.(*protocol.PluginMcpDefinitionStdioPayload)
	if len(local.Env) != 0 || strings.Join(local.Args, " ") != "-y fixture --port 8080" {
		t.Fatal("argument or environment edit lost")
	}
	inv.Turn.Config.Mode = protocol.WorkModePlan
	tool = n.mcpManager(inv)
	run(inspect)
	if _, err := tool.prepare(t.Context(), json.RawMessage(update(`{"type":"stdio","command":"npx","args":[],"env":[]}`))); err == nil {
		t.Fatal("Plan accepted edit")
	}
}

func TestManageMCPHidesInlineCredentials(t *testing.T) {
	for _, raw := range []string{
		`{"type":"streamable-http","url":"https://fixture.test/mcp?token=private","headers":[]}`,
		`{"type":"sse","url":"https://fixture.test/mcp?key=private","headers":[]}`,
		`{"type":"stdio","command":"npx","args":["server","--api-key","private"],"env":[]}`,
	} {
		var d protocol.PluginMcpDefinition
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err)
		}
		if mcpPublicDefinition(d) {
			t.Fatal("exposed private definition")
		}
	}
}
