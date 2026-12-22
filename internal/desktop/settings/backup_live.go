package settings

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// BackupRecord is one stored backup and the copies it can be restored from.
type BackupRecord struct {
	ID            string
	Created       time.Time
	Size          uint64
	Local, Online bool
}

// BackupRestore is a restore's source and form: a local archive File, or
// the stored backup ID from its local or Online copy; Target is the new
// profile's path on the host.
type BackupRestore struct {
	File               string
	ID                 string
	Online             bool
	Target, Passphrase string
}

// BackupActions are the live page's actions and what the Node listed.
// Their outcomes are toasts; done reports whether a dialog may close.
type BackupActions struct {
	// Host names the Node these actions address. Status is the reason
	// machine backup controls are unavailable, independently of session access.
	Host   string
	Status string
	// Save saves the storage dialog's draft with its typed secrets. The
	// schedule's draft is saved as it changes.
	Save func(target BackupTarget, done func(bool))
	// ScheduleChanged publishes the updated draft to its owning Node.
	ScheduleChanged func(immediate bool)
	// Retry is whether the Node has not confirmed the storage save sent
	// last. The dialog that sent it keeps its draft as sent and its Save
	// sends that request again.
	Retry bool
	// Forget drops that unconfirmed save when its dialog closes, so that
	// a later identical draft is a new request.
	Forget func()
	// Keep saves how many of the Node's backups stay stored; 0 keeps all.
	Keep         func(keep int)
	ChooseFolder func(initial string, selected func(string))
	Export, Now  func()
	CleanStorage func()
	// Import chooses a local archive.
	Import func(selected func(string))
	// List reads the stored backups into Records.
	List    func()
	Restore func(restore BackupRestore, done func(bool))
	// Restart puts the profile restored at target in place of the one in
	// use, which is kept beside it, and starts the application again. It is
	// offered after a restore while Restartable: the page shows this
	// Desktop's own Node.
	Restart       func(target string)
	Restartable   bool
	Unarchive     func(id string)
	UnarchiveMany func(ids []string)
	ArchiveAll    func()
	// PrepareDelete and PrepareDeleteMany capture the shown host and revisions before confirmation.
	// An empty ID passed to PrepareDelete means all sessions.
	PrepareDelete     func(id string) func()
	PrepareDeleteMany func(ids []string) func()

	// Archive access follows the session's scope rather than backup status.
	ArchiveUnavailable, ArchiveBusy bool
	ArchiveBlocked                  bool

	Records          []BackupRecord
	Partial, Listing bool
}

func (a *BackupActions) confirmOnHost(c *ui.Context, message string) string {
	if a == nil || a.Host == "" {
		return message
	}
	return i18n.T(c, "backup_action_host", "name", a.Host) + "\n\n" + message
}

// CloseBackupDialogs drops the page's dialogs and their drafts, typed
// secrets included, when the page turns to another host.
func (m *Model) CloseBackupDialogs() {
	m.backups, m.configuration = backupDialogs{}, configurationImport{}
}

// BackupEditing reports whether a backup dialog holds a draft.
func (m *Model) BackupEditing() bool { return m.backups.editing || m.backups.restoring }

// restoreProblem validates the restore form: the i18n key of the problem, or "".
func (r BackupRestore) restoreProblem(passphraseSet bool) string {
	switch {
	case strings.TrimSpace(r.Target) == "":
		return "backup_invalid_target"
	case r.Passphrase == "" && !passphraseSet:
		return "backup_passphrase_required"
	}
	return ""
}

// openRestore opens the restore form on a source.
func (d *backupDialogs) openRestore(source BackupRestore) {
	source.Target, source.Passphrase = "", ""
	d.restore, d.restoring = source, true
}

// recordsDialog lists the storage's backups; each restores from the copy chosen.
func recordsDialog(c *ui.Context, m *Model) {
	d := &m.backups
	records := ObserveRows(m, func() []BackupRecord {
		if a := m.BackupActions; a != nil {
			return a.Records
		}
		return nil
	})
	type listState struct{ loading, partial, pending bool }
	state := ObserveValue(m, func() listState {
		if a := m.BackupActions; a != nil {
			return listState{len(a.Records) == 0 && a.Listing, a.Partial, m.Backup.Pending}
		}
		return listState{}
	})
	t := func(k string) string { return i18n.T(c, k) }
	title := t("backup_restore_storage")
	kit.Dialog(c, bind(&d.records, m.Refresh), func(panel ui.Element) {
		panel.Key("records").Style(style.Width(func() float32 { return DialogWidth(c, 640) })).Label(title)
		kit.DialogHeader(c, title)
		ui.Dynamic(func() {
			p := theme.Of(c)
			list := state()
			rows := records()
			switch {
			case len(rows) != 0:
				ui.ScrollView().Key("list").Style(style.Grow(1), style.Shrink(1)).Dividers(style.Rule{Width: 1, Color: p.Border}).Children(func() {
					for _, record := range rows {
						kit.Entry(c, record.ID, func() {
							kit.Record(c, record.Created.Local().Format("2006-01-02 15:04"), fmt.Sprintf("%.1f MiB", float64(record.Size)/(1024*1024)))
						}, nil, func() {
							if record.Local {
								kit.TextAction(c, t("backup_local"), list.pending).Key("local").OnClick(func() { defer m.Refresh(); d.openRestore(BackupRestore{ID: record.ID}) })
							}
							if record.Online {
								kit.TextAction(c, t("backup_online_enabled"), list.pending).Key("online").OnClick(func() { defer m.Refresh(); d.openRestore(BackupRestore{ID: record.ID, Online: true}) })
							}
						})
					}
				})
			case list.loading:
				ui.Row().Key("loading").Style(style.Justify(style.Center), style.Padding(24)).Children(func() { kit.Loader(c, 20) })
			default:
				kit.Result(c, kit.ResultProps{Icon: icons.Archive, Title: t("backup_empty"), Card: true})
			}
			if list.partial {
				ui.Text(t("backup_partial")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
			}
		})
		kit.DialogFooter(c, func() {
			kit.Secondary(c, t("close")).Key("close").OnClick(func() { d.records = false; m.Refresh() })
		})
	})
}

// restoreDialog asks for the passphrase and the new profile's path. The
// host and the consequence are named once; a failed restore keeps the form.
func restoreDialog(c *ui.Context, m *Model) {
	d, a := &m.backups, m.BackupActions
	if !d.restoring || a == nil {
		return
	}
	p := theme.Of(c)
	t := func(k string) string { return i18n.T(c, k) }
	title := t("backup_restore")
	x := &d.restore
	kit.Dialog(c, bind(&d.restoring, m.Refresh), func(panel ui.Element) {
		panel.Key("restore").Style(style.Width(func() float32 { return DialogWidth(c, 560) })).Label(title)
		kit.DialogHeader(c, title)
		ui.Column().Key("body").Style(style.Gap(16)).Children(func() {
			if a.Host != "" {
				ui.Text(i18n.T(c, "backup_action_host", "name", a.Host)).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
			}
			ui.Text(t("backup_restore_consequence")).Style(style.FontSize(kit.RowFont))
			label := t("backup_passphrase")
			kit.Field(c, "passphrase", label, "", func() {
				in := textInput(&x.Passphrase).Password(true).Key("input").Label(label).Style(style.Width(style.Fill)).Disabled(m.Backup.Pending)
				if m.Backup.Saved.PassphraseSet {
					in.Placeholder(t("backup_keep_secret"))
				}
			})
			target := t("backup_target")
			kit.Field(c, "target", target, "", func() {
				textInput(&x.Target).Key("input").Label(target).Style(style.Width(style.Fill)).Disabled(m.Backup.Pending)
			})
		})
		DialogFooter(c, title, func() { d.restoring = false; m.Refresh() }, func() {
			defer m.Refresh()
			if m.Backup.Pending {
				return
			}
			if problem := x.restoreProblem(m.Backup.Saved.PassphraseSet); problem != "" {
				kit.Toast(c, kit.Failed, t(problem))
				return
			}
			request := *x
			request.Target = strings.TrimSpace(request.Target)
			a.Restore(request, func(ok bool) {
				if ok {
					d.restoring, d.records, d.restore = false, false, BackupRestore{}
					// The restored profile can take this one's place.
					d.restart, d.restarting = request.Target, a.Restartable
				}
			})
		}, m.Backup.Pending)
	})
}
