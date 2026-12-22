package settings

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

var backupMessages = Messages{"backup_saved", "backup_failed", "backup_conflict", "backup_unknown"}

// backupDialogs are the Backup page's dialogs: the storage editor with
// its draft, the archived sessions and deleting every session. The live
// page adds the stored backups, the restore form and deleting selected sessions.
type backupDialogs struct {
	selected                    *ui.Signal[int]
	editing, archives, deleting bool
	draft                       BackupTarget
	archiveSelection            kit.RowSelection[string]
	// unconfirmed is whether the storage dialog's save did not succeed;
	// with BackupActions.Retry its draft is locked and Save reads Retry.
	unconfirmed bool
	// keeping is the retention awaiting its confirmation.
	keeping            bool
	keep               int
	records, restoring bool
	restore            BackupRestore
	removing           bool
	removedTitle       string
	removedCount       int
	remove             func()
	// removedPrivate is a session without a project, whose private
	// workspace is deleted with it.
	removedPrivate bool
	// restarting offers the restart on the profile just restored at restart.
	restarting bool
	restart    string
}

// Check validates the storage draft: the i18n key of the problem, or "".
func (b *BackupTarget) Check() string {
	switch {
	case b.Tab < 2 && strings.TrimSpace(b.Endpoint) == "", b.Tab == 1 && strings.TrimSpace(b.Bucket) == "",
		b.Tab == 2 && strings.TrimSpace(b.Directory) == "":
		return "backup_invalid"
	case b.Passphrase == "" && !b.PassphraseSet:
		return "backup_passphrase_required"
	case b.Passphrase != "" && len([]rune(b.Passphrase)) < 8:
		return "backup_passphrase_invalid"
	case b.Passphrase != b.Confirm:
		return "backup_passphrase_mismatch"
	}
	return ""
}

// BackupKeeps are the retentions offered: every backup, or the last few.
var BackupKeeps = []int{0, 3, 7, 14, 30}

// backupKeepOptions are the retention's choices and their labels; a count
// the Node holds that the page does not offer is listed with them.
func backupKeepOptions(c *ui.Context, saved int) (counts []int, labels []string) {
	counts = BackupKeeps
	if !slices.Contains(counts, saved) {
		counts = append(slices.Clone(counts), saved)
		slices.Sort(counts)
	}
	for _, n := range counts {
		label := i18n.T(c, "backup_keep_all")
		if n > 0 {
			label = i18n.T(c, "backup_keep_last", "count", n)
		}
		labels = append(labels, label)
	}
	return counts, labels
}

// backupLast is the last backup's row: when it ended, what it left out,
// and its outcome; the Node's reason for a failure is the outcome's tooltip.
func backupLast(c *ui.Context, last BackupLast) {
	if last.At.IsZero() {
		return
	}
	p := theme.Of(c)
	detail := last.At.Local().Format("2006-01-02 15:04")
	if last.Skipped > 0 {
		detail += " · " + i18n.T(c, "backup_last_skipped", "count", last.Skipped)
	}
	kit.Row(c, "last", i18n.T(c, "backup_last"), detail, func() {
		if last.Problem == "" {
			ui.Text(i18n.T(c, "backup_last_done")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
			return
		}
		outcome := ui.Text(i18n.T(c, last.Problem)).Style(style.FontSize(kit.RowFont), style.TextColor(p.Danger))
		if last.Reason != "" {
			kit.Tooltip(c, outcome, last.Reason)
		}
	})
}

// backup is the storage and the schedule, exporting, backing up and
// restoring, and the sessions' archive and deletion. Exports, backups and
// restores read and write archives, and the sessions are the user's: the
// preview stops at the notice for them.
func backup(c *ui.Context, m *Model) {
	d := &m.backups
	t := func(k string) string { return i18n.T(c, k) }
	type availability struct {
		node        string
		status      string
		unavailable bool
	}
	scope := ui.NewMemo(func() availability {
		m.observe()
		if a := m.BackupActions; a != nil {
			return availability{m.managedNodeID(), a.Status, a.ArchiveUnavailable}
		}
		return availability{}
	})
	ui.Dynamic(func() {
		scope := scope.Get()
		kit.Group(c, "backup", "", "", nil, func() {
			if scope.status != "" {
				settingsTargetStatus(c, scope.status)
				if scope.unavailable {
					return
				}
			}
			kit.Card(c, func() {
				if scope.status == "" {
					backupControls(c, m)
				}
				type archiveKey struct {
					actions                                                 *BackupActions
					locked, blocked, empty, noSessions, archiving, deleting bool
				}
				archive := ui.NewMemo(func() archiveKey {
					m.observe()
					a := m.BackupActions
					return archiveKey{
						actions: a, locked: a != nil && (a.ArchiveUnavailable || a.ArchiveBusy), blocked: a != nil && a.ArchiveBlocked,
						empty: m.Sessions == 0, noSessions: m.Live && m.Sessions == 0 && len(m.Archived) == 0,
						archiving: m.Busy[BusyBackup+"archive"], deleting: m.Busy[BusyBackup+"delete"],
					}
				})
				ui.Dynamic(func() { archive.Get(); backupArchiveRows(c, m) })
			})
		})
	})
	type storageKey struct {
		open, pending, retry bool
		tab                  int
		directory            string
		credentials          bool
	}
	ui.DynamicOn(func() storageKey {
		m.observe()
		return storageKey{d.editing, m.Backup.Pending, d.unconfirmed && m.BackupActions != nil && m.BackupActions.Retry, d.draft.Tab, d.draft.Directory, d.draft.CredentialsSet}
	}, func(storageKey) { storageDialog(c, m) })
	ui.DynamicOn(ObserveValue(m, func() bool { return m.configuration.open }), func(bool) { configurationDialog(c, m) })
	ui.DynamicOn(ObserveValue(m, func() [2]bool { return [2]bool{d.archives, d.removing} }), func([2]bool) { archivesDialog(c, m) })
	ui.DynamicOn(func() bool { m.observe(); return d.deleting }, func(open bool) {
		a := m.BackupActions
		if open {
			// Destructive: named and its consequence said once.
			kit.AlertDialog(c, ui.NewSignal(true), t("backup_delete_all")+"?", a.confirmOnHost(c, t("backup_delete_all_consequence")), func(index int) {
				d.deleting = false
				defer func() { d.remove = nil; m.Refresh() }()
				if index != 1 {
					return
				}
				if a == nil {
					notice(c)
				} else if d.remove != nil {
					d.remove()
				}
			}, t("settings_cancel"), t("backup_delete_all_action"))
		}
	})
	ui.DynamicOn(func() bool { m.observe(); return d.keeping }, func(bool) {
		a := m.BackupActions
		// Destructive: the backups are named and their deletion said once.
		Confirm(c, "keep", &d.keeping, i18n.T(c, "backup_keep_confirm", "count", d.keep), a.confirmOnHost(c, t("backup_keep_consequence")), t("settings_save"), func(yes bool) {
			if yes {
				m.keepBackups(c, d.keep)
			}
			m.Refresh()
		})
	})
	ui.Show(ObserveValue(m, func() bool { return d.records && !d.restoring && m.BackupActions != nil }), func() { recordsDialog(c, m) })
	ui.DynamicOn(func() [2]bool { m.observe(); return [2]bool{d.restoring, m.Backup.Pending} }, func([2]bool) { restoreDialog(c, m) })
	ui.DynamicOn(func() bool { m.observe(); return d.restarting }, func(bool) {
		a := m.BackupActions
		// The consequence for the profile in use is said once.
		Confirm(c, "restart-restored", &d.restarting, t("backup_restart_restored")+"?", a.confirmOnHost(c, t("backup_restart_consequence")), t("updates_restart"), func(yes bool) {
			defer m.Refresh()
			if yes && a != nil {
				a.Restart(d.restart)
			}
		})
	})
	ui.DynamicOn(func() bool { m.observe(); return d.removing }, func(bool) {
		a := m.BackupActions
		if d.removing && a != nil {
			var message string
			switch {
			case d.removedCount > 1:
				message = i18n.T(c, "session_delete_many_confirm", "count", d.removedCount)
			case d.removedPrivate:
				message = i18n.T(c, "session_delete_private_named", "name", d.removedTitle)
			default:
				message = i18n.T(c, "session_delete_named", "name", d.removedTitle)
			}
			kit.AlertDialog(c, ui.NewSignal(true), t("session_delete"), a.confirmOnHost(c, message), func(index int) {
				d.removing = false
				defer func() { d.remove = nil; m.Refresh() }()
				if index != 1 {
					return
				}
				if d.remove != nil {
					d.remove()
				}
			}, t("settings_cancel"), t("backup_delete"))
		}
	})
}

// Storage drafts and archive selections are published on the same model.
// Only rebind controls when their displayed values or owning Node change.
func backupControls(c *ui.Context, m *Model) {
	type storage struct {
		actions                                *BackupActions
		pending, scheduled, passphrase, target bool
		keep                                   int
		last                                   BackupLast
		busy                                   [5]bool
	}
	state := ui.NewMemo(func() storage {
		m.observe()
		b := &m.Backup
		k := storage{actions: m.BackupActions, pending: b.Pending, scheduled: b.Draft.Schedule,
			passphrase: b.Saved.PassphraseSet, target: backupConfigured(b.Saved), keep: b.Saved.Keep, last: b.Saved.Last}
		for i, action := range [...]string{"storage", "export", "now", "import", "clean-storage"} {
			k.busy[i] = m.Busy[BusyBackup+action]
		}
		return k
	})
	ui.Dynamic(func() { state.Get(); backupStorageRows(c, m) })
	type config struct {
		actions                       *ConfigurationActions
		pending, exporting, importing bool
	}
	configuration := ui.NewMemo(func() config {
		m.observe()
		return config{m.ConfigurationActions, m.Backup.Pending, m.Busy[BusyBackup+"configuration-export"], m.Busy[BusyBackup+"configuration-import"]}
	})
	ui.Dynamic(func() { configuration.Get(); configurationRows(c, m) })
}

func backupConfigured(t BackupTarget) bool {
	return t.PassphraseSet && (t.Tab == 2 && t.Directory != "" || t.Tab < 2 && t.Endpoint != "")
}

func backupStorageRows(c *ui.Context, m *Model) {
	b, d, a := &m.Backup, &m.backups, m.BackupActions
	t := func(k string) string { return i18n.T(c, k) }
	target := backupConfigured(b.Saved)
	entry := func(key, title, action string, run func()) {
		kit.Entry(c, key, func() { ui.Text(title).Style(style.FontSize(kit.RowFont)) }, nil, func() {
			kit.TextActionBusy(c, action, b.Pending, m.Busy[BusyBackup+key]).Key("action").OnClick(run)
		})
	}
	configure := func() {
		d.draft, d.unconfirmed = b.Saved, false
		d.draft.Passphrase, d.draft.Confirm, d.draft.Identity, d.draft.Secret, d.draft.Token = "", "", "", "", ""
		d.editing = true
		m.Refresh()
	}
	entry("storage", t("backup_destination"), t("backup_configure"), configure)
	// Capture the binding of this editor, not a later selected Node.
	var scheduleChanged func(bool)
	if a != nil {
		scheduleChanged = a.ScheduleChanged
	}
	changed := func(immediate bool) {
		if scheduleChanged != nil {
			scheduleChanged(immediate)
		}
	}
	Switch(c, "schedule", t("backup_schedule_enabled"), "", &b.Draft.Schedule, b.Pending).OnChange(func() {
		defer m.Refresh()
		if a == nil {
			report(c, b.Commit(), Messages{Failed: backupMessages.Failed, Conflict: backupMessages.Conflict, Uncertain: backupMessages.Uncertain})
		} else {
			changed(true)
		}
	})
	if b.Draft.Schedule {
		kit.Row(c, "time", t("backup_schedule_time"), "", func() {
			value := ui.NewSignal(b.Draft.Time)
			ui.Watch(func() time.Time { m.observe(); return b.Draft.Time }, func(t, _ time.Time) { value.Set(t) })
			ui.TimeInput(value).Key("time").Label(t("backup_schedule_time")).Disabled(b.Pending).OnChange(func() {
				b.Draft.Time = value.Peek()
				changed(false)
			})
		})
		kit.Row(c, "timezone", t("backup_timezone"), "", func() {
			value := ui.NewSignal(b.Draft.Timezone)
			ui.Watch(func() string { m.observe(); return b.Draft.Timezone }, func(t, _ string) { value.Set(t) })
			ui.TextInput(value).Key("input").Label(t("backup_timezone")).Style(style.Width(192)).Disabled(b.Pending).OnChange(func() { b.Draft.Timezone = value.Peek(); changed(false) })
		})
	}
	// The picker is optimistic. Reset its local choice to the saved value
	// when confirmation is opened or cancelled, leaving the form mounted.
	keeping := ui.NewMemo(func() bool { m.observe(); return d.keeping })
	ui.Dynamic(func() {
		keeping.Get()
		counts, labels := backupKeepOptions(c, b.Saved.Keep)
		chosen := slices.Index(counts, b.Saved.Keep)
		kit.Row(c, "keep", t("backup_keep"), "", func() {
			Pick(c, "keep", t("backup_keep"), &chosen, labels, b.Pending).Style(style.Width(160)).OnChange(func() {
				defer m.Refresh()
				// Keeping fewer deletes stored backups: confirmed first.
				// Keeping all deletes nothing and is saved at once.
				if d.keep = counts[chosen]; d.keep > 0 {
					d.keeping = true
					return
				}
				m.keepBackups(c, 0)
			})
		})
	})
	export := t("backup_configure")
	if b.Saved.PassphraseSet {
		export = t("backup_export")
	}
	entry("export", t("backup_export_data"), export, func() {
		if !b.Saved.PassphraseSet {
			configure()
			return
		}
		if a == nil {
			notice(c)
			return
		}
		a.Export()
	})
	now := t("backup_configure")
	if target {
		now = t("backup_now")
	}
	entry("now", t("backup_now"), now, func() {
		if !target {
			configure()
			return
		}
		if a == nil {
			notice(c)
			return
		}
		a.Now()
	})
	backupLast(c, b.Saved.Last)
	entry("import", t("backup_import"), t("backup_restore"), func() {
		if a == nil {
			notice(c)
			return
		}
		a.Import(func(path string) { d.openRestore(BackupRestore{File: path}); m.Refresh() })
	})
	kit.Entry(c, "storage-restore", func() { ui.Text(t("backup_restore_storage")).Style(style.FontSize(kit.RowFont)) }, nil, func() {
		kit.TextAction(c, t("backup_restore"), b.Pending || !target).Key("action").OnClick(func() {
			if a == nil {
				notice(c)
				return
			}
			d.records = true
			m.Refresh()
			a.List()
		})
	})
	kit.Entry(c, "clean-storage", func() { ui.Text(t("backup_clean_storage")).Style(style.FontSize(kit.RowFont)) }, nil, func() {
		busy := m.Busy[BusyBackup+"clean-storage"]
		kit.TextActionBusy(c, t("backup_clean_storage_action"), busy || b.Pending, busy).Key("action").OnClick(func() {
			if a == nil {
				notice(c)
				return
			}
			if a.CleanStorage != nil {
				a.CleanStorage()
			}
		})
	})
}

func backupArchiveRows(c *ui.Context, m *Model) {
	d, a := &m.backups, m.BackupActions
	t := func(k string) string { return i18n.T(c, k) }
	locked := a != nil && (a.ArchiveUnavailable || a.ArchiveBusy)
	kit.Entry(c, "archives", func() { ui.Text(t("backup_archived_sessions")).Style(style.FontSize(kit.RowFont)) }, nil, func() {
		kit.TextAction(c, t("backup_manage"), locked).Key("action").OnClick(func() { d.archives = true; m.Refresh() })
	})
	kit.Entry(c, "archive-all", func() { ui.Text(t("backup_archive_all")).Style(style.FontSize(kit.RowFont)) }, nil, func() {
		kit.TextActionBusy(c, t("backup_archive_all_action"), locked || m.Sessions == 0 || a != nil && a.ArchiveBlocked, m.Busy[BusyBackup+"archive"]).Key("action").OnClick(func() {
			if a == nil {
				notice(c)
				return
			}
			a.ArchiveAll()
		})
	})
	kit.Entry(c, "delete-all", func() { ui.Text(t("backup_delete_all")).Style(style.FontSize(kit.RowFont)) }, func() {
		noSessions := m.Live && m.Sessions == 0 && len(m.Archived) == 0
		kit.DangerBusy(c, t("backup_delete_all_action"), m.Busy[BusyBackup+"delete"]).Key("action").Style(style.Height(28)).Disabled(locked || noSessions || m.Busy[BusyBackup+"delete"]).OnClick(func() {
			if a == nil {
				d.deleting = true
				m.Refresh()
				return
			}
			if a.PrepareDelete != nil {
				d.remove = a.PrepareDelete("")
				d.deleting = d.remove != nil
				m.Refresh()
			}
		})
	}, nil)
}

// keepBackups saves the retention. The live page's Node saves it and its
// outcome is a toast; the preview keeps it in memory.
func (m *Model) keepBackups(c *ui.Context, keep int) {
	if a := m.BackupActions; a != nil {
		a.Keep(keep)
		return
	}
	m.Backup.Saved.Keep, m.Backup.Draft.Keep = keep, keep
	report(c, m.Backup.Commit(), backupMessages)
}

// storageDialog is WebDAV, S3 or a local folder, their fields, and the
// encryption passphrase. Saved secrets are never shown: their inputs are
// empty with a placeholder keeping them.
func storageDialog(c *ui.Context, m *Model) {
	d := &m.backups
	if !d.editing {
		// The dialog closed on a save that did not succeed: its kept
		// request, if any, goes with its draft.
		if d.unconfirmed {
			d.unconfirmed = false
			if a := m.BackupActions; a != nil && a.Forget != nil {
				a.Forget()
			}
		}
		return
	}
	t := func(k string) string { return i18n.T(c, k) }
	x := &d.draft
	title := t("backup_destination")
	// A save the Node has not confirmed keeps its draft as it was sent.
	retry := m.BackupActions != nil && m.BackupActions.Retry && d.unconfirmed
	action := t("settings_save")
	if retry {
		action = t("plugins_retry")
	}
	kit.Dialog(c, bind(&d.editing, m.Refresh), func(panel ui.Element) {
		panel.Key("storage").Style(style.Width(func() float32 { return min(600, width(c)-48) })).Label(title)
		kit.DialogHeader(c, title)
		kit.DialogBody(c).Key("body").Style(style.Grow(1), style.Shrink(1), style.Gap(16)).Children(func() {
			kit.Segmented(c, "tabs", bind(&x.Tab, m.Refresh), []string{t("backup_webdav"), t("backup_s3"), t("backup_local")}, kit.SegmentedProps{Block: true, Disabled: retry}).Label(title)
			input := func(key string, value *string, secret, kept bool) {
				label := t(key)
				kit.Field(c, key, label, "", func() {
					in := textInput(value).Password(secret).Key("input").Label(label).Style(style.Width(style.Fill)).Disabled(retry)
					// The input keeps its last placeholder, so cleared
					// credentials reset it.
					placeholder := ""
					if kept {
						placeholder = t("backup_keep_secret")
					}
					in.Placeholder(placeholder)
				})
			}
			if x.Tab == 2 {
				label := t("backup_local_directory")
				kit.Field(c, "directory", label, "", func() {
					ui.Row().Style(style.Gap(8)).Children(func() {
						directory := ui.NewSignal(x.Directory)
						ui.TextInput(directory).Key("input").Label(label).ReadOnly(true).Style(style.Grow(1))
						// The folder picker browses the host's disk.
						kit.Secondary(c, t("backup_choose_directory")).Key("choose").Disabled(retry).OnClick(func() {
							if a := m.BackupActions; a != nil {
								a.ChooseFolder(x.Directory, func(path string) {
									x.Directory = path
									directory.Set(path)
									m.Refresh()
								})
								return
							}
							notice(c)
						})
					})
				})
			} else {
				input("backup_endpoint", &x.Endpoint, false, false)
				input("backup_prefix", &x.Prefix, false, false)
				if x.Tab == 1 {
					input("backup_bucket", &x.Bucket, false, false)
					input("backup_region", &x.Region, false, false)
				}
				input("backup_identity", &x.Identity, false, x.CredentialsSet)
				input("backup_secret", &x.Secret, true, x.CredentialsSet)
				if x.Tab == 1 {
					input("backup_session_token", &x.Token, true, x.CredentialsSet)
				}
			}
			input("backup_passphrase", &x.Passphrase, true, x.PassphraseSet)
			input("backup_confirm_passphrase", &x.Confirm, true, x.PassphraseSet)
			if x.CredentialsSet && x.Tab < 2 {
				kit.TextAction(c, t("backup_clear_credentials"), retry).Key("clear").Style(style.AlignSelf(style.Start)).OnClick(func() {
					x.CredentialsSet = false
					m.Refresh()
				})
			}
		})
		DialogFooter(c, action, func() { d.editing = false; m.Refresh() }, func() {
			defer m.Refresh()
			if problem := x.Check(); problem != "" {
				kit.Toast(c, kit.Failed, t(problem))
				return
			}
			if a := m.BackupActions; a != nil {
				// The draft, typed secrets included, stays in the dialog
				// until the Node has saved it.
				if m.Backup.Pending {
					return
				}
				a.Save(*x, func(ok bool) {
					defer m.Refresh()
					d.unconfirmed = !ok
					if ok {
						d.editing, d.draft = false, BackupTarget{}
					}
				})
				return
			}
			saved := *x
			saved.PassphraseSet = saved.PassphraseSet || saved.Passphrase != ""
			saved.CredentialsSet = saved.CredentialsSet || saved.Identity != "" || saved.Secret != ""
			saved.Passphrase, saved.Confirm, saved.Identity, saved.Secret, saved.Token = "", "", "", "", ""
			saved.Schedule, saved.Time, saved.Timezone = m.Backup.Draft.Schedule, m.Backup.Draft.Time, m.Backup.Draft.Timezone
			m.Backup.Draft = saved
			o := m.Backup.Commit()
			report(c, o, backupMessages)
			d.editing = o != kit.Done
		}, m.BackupActions != nil && m.Backup.Pending)
	})
}

// archivesDialog lists archived sessions with individual and selection actions.
func archivesDialog(c *ui.Context, m *Model) {
	d := &m.backups
	if !d.archives {
		d.archiveSelection.Reset()
		return
	}
	if d.removing {
		return
	}
	t := func(k string) string { return i18n.T(c, k) }
	type archiveItem struct {
		session                       viewmodel.Archived
		locked, unarchiving, deleting bool
	}
	rows := ObserveRowsBy(m, func() []viewmodel.Archived { return m.Archived }, func(a viewmodel.Archived) archiveItem {
		locked := m.BackupActions != nil && (m.BackupActions.ArchiveUnavailable || m.BackupActions.ArchiveBusy)
		return archiveItem{a, locked, m.Busy[BusyBackup+"unarchive/"+a.ID], m.Busy[BusyBackup+"delete/"+a.ID]}
	})
	order := func() []string {
		ids := make([]string, len(m.Archived))
		for i, a := range m.Archived {
			ids[i] = a.ID
		}
		return ids
	}
	title := t("backup_archived_sessions")
	kit.Dialog(c, bind(&d.archives, m.Refresh), func(panel ui.Element) {
		panel.Key("archives").Style(style.Width(func() float32 { return DialogWidth(c, 560) })).Label(title)
		kit.DialogHeader(c, title)
		empty := ui.NewMemo(func() bool { return len(rows()) == 0 })
		ui.Dynamic(func() {
			if empty.Get() {
				d.archiveSelection.Reset()
				kit.Result(c, kit.ResultProps{Icon: icons.Archive, Title: t("backup_no_archived"), Card: true})
				return
			}
			p := theme.Of(c)
			ui.ScrollView().Key("list").Role(ui.RoleList).Style(style.Grow(1), style.Shrink(1)).Dividers(style.Rule{Width: 1, Color: p.Border}).Children(func() {
				ui.For(rows, func(item archiveItem) string { return item.session.ID }, func(item archiveItem) {
					archiveRow(c, m, item.session, order, item.locked, p)
				})
			})
		})
		kit.DialogFooter(c, func() {
			kit.Secondary(c, t("close")).Key("close").OnClick(func() { d.archives = false; m.Refresh() })
		})
	})
}

func archiveRow(c *ui.Context, m *Model, a viewmodel.Archived, order func() []string, locked bool, p *theme.Palette) {
	unarchiveLabel, deleteLabel := i18n.T(c, "backup_unarchive"), i18n.T(c, "backup_delete")
	at := ""
	if !a.At.IsZero() {
		at = a.At.Format(time.DateOnly)
	}
	row := kit.Entry(c, a.ID, func() { kit.Record(c, a.Title, at) }, nil, func() {
		kit.TextActionBusy(c, unarchiveLabel, locked, m.Busy[BusyBackup+"unarchive/"+a.ID]).Key("unarchive").OnClick(func() {
			m.unarchiveSelection(c, []string{a.ID})
		})
		kit.TextActionBusy(c, deleteLabel, locked, m.Busy[BusyBackup+"delete/"+a.ID]).Key("delete").Style(style.TextColor(p.Danger)).OnClick(func() {
			m.prepareArchiveDeletion(c, a, []string{a.ID})
		})
	}).Focusable().Role(ui.RoleListItem).Label(a.Title).Style(style.Cursor(style.CursorPointer))
	selection := &m.backups.archiveSelection
	row.OnClick(func() {
		selection.Click(a.ID, order(), c.Modifiers())
		m.backups.selected.Set(m.backups.selected.Peek() + 1)
	})
	row.ContextMenu(func(menu *ui.Menu) {
		targets := selection.Context(a.ID, order())
		c.Post(func() {
			if row.Valid() {
				m.backups.selected.Notify()
			}
		})
		menu.Item(unarchiveLabel).Disabled(locked).OnClick(func() { m.unarchiveSelection(c, targets); m.Refresh() })
		menu.Item(deleteLabel).Danger().Disabled(locked).OnClick(func() { m.prepareArchiveDeletion(c, a, targets); m.Refresh() })
	})
	if m.backups.selected == nil {
		m.backups.selected = ui.NewSignal(0)
	}
	selected := func() bool { m.backups.selected.Get(); return selection.Has(a.ID) }
	row.AccessSelected(selected).Style(style.Radius(p.Radius), style.Background(func() style.Color {
		if selected() {
			return p.Selected()
		}
		return style.Color{}
	}))

}

func (m *Model) unarchiveSelection(c *ui.Context, ids []string) {
	if len(ids) == 0 {
		return
	}
	a := m.BackupActions
	switch {
	case len(ids) == 1 && a != nil && a.Unarchive != nil:
		a.Unarchive(ids[0])
	case len(ids) > 1 && a != nil && a.UnarchiveMany != nil:
		a.UnarchiveMany(ids)
	default:
		notice(c)
	}
}

func (m *Model) prepareArchiveDeletion(c *ui.Context, session viewmodel.Archived, ids []string) {
	d, a := &m.backups, m.BackupActions
	if len(ids) == 0 || d.removing {
		return
	}
	var remove func()
	switch {
	case len(ids) == 1 && a != nil && a.PrepareDelete != nil:
		remove = a.PrepareDelete(ids[0])
	case len(ids) > 1 && a != nil && a.PrepareDeleteMany != nil:
		remove = a.PrepareDeleteMany(ids)
	default:
		notice(c)
	}
	if remove != nil {
		d.removedTitle, d.removedPrivate, d.removedCount = session.Title, session.Private, len(ids)
		d.remove, d.removing = remove, true
		m.Refresh()
	}
}
