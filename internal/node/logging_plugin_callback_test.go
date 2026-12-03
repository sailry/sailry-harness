package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const callbackCapacityFaultMessage = "plugin callback workers are busy"

func TestReadPluginCallbackCapacityLogging(t *testing.T) {
	t.Setenv("SAILRY_TELEMETRY", "off")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(root, "profile")
	closeLog, err := logging.Install(profile, "host")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeLog)
	const name, entry = "callback-fixture", "dev.sailry.platform/host/main.js"
	manifest := `{"$schema":"` + plugins.ManifestSchema + `","name":"` + name + `","version":"0.1.0","extensions":{"dev.sailry.platform":{"api_version":"v1","host":{"entry":"` + entry + `","resources":["` + entry + `"],"handlers":["read"],"read_only":["read"]}}}}`
	assembly := fixtureModuleAssembly()
	assembly.BundledPackages = fstest.MapFS{
		"plugins/catalog.json":             {Data: []byte(`{"version":1,"packages":[]}`)},
		"plugins/" + name + "/plugin.json": {Data: []byte(manifest)},
		"plugins/" + name + "/" + entry:    {Data: []byte(`export function read() { return true; }`)},
	}
	environment := process.NewEnvironment([]string{"PATH=/usr/bin:/bin"})
	node, err := StartWithOptions(t.Context(), profile, Options{Assembly: assembly, Environment: &environment, MCP: fixtureMCPOptions()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := node.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})

	info, err := node.plugins.manager.InstallBundled(t.Context(), name)
	if err != nil {
		t.Fatal(err)
	}
	if err := node.profile.Store.Node.Write(t.Context(), func(db *sql.Conn) error {
		var err error
		info, err = store.InstallPlugin(t.Context(), db, info, 0, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	scope := protocol.DefaultPluginContext()
	scope.Package = plugins.PackageReference(info)
	request := protocol.NewRequest(node.ID(), protocol.Command{Kind: "read_plugin_callback", Data: protocol.CommandReadPluginCallbackPayload{Handler: "read", Input: json.RawMessage(`null`)}})
	request.Plugin = &scope

	// Occupy the Node's callback slots without scheduling scripts or waiting on time.
	slot := protocol.NewRequestID()
	occupied := &pluginInvocation{cancel: func() {}}
	node.plugins.mu.Lock()
	for range 63 {
		node.plugins.invocations[protocol.NewRequestID()] = occupied
	}
	node.plugins.invocations[slot] = occupied
	node.plugins.mu.Unlock()
	defer func() {
		node.plugins.mu.Lock()
		clear(node.plugins.invocations)
		node.plugins.mu.Unlock()
	}()

	var severity slog.Level
	var fields logging.Fields
	logging.SetReport(func(level slog.Level, values logging.Fields) {
		if values["request"] == request.ID.String() {
			severity, fields = level, values
		}
	})
	defer logging.SetReport(nil)
	accepted, err := node.Dispatch(t.Context(), node.ID(), request)
	if err != nil || accepted.Receipt.Durable {
		t.Fatalf("read admission = %+v, %v", accepted.Receipt, err)
	}
	result := <-accepted.Completion
	fault := result.Fault
	if fault == nil || fault.Code != protocol.ErrorCodeBusy || fault.Message != callbackCapacityFaultMessage || fault.Details != nil ||
		!fault.ReportOwned || !logging.ValidReportRef(fault.ReportRef) || result.Output.Kind != "" {
		t.Fatalf("capacity refusal = %+v", result)
	}
	if severity != slog.LevelWarn || fields["phase"] != logging.Failed || fields["code"] != "busy" || fields["operation"] != request.Command.Kind ||
		fields["command_stage"] != "completion" || fields["report_ref"] != fault.ReportRef {
		t.Errorf("capacity refusal logged as %v %v", severity, fields)
	}

	node.plugins.mu.Lock()
	delete(node.plugins.invocations, slot)
	node.plugins.mu.Unlock()
	result = dispatchFixture(t, node, node.ID(), request)
	if data, ok := result.Output.Data.(json.RawMessage); result.Fault != nil || result.Output.Kind != "plugin_result" || !ok || string(data) != "true" {
		t.Fatalf("read with a free slot = %+v", result)
	}
}

func TestOtherPluginCallbackFailuresRemainErrors(t *testing.T) {
	closeLog, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "host")
	if err != nil {
		t.Fatal(err)
	}
	defer closeLog()
	var severity slog.Level
	var fields logging.Fields
	logging.SetReport(func(level slog.Level, values logging.Fields) { severity, fields = level, values })
	defer logging.SetReport(nil)
	for _, test := range []struct {
		name, kind string
		fault      protocol.Fault
	}{
		{"other busy reason", "read_plugin_callback", protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "storage is busy"}},
		{"other command", "call_plugin", protocol.Fault{Code: protocol.ErrorCodeBusy, Message: callbackCapacityFaultMessage}},
		{"internal failure", "read_plugin_callback", protocol.Fault{Code: protocol.ErrorCodeInternal, Message: callbackCapacityFaultMessage}},
		{"script diagnostic", "read_plugin_callback", protocol.Fault{Code: protocol.ErrorCodeBusy, Message: callbackCapacityFaultMessage, Details: &protocol.FaultDetails{Kind: "system_diagnostic"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fields = nil
			rejectCommand(logging.NewQuery("command", slog.String("operation", test.kind)), test.kind, &test.fault, false)
			if severity != slog.LevelError || fields["phase"] != logging.Failed || fields["code"] != string(test.fault.Code) || fields["operation"] != test.kind {
				t.Fatalf("%s logged as %v %v", test.kind, severity, fields)
			}
		})
	}
}
