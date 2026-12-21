package live

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Settings › Backup: the selected Node's storage, schedule and archives.
// Settings are read when the page shows and after every action; the
// schedule's draft is saved shortly after it changes.

// backupScheduleDelay is how long the schedule's draft rests before it is saved.
const backupScheduleDelay = 350 * time.Millisecond

// backupSettingsState is a Node's backup settings and the action running
// against it. shown, visible and actions are the local runtime's: the Node
// the page holds, whether the page showed last frame, and its actions.
type backupSettingsState struct {
	model   settings.Stored[settings.BackupTarget]
	saved   protocol.BackupSettings
	known   bool
	reading bool
	failed  bool
	stale   bool
	busy    bool
	work    string
	archive string
	// The window keeps in-flight and unresolved unarchives across host bindings.
	unarchives map[protocol.NodeID]*backupUnarchives
	// retry is whether the storage save sent last is a request the Node
	// has not confirmed (client.Retained), which the same save sends again.
	retry bool
	// storage is that save's command while its dialog may send it again.
	storage *protocol.Command
	// restores retain their original command and staging stream while the
	// outcome is pending on this Node.
	restores map[settings.BackupRestore]protocol.Command
	// imported is the configuration import whose outcome is unknown, which
	// its dialog's Retry sends again.
	imported *protocol.Command

	records []settings.BackupRecord
	partial bool
	listing bool

	schedule        *backupSchedule
	scheduleTimer   *time.Timer
	scheduleWriting bool
	scheduleRefused bool

	shown                   *Runtime
	visible                 bool
	binding                 uint64
	actions                 *settings.BackupActions
	configuration           *settings.ConfigurationActions
	shownWork, shownArchive string
	// restart is the Desktop's switch to a restored profile; nil without one.
	restart func(restored string, refused func(error))
}

// SetRestartProfile gives the Backup page the Desktop's restart on a profile
// restored by its own Node. refused reports, from any goroutine, a restored
// profile that cannot be used: nothing was changed.
func (r *Runtime) SetRestartProfile(restart func(restored string, refused func(error))) {
	r.localRuntime().backupSettings.restart = restart
}

// backupSchedule is the schedule as the page drafts it.
type backupSchedule struct {
	enabled      bool
	hour, minute int
	timezone     string
}

// backupSettingsFrame projects only the selected Node's settings and history.
func (r *Runtime) backupSettingsFrame(c *ui.Context) {
	root := r.localRuntime()
	state := &root.backupSettings
	m := root.App.Settings
	owner := root.managedSettingsNode()
	visible := root.App.Page == shell.SettingsPage && m.Section == settings.Backup
	turned := owner != state.shown
	entered := visible && (!state.visible || turned)
	state.visible = visible
	if state.actions == nil {
		state.actions = root.backupActions()
	}
	m.BackupActions = state.actions
	if state.configuration == nil {
		state.configuration = root.configurationActions()
	}
	m.ConfigurationActions = state.configuration
	if turned {
		if previous := state.shown; previous != nil {
			previous.backupSettings.model = m.Backup
			previous.forgetBackupStorage()
			previous.forgetConfigurationImport()
		}
		state.shown = owner
		state.binding++
		m.CloseBackupDialogs()
		m.Backup = settings.Stored[settings.BackupTarget]{}
		state.actions.ScheduleChanged = nil
		if owner != nil {
			m.Backup = owner.backupSettings.model
			state.actions.ScheduleChanged = owner.editBackupSchedule
		}
	}
	// A read or another operation may have delayed an edit beyond a page
	// or host switch. Resume it only on the Runtime that owns the draft.
	root.saveBackupSchedule()
	for _, bound := range root.bindings {
		bound.saveBackupSchedule()
	}
	status := owner.machineSettingsStatus()
	if owner != nil && status != state.actions.Status {
		if status != "" {
			owner.forgetBackupStorage()
			owner.forgetConfigurationImport()
			state.binding++
			m.CloseBackupDialogs()
		} else {
			entered = visible
		}
	}
	state.actions.Status = status
	// Only this Desktop's own profile can be switched and restarted.
	state.actions.Restartable = owner == root && state.restart != nil
	state.actions.ArchiveUnavailable = owner == nil
	state.actions.ArchiveBlocked = false
	if owner == nil {
		m.Backup.Pending, m.Archived, m.Sessions = true, nil, 0
		state.actions.Records, state.actions.Partial, state.actions.Listing, state.actions.Retry = nil, false, false, false
		state.actions.Host, state.actions.ArchiveBusy = "", false
		root.showBackupWork("", "")
		return
	}
	s := &owner.backupSettings
	archive := owner.backupArchiveWork()
	state.actions.ArchiveBusy = s.busy || archive != ""
	root.showBackupWork(s.work, archive)
	m.Backup.Pending = state.actions.ArchiveBusy || !s.known || state.actions.Status != ""
	if state.actions.Status != "" {
		state.actions.Records, state.actions.Partial, state.actions.Listing, state.actions.Retry = nil, false, false, false
	} else {
		state.actions.Records, state.actions.Partial, state.actions.Listing, state.actions.Retry = s.records, s.partial, s.listing, s.retry
	}
	if !visible {
		return
	}
	state.actions.Host = root.backupHostName(c, owner)
	sessions := owner.visibleSessions()
	m.Archived, m.Sessions = backupSessions(sessions, i18n.T(c, "conversation"))
	lanes := client.AggregateLanes(sessions)
	for i, session := range sessions {
		if !session.Archived && session.Delegation == nil && archiveBusy(session, lanes[i]) {
			state.actions.ArchiveBlocked = true
			break
		}
	}
	if state.actions.Status != "" {
		return
	}
	if entered {
		s.failed = false
		s.stale = s.known
	}
	if !s.reading && !s.busy && (!s.known || s.stale) && !s.failed {
		owner.readBackupSettings()
	}
}

func (r *Runtime) backupHostName(c *ui.Context, owner *Runtime) string {
	if r.App != nil && !r.App.RemoteHostsEnabled() {
		return ""
	}
	if owner == r {
		return i18n.T(c, localHostNameKey)
	}
	return r.hostLabel(c, owner.controller.Target())
}

func (r *Runtime) showBackupWork(backup, archive string) {
	s := &r.backupSettings
	for _, pair := range []struct {
		shown *string
		next  string
	}{{&s.shownWork, backup}, {&s.shownArchive, archive}} {
		if *pair.shown == pair.next {
			continue
		}
		if *pair.shown != "" {
			r.App.Settings.SetBusy(settings.BusyBackup+*pair.shown, false)
		}
		*pair.shown = pair.next
		if pair.next != "" {
			r.App.Settings.SetBusy(settings.BusyBackup+pair.next, true)
		}
	}
}

// backupSessions are the archived sessions the page lists and how many
// sessions Archive all would archive. Delegated sessions follow their parents.
func backupSessions(sessions []protocol.Session, untitled string) (archived []viewmodel.Archived, active int) {
	for _, session := range sessions {
		switch {
		case session.Delegation != nil:
		case !session.Archived:
			active++
		case session.Association.IsDirectoryDiscussion() && session.IsSailryBotDiscussion() &&
			(session.Association.Kind == "bot_desk" || session.Association.Kind == "squad_desk"):
			// The contact header owns its read-only history.
			continue
		default:
			row := viewmodel.Archived{ID: session.ID.String(), Title: session.Activity.Title, Private: session.Project == nil}
			if row.Title == "" {
				row.Title = untitled
			}
			if last := lastRun(session); last != nil {
				row.At = time.UnixMilli(*last)
			}
			archived = append(archived, row)
		}
	}
	return archived, active
}

// backupRevisions are the sessions a bulk command names at the revisions
// the page saw. Archiving excludes sessions that are already archived.
func backupRevisions(sessions []protocol.Session, archived bool) []protocol.SessionRevision {
	expected := []protocol.SessionRevision{}
	for _, session := range sessions {
		if session.Delegation == nil && (archived || !session.Archived) {
			expected = append(expected, protocol.SessionRevision{Session: session.ID, Revision: session.Revision})
		}
	}
	return expected
}

// backupStorageTab is the storage a Node's settings use: 2 for the local
// folder alone, otherwise the destination's kind.
func backupStorageTab(value protocol.BackupSettings) int {
	switch {
	case !value.OnlineEnabled && value.Local != nil && value.Local.Enabled:
		return 2
	case value.Destination != nil && value.Destination.Kind == protocol.BackupKindS3:
		return 1
	}
	return 0
}

// backupTarget is the page's view of a Node's settings. No secret is part
// of it: the Node reports only whether they are set.
func backupTarget(value protocol.BackupSettings) settings.BackupTarget {
	target := settings.BackupTarget{Tab: backupStorageTab(value), Prefix: "sailry-backups", Timezone: "UTC",
		Time: time.Date(2026, 1, 1, 3, 0, 0, 0, time.Local), PassphraseSet: value.PassphraseConfigured, CredentialsSet: value.CredentialsConfigured}
	if d := value.Destination; d != nil {
		target.Endpoint, target.Prefix, target.Bucket, target.Region = d.Endpoint, d.Root, d.Bucket, d.Region
	}
	if value.Local != nil {
		target.Directory = value.Local.Directory
	}
	if s := value.Schedule; s != nil {
		target.Schedule, target.Timezone = s.Enabled, s.Timezone
		target.Time = time.Date(2026, 1, 1, int(s.Hour), int(s.Minute), 0, 0, time.Local)
	}
	target.Keep = int(value.Keep)
	if last := value.Last; last != nil {
		target.Last = settings.BackupLast{At: time.UnixMilli(int64(min(last.FinishedMs, 1<<62))), Reason: last.Reason, Skipped: int(last.Skipped)}
		if last.Error != nil {
			_, target.Last.Problem = backupFailure(&protocol.Fault{Code: *last.Error, Message: last.Reason, Details: last.Details})
		}
	}
	return target
}

// backupKeepUpdate saves only how many backups stay stored; every secret
// is kept.
func backupKeepUpdate(keep int, saved protocol.BackupSettings) protocol.BackupUpdate {
	saved.Keep = uint32(keep)
	return protocol.BackupUpdate{Settings: saved, Identity: backupKeep(), Secret: backupKeep(), SessionToken: backupKeep(), Passphrase: backupKeep()}
}

func backupScheduleOf(target settings.BackupTarget) backupSchedule {
	return backupSchedule{enabled: target.Schedule, hour: target.Time.Hour(), minute: target.Time.Minute(), timezone: strings.TrimSpace(target.Timezone)}
}

func backupKeep() protocol.PluginSettingsSecretUpdate {
	return protocol.PluginSettingsSecretUpdate{Kind: "keep"}
}

// backupScheduleUpdate saves only the schedule; every secret is kept.
func backupScheduleUpdate(draft backupSchedule, saved protocol.BackupSettings) protocol.BackupUpdate {
	saved.Schedule = &protocol.BackupSchedule{Enabled: draft.enabled, Timezone: draft.timezone, Hour: uint8(draft.hour), Minute: uint8(draft.minute)}
	return protocol.BackupUpdate{Settings: saved, Identity: backupKeep(), Secret: backupKeep(), SessionToken: backupKeep(), Passphrase: backupKeep()}
}

// backupStorageUpdate is the storage dialog's draft as the Node saves it,
// at the revision the page read. A typed secret replaces the stored one, a
// blank one keeps it, and cleared credentials are removed; WebDAV has no
// session token. The schedule is not the dialog's to change.
func backupStorageUpdate(target settings.BackupTarget, saved protocol.BackupSettings) protocol.BackupUpdate {
	directory := strings.TrimSpace(target.Directory)
	next := saved
	if target.Tab < 2 {
		kind := protocol.BackupKindWebdav
		if target.Tab == 1 {
			kind = protocol.BackupKindS3
		}
		next.Destination = &protocol.BackupDestination{Kind: kind, Endpoint: strings.TrimSpace(target.Endpoint), Root: strings.TrimSpace(target.Prefix),
			Bucket: strings.TrimSpace(target.Bucket), Region: strings.TrimSpace(target.Region)}
	}
	next.OnlineEnabled, next.Local = target.Tab < 2, nil
	if directory != "" {
		next.Local = &protocol.BackupLocal{Directory: directory, Enabled: target.Tab == 2}
	}
	clear := saved.CredentialsConfigured && !target.CredentialsSet
	credential := func(value string) protocol.PluginSettingsSecretUpdate {
		switch {
		case value != "":
			return protocol.PluginSettingsSecretUpdate{Kind: "replace", Data: protocol.NewSecret(value)}
		case clear:
			return protocol.PluginSettingsSecretUpdate{Kind: "clear"}
		}
		return backupKeep()
	}
	update := protocol.BackupUpdate{Settings: next, Identity: credential(target.Identity), Secret: credential(target.Secret),
		SessionToken: protocol.PluginSettingsSecretUpdate{Kind: "clear"}, Passphrase: backupKeep()}
	if target.Tab != 0 {
		update.SessionToken = credential(target.Token)
	}
	if target.Passphrase != "" {
		update.Passphrase = protocol.PluginSettingsSecretUpdate{Kind: "replace", Data: protocol.NewSecret(target.Passphrase)}
	}
	return update
}

// backupStorageDirty reports whether the dialog's draft differs from what
// the Node holds; a clean draft closes without a request.
func backupStorageDirty(target settings.BackupTarget, saved protocol.BackupSettings) bool {
	current := backupTarget(saved)
	return saved.CredentialsConfigured && !target.CredentialsSet ||
		target.Identity != "" || target.Secret != "" || target.Token != "" || target.Passphrase != "" || target.Confirm != "" ||
		target.Tab != current.Tab || strings.TrimSpace(target.Endpoint) != current.Endpoint || strings.TrimSpace(target.Prefix) != current.Prefix ||
		strings.TrimSpace(target.Bucket) != current.Bucket || strings.TrimSpace(target.Region) != current.Region ||
		strings.TrimSpace(target.Directory) != current.Directory ||
		(target.Tab == 2) != (saved.Local != nil && saved.Local.Enabled) || (target.Tab < 2) != saved.OnlineEnabled
}

// backupRecords are the stored backups by copy. A backup the Node lists
// without locations is an online one.
func backupRecords(page protocol.BackupPage) []settings.BackupRecord {
	records := make([]settings.BackupRecord, 0, len(page.Records))
	for _, record := range page.Records {
		row := settings.BackupRecord{ID: record.ID, Created: time.UnixMilli(int64(min(record.CreatedMs, 1<<62))), Size: record.SizeBytes, Online: true}
		if copies, listed := page.Locations[record.ID]; listed {
			row.Local, row.Online = copies.Local, copies.Online
		}
		records = append(records, row)
	}
	return records
}

// backupFailure is a failed backup action's toast.
func backupFailure(err error) (kit.Outcome, string) {
	var fault *protocol.Fault
	var remote *link.FaultError
	if errors.As(err, &remote) {
		fault = &remote.Fault
	} else {
		errors.As(err, &fault)
	}
	if fault != nil && fault.Details != nil && fault.Details.Kind == "backup_partial" {
		if _, ok := detail[protocol.FaultDetailsBackupPartialPayload](fault.Details.Data); ok {
			if fault.Code == protocol.ErrorCodeOutcomeUnknown {
				return kit.Uncertain, "backup_online_unknown"
			}
			return kit.Failed, "backup_online_failed"
		}
	}
	switch faultCode(err) {
	case protocol.ErrorCodeRevisionConflict, protocol.ErrorCodeConflict:
		return kit.Conflict, "backup_conflict"
	case protocol.ErrorCodeInvalidRequest:
		return kit.Failed, "backup_invalid"
	case protocol.ErrorCodePermissionDenied:
		return kit.Failed, "backup_denied"
	case protocol.ErrorCodeOutcomeUnknown:
		return kit.Uncertain, "backup_unknown"
	}
	return kit.Failed, "backup_failed"
}

// backupSessionFailure is a failed session action's toast.
func backupSessionFailure(err error) (kit.Outcome, string) {
	switch faultCode(err) {
	case protocol.ErrorCodeBusy:
		return kit.Failed, "backup_sessions_busy"
	case protocol.ErrorCodeRevisionConflict, protocol.ErrorCodeNotFound:
		return kit.Conflict, "session_changed"
	case protocol.ErrorCodeOutcomeUnknown:
		return kit.Uncertain, "backup_sessions_unknown"
	}
	return kit.Failed, "backup_sessions_failed"
}

// backupModel keeps each Node's unpublished draft when the page switches.
func (r *Runtime) backupModel() *settings.Stored[settings.BackupTarget] {
	root := r.localRuntime()
	if root.backupSettings.shown == r {
		return &root.App.Settings.Backup
	}
	return &r.backupSettings.model
}

// acceptBackupSettings takes what the Node holds and keeps its unsaved schedule.
func (r *Runtime) acceptBackupSettings(value protocol.BackupSettings) {
	s := &r.backupSettings
	model := r.backupModel()
	draft, previous := model.Draft, backupScheduleOf(model.Saved)
	dirty := s.known && backupScheduleOf(draft) != previous
	s.saved, s.known, s.failed, s.stale = value, true, false, false
	target := backupTarget(value)
	*model = settings.Stored[settings.BackupTarget]{Saved: target, Draft: target, Revision: value.Revision}
	next := backupScheduleOf(target)
	if s.schedule != nil && *s.schedule == next {
		r.stopBackupScheduleTimer()
		s.schedule, s.scheduleRefused = nil, false
		return
	}
	if dirty || s.schedule != nil {
		model.Draft.Schedule, model.Draft.Time, model.Draft.Timezone = draft.Schedule, draft.Time, draft.Timezone
	}
	if s.schedule != nil && !s.scheduleWriting && !s.scheduleRefused && previous != next {
		s.scheduleRefused = true
		r.enqueue(func(c *ui.Context) { kit.Toast(c, kit.Conflict, i18n.T(c, "backup_conflict")) })
	}
}

// runCleanStorage reclaims profile storage and unused clean managed worktrees.
func (r *Runtime) runCleanStorage() {
	s := &r.backupSettings
	if s.busy || r.ctx != nil && r.ctx.Err() != nil {
		return
	}
	s.busy, s.work = true, "clean-storage"
	r.localRuntime().App.Notify()
	started := r.async(func() {
		output, err := r.controller.Do(r.ctx, protocol.Command{Kind: "clean_storage"})
		result, ok := detail[protocol.StorageCleanupResult](output.Data)
		if err == nil && (output.Kind != "storage_cleaned" || !ok) {
			err = fmt.Errorf("unexpected storage cleanup response")
		}
		r.enqueue(func(c *ui.Context) {
			s.busy, s.work = false, ""
			if err != nil {
				kit.Toast(c, kit.Failed, i18n.T(c, "backup_clean_storage_failed"))
				return
			}
			switch {
			case result.ReclaimedBytes > 0:
				kit.Toast(c, kit.Done, i18n.T(c, "backup_clean_storage_done", "size", formatStorageBytes(result.ReclaimedBytes)))
			case result.RemovedWorktrees > 0:
				kit.Toast(c, kit.Done, i18n.T(c, "backup_clean_storage_worktrees", "count", int(result.RemovedWorktrees)))
			default:
				kit.Toast(c, kit.Done, i18n.T(c, "backup_clean_storage_nothing"))
			}
		})
	})
	if !started {
		s.busy, s.work = false, ""
	}
}

func formatStorageBytes(n uint64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// A failed read waits for a new schedule edit or page entry. Never retry
// on every frame or write a draft against a failed refresh's cached base.
func (r *Runtime) readBackupSettings() {
	s := &r.backupSettings
	if s.reading || r.ctx != nil && r.ctx.Err() != nil {
		return
	}
	s.reading, s.stale = true, false
	edit := s.schedule
	s.reading = r.async(func() {
		output, err := r.controller.Do(r.ctx, protocol.Command{Kind: "read_backup_settings"})
		value, ok := detail[protocol.BackupSettings](output.Data)
		if err == nil && (output.Kind != "backup_settings" || !ok) {
			err = fmt.Errorf("unexpected backup settings response")
		}
		r.enqueue(func(c *ui.Context) {
			s.reading = false
			if err != nil {
				// An edit made during this read also gets one fresh attempt.
				s.stale = s.schedule != nil && s.schedule != edit && !s.scheduleRefused
				s.failed = !s.stale
				if root := r.localRuntime(); root.backupSettings.shown == r && root.backupSettings.visible {
					outcome, key := backupFailure(err)
					kit.Toast(c, outcome, i18n.T(c, key))
				}
				return
			}
			r.acceptBackupRead(value)
		})
	})
}

// acceptBackupRead takes a read's answer, unless it is older than the
// settings held: such a read was answered before an action whose result was
// accepted since, and would take the page back to what that action replaced.
func (r *Runtime) acceptBackupRead(value protocol.BackupSettings) {
	if s := &r.backupSettings; s.known && value.Revision < s.saved.Revision {
		return
	}
	r.acceptBackupSettings(value)
}

func (r *Runtime) stopBackupScheduleTimer() {
	s := &r.backupSettings
	if s.scheduleTimer != nil {
		s.scheduleTimer.Stop()
		s.scheduleTimer = nil
	}
}

// Capture the schedule, not the storage settings or the currently visible page.
func (r *Runtime) editBackupSchedule(immediate bool) {
	s, root := &r.backupSettings, r.localRuntime()
	if root.backupSettings.shown != r || !s.known {
		return
	}
	model := r.backupModel()
	draft := backupScheduleOf(model.Draft)
	r.stopBackupScheduleTimer()
	root.personalInstructions.reported = false
	s.scheduleRefused = false
	if !s.scheduleWriting && draft == backupScheduleOf(model.Saved) {
		s.schedule = nil
		return
	}
	s.schedule = &draft
	if s.failed {
		s.failed, s.stale = false, true
	}
	if immediate {
		r.saveBackupSchedule()
		return
	}
	s.scheduleTimer = time.AfterFunc(backupScheduleDelay, func() {
		r.deliverEditResult(func(*ui.Context) {
			if s.schedule == &draft && s.scheduleTimer != nil {
				s.scheduleTimer = nil
				r.saveBackupSchedule()
			}
		})
	})
}

func (r *Runtime) saveBackupSchedule() {
	s := &r.backupSettings
	edit := s.schedule
	if edit == nil || s.scheduleTimer != nil || s.scheduleRefused || s.busy || s.reading || s.failed ||
		!s.known || r.ctx != nil && r.ctx.Err() != nil || r.machineSettingsStatus() != "" ||
		!r.controller.Connected() || r.backupArchiveWork() != "" || edit.enabled && edit.timezone == "" {
		return
	}
	if s.stale {
		r.readBackupSettings()
		return
	}
	if *edit == backupScheduleOf(r.backupModel().Saved) {
		s.schedule = nil
		return
	}
	command := protocol.Command{Kind: "save_backup_settings", Data: backupScheduleUpdate(*edit, s.saved)}
	s.busy, s.scheduleWriting = true, true
	r.executeScoped("", command, func(_ *ui.Context, out protocol.Output, err error) {
		value, ok := detail[protocol.BackupSettings](out.Data)
		if err == nil && (!ok || out.Kind != "backup_settings") {
			err = fmt.Errorf("unexpected backup settings response")
		}
		if err == nil {
			// A successful reply may canonicalize the schedule. Accept it once,
			// but never clear an edit made after this request started.
			if s.schedule == edit && value.Revision >= s.saved.Revision {
				s.schedule = nil
				model := r.backupModel()
				model.Draft = model.Saved
			}
			r.acceptBackupRead(value)
		} else {
			s.stale, s.scheduleRefused = true, s.schedule == edit
			outcome, key := backupFailure(err)
			r.enqueue(func(c *ui.Context) { kit.Toast(c, outcome, i18n.T(c, key)) })
		}
		s.busy, s.scheduleWriting = false, false
		r.localRuntime().App.Notify()
	}, r.deliverEditResult)
	r.localRuntime().App.Notify()
}

// submitBackup runs one action against the Node; the page's controls stay
// disabled until it ends. Its outcome is a toast, and the settings are read
// again unless the Node returned them. A request whose outcome is unknown
// is retained and sent again by the same action.
func (r *Runtime) submitBackup(command protocol.Command, done string, finished func(error)) {
	s := &r.backupSettings
	s.busy = true
	r.localRuntime().App.Notify()
	r.execute(command, func(c *ui.Context, output protocol.Output, err error) {
		s.work, s.busy, s.stale = "", false, true
		if value, ok := detail[protocol.BackupSettings](output.Data); err == nil && ok && output.Kind == "backup_settings" {
			r.acceptBackupRead(value)
		}
		outcome, key := kit.Done, done
		if err != nil {
			outcome, key = backupFailure(err)
		}
		if key != "" {
			kit.Toast(c, outcome, i18n.T(c, key))
		}
		if finished != nil {
			finished(err)
		}
	})
}

// backupActions are the page's actions; each acts on the Node the page shows.
func (r *Runtime) backupActions() *settings.BackupActions {
	state := &r.backupSettings
	current := func() *Runtime {
		owner := state.shown
		if !state.visible || owner == nil || r.managedSettingsNode() != owner || !owner.controller.Connected() {
			return nil
		}
		return owner
	}
	ready := func() *Runtime {
		owner := current()
		if owner == nil || owner.machineSettingsStatus() != "" || owner.backupSettings.busy ||
			owner.backupArchiveWork() != "" || !owner.backupSettings.known {
			return nil
		}
		return owner
	}
	archiveReady := func() *Runtime {
		if owner := current(); owner != nil && !owner.backupSettings.busy && owner.backupArchiveWork() == "" {
			return owner
		}
		return nil
	}
	unarchive := func(ids []string, operation string) {
		if owner := archiveReady(); owner != nil {
			if expected := owner.backupArchiveSelection(ids); len(expected) != 0 {
				owner.submitUnarchives(expected, operation)
			}
		}
	}
	picker := func(key string) {
		r.enqueue(func(c *ui.Context) { kit.Toast(c, kit.Failed, i18n.T(c, key)) })
	}
	return &settings.BackupActions{
		Save: func(target settings.BackupTarget, done func(bool)) {
			owner := ready()
			if owner == nil {
				done(false)
				return
			}
			binding := state.binding
			s := &owner.backupSettings
			var command protocol.Command
			if s.retry && s.storage != nil {
				command = *s.storage
			} else {
				if !backupStorageDirty(target, s.saved) {
					done(true)
					return
				}
				command = protocol.Command{Kind: "save_backup_settings", Data: backupStorageUpdate(target, s.saved)}
			}
			s.storage = &command
			owner.submitBackup(command, "backup_saved", func(err error) {
				if s.storage != &command {
					// The dialog closed, or sent another draft, meanwhile.
					owner.forgetCommand(command)
				} else if s.retry = client.Retained(err); !s.retry {
					s.storage = nil
				}
				if state.shown == owner && state.binding == binding {
					state.actions.Retry = s.retry
					done(err == nil)
				}
			})
		},
		Forget: func() {
			if owner := state.shown; owner != nil {
				owner.forgetBackupStorage()
				state.actions.Retry = false
			}
		},
		Keep: func(keep int) {
			if owner := ready(); owner != nil && keep >= 0 && uint32(keep) != owner.backupSettings.saved.Keep {
				command := protocol.Command{Kind: "save_backup_settings", Data: backupKeepUpdate(keep, owner.backupSettings.saved)}
				owner.submitBackup(command, "backup_saved", nil)
			}
		},
		ChooseFolder: func(initial string, selected func(string)) {
			owner := ready()
			if owner == nil {
				return
			}
			binding := state.binding
			r.chooseDirectory(owner.controller.Target().String(), state.actions.Host, "backup_local_directory", initial, func() bool {
				return state.binding == binding && current() == owner && r.App.Settings.BackupEditing()
			}, selected)
		},
		Export: func() {
			owner := ready()
			if owner == nil {
				return
			}
			if r.attachments == nil || r.attachments.native.SaveFile == nil {
				picker("files_download_picker")
				return
			}
			revision := owner.backupSettings.saved.Revision
			r.attachments.native.SaveFile("sailry-backup.age", func(path string) {
				if path != "" {
					r.enqueue(func(*ui.Context) { owner.downloadBackup(path, revision) })
				}
			})
		},
		Now: func() {
			if owner := ready(); owner != nil {
				command := protocol.Command{Kind: "export_backup", Data: protocol.CommandExportBackupPayload{ExpectedRevision: owner.backupSettings.saved.Revision}}
				owner.backupSettings.work = "now"
				owner.submitBackup(command, "backup_exported", nil)
			}
		},
		CleanStorage: func() {
			owner := current()
			if owner == nil || owner.machineSettingsStatus() != "" || owner.backupSettings.busy || owner.backupArchiveWork() != "" {
				return
			}
			owner.runCleanStorage()
		},
		Import: func(selected func(string)) {
			owner := ready()
			if owner == nil {
				return
			}
			if r.attachments == nil || r.attachments.native.PickFiles == nil {
				picker("files_upload_picker")
				return
			}
			binding := state.binding
			r.attachments.native.PickFiles(func(paths []string) {
				if len(paths) == 0 {
					return
				}
				path := paths[0]
				r.enqueue(func(*ui.Context) {
					if state.binding == binding && current() == owner {
						selected(path)
					}
				})
			})
		},
		List: func() {
			if owner := ready(); owner != nil {
				owner.listBackups()
			}
		},
		Restore: func(restore settings.BackupRestore, done func(bool)) {
			owner := ready()
			if owner == nil {
				done(false)
				return
			}
			binding := state.binding
			finished := func(err error) {
				if state.binding == binding && state.shown == owner {
					done(err == nil)
				}
			}
			if command, pending := owner.backupSettings.restores[restore]; pending {
				owner.submitBackupRestore(restore, command, finished)
				return
			}
			if restore.File != "" {
				owner.restoreBackupFile(restore, finished)
				return
			}
			location := protocol.BackupLocationLocal
			if restore.Online {
				location = protocol.BackupLocationOnline
			}
			command := protocol.Command{Kind: "restore_backup", Data: protocol.CommandRestoreBackupPayload{ID: restore.ID,
				ExpectedRevision: owner.backupSettings.saved.Revision, Target: restore.Target, Passphrase: backupPassphrase(restore.Passphrase), Location: location}}
			owner.submitBackupRestore(restore, command, finished)
		},
		Restart: func(target string) {
			if state.restart == nil || current() != r {
				return
			}
			state.restart(target, func(error) {
				r.enqueue(func(c *ui.Context) { kit.Toast(c, kit.Failed, i18n.T(c, "backup_restart_invalid")) })
			})
		},
		Unarchive:     func(id string) { unarchive([]string{id}, "unarchive/"+id) },
		UnarchiveMany: func(ids []string) { unarchive(ids, "unarchive-many") },
		PrepareDelete: func(id string) func() {
			owner := archiveReady()
			if owner == nil {
				return nil
			}
			var command protocol.Command
			operation := "delete"
			if id == "" {
				expected := backupRevisions(owner.visibleSessions(), true)
				if len(expected) == 0 {
					return nil
				}
				command = protocol.Command{Kind: "remove_sessions", Data: protocol.CommandRemoveSessionsPayload{Expected: expected}}
			} else {
				expected := owner.backupArchiveSelection([]string{id})
				if len(expected) == 0 {
					return nil
				}
				command = protocol.Command{Kind: "remove_session", Data: protocol.CommandRemoveSessionPayload{Session: expected[0].Session, ExpectedRevision: expected[0].Revision}}
				operation += "/" + id
			}
			return func() { owner.submitBackupDeletion(command, operation) }
		},
		PrepareDeleteMany: func(ids []string) func() {
			owner := archiveReady()
			if owner == nil {
				return nil
			}
			expected := owner.backupArchiveSelection(ids)
			if len(expected) == 0 {
				return nil
			}
			command := protocol.Command{Kind: "remove_sessions", Data: protocol.CommandRemoveSessionsPayload{Expected: expected}}
			return func() { owner.submitBackupDeletion(command, "delete-many") }
		},
		ArchiveAll: func() {
			if owner := archiveReady(); owner != nil {
				if expected := backupRevisions(owner.visibleSessions(), false); len(expected) != 0 {
					command := protocol.Command{Kind: "archive_sessions", Data: protocol.CommandArchiveSessionsPayload{Expected: expected}}
					owner.submitArchive(command, "backup_archived", "archive")
				}
			}
		},
	}
}

// A pending restore must be settled with the original command, without
// making a second upload or taking a new expected revision.
func (r *Runtime) submitBackupRestore(restore settings.BackupRestore, command protocol.Command, finished func(error)) {
	s := &r.backupSettings
	r.submitBackup(command, "backup_restored", func(err error) {
		if client.Retained(err) {
			if s.restores == nil {
				s.restores = make(map[settings.BackupRestore]protocol.Command)
			}
			s.restores[restore] = command
		} else {
			delete(s.restores, restore)
			if upload, ok := detail[protocol.CommandRestoreBackupFilePayload](command.Data); ok && err != nil && faultCode(err) != protocol.ErrorCodeOutcomeUnknown {
				r.async(func() {
					_, _ = r.controller.Do(r.ctx, protocol.Command{Kind: "cancel_file_transfer", Data: protocol.CommandCancelFileTransferPayload{Stream: upload.Stream}})
				})
			}
		}
		finished(err)
	})
}

func (r *Runtime) forgetBackupStorage() {
	s := &r.backupSettings
	if s.storage != nil {
		r.forgetCommand(*s.storage)
	}
	s.storage, s.retry = nil, false
}

// Session commands use the session's ACL and revision without requiring
// access to the Node's backup administration.
func (r *Runtime) submitArchive(command protocol.Command, done, operation string) {
	s := &r.backupSettings
	s.archive = operation
	r.localRuntime().App.Notify()
	r.execute(command, func(c *ui.Context, _ protocol.Output, err error) {
		s.archive = ""
		reportArchiveResult(c, done, err)
	})
}

func reportArchiveResult(c *ui.Context, done string, err error) {
	outcome, key := kit.Done, done
	if err != nil {
		outcome, key = backupSessionFailure(err)
	}
	kit.Toast(c, outcome, i18n.T(c, key))
}

// backupPassphrase is a typed passphrase; blank uses the Node's saved one.
func backupPassphrase(value string) *protocol.Secret {
	if value == "" {
		return nil
	}
	secret := protocol.NewSecret(value)
	return &secret
}

// listBackups reads the storage's backups for the restore dialog.
func (r *Runtime) listBackups() {
	s := &r.backupSettings
	if s.listing {
		return
	}
	s.records, s.partial = nil, false
	r.localRuntime().App.Notify()
	s.listing = r.async(func() {
		output, err := r.controller.Do(r.ctx, protocol.Command{Kind: "list_backups"})
		page, ok := detail[protocol.BackupPage](output.Data)
		if err == nil && (output.Kind != "backups" || !ok) {
			err = fmt.Errorf("unexpected backups response")
		}
		r.enqueue(func(c *ui.Context) {
			s.listing = false
			if err != nil {
				outcome, key := backupFailure(err)
				kit.Toast(c, outcome, i18n.T(c, key))
				return
			}
			s.records, s.partial = backupRecords(page), page.Partial
		})
	})
}

// backupTransferEnded reports a transfer's end as a toast; a cancelled one
// shows none.
func (r *Runtime) backupTransferEnded(c *ui.Context, err error, done string) {
	switch {
	case err == nil:
		if done != "" {
			kit.Toast(c, kit.Done, i18n.T(c, done))
		}
	case errors.Is(err, context.Canceled) || faultCode(err) == protocol.ErrorCodeCancelled:
	default:
		outcome, key := backupFailure(err)
		kit.Toast(c, outcome, i18n.T(c, key))
	}
}

// downloadBackup exports a sealed archive to the path the user chose. The
// file appears there only once it is complete.
func (r *Runtime) downloadBackup(path string, revision uint64) {
	s := &r.backupSettings
	if s.busy || !s.known || r.machineSettingsStatus() != "" || !r.controller.Connected() {
		return
	}
	s.busy = r.async(func() {
		err := r.exportBackup(r.ctx, path, revision)
		r.enqueue(func(c *ui.Context) {
			s.work, s.busy, s.stale = "", false, true
			r.backupTransferEnded(c, err, "backup_exported")
		})
	})
	if s.busy {
		s.work = "export"
	}
}

func (r *Runtime) exportBackup(ctx context.Context, path string, revision uint64) error {
	target, err := prepareDownloadDestination(path)
	if err != nil {
		return err
	}
	defer target.close()
	output, err := r.controller.Do(ctx, protocol.Command{Kind: "download_backup", Data: protocol.CommandDownloadBackupPayload{ExpectedRevision: revision}})
	if err != nil {
		return err
	}
	download, ok := detail[protocol.BackupDownload](output.Data)
	if output.Kind != "backup_download" || !ok {
		return fmt.Errorf("unexpected backup download response")
	}
	if err = r.controller.Download(ctx, download.Stream, download.Size, download.Revision, target.file, func(uint64) {}); err != nil {
		return err
	}
	return target.publish(ctx)
}

// restoreBackupFile stages the chosen archive on the Node, then restores it
// into the new profile. A restore the Node refused releases what was staged.
func (r *Runtime) restoreBackupFile(restore settings.BackupRestore, finished func(error)) {
	s := &r.backupSettings
	revision := s.saved.Revision
	s.busy = r.async(func() {
		upload, err := r.stageBackup(r.ctx, restore.File)
		r.enqueue(func(c *ui.Context) {
			s.busy = false
			if err != nil {
				r.backupTransferEnded(c, err, "")
				finished(err)
				return
			}
			command := protocol.Command{Kind: "restore_backup_file", Data: protocol.CommandRestoreBackupFilePayload{Stream: upload.Stream,
				ExpectedRevision: revision, Target: restore.Target, Passphrase: backupPassphrase(restore.Passphrase)}}
			r.submitBackupRestore(restore, command, finished)
		})
	})
	if !s.busy {
		finished(context.Canceled)
	} else {
		r.localRuntime().App.Notify()
	}
}

// stageBackup uploads a local archive to the Node's private staging.
func (r *Runtime) stageBackup(ctx context.Context, path string) (protocol.BackupUpload, error) {
	source, err := localSource(ctx, path, nil, "", backupUploadLimit)
	if err != nil {
		return protocol.BackupUpload{}, err
	}
	defer source.reader.Close()
	if source.size == 0 {
		return protocol.BackupUpload{}, fileActionFault(protocol.ErrorCodeInvalidRequest, "select a nonempty backup archive file")
	}
	output, err := r.controller.Do(ctx, protocol.Command{Kind: "upload_backup", Data: protocol.CommandUploadBackupPayload{Size: source.size, Revision: source.revision}})
	if err != nil {
		return protocol.BackupUpload{}, err
	}
	upload, ok := detail[protocol.BackupUpload](output.Data)
	if output.Kind != "backup_upload" || !ok {
		return protocol.BackupUpload{}, fmt.Errorf("unexpected backup upload response")
	}
	return upload, r.controller.Upload(ctx, upload.Stream, upload.Size, upload.Revision, source.reader, func(uint64) {})
}

// backupUploadLimit is the largest archive the Node accepts.
const backupUploadLimit = 1 << 40
