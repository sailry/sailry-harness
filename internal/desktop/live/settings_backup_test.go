package live

import (
	"encoding/json"
	"errors"
	desktop "github.com/sailry/sailry-harness/internal/desktop/testassembly"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestBackupScheduleEditsOutlivePage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, _, drain := instructionsCloseFixture(t)
		r.backupSettings.shown = r
		r.acceptBackupSettings(protocol.BackupSettings{Revision: 7, Keep: 3})
		source.respond = func(request protocol.Request) link.Response {
			update, _ := detail[protocol.BackupUpdate](request.Command.Data)
			value := update.Settings
			value.Revision++
			return link.Response{Output: protocol.Output{Kind: "backup_settings", Data: value}}
		}
		model := r.backupModel()
		model.Draft.Schedule = true
		r.editBackupSchedule(true)
		drain()
		if !model.Saved.Schedule || model.Revision != 8 {
			t.Fatal("the switch waited for another frame")
		}
		model.Draft.Timezone = "Asia/Tokyo"
		r.editBackupSchedule(false)
		time.Sleep(200 * time.Millisecond)
		model.Draft.Timezone = "Asia/Shanghai"
		r.editBackupSchedule(false)
		r.App.Settings.Open(settings.General)
		time.Sleep(backupScheduleDelay - time.Millisecond)
		drain()
		if n := len(source.sent("save_backup_settings")); n != 1 {
			t.Fatalf("early writes: %d", n)
		}
		time.Sleep(time.Millisecond)
		drain()
		if model.Saved.Timezone != "Asia/Shanghai" || model.Revision != 9 || r.backupSettings.saved.Keep != 3 {
			t.Fatalf("incorrect schedule after leaving: %+v", model.Saved)
		}
		model.Draft.Timezone = "Europe/Berlin"
		r.editBackupSchedule(false)
		var settled []bool
		if !r.FlushEdits(func(ok bool) { settled = append(settled, ok) }) {
			t.Fatal("close did not wait for schedule save")
		}
		drain()
		time.Sleep(backupScheduleDelay)
		drain()
		if !slices.Equal(settled, []bool{true}) || model.Saved.Timezone != "Europe/Berlin" || len(source.sent("save_backup_settings")) != 3 {
			t.Fatalf("unexpected close results: %v, %+v", settled, model.Saved)
		}
	})
}

func TestBackupScheduleEditRecoversAfterFailedRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, _, drain := instructionsCloseFixture(t)
		r.backupSettings.shown = r
		r.acceptBackupSettings(protocol.BackupSettings{Revision: 7, Keep: 3})
		model := r.backupModel()
		source.respond = func(request protocol.Request) link.Response {
			if request.Command.Kind == "read_backup_settings" {
				if len(source.sent("read_backup_settings")) <= 2 {
					return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "read failed"}}
				}
				return link.Response{Output: protocol.Output{Kind: "backup_settings", Data: protocol.BackupSettings{Revision: 8, Keep: 14}}}
			}
			update, _ := detail[protocol.BackupUpdate](request.Command.Data)
			value := update.Settings
			value.Revision++
			return link.Response{Output: protocol.Output{Kind: "backup_settings", Data: value}}
		}
		settle := func() {
			for range 4 {
				drain()
				drainRuntimeQueue(r, nil)
				r.saveBackupSchedule()
			}
		}
		r.readBackupSettings()
		settle()
		if !r.backupSettings.failed || len(source.sent("read_backup_settings")) != 1 {
			t.Fatal("failed refresh should wait for an edit")
		}
		model.Draft.Schedule = true
		r.editBackupSchedule(true)
		settle()
		if !model.Draft.Schedule || len(source.sent("read_backup_settings")) != 2 || len(source.sent("save_backup_settings")) != 0 {
			t.Fatal("expected one retry and no write against stale settings")
		}
		model.Draft.Timezone = "Asia/Tokyo"
		r.editBackupSchedule(false)
		time.Sleep(backupScheduleDelay)
		settle()
		writes := source.sent("save_backup_settings")
		if len(writes) != 1 || !model.Saved.Schedule || model.Saved.Timezone != "Asia/Tokyo" || model.Revision != 9 || r.backupSettings.schedule != nil {
			t.Fatalf("schedule did not recover: %d writes, %+v", len(writes), model)
		}
		update, _ := detail[protocol.BackupUpdate](writes[0].Data)
		if update.Settings.Revision != 8 || update.Settings.Keep != 14 {
			t.Fatalf("save did not use the refreshed base: %+v", update.Settings)
		}
	})
}

func TestBackupScheduleRefusedAndNormalized(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, _, drain := instructionsCloseFixture(t)
		r.backupSettings.shown = r
		r.acceptBackupSettings(protocol.BackupSettings{Revision: 7})
		model := r.backupModel()
		source.respond = func(protocol.Request) link.Response {
			return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeRevisionConflict, Message: "changed"}}
		}
		model.Draft.Schedule, model.Draft.Timezone = true, "Asia/Tokyo"
		r.editBackupSchedule(true)
		drain()
		r.acceptBackupSettings(protocol.BackupSettings{Revision: 8, Keep: 14})
		r.saveBackupSchedule()
		drain()
		if model.Draft.Timezone != "Asia/Tokyo" || model.Saved.Schedule || len(source.sent("save_backup_settings")) != 1 {
			t.Fatalf("refused draft was lost or replayed: %+v", model)
		}
		source.respond = func(request protocol.Request) link.Response {
			update, _ := detail[protocol.BackupUpdate](request.Command.Data)
			value := update.Settings
			value.Revision++
			value.Schedule.Timezone = "UTC"
			return link.Response{Output: protocol.Output{Kind: "backup_settings", Data: value}}
		}
		model.Draft.Timezone = "Etc/UTC"
		r.editBackupSchedule(true)
		drain()
		r.saveBackupSchedule()
		drain()
		if model.Draft.Timezone != "UTC" || model.Revision != 9 || model.Saved.Keep != 14 || len(source.sent("save_backup_settings")) != 2 || r.FlushEdits(nil) {
			t.Fatalf("canonical schedule was not accepted once: %+v", model)
		}
	})
}

func TestManagedSystemSettings(t *testing.T) {
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, desktop.Full())
	app.Page = shell.SettingsPage
	var owners [2]*Runtime
	var transports [2]*conversationTestTransport
	for index := range owners {
		snapshot := protocol.DefaultSnapshot()
		snapshot.Node = protocol.NodeID{byte(index + 1)}
		snapshot.User = &protocol.User{ID: protocol.UserID{byte(index + 1)}, Administrator: index == 0, State: "active"}
		snapshot.Sessions = []protocol.Session{{ID: protocol.NewSessionID(), Revision: uint64(index + 1)}}
		transport := &conversationTestTransport{snapshot: snapshot}
		transports[index] = transport
		controller := client.New(transport)
		if err := controller.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { controller.Close() })
		owners[index] = &Runtime{ctx: t.Context(), App: app, controller: controller, busy: map[string]bool{}, uncertain: map[string]protocol.Request{}}
		transport.handle = func(request protocol.Request) (link.Response, bool) {
			out := func(kind string, value any) (link.Response, bool) {
				return link.Response{Output: protocol.Output{Kind: kind, Data: value}}, true
			}
			switch request.Command.Kind {
			case "read_backup_settings":
				return out("backup_settings", protocol.BackupSettings{Revision: 10, Local: &protocol.BackupLocal{Directory: "/backups/local", Enabled: true}})
			case "archive_sessions":
				return out("sessions_archived", snapshot.Sessions)
			}
			return link.Response{}, false
		}
	}
	root, remote := owners[0], owners[1]
	remote.parent = root
	remoteID := remote.controller.Target().String()
	root.bindings = map[string]*Runtime{remoteID: remote}
	m := app.Settings
	tester := mountRuntimeTest(t, func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		runtimeTestFrame(func() {
			root.mu.Lock()
			queue := root.queue
			root.queue = nil
			root.mu.Unlock()
			for _, finish := range queue {
				finish(c)
			}
			root.backupSettingsFrame(c)
		})
	}, 640, 480, 1, "", ui.TesterOptions{})
	settle := func() {
		for range 4 {
			tester.Frame()
			root.workers.Wait()
			remote.workers.Wait()
		}
	}
	requests := func(index int, kind string) []protocol.Request {
		transport := transports[index]
		transport.mu.Lock()
		defer transport.mu.Unlock()
		var selected []protocol.Request
		for _, request := range transport.requests {
			if request.Command.Kind == kind {
				selected = append(selected, request)
			}
		}
		return selected
	}

	m.ManagedNode = remoteID
	settle()

	m.Open(settings.Backup)
	settle()
	if a := m.BackupActions; a.Status != "permission_denied" || a.ArchiveUnavailable || a.Restartable || m.Sessions != 1 || len(requests(1, "read_backup_settings")) != 0 {
		t.Fatalf("backup authorization and session scope were mixed: %q, sessions %d", a.Status, m.Sessions)
	}
	m.BackupActions.ArchiveAll()
	settle()
	received := requests(1, "archive_sessions")
	if len(received) != 1 || len(requests(0, "archive_sessions")) != 0 {
		t.Fatalf("archive ran against the wrong Node: %+v", received)
	}
	archived, _ := detail[protocol.CommandArchiveSessionsPayload](received[0].Command.Data)
	session := transports[1].snapshot.Sessions[0]
	if !slices.Equal(archived.Expected, []protocol.SessionRevision{{Session: session.ID, Revision: session.Revision}}) {
		t.Fatalf("archive captured the wrong sessions: %+v", archived.Expected)
	}
	m.ManagedNode = "missing-host"
	settle()
	if m.BackupActions.Status != "connections_offline" || !m.BackupActions.ArchiveUnavailable || m.Sessions != 0 {
		t.Fatal("missing Host retained the previous settings actions")
	}
	m.ManagedNode = ""
	settle()
	if m.BackupActions.Status != "" || m.Backup.Saved.Directory != "/backups/local" || m.Backup.Revision != 10 || len(requests(0, "read_backup_settings")) != 1 {
		t.Fatalf("returning to this device loaded the wrong backup settings: %+v", m.Backup)
	}
}

// checkBackupSettingsHelpers covers the page's projection of a Node's
// backup settings and the requests its drafts become.
func checkBackupSettingsHelpers(t *testing.T) {
	t.Helper()
	empty := protocol.BackupSettings{Revision: 1}
	if target := backupTarget(empty); target.Tab != 0 || target.Prefix != "sailry-backups" || target.Timezone != "UTC" || target.Time.Hour() != 3 || target.Schedule || target.PassphraseSet {
		t.Errorf("unconfigured target = %+v", target)
	}
	saved := protocol.BackupSettings{Revision: 7, CredentialsConfigured: true, PassphraseConfigured: true, OnlineEnabled: true,
		Destination: &protocol.BackupDestination{Kind: protocol.BackupKindS3, Endpoint: "https://s3.example.com", Root: "backups", Bucket: "profile", Region: "auto"},
		Local:       &protocol.BackupLocal{Directory: "/srv/backups"},
		Schedule:    &protocol.BackupSchedule{Enabled: true, Timezone: "Asia/Shanghai", Hour: 4, Minute: 30}}
	target := backupTarget(saved)
	want := settings.BackupTarget{Tab: 1, Endpoint: "https://s3.example.com", Prefix: "backups", Bucket: "profile", Region: "auto", Directory: "/srv/backups",
		Schedule: true, Time: target.Time, Timezone: "Asia/Shanghai", PassphraseSet: true, CredentialsSet: true}
	if target != want || target.Time.Hour() != 4 || target.Time.Minute() != 30 {
		t.Errorf("target = %+v", target)
	}
	local := saved
	local.OnlineEnabled, local.Local = false, &protocol.BackupLocal{Directory: "/srv/backups", Enabled: true}
	if backupStorageTab(local) != 2 {
		t.Error("a local-only target is not the local tab")
	}

	// An untouched draft closes without a request; each edit is one.
	if backupStorageDirty(target, saved) {
		t.Error("the saved target reads as dirty")
	}
	for name, edit := range map[string]func(*settings.BackupTarget){
		"endpoint":    func(x *settings.BackupTarget) { x.Endpoint = "https://other.example.com" },
		"tab":         func(x *settings.BackupTarget) { x.Tab = 2 },
		"secret":      func(x *settings.BackupTarget) { x.Secret = "typed" },
		"passphrase":  func(x *settings.BackupTarget) { x.Passphrase, x.Confirm = "new passphrase", "new passphrase" },
		"credentials": func(x *settings.BackupTarget) { x.CredentialsSet = false },
		"directory":   func(x *settings.BackupTarget) { x.Directory = "" },
	} {
		draft := target
		edit(&draft)
		if !backupStorageDirty(draft, saved) {
			t.Errorf("%s edit reads as clean", name)
		}
	}

	// Blank secrets keep the stored ones, typed ones replace them, and
	// the schedule is left as saved.
	kind := func(update protocol.BackupUpdate) [4]string {
		return [4]string{update.Identity.Kind, update.Secret.Kind, update.SessionToken.Kind, update.Passphrase.Kind}
	}
	draft := target
	draft.Endpoint, draft.Secret, draft.Passphrase = " https://other.example.com ", "typed", "new passphrase"
	draft.Schedule = false
	update := backupStorageUpdate(draft, saved)
	if kind(update) != [4]string{"keep", "replace", "keep", "replace"} || update.Settings.Revision != 7 ||
		update.Settings.Destination.Endpoint != "https://other.example.com" || update.Settings.Destination.Kind != protocol.BackupKindS3 ||
		!update.Settings.OnlineEnabled || update.Settings.Local == nil || update.Settings.Local.Enabled || !reflect.DeepEqual(update.Settings.Schedule, saved.Schedule) {
		t.Errorf("storage update = %+v", update)
	}
	if secret, ok := update.Secret.Data.(protocol.Secret); !ok || secret.Expose() != "typed" {
		t.Errorf("secret update = %#v", update.Secret.Data)
	}
	if saved.Destination.Endpoint != "https://s3.example.com" {
		t.Error("the update changed the saved settings")
	}
	// Cleared credentials are removed; WebDAV never keeps a session token.
	draft = target
	draft.Tab, draft.CredentialsSet = 0, false
	if update = backupStorageUpdate(draft, saved); kind(update) != [4]string{"clear", "clear", "clear", "keep"} || update.Settings.Destination.Kind != protocol.BackupKindWebdav {
		t.Errorf("cleared update = %+v", update)
	}
	// The local folder alone turns the online target off and keeps it stored.
	draft = target
	draft.Tab = 2
	if update = backupStorageUpdate(draft, saved); update.Settings.OnlineEnabled || update.Settings.Local == nil || !update.Settings.Local.Enabled ||
		!reflect.DeepEqual(update.Settings.Destination, saved.Destination) {
		t.Errorf("local update = %+v", update)
	}
	// The schedule is saved alone with every secret kept, and the request
	// carries no secret.
	schedule := backupScheduleUpdate(backupSchedule{enabled: true, hour: 23, minute: 5, timezone: "Europe/Berlin"}, saved)
	if kind(schedule) != [4]string{"keep", "keep", "keep", "keep"} || *schedule.Settings.Schedule != (protocol.BackupSchedule{Enabled: true, Timezone: "Europe/Berlin", Hour: 23, Minute: 5}) ||
		saved.Schedule.Hour != 4 || !reflect.DeepEqual(schedule.Settings.Destination, saved.Destination) {
		t.Errorf("schedule update = %+v", schedule)
	}
	if encoded, err := json.Marshal(protocol.Command{Kind: "save_backup_settings", Data: schedule}); err != nil || strings.Contains(string(encoded), "replace") {
		t.Errorf("schedule request = %s, %v", encoded, err)
	}
	// Retention is saved alone too; the Node's record of its last backup is
	// shown with the problem a failure's code stands for.
	if retention := backupKeepUpdate(7, saved); kind(retention) != [4]string{"keep", "keep", "keep", "keep"} || retention.Settings.Keep != 7 ||
		retention.Settings.Revision != 7 || saved.Keep != 0 || !reflect.DeepEqual(retention.Settings.Schedule, saved.Schedule) {
		t.Errorf("retention update = %+v", retention)
	}
	denied := protocol.ErrorCodePermissionDenied
	ended := saved
	ended.Keep, ended.Last = 14, &protocol.BackupOutcome{FinishedMs: 1_700_000_000_000, Error: &denied, Reason: "backup folder is not writable"}
	if got := backupTarget(ended); got.Keep != 14 || got.Last != (settings.BackupLast{At: time.UnixMilli(1_700_000_000_000), Problem: "backup_denied", Reason: "backup folder is not writable"}) {
		t.Errorf("failed backup = %+v", got.Last)
	}
	ended.Last = &protocol.BackupOutcome{FinishedMs: 1_700_000_000_000, Skipped: 3}
	if got := backupTarget(ended).Last; got.Problem != "" || got.Skipped != 3 || got.At.IsZero() {
		t.Errorf("finished backup = %+v", got)
	}
	edited := target
	edited.Time, edited.Timezone = time.Date(2026, 1, 1, 23, 5, 0, 0, time.Local), " Europe/Berlin "
	if got := backupScheduleOf(edited); got != (backupSchedule{enabled: true, hour: 23, minute: 5, timezone: "Europe/Berlin"}) {
		t.Errorf("schedule draft = %+v", got)
	}
	if backupPassphrase("") != nil || backupPassphrase("typed").Expose() != "typed" {
		t.Error("restore passphrase is wrong")
	}

	// Stored backups name the copies they can be restored from.
	records := backupRecords(protocol.BackupPage{Records: []protocol.BackupRecord{{ID: "a", CreatedMs: 1_700_000_000_000, SizeBytes: 5}, {ID: "b"}},
		Locations: map[string]protocol.BackupLocations{"a": {Local: true}}})
	if len(records) != 2 || !records[0].Local || records[0].Online || records[1].Local || !records[1].Online ||
		records[0].Size != 5 || !records[0].Created.Equal(time.UnixMilli(1_700_000_000_000)) {
		t.Errorf("records = %+v", records)
	}

	// Sessions: delegated ones follow their parents and are never named.
	finished := int64(1_700_000_000_000)
	delegation := &protocol.Delegation{}
	first, second, third, fourth := protocol.NewSessionID(), protocol.NewSessionID(), protocol.NewSessionID(), protocol.NewSessionID()
	sessions := []protocol.Session{
		{ID: first, Revision: 2},
		{ID: second, Revision: 3, Archived: true, Activity: protocol.ActivitySummary{Title: "Archived", Run: &protocol.ConversationRun{FinishedMs: &finished}}},
		{ID: third, Revision: 4, Archived: true, Project: &protocol.ProjectID{1}},
		{ID: fourth, Revision: 5, Delegation: &delegation},
	}
	archived, active := backupSessions(sessions, "Untitled")
	if active != 1 || len(archived) != 2 || archived[0].ID != second.String() || archived[0].Title != "Archived" || !archived[0].At.Equal(time.UnixMilli(finished)) ||
		archived[1].Title != "Untitled" || !archived[1].At.IsZero() || !archived[0].Private || archived[1].Private {
		t.Errorf("sessions = %+v, %d", archived, active)
	}
	if got := backupRevisions(sessions, false); !reflect.DeepEqual(got, []protocol.SessionRevision{{Session: first, Revision: 2}}) {
		t.Errorf("archive revisions = %+v", got)
	}
	if got := backupRevisions(sessions, true); len(got) != 3 || got[2].Session != third {
		t.Errorf("remove revisions = %+v", got)
	}
	if got := backupRevisions(nil, true); got == nil || len(got) != 0 {
		t.Errorf("empty revisions = %#v", got)
	}

	// Failure, conflict and uncertain outcomes are distinct toasts.
	fault := func(code protocol.ErrorCode) error { return &link.FaultError{Fault: protocol.Fault{Code: code}} }
	partial := func(code protocol.ErrorCode) *protocol.Fault {
		return &protocol.Fault{Code: code, Details: &protocol.FaultDetails{Kind: "backup_partial", Data: protocol.FaultDetailsBackupPartialPayload{}}}
	}
	for _, test := range []struct {
		err      error
		outcome  kit.Outcome
		key      string
		sessions bool
	}{
		{fault(protocol.ErrorCodeRevisionConflict), kit.Conflict, "backup_conflict", false},
		{fault(protocol.ErrorCodeConflict), kit.Conflict, "backup_conflict", false},
		{fault(protocol.ErrorCodeInvalidRequest), kit.Failed, "backup_invalid", false},
		{fault(protocol.ErrorCodePermissionDenied), kit.Failed, "backup_denied", false},
		{fault(protocol.ErrorCodeOutcomeUnknown), kit.Uncertain, "backup_unknown", false},
		{partial(protocol.ErrorCodeUnavailable), kit.Failed, "backup_online_failed", false},
		{partial(protocol.ErrorCodeOutcomeUnknown), kit.Uncertain, "backup_online_unknown", false},
		{&link.FaultError{Fault: *partial(protocol.ErrorCodeUnavailable)}, kit.Failed, "backup_online_failed", false},
		{&link.FaultError{Fault: *partial(protocol.ErrorCodeOutcomeUnknown)}, kit.Uncertain, "backup_online_unknown", false},
		{errors.New("disk"), kit.Failed, "backup_failed", false},
		{fault(protocol.ErrorCodeBusy), kit.Failed, "backup_sessions_busy", true},
		{fault(protocol.ErrorCodeNotFound), kit.Conflict, "session_changed", true},
		{fault(protocol.ErrorCodeOutcomeUnknown), kit.Uncertain, "backup_sessions_unknown", true},
		{fault(protocol.ErrorCodeUnavailable), kit.Failed, "backup_sessions_failed", true},
	} {
		failure := backupFailure
		if test.sessions {
			failure = backupSessionFailure
		}
		if outcome, key := failure(test.err); outcome != test.outcome || key != test.key {
			t.Errorf("%v = %v %q, want %v %q", test.err, outcome, key, test.outcome, test.key)
		}
	}

	// Closing the storage dialog on an unconfirmed save drops the request
	// kept for it, and no other: the same draft sent later is a new request.
	{
		r := &Runtime{App: shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, desktop.Full()), uncertain: map[string]protocol.Request{}}
		state := &r.backupSettings
		state.shown, state.known = r, true
		state.actions = r.backupActions()
		storage, other := protocol.Command{Kind: "save_backup_settings", Data: backupStorageUpdate(target, saved)}, protocol.Command{Kind: "export_backup", Data: protocol.DefaultCommandExportBackupPayload()}
		key := func(command protocol.Command) string {
			encoded, err := json.Marshal(command)
			if err != nil {
				t.Fatal(err)
			}
			return "\x00" + string(encoded)
		}
		r.uncertain[key(storage)], r.uncertain[key(other)] = protocol.Request{}, protocol.Request{}
		state.storage, state.retry, state.actions.Retry = &storage, true, true
		state.actions.Forget()
		if _, kept := r.uncertain[key(storage)]; kept || len(r.uncertain) != 1 || state.retry || state.actions.Retry || state.storage != nil {
			t.Errorf("a closed storage dialog kept its request: %d kept, retry %v", len(r.uncertain), state.retry)
		}
		state.actions.Forget()
		if len(r.uncertain) != 1 {
			t.Error("a dialog without a kept request dropped another")
		}
	}

	// An upload whose publication the Node answered with something else is
	// over: the answer cannot change, so its request is not kept to be
	// asked about again.
	{
		r := &Runtime{App: shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, desktop.Full())}
		item, record := &composer.Attachment{}, &attachmentRecord{running: true}
		r.attachments = &attachmentState{items: map[*composer.Attachment]*attachmentRecord{item: record}}
		pending, expected := protocol.Request{}, protocol.AttachmentSpec{Name: "notes.txt", Size: 4}
		r.finishAttachment(item, record, protocol.Output{Kind: "attachment", Data: protocol.Attachment{Spec: protocol.AttachmentSpec{Name: "other.txt"}}}, nil, &pending, expected)
		mountRuntimeTest(t, func(c *ui.Context) {
			runtimeTestFrame(func() {
				queue := r.queue
				r.queue = nil
				for _, f := range queue {
					f(c)
				}
			})
		}, 320, 240, 1, "", ui.TesterOptions{}).Frame()
		if record.pending != nil || record.running || record.ready != nil || item.Status != composer.Failed {
			t.Errorf("an unexpected publication left pending %v, status %v", record.pending != nil, item.Status)
		}
	}

	// A read answered before an action that was accepted since does not
	// take the page back; a newer one is taken.
	r := &Runtime{App: shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, desktop.Full())}
	r.acceptBackupSettings(saved)
	r.acceptBackupRead(protocol.BackupSettings{Revision: 6})
	if held := r.backupSettings.saved; held.Revision != 7 || held.Local == nil {
		t.Errorf("an older read left %+v", held)
	}
	r.acceptBackupRead(protocol.BackupSettings{Revision: 8})
	if held := r.backupSettings.saved; held.Revision != 8 {
		t.Errorf("a newer read left %+v", held)
	}
}

func TestBackupOmitsReadOnlyContactHistory(t *testing.T) {
	var sessions []protocol.Session
	for _, kind := range []string{"bot_desk", "squad_desk", "other"} {
		sessions = append(sessions, protocol.Session{ID: protocol.NewSessionID(), Archived: true, Association: &protocol.ConversationAssociation{Namespace: "sailry-code", Kind: kind, ID: "one", Directory: "role"}})
	}
	rows, active := backupSessions(sessions, "Untitled")
	if active != 0 || len(rows) != 1 || rows[0].ID != sessions[2].ID.String() {
		t.Fatalf("unexpected restore options: %+v", rows)
	}
}
