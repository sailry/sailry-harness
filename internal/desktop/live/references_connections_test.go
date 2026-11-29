package live

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	harness "github.com/sailry/sailry-harness/internal/assembly/desktop"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// testConnectionReferences covers the Databases and SSH pages of the `@`
// picker. Register it under an existing conversation test:
// t.Run("connection references", testConnectionReferences).
func testConnectionReferences(t *testing.T) {
	node, project, other := protocol.NodeID{1}, protocol.ProjectID{2}, protocol.ProjectID{3}
	global := &protocol.ConnectionSharing{Kind: "global"}
	shared := &protocol.ConnectionSharing{Kind: "projects", Data: []protocol.ProjectID{project}}
	foreign := &protocol.ConnectionSharing{Kind: "projects", Data: &[]protocol.ProjectID{other}}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = node
	file := protocol.DatabaseConnection{Kind: "sqlite", Data: protocol.DatabaseConnectionSqlitePayload{Path: "/fixture/data.db"}}
	snapshot.Databases = []protocol.DatabaseProfile{
		{ID: protocol.DatabaseID{1}, Revision: 4, Name: "billing", Sharing: global, Connection: file},
		{ID: protocol.DatabaseID{2}, Revision: 1, Name: "cache", Sharing: shared, Connection: file},
		{ID: protocol.DatabaseID{3}, Revision: 1, Name: "foreign", Sharing: foreign, Connection: file},
		{ID: protocol.DatabaseID{4}, Revision: 1, Name: "private", Connection: file},
	}
	snapshot.Ssh = []protocol.SshProfile{
		{ID: protocol.SshID{1}, Revision: 2, Name: "build", Host: "build.example", Port: 2222, Username: "ci", Authentication: protocol.SshAuthenticationPassword, Sharing: shared},
		{ID: protocol.SshID{2}, Revision: 1, Name: "foreign", Host: "other.example", Port: 22, Username: "root", Authentication: protocol.SshAuthenticationPassword, Sharing: foreign},
	}
	inProject := connectionScope{project: &project}
	billing := snapshot.Databases[0]

	t.Run("profiles follow sharing and the bound resource", func(t *testing.T) {
		names := func(scope connectionScope) string {
			text := ""
			for _, profile := range referenceDatabases(snapshot, scope) {
				text += profile.Name + " "
			}
			for _, profile := range referenceSsh(snapshot, scope) {
				text += "ssh:" + profile.Name + " "
			}
			return text
		}
		if got := names(inProject); got != "billing cache ssh:build " {
			t.Fatal("project scope", got)
		}
		if got := names(connectionScope{}); got != "billing " {
			t.Fatal("ordinary conversation sharing", got)
		}
		bound := connectionScope{project: &project, resource: &protocol.ConnectionResource{Kind: "database", Data: protocol.DatabaseID{4}}}
		if got := names(bound); got != "private " {
			t.Fatal("bound database scope", got)
		}
		host := protocol.SshID{2}
		if got := names(connectionScope{resource: &protocol.ConnectionResource{Kind: "ssh", Data: &host}}); got != "ssh:foreign " {
			t.Fatal("bound SSH scope", got)
		}
	})
	t.Run("ordinary draft submits global connection references", func(t *testing.T) {
		ordinary := connectionScope{}
		local := snapshot
		local.Ssh = append([]protocol.SshProfile{{ID: protocol.SshID{3}, Name: "shared host", Sharing: global}}, snapshot.Ssh...)
		pages := databasePageRows(referenceDatabases(local, ordinary))
		hosts := sshReferenceRows(referenceSsh(local, ordinary))
		if len(pages) != 1 || len(hosts) != 1 || hosts[0].Label != "shared host" {
			t.Fatalf("ordinary picker: databases=%v ssh=%v", pages, hosts)
		}
		id, _, ok := parseDatabasePage(pages[0].ID)
		if !ok || id != billing.ID {
			t.Fatal("ordinary picker lost the global database")
		}
		current := databaseCatalogRows(billing, nil, protocol.DatabaseCatalog{})[0]
		current.Label, current.Key = current.Insert, false
		input := conversationInput(composer.Message{Text: "inspect", References: []composer.Reference{current, hosts[0]}})
		if len(input.References) != 2 || input.References[0].Target.Kind != "database" || input.References[1].Target.Kind != "ssh" {
			t.Fatalf("ordinary draft submission: %+v", input.References)
		}
		database, parsed := detail[protocol.ConversationReferenceTargetDatabasePayload](input.References[0].Target.Data)
		if name, ok := referenceDatabaseName(local, ordinary, database.Connection); !parsed || !ok || name != billing.Name {
			t.Fatalf("ordinary database reference unavailable: %+v", input.References[0])
		}
		ssh, parsed := detail[protocol.SshID](input.References[1].Target.Data)
		if _, ok := referenceSSHEndpoint(local, ordinary, ssh); !parsed || !ok {
			t.Fatalf("ordinary SSH reference unavailable: %+v", input.References[1])
		}
	})
	t.Run("rows insert protocol targets", func(t *testing.T) {
		pages := databasePageRows(referenceDatabases(snapshot, inProject))
		if len(pages) != 2 || pages[0].Kind != composer.Page || pages[0].Source != connectionReferenceSource || pages[0].Label != "billing" {
			t.Fatalf("database pages: %+v", pages)
		}
		if id, database, ok := parseDatabasePage(pages[0].ID); !ok || id != billing.ID || database != nil {
			t.Fatal("profile page identity did not round-trip")
		}
		nested := "tenant/main"
		if id, database, ok := parseDatabasePage(databasePageID(billing.ID, &nested)); !ok || id != billing.ID || database == nil || *database != nested {
			t.Fatal("database page identity did not round-trip")
		}
		if _, _, ok := parseDatabasePage("databases"); ok {
			t.Fatal("the category page parsed as a profile page")
		}
		listed := databaseCatalogRows(billing, nil, protocol.DatabaseCatalog{Kind: "databases", Data: []string{"main", "audit"}})
		if len(listed) != 3 || listed[0].Kind != composer.Database || listed[0].Label != "reference_select_current" || !listed[0].Key || listed[0].Insert != "billing" || listed[1].Kind != composer.Page || listed[2].Label != "audit" {
			t.Fatalf("database list rows: %+v", listed)
		}
		main := "main"
		tables := databaseCatalogRows(billing, &main, protocol.DatabaseCatalog{Kind: "tables", Data: &protocol.DatabaseCatalogTablesPayload{Database: "main", Tables: []protocol.DatabaseTable{{Schema: "public", Name: "invoices"}, {Schema: "audit", Name: "invoices"}}}})
		if len(tables) != 3 || tables[0].Insert != "billing/main" || tables[1].Label != "main/invoices" || tables[1].Kind != composer.Database {
			t.Fatalf("table rows: %+v", tables)
		}
		seen := map[string]bool{}
		for _, row := range append(listed, tables...) {
			if seen[row.ID] {
				t.Fatal("sibling rows share an identity", row.ID)
			}
			seen[row.ID] = true
		}
		hosts := sshReferenceRows(referenceSsh(snapshot, inProject))
		if len(hosts) != 1 || hosts[0].Kind != composer.Location || hosts[0].Label != "build" {
			t.Fatalf("SSH rows: %+v", hosts)
		}
		current := tables[0]
		current.Label, current.Key = current.Insert, false
		input := conversationInput(composer.Message{Text: "@billing/main @main/invoices @build", References: []composer.Reference{current, tables[1], hosts[0]}})
		if len(input.References) != 3 {
			t.Fatalf("references were not submitted: %+v", input.References)
		}
		whole, ok := detail[protocol.ConversationReferenceTargetDatabasePayload](input.References[0].Target.Data)
		if !ok || input.References[0].Target.Kind != "database" || input.References[0].Label != "billing/main" || whole.Connection != billing.ID || whole.Database == nil || *whole.Database != "main" || whole.Table != nil {
			t.Fatalf("database target: %+v", input.References[0])
		}
		table, ok := detail[protocol.ConversationReferenceTargetDatabasePayload](input.References[1].Target.Data)
		if !ok || table.Table == nil || *table.Table != (protocol.DatabaseTable{Schema: "public", Name: "invoices"}) || *table.Database != "main" {
			t.Fatalf("table target: %+v", input.References[1])
		}
		ssh, ok := detail[protocol.SshID](input.References[2].Target.Data)
		if !ok || input.References[2].Target.Kind != "ssh" || ssh != (protocol.SshID{1}) {
			t.Fatalf("SSH target: %+v", input.References[2])
		}
		for index, chosen := range []composer.Reference{current, tables[1], hosts[0]} {
			restored, ok := composerReference(input.References[index])
			if !ok || restored.ID != chosen.ID || restored.Kind != chosen.Kind || restored.Label != chosen.Label {
				t.Fatalf("sent reference %d did not restore its composer identity: %+v", index, restored)
			}
		}
		if name, ok := referenceDatabaseName(snapshot, inProject, table.Connection); !ok || name != "billing" {
			t.Fatal("database reference name", name)
		}
		if endpoint, ok := referenceSSHEndpoint(snapshot, inProject, ssh); !ok || endpoint != (shell.SSHReferenceEndpoint{Username: "ci", Host: "build.example", Port: 2222}) {
			t.Fatal("SSH reference endpoint", endpoint)
		}
		if _, ok := referenceSSHEndpoint(snapshot, connectionScope{project: &other}, ssh); ok {
			t.Fatal("an unshared profile was described")
		}
	})
	t.Run("catalogs load from the captured Node per composer", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		transport := newConnectionFixtureTransport(snapshot)
		transport.catalogs[billing.ID.String()] = protocol.DatabaseCatalog{Kind: "databases", Data: []string{"main"}}
		transport.gate = make(chan struct{})
		controller := client.New(transport)
		if err := controller.Start(ctx); err != nil {
			t.Fatal(err)
		}
		defer controller.Close()
		r := &Runtime{ctx: ctx, controller: controller}
		updates := make(chan struct{}, 1)
		r.invalidate = func() {
			select {
			case updates <- struct{}{}:
			default:
			}
		}
		defer func() { cancel(); r.workers.Wait() }()
		tester := ui.NewTester(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			r.mu.Lock()
			queue := r.queue
			r.queue = nil
			r.mu.Unlock()
			for _, complete := range queue {
				complete(c)
			}
		}, 600, 400)
		tester.SetLocale("en")
		pump := func(done func() bool) {
			t.Helper()
			for !done() {
				tester.Frame()
				if done() {
					return
				}
				select {
				case <-updates:
				case <-ctx.Done():
					t.Fatal("catalog read did not settle")
				}
			}
		}
		settled := func(session string) func() bool {
			return func() bool {
				entry := r.connectionReferences[referenceCatalogKey(session, billing, nil)]
				return entry != nil && !entry.loading
			}
		}
		if rows := r.databaseReferences("first", inProject, billing, nil); rows != nil {
			t.Fatal("rows appeared before the Node answered")
		}
		if rows := r.databaseReferences("first", inProject, billing, nil); rows != nil || !transport.await(ctx, "browse_database", 1) {
			t.Fatal("a pending page was browsed twice")
		}
		var request protocol.CommandBrowseDatabasePayload
		transport.mu.Lock()
		for _, admitted := range transport.requests {
			if admitted.Command.Kind == "browse_database" {
				request, _ = detail[protocol.CommandBrowseDatabasePayload](admitted.Command.Data)
			}
		}
		transport.mu.Unlock()
		if request.Profile != billing.ID || request.ExpectedRevision != billing.Revision || request.Database != nil {
			t.Fatalf("browse request: %+v", request)
		}
		// A late answer belongs to the composer that asked for it.
		close(transport.gate)
		pump(settled("first"))
		if rows := r.databaseReferences("first", inProject, billing, nil); len(rows) != 2 || rows[1].Label != "main" {
			t.Fatalf("loaded rows: %+v", rows)
		}
		if rows := r.databaseReferences("second", inProject, billing, nil); rows != nil || !transport.await(ctx, "browse_database", 2) {
			t.Fatal("another composer reused a late answer")
		}
		pump(settled("second"))
		// Every opened picker browses again; another composer keeps its rows.
		r.resetConnectionReferences("first")
		if rows := r.databaseReferences("second", inProject, billing, nil); len(rows) != 2 || transport.count("browse_database") != 2 {
			t.Fatal("reopening one picker dropped another composer's rows")
		}
		transport.mu.Lock()
		transport.failure = protocol.ErrorCodeUnavailable
		transport.mu.Unlock()
		if rows := r.databaseReferences("first", inProject, billing, nil); rows != nil || !transport.await(ctx, "browse_database", 3) {
			t.Fatal("a reopened picker did not browse again")
		}
		pump(settled("first"))
		if rows := r.databaseReferences("first", inProject, billing, nil); rows != nil || transport.count("browse_database") != 3 {
			t.Fatal("a failed page retried without reopening the picker")
		}
	})
}

func connectionReferencesFixtureSnapshot(withProfiles bool) (protocol.Snapshot, protocol.SessionID, protocol.DatabaseProfile) {
	node, project, worktree, provider := protocol.NodeID{1}, protocol.ProjectID{2}, protocol.WorktreeID{3}, protocol.ProviderID{4}
	sessionID := protocol.SessionID{5}
	other := protocol.ProjectID{6}
	config := protocol.DefaultSessionConfig()
	config.Provider, config.Model, config.Mode, config.Permission = provider, "fixture", "code", "ask"
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = node
	snapshot.Projects = []protocol.Project{{ID: project, Name: "Workspace", Path: "/fixture/project"}}
	snapshot.Worktrees = []protocol.Worktree{{ID: worktree, Project: &project, Path: "/fixture/worktree", Main: true}}
	snapshot.Providers = []protocol.ConversationProvider{{
		ID: provider, Revision: 7, Enabled: true, Name: "Provider", Api: "responses", Authentication: "api_key",
		Models: []protocol.ConversationModel{{ID: "fixture", DefaultEffort: protocol.Effort{Kind: "default"}}},
	}}
	snapshot.Sessions = []protocol.Session{
		{ID: sessionID, Revision: 1, Worktree: worktree, Project: &project, Config: config, Roles: protocol.DefaultRoleSnapshot()},
	}
	var billing protocol.DatabaseProfile
	if withProfiles {
		global := &protocol.ConnectionSharing{Kind: "global"}
		shared := &protocol.ConnectionSharing{Kind: "projects", Data: []protocol.ProjectID{project}}
		foreign := &protocol.ConnectionSharing{Kind: "projects", Data: []protocol.ProjectID{other}}
		file := protocol.DatabaseConnection{Kind: "sqlite", Data: protocol.DatabaseConnectionSqlitePayload{Path: "/fixture/data.db"}}
		billing = protocol.DatabaseProfile{ID: protocol.DatabaseID{1}, Revision: 4, Name: "billing", Sharing: global, Connection: file}
		snapshot.Databases = []protocol.DatabaseProfile{
			billing,
			{ID: protocol.DatabaseID{2}, Revision: 1, Name: "cache", Sharing: shared, Connection: file},
			{ID: protocol.DatabaseID{3}, Revision: 1, Name: "foreign", Sharing: foreign, Connection: file},
			{ID: protocol.DatabaseID{4}, Revision: 1, Name: "private", Connection: file},
		}
		snapshot.Ssh = []protocol.SshProfile{
			{ID: protocol.SshID{1}, Revision: 2, Name: "build", Host: "build.example", Port: 2222, Username: "ci", Authentication: protocol.SshAuthenticationPassword, Sharing: shared},
			{ID: protocol.SshID{2}, Revision: 1, Name: "foreign", Host: "other.example", Port: 22, Username: "root", Authentication: protocol.SshAuthenticationPassword, Sharing: foreign},
		}
	}
	return snapshot, sessionID, billing
}

func TestConnectionReferencesFollowAssembly(t *testing.T) {
	hasRef := func(refs []composer.Reference, id string) bool {
		return slices.ContainsFunc(refs, func(ref composer.Reference) bool { return ref.ID == id })
	}
	hasConnGroup := func(refs []composer.Reference) bool {
		return slices.ContainsFunc(refs, func(ref composer.Reference) bool { return ref.Group == "reference_group_connections" })
	}

	for _, variant := range []struct {
		name               string
		assembly           func() shell.Assembly
		withProfiles       bool
		wantDatabases, ssh bool
	}{
		{name: "empty assembly with profiles", assembly: func() shell.Assembly { return shell.Assembly{} }, withProfiles: true},
		{name: "empty assembly with empty snapshot", assembly: func() shell.Assembly { return shell.Assembly{} }},
		{name: "Harness assembly with profiles", assembly: harness.Harness, withProfiles: true},
		{
			name: "databases only",
			assembly: func() shell.Assembly {
				return shell.Assemble(func(a *shell.Assembly) { a.RegisterComposerReference(shell.ComposerReferenceDatabases) })
			},
			withProfiles:  true,
			wantDatabases: true,
		},
		{
			name: "ssh only",
			assembly: func() shell.Assembly {
				return shell.Assemble(func(a *shell.Assembly) { a.RegisterComposerReference(shell.ComposerReferenceSSH) })
			},
			withProfiles: true,
			ssh:          true,
		},
		{
			name: "both registered",
			assembly: func() shell.Assembly {
				return shell.Assemble(func(a *shell.Assembly) {
					a.RegisterComposerReference(shell.ComposerReferenceDatabases)
					a.RegisterComposerReference(shell.ComposerReferenceSSH)
				})
			},
			withProfiles:  true,
			wantDatabases: true,
			ssh:           true,
		},
	} {
		t.Run(variant.name, func(t *testing.T) {
			snapshot, sessionID, billing := connectionReferencesFixtureSnapshot(variant.withProfiles)
			browseCalls := 0
			transport := &conversationTestTransport{snapshot: snapshot}
			transport.handle = func(request protocol.Request) (link.Response, bool) {
				switch request.Command.Kind {
				case "browse_database":
					browseCalls++
					return link.Response{Output: protocol.Output{
						Kind: "database_outcome",
						Data: protocol.DatabaseOutcome{Kind: "catalog", Data: protocol.DatabaseCatalog{Kind: "databases", Data: []string{"main"}}},
					}}, true
				default:
					return link.Response{}, false
				}
			}
			transport.conversation = protocol.DefaultConversationSnapshot()
			transport.conversation.Node = snapshot.Node
			transport.conversation.Page.Session, transport.conversation.Page.Revision = sessionID, 1
			controller := client.New(transport)
			if err := controller.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			defer controller.Close()

			r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "preferences.json")), variant.assembly())
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()

			cv := &viewmodel.Conversation{Node: snapshot.Node.String(), ID: sessionID.String()}
			comp := r.App.Composer(cv.ID)
			var ctx *composer.Context
			tester := ui.NewTesterWith(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				r.drain(c)
				var actions shell.ConversationActions
				ctx, actions = r.conversation(c, cv, comp)
				ui.Column(c).Fill().Justify(ui.End).Children(func() {
					composer.View(c, comp, ctx, actions)
				})
				r.afterFrame()
			}, 720, 520, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
			tester.SetLocale("en")
			tester.SetScale(0.125)

			settle := func() {
				for range 4 {
					r.workers.Wait()
					tester.Frame()
				}
			}
			settle()

			if got := hasRef(ctx.References, "databases"); got != variant.wantDatabases {
				t.Fatalf("databases ref = %v, want %v: %+v", got, variant.wantDatabases, ctx.References)
			}
			if got := hasRef(ctx.References, "ssh"); got != variant.ssh {
				t.Fatalf("ssh ref = %v, want %v: %+v", got, variant.ssh, ctx.References)
			}
			if got := hasConnGroup(ctx.References); got != (variant.wantDatabases || variant.ssh) {
				t.Fatalf("connections group = %v, want %v: %+v", got, variant.wantDatabases || variant.ssh, ctx.References)
			}
			if len(ctx.References) == 0 {
				t.Fatal("composer references were empty")
			}
			firstPtr := &ctx.References[0]
			for range 3 {
				tester.Frame()
				r.workers.Wait()
				if &ctx.References[0] != firstPtr {
					t.Fatal("unchanged frame rebuilt composer references slice")
				}
			}

			// Open the @ picker and verify visible options and interactive browsing.
			if err := tester.Click(i18n.In("en", "composer")); err != nil {
				t.Fatal(err)
			}
			tester.Type("@")
			settle()
			_, hasDBOption := tester.AccessByRole(ui.RoleOption, i18n.In("en", "reference_databases"))
			_, hasSSHOption := tester.AccessByRole(ui.RoleOption, i18n.In("en", "reference_ssh"))
			hasGroupHeading := tester.HasText(i18n.In("en", "reference_group_connections"))
			if hasDBOption != variant.wantDatabases || hasSSHOption != variant.ssh || hasGroupHeading != (variant.wantDatabases || variant.ssh) {
				t.Fatalf("picker options db=%v ssh=%v group=%v, want db=%v ssh=%v (texts=%q)",
					hasDBOption, hasSSHOption, hasGroupHeading, variant.wantDatabases, variant.ssh, tester.Texts())
			}

			if variant.wantDatabases && variant.withProfiles {
				if err := tester.Click(i18n.In("en", "reference_databases")); err != nil {
					t.Fatal(err)
				}
				settle()
				if _, ok := tester.AccessByRole(ui.RoleOption, billing.Name); !ok {
					t.Fatalf("global database %q not listed: %q", billing.Name, tester.Texts())
				}
				if _, ok := tester.AccessByRole(ui.RoleOption, "cache"); !ok {
					t.Fatalf("project-shared database not listed: %q", tester.Texts())
				}
				if _, ok := tester.AccessByRole(ui.RoleOption, "foreign"); ok {
					t.Fatalf("foreign database leaked into picker: %q", tester.Texts())
				}
				if _, ok := tester.AccessByRole(ui.RoleOption, "private"); ok {
					t.Fatalf("private database leaked into picker: %q", tester.Texts())
				}
				if err := tester.Click(billing.Name); err != nil {
					t.Fatal(err)
				}
				settle()
				if browseCalls == 0 {
					t.Fatal("browsing a database profile did not dispatch browse_database")
				}
				if _, ok := tester.AccessByRole(ui.RoleOption, "main"); !ok {
					t.Fatalf("browsed database child %q not listed: %q", "main", tester.Texts())
				}
			} else if browseCalls != 0 {
				t.Fatalf("browse_database ran %d times without databases enabled", browseCalls)
			}

			if variant.ssh && variant.withProfiles {
				comp.Draft = ""
				comp.References = nil
				settle()
				if err := tester.Click(i18n.In("en", "composer")); err != nil {
					t.Fatal(err)
				}
				tester.Type("@")
				settle()
				if err := tester.Click(i18n.In("en", "reference_ssh")); err != nil {
					t.Fatal(err)
				}
				settle()
				if _, ok := tester.AccessByRole(ui.RoleOption, "build"); !ok {
					t.Fatalf("project-shared SSH profile not listed: %q", tester.Texts())
				}
				if _, ok := tester.AccessByRole(ui.RoleOption, "foreign"); ok {
					t.Fatalf("foreign SSH profile leaked into picker: %q", tester.Texts())
				}
				if err := tester.Click("build"); err != nil {
					t.Fatal(err)
				}
				settle()
				if len(comp.References) != 1 || comp.References[0].ID != sshReferencePrefix+(protocol.SshID{1}).String() {
					t.Fatalf("SSH selection did not insert expected reference: %+v", comp.References)
				}
			}
		})
	}
}

func TestConnectionReferencesLegacyPluginFallback(t *testing.T) {
	snapshot, sessionID, billing := connectionReferencesFixtureSnapshot(true)
	dbPkg := protocol.DefaultPluginSummary()
	dbPkg.Name, dbPkg.Revision, dbPkg.Digest, dbPkg.Enabled = "databases", 1, "db-digest", true
	sshPkg := protocol.DefaultPluginSummary()
	sshPkg.Name, sshPkg.Revision, sshPkg.Digest, sshPkg.Enabled = "ssh", 1, "ssh-digest", true
	desktopPkg := protocol.DefaultPluginSummary()
	desktopPkg.Name, desktopPkg.Revision, desktopPkg.Digest, desktopPkg.Enabled = "desktop-only", 1, "desk-digest", true
	incompatPkg := protocol.DefaultPluginSummary()
	incompatPkg.Name, incompatPkg.Revision, incompatPkg.Digest, incompatPkg.Enabled = "broken", 1, "broken-digest", true
	incompatPkg.Compatibility.Kind = "incompatible"

	transport := &conversationTestTransport{snapshot: snapshot}
	transport.conversation = protocol.DefaultConversationSnapshot()
	transport.conversation.Node = snapshot.Node
	transport.conversation.Page.Session, transport.conversation.Page.Revision = sessionID, 1
	controller := client.New(transport)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer controller.Close()

	// Bare Harness assembly: no native database or SSH modules registered.
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "preferences.json")), shell.Assembly{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if r.packages == nil {
		r.packages = newPackageState()
	}

	cv := &viewmodel.Conversation{Node: snapshot.Node.String(), ID: sessionID.String()}
	comp := r.App.Composer(cv.ID)
	var ctx *composer.Context
	tester := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		r.drain(c)
		ctx, _ = r.conversation(c, cv, comp)
		r.afterFrame()
	}, 640, 400)
	tester.SetLocale("en")

	hasRef := func(id string) bool {
		return slices.ContainsFunc(ctx.References, func(ref composer.Reference) bool { return ref.ID == id })
	}
	refresh := func(plugins []protocol.PluginSummary) {
		transport.mu.Lock()
		transport.snapshot.Cursor++
		transport.snapshot.Plugins = plugins
		transport.mu.Unlock()
		if err := controller.Refresh(t.Context()); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
		r.workers.Wait()
		tester.Frame()
	}

	// Desktop-scoped or incompatible plugins must not enable connection mentions.
	r.packages.infos[desktopPkg.Name] = protocol.PluginInfo{
		Summary:   desktopPkg,
		Extension: &protocol.PluginExtension{Scope: protocol.PluginScopeDesktop, Actions: []protocol.PluginAction{protocol.PluginActionReadDatabases, protocol.PluginActionReadSsh}},
	}
	r.packages.infos[incompatPkg.Name] = protocol.PluginInfo{
		Summary:   incompatPkg,
		Extension: &protocol.PluginExtension{Scope: protocol.PluginScopeHost, Actions: []protocol.PluginAction{protocol.PluginActionReadDatabases, protocol.PluginActionReadSsh}},
	}
	refresh([]protocol.PluginSummary{desktopPkg, incompatPkg})
	if hasRef("databases") || hasRef("ssh") {
		t.Fatalf("desktop-scoped or incompatible plugin leaked connection mentions: %+v", ctx.References)
	}

	// Enabled compatible host-scoped databases plugin exposes only Databases.
	r.packages.infos[dbPkg.Name] = protocol.PluginInfo{
		Summary:   dbPkg,
		Extension: &protocol.PluginExtension{Scope: protocol.PluginScopeHost, Actions: []protocol.PluginAction{protocol.PluginActionReadDatabases}},
	}
	refresh([]protocol.PluginSummary{dbPkg})
	if !hasRef("databases") || hasRef("ssh") {
		t.Fatalf("databases plugin mentions: db=%v ssh=%v", hasRef("databases"), hasRef("ssh"))
	}
	// Seed a settled catalog entry to confirm disabling the plugin clears it.
	r.connectionReferences = map[string]*referenceCatalog{
		referenceCatalogKey(cv.ID, billing, nil): {loading: false, catalog: &protocol.DatabaseCatalog{Kind: "databases", Data: []string{"main"}}},
	}

	// Enabled compatible host-scoped SSH plugin exposes only SSH.
	r.packages.infos[sshPkg.Name] = protocol.PluginInfo{
		Summary:   sshPkg,
		Extension: &protocol.PluginExtension{Scope: protocol.PluginScopeHost, Actions: []protocol.PluginAction{protocol.PluginActionReadSsh}},
	}
	disabledDB := dbPkg
	disabledDB.Enabled = false
	r.packages.infos[dbPkg.Name] = protocol.PluginInfo{
		Summary:   disabledDB,
		Extension: &protocol.PluginExtension{Scope: protocol.PluginScopeHost, Actions: []protocol.PluginAction{protocol.PluginActionReadDatabases}},
	}
	refresh([]protocol.PluginSummary{disabledDB, sshPkg})
	if hasRef("databases") || !hasRef("ssh") {
		t.Fatalf("ssh-only plugin mentions: db=%v ssh=%v", hasRef("databases"), hasRef("ssh"))
	}
	if len(r.connectionReferences) != 0 {
		t.Fatalf("disabling databases plugin retained settled database catalogs: %+v", r.connectionReferences)
	}

	// Disabling all connection plugins removes both and clears cached connReferences.
	disabledSSH := sshPkg
	disabledSSH.Enabled = false
	r.packages.infos[sshPkg.Name] = protocol.PluginInfo{
		Summary:   disabledSSH,
		Extension: &protocol.PluginExtension{Scope: protocol.PluginScopeHost, Actions: []protocol.PluginAction{protocol.PluginActionReadSsh}},
	}
	refresh([]protocol.PluginSummary{disabledDB, disabledSSH})
	if hasRef("databases") || hasRef("ssh") {
		t.Fatalf("disabled plugins kept connection mentions: %+v", ctx.References)
	}
	if catalog := r.composerCatalogs[cv.ID]; catalog != nil && (catalog.connRefKey.valid || catalog.connReferences != nil) {
		t.Fatalf("disabling all connection plugins retained cached connReferences: %+v", catalog)
	}
}

func TestHistoricalConnectionReferencesRemainDecodableWithoutModules(t *testing.T) {
	snapshot, sessionID, billing := connectionReferencesFixtureSnapshot(true)
	r := pluginViewFixture(t, &pluginViewTestNode{snapshot: snapshot})
	r.App = shell.NewLiveWithAssembly(r.App.Data, shell.Assembly{})
	r.App.Data.Unassigned = append(r.App.Data.Unassigned, &viewmodel.Conversation{ID: sessionID.String(), Node: snapshot.Node.String()})

	turn := protocol.TurnID{9}
	dbRef := protocol.ConversationReference{
		Label: "billing/main",
		Target: protocol.ConversationReferenceTarget{
			Kind: "database",
			Data: protocol.ConversationReferenceTargetDatabasePayload{Connection: billing.ID, Database: new("main")},
		},
	}
	sshRef := protocol.ConversationReference{
		Label:  "build",
		Target: protocol.ConversationReferenceTarget{Kind: "ssh", Data: protocol.SshID{1}},
	}
	page := protocol.ConversationPage{
		Session: sessionID,
		Entries: []protocol.ConversationEntry{{
			ID: "e1", Turn: turn, Author: "user",
			Parts: []protocol.ConversationPart{
				{Kind: "reference", Data: dbRef},
				{Kind: "reference", Data: sshRef},
			},
		}},
	}
	refs := r.conversationReferences(sessionID.String(), page)[turn.String()]
	if len(refs) != 2 || refs[0].Label != "billing/main" || refs[0].TypeKey != "reference_databases" ||
		refs[1].Label != "build" || refs[1].TypeKey != "reference_ssh" {
		t.Fatalf("historical references did not decode safely without modules: %+v", refs)
	}
	// Clicking a historical reference when the module is absent must fail closed cleanly.
	refs[0].Open()
	refs[1].Open()
	tester := ui.NewTester(func(c *ui.Context) {
		r.mu.Lock()
		pending := r.queue
		r.queue = nil
		r.mu.Unlock()
		for _, run := range pending {
			run(c)
		}
		kit.ToastHost(c)
	}, 400, 240)
	tester.SetLocale("en")
	tester.Frame()
}
