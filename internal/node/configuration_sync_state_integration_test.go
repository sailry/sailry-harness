//go:build integration

package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func startSyncStateNode(t *testing.T, opts Options) *Node {
	t.Helper()
	opts.Network, opts.MCP = &link.NetworkScope{Bind: "127.0.0.1:0"}, fixtureMCPOptions()
	n, err := StartWithOptions(t.Context(), filepath.Join(t.TempDir(), "profile"), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Stop(context.Background()) })
	return n
}

func waitSyncState(t *testing.T, desktop, executor *Node, state, failure, previous string) store.ConfigurationSyncPeer {
	t.Helper()
	var local, remote store.ConfigurationSyncPeer
	for deadline := time.Now().Add(25 * time.Second); time.Now().Before(deadline); {
		var localErr, remoteErr error
		local, localErr = desktop.readSyncPeer(t.Context(), executor.ID(), "executor")
		remote, remoteErr = executor.readSyncPeer(t.Context(), desktop.ID(), "source")
		if localErr == nil && remoteErr == nil && local.Status == state && remote.Status == state &&
			local.Failure == failure && remote.Failure == failure && local.Config == remote.Config &&
			local.Config != previous && local.Packages == remote.Packages && local.Cached == remote.Cached {
			return remote
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("wanted %s (%s), desktop %s (%s), executor %s (%s)", state, failure, local.Status, local.Failure, remote.Status, remote.Failure)
	return remote
}

func TestConfigurationSyncRunsUnboundRoleWithDesktopDefaults(t *testing.T) {
	ctx := t.Context()
	desktop := startSyncStateNode(t, Options{})
	bindings := make(chan model.Binding, 1)
	script := &harnessToolScript{replies: []string{"Verified with the default model"}}
	executor := startSyncStateNode(t, Options{Headless: true, Model: func(_ context.Context, binding model.Binding) (fantasy.LanguageModel, error) {
		select {
		case bindings <- binding:
		default:
		}
		return script, nil
	}})
	provider := forwardingProvider(t, desktop, "https://fixture.invalid/v1")
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name, role.Instructions = protocol.NewRoleID(), "review", "Review", "Review the project."
	role = commandFixture(t, desktop, protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: role}}).Data.(protocol.RoleProfile)
	draft := protocol.DefaultProjectsDraft()
	draft.Name, draft.Path, draft.Source = "Fixture", t.TempDir(), protocol.ProjectsSource{Kind: "local"}
	project := commandFixture(t, executor, protocol.Command{Kind: "create_project", Data: draft}).Data.(protocol.Project)
	pairDesktopFixture(t, ctx, desktop, executor.Link(), link.PairingExecutor)
	initial := waitSyncState(t, desktop, executor, "synced", "", "")
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Credential = provider.ID, provider.DefaultModel, provider.Credential
	config.Mode, config.Permission = protocol.WorkModeCode, protocol.PermissionAsk
	var changes []protocol.Event
	if err := desktop.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		defaults, err := store.SaveDefaults(ctx, db, desktop.ID(), protocol.Defaults{Config: &config})
		if err != nil {
			return err
		}
		changes = []protocol.Event{{Kind: "defaults_changed", Data: defaults}}
		_, err = store.RecordEvents(ctx, db, desktop.ID(), changes)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	desktop.conversationEvents(changes)
	waitSyncState(t, desktop, executor, "synced", "", initial.Config)
	host := executor.ID()
	work := commandFixture(t, desktop, protocol.Command{Kind: "start_project_task", Data: &protocol.StartProjectTaskInput{
		Project: project.ID, ExecutionNode: &host, Role: &protocol.RoleReference{ID: role.ID, Revision: role.Revision}, Title: "Review", Message: "Review the project.",
	}}).Data.(protocol.ProjectTaskWork)
	if work.Session == nil || work.ExecutionNode == nil || *work.ExecutionNode != host {
		t.Fatal("missing executor session")
	}
	select {
	case binding := <-bindings:
		if binding.Config.Model != config.Model || binding.Config.Credential == nil || binding.Config.Credential.Node != host || binding.Config.Credential.ID == provider.Credential.ID {
			t.Fatal("execution did not use the mirrored model and its executor-local credential")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the model-less role never ran on the executor")
	}
}

type failingSyncModule struct {
	fixtureSyncModule
	failExport atomic.Bool
	failApply  atomic.Bool
	applied    atomic.Int32
}

func (m *failingSyncModule) ExportConfiguration(ctx context.Context, r moduleapi.ConfigurationReader) (json.RawMessage, error) {
	if m.failExport.Load() {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "private module account and profile path"}
	}
	return m.fixtureSyncModule.ExportConfiguration(ctx, r)
}

func (m *failingSyncModule) ApplyConfiguration(ctx context.Context, w moduleapi.ConfigurationWriter, data json.RawMessage) error {
	if m.failApply.Load() {
		return errors.New("private executor path")
	}
	m.applied.Add(1)
	return m.fixtureSyncModule.ApplyConfiguration(ctx, w, data)
}

func TestConfigurationSyncFailureAndRecoveryOnBothPeers(t *testing.T) {
	ctx := t.Context()
	start := func(headless bool) (*Node, *failingSyncModule) {
		module := &failingSyncModule{fixtureSyncModule: fixtureSyncModule{"fixture"}}
		return startSyncStateNode(t, Options{Headless: headless, Assembly: moduleapi.Assembly{Modules: []moduleapi.Module{module}}}), module
	}
	desktop, source := start(false)
	executor, target := start(true)
	pairDesktopFixture(t, ctx, desktop, executor.Link(), link.PairingExecutor)
	initial := waitSyncState(t, desktop, executor, "synced", "", "")
	address, err := desktop.Link().Address(ctx)
	if err != nil {
		t.Fatal(err)
	}
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name = protocol.NewRoleID(), "transient", "Transient"
	source.failExport.Store(true)
	role = commandFixture(t, desktop, protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: role}}).Data.(protocol.RoleProfile)
	failed := waitSyncState(t, desktop, executor, "failed", syncExportFailure.Message, "")
	if failed.Config != initial.Config || failed.Packages != initial.Packages {
		t.Fatal("broadcast export failure replaced the last successful fingerprints")
	}
	for _, action := range []string{"manifest", "document"} {
		_, err := executor.callSync(ctx, address, protocol.ConfigurationSyncRequest{Action: action})
		var fault *protocol.Fault
		if !errors.As(err, &fault) || fault.Code != syncExportFailure.Code || fault.Message != syncExportFailure.Message || fault.Details != nil {
			t.Fatalf("%s returned an unsafe or missing export diagnostic", action)
		}
	}
	if err := desktop.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		view, err := store.ReadConfigurationFollow(ctx, db)
		if err == nil && (len(view.Targets) != 1 || view.Targets[0].Status != "failed" || view.Targets[0].Error == nil || view.Targets[0].Error.Message != syncExportFailure.Message) {
			t.Error("desktop settings did not receive the export failure")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	installed := target.applied.Load()
	source.failExport.Store(false)
	commandFixture(t, desktop, protocol.Command{Kind: "remove_role", Data: protocol.CommandRemoveRolePayload{Role: role.ID, ExpectedRevision: role.Revision}})
	recovered := waitSyncState(t, desktop, executor, "synced", "", "")
	if recovered.Config != initial.Config || target.applied.Load() != installed {
		t.Fatal("recovery with the same fingerprint reinstalled the snapshot")
	}
	source.failExport.Store(true)
	executor.pullConfiguration(ctx, address, recovered)
	failed = waitSyncState(t, desktop, executor, "failed", syncExportFailure.Message, "")
	source.failExport.Store(false)
	executor.pullConfiguration(ctx, address, failed)
	waitSyncState(t, desktop, executor, "synced", "", "")

	target.failApply.Store(true)
	role.ID, role.Key, role.Revision = protocol.NewRoleID(), "retained", 0
	commandFixture(t, desktop, protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: role}})
	failed = waitSyncState(t, desktop, executor, "failed", "Configuration could not be applied", "")
	if failed.Config != initial.Config {
		t.Fatal("rejected install replaced the committed fingerprint")
	}
	executor.pullConfiguration(ctx, address, failed)
	failed = waitSyncState(t, desktop, executor, "failed", "Configuration could not be applied", "")
	target.failApply.Store(false)
	executor.pullConfiguration(ctx, address, failed)
	recovered = waitSyncState(t, desktop, executor, "synced", "", initial.Config)
	if err := desktop.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	offline, cancel := context.WithTimeout(ctx, time.Second)
	executor.pullConfiguration(offline, address, recovered)
	cancel()
	current, err := executor.readSyncPeer(ctx, desktop.ID(), "source")
	if err != nil || current.Status != "synced" || current.Config != recovered.Config || current.Failure != "" {
		t.Fatal("an offline desktop was recorded as a configuration failure", err)
	}
}

// A previously paired host may still have a bot whose model was removed.
// A fresh host must also accept the same desktop configuration.
func TestConfigurationSyncSecondExecutorAfterProviderRemoval(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	desktop := startSyncStateNode(t, Options{})
	first := startSyncStateNode(t, Options{Headless: true})
	second := startSyncStateNode(t, Options{Headless: true})
	provider := forwardingProvider(t, desktop, "https://fixture.invalid/v1")
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name = protocol.NewRoleID(), "review", "Review"
	role.Model = &protocol.RoleModel{Provider: provider.ID, Model: provider.DefaultModel}
	commandFixture(t, desktop, protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: role}})
	pairDesktopFixture(t, ctx, desktop, first.Link(), link.PairingExecutor)
	initial := waitSyncState(t, desktop, first, "synced", "", "")
	commandFixture(t, desktop, protocol.Command{Kind: "remove_provider", Data: protocol.CommandRemoveProviderPayload{Provider: provider.ID, ExpectedRevision: provider.Revision}})
	pairDesktopFixture(t, ctx, desktop, second.Link(), link.PairingExecutor)
	waitSyncState(t, desktop, first, "synced", "", initial.Config)
	address, err := second.Link().Address(ctx)
	if err != nil {
		t.Fatal(err)
	}
	remote := client.New(desktop.Link().Remote(address))
	defer remote.Close()
	if err := remote.Start(ctx); err != nil {
		t.Fatal(err)
	}
	draft := protocol.DefaultProjectsDraft()
	draft.Name, draft.Path, draft.Visibility = "sync-fixture", t.TempDir(), protocol.ProjectVisibilityPrivate
	draft.Source = protocol.ProjectsSource{Kind: "local"}
	result, err := remote.Do(ctx, protocol.Command{Kind: "create_project", Data: &draft})
	project, ok := dispatchPayload[protocol.Project](result.Data)
	if err != nil || !ok {
		t.Fatalf("create: %v", err)
	}
	if _, err := remote.Do(ctx, protocol.Command{Kind: "remove_project", Data: &protocol.CommandRemoveProjectPayload{Expected: project}}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	waitSyncState(t, desktop, second, "synced", "", "")
}
