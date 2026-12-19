//go:build !mygo1

package settings

import (
	"slices"
	"strings"
	"time"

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
			ui.Text(c, i18n.T(c, "backup_last_done")).FontSize(kit.RowFont).TextColor(p.MutedForeground)
			return
		}
		outcome := ui.Text(c, i18n.T(c, last.Problem)).FontSize(kit.RowFont).TextColor(p.Danger)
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
	a := m.BackupActions
	t := func(k string) string { return i18n.T(c, k) }
	kit.Group(c, "backup", "", "", nil, func() {
		if a != nil && a.Status != "" {
			settingsTargetStatus(c, a.Status)
			if a.ArchiveUnavailable {
				return
			}
		}
		kit.Card(c, func() {
			if a == nil || a.Status == "" {
				backupStorageRows(c, m)
				configurationRows(c, m)
			}
			backupArchiveRows(c, m)
		})
	})
	storageDialog(c, m)
	configurationDialog(c, m)
	archivesDialog(c, m)
	if d.deleting {
		// Destructive: named and its consequence said once.
		if kit.AlertDialog(c.Key("delete-all"), &d.deleting, t("backup_delete_all")+"?", a.confirmOnHost(c, t("backup_delete_all_consequence")),
			t("settings_cancel"), t("backup_delete_all_action")) == 1 {
			if a == nil {
				notice(c)
			} else if d.remove != nil {
				d.remove()
			}
		}
		if !d.deleting {
			d.remove = nil
		}
	}
	// Destructive: the backups are named and their deletion said once.
	if Confirm(c, "keep", &d.keeping, i18n.T(c, "backup_keep_confirm", "count", d.keep), a.confirmOnHost(c, t("backup_keep_consequence")), t("settings_save")) {
		m.keepBackups(c, d.keep)
	}
	recordsDialog(c, m)
	restoreDialog(c, m)
	// The consequence for the profile in use is said once.
	if Confirm(c, "restart-restored", &d.restarting, t("backup_restart_restored")+"?", a.confirmOnHost(c, t("backup_restart_consequence")), t("updates_restart")) && a != nil {
		a.Restart(d.restart)
	}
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
		if kit.AlertDialog(c.Key("delete-session"), &d.removing, t("session_delete"), a.confirmOnHost(c, message),
			t("settings_cancel"), t("backup_delete")) == 1 {
			if d.remove != nil {
				d.remove()
			}
		}
		if !d.removing {
			d.remove = nil
		}
	}
}

func backupStorageRows(c *ui.Context, m *Model) {
	b, d, a := &m.Backup, &m.backups, m.BackupActions
	t := func(k string) string { return i18n.T(c, k) }
	target := b.Saved.PassphraseSet && (b.Saved.Tab == 2 && b.Saved.Directory != "" || b.Saved.Tab < 2 && b.Saved.Endpoint != "")
	entry := func(key, title, action string, run func()) {
		kit.Entry(c, key, func() { ui.Text(c, title).FontSize(kit.RowFont) }, nil, func() {
			kit.TextActionBusy(c.Key("action"), action, b.Pending, m.Busy[BusyBackup+key]).OnClick(run)
		})
	}
	configure := func() {
		d.draft, d.unconfirmed = b.Saved, false
		d.draft.Passphrase, d.draft.Confirm, d.draft.Identity, d.draft.Secret, d.draft.Token = "", "", "", "", ""
		d.editing = true
	}
	entry("storage", t("backup_destination"), t("backup_configure"), configure)
	// The live page saves the schedule's draft whenever it changes.
	if settingSwitch(c, "schedule", t("backup_schedule_enabled"), "", &b.Draft.Schedule, b.Pending) && a == nil {
		report(c, b.Commit(), Messages{Failed: backupMessages.Failed, Conflict: backupMessages.Conflict, Uncertain: backupMessages.Uncertain})
	}
	if b.Draft.Schedule {
		kit.Row(c, "time", t("backup_schedule_time"), "", func() {
			ui.TimeInput(c.Key("time"), &b.Draft.Time).Label(t("backup_schedule_time")).Disabled(b.Pending)
		})
		kit.Row(c, "timezone", t("backup_timezone"), "", func() {
			ui.TextInput(c.Key("input"), &b.Draft.Timezone).Label(t("backup_timezone")).Width(192).Disabled(b.Pending)
		})
	}
	counts, labels := backupKeepOptions(c, b.Saved.Keep)
	chosen := slices.Index(counts, b.Saved.Keep)
	kit.Row(c, "keep", t("backup_keep"), "", func() {
		if !pick(c, "keep", t("backup_keep"), &chosen, labels, b.Pending).Width(160).Changed() {
			return
		}
		// Keeping fewer deletes stored backups: confirmed first.
		// Keeping all deletes nothing and is saved at once.
		if d.keep = counts[chosen]; d.keep > 0 {
			d.keeping = true
			return
		}
		m.keepBackups(c, 0)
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
		a.Import(func(path string) { d.openRestore(BackupRestore{File: path}) })
	})
	kit.Entry(c, "storage-restore", func() { ui.Text(c, t("backup_restore_storage")).FontSize(kit.RowFont) }, nil, func() {
		kit.TextAction(c.Key("action"), t("backup_restore"), b.Pending || !target).OnClick(func() {
			if a == nil {
				notice(c)
				return
			}
			d.records = true
			a.List()
		})
	})
	kit.Entry(c, "clean-storage", func() { ui.Text(c, t("backup_clean_storage")).FontSize(kit.RowFont) }, nil, func() {
		busy := m.Busy[BusyBackup+"clean-storage"]
		kit.TextActionBusy(c.Key("action"), t("backup_clean_storage_action"), busy || b.Pending, busy).OnClick(func() {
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
	kit.Entry(c, "archives", func() { ui.Text(c, t("backup_archived_sessions")).FontSize(kit.RowFont) }, nil, func() {
		kit.TextAction(c.Key("action"), t("backup_manage"), locked).OnClick(func() { d.archives = true })
	})
	kit.Entry(c, "archive-all", func() { ui.Text(c, t("backup_archive_all")).FontSize(kit.RowFont) }, nil, func() {
		kit.TextActionBusy(c.Key("action"), t("backup_archive_all_action"), locked || m.Sessions == 0 || a != nil && a.ArchiveBlocked, m.Busy[BusyBackup+"archive"]).OnClick(func() {
			if a == nil {
				notice(c)
				return
			}
			a.ArchiveAll()
		})
	})
	kit.Entry(c, "delete-all", func() { ui.Text(c, t("backup_delete_all")).FontSize(kit.RowFont) }, func() {
		noSessions := m.Live && m.Sessions == 0 && len(m.Archived) == 0
		kit.DangerBusy(c.Key("action"), t("backup_delete_all_action"), m.Busy[BusyBackup+"delete"]).Height(28).Disabled(locked || noSessions || m.Busy[BusyBackup+"delete"]).OnClick(func() {
			if a == nil {
				d.deleting = true
				return
			}
			if a.PrepareDelete != nil {
				d.remove = a.PrepareDelete("")
				d.deleting = d.remove != nil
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
	kit.Dialog(c.Key("storage"), &d.editing, func() {
		kit.DialogHeader(c, title)
		kit.DialogBody(c.Key("body")).Grow(1).Shrink(1).Gap(16).Children(func() {
			kit.Segmented(c, "tabs", &x.Tab, []string{t("backup_webdav"), t("backup_s3"), t("backup_local")}, kit.SegmentedProps{Block: true, Disabled: retry}).Label(title)
			input := func(key string, value *string, secret, kept bool) {
				label := t(key)
				kit.Field(c, key, label, "", func() {
					in := ui.TextInput(c.Key("input"), value).Label(label).FillWidth().Disabled(retry)
					if secret {
						in.Password()
					}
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
					ui.Row(c).Gap(8).Children(func() {
						ui.TextInput(c.Key("input"), &x.Directory).Label(label).ReadOnly(true).Grow(1)
						// The folder picker browses the host's disk.
						kit.Secondary(c.Key("choose"), t("backup_choose_directory")).Disabled(retry).OnClick(func() {
							if a := m.BackupActions; a != nil {
								a.ChooseFolder(x.Directory, func(path string) { x.Directory = path })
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
				kit.TextAction(c.Key("clear"), t("backup_clear_credentials"), retry).AlignSelf(ui.Start).OnClick(func() {
					x.CredentialsSet = false
				})
			}
		})
		DialogFooter(c, action, func() { d.editing = false }, func() {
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
	}).Width(min(600, width(c)-48)).Label(title)
}

// archivesDialog lists archived sessions with individual and selection actions.
func archivesDialog(c *ui.Context, m *Model) {
	d := &m.backups
	if !d.archives {
		d.archiveSelection.Reset()
		return
	}
	p := theme.Of(c)
	t := func(k string) string { return i18n.T(c, k) }
	locked := m.BackupActions != nil && (m.BackupActions.ArchiveUnavailable || m.BackupActions.ArchiveBusy)
	title := t("backup_archived_sessions")
	kit.Dialog(c.Key("archives"), &d.archives, func() {
		kit.DialogHeader(c, title)
		if len(m.Archived) == 0 {
			d.archiveSelection.Reset()
			kit.Result(c, kit.ResultProps{Icon: icons.Archive, Title: t("backup_no_archived"), Card: true})
		} else {
			order := make([]string, 0, len(m.Archived))
			for _, a := range m.Archived {
				order = append(order, a.ID)
			}
			ui.Scroll(c.Key("list")).Role(ui.RoleList).Grow(1).Shrink(1).Dividers(1, p.Border).Children(func() {
				for _, a := range m.Archived {
					archiveRow(c, m, a, order, locked)
				}
			})
		}
		kit.DialogFooter(c, func() {
			kit.Secondary(c.Key("close"), t("close")).OnClick(func() { d.archives = false })
		})
	}).Width(min(560, width(c)-48)).Label(title)
}

func archiveRow(c *ui.Context, m *Model, a viewmodel.Archived, order []string, locked bool) {
	p := theme.Of(c)
	unarchiveLabel, deleteLabel := i18n.T(c, "backup_unarchive"), i18n.T(c, "backup_delete")
	at := ""
	if !a.At.IsZero() {
		at = a.At.Format(time.DateOnly)
	}
	row := kit.Entry(c, a.ID, func() { kit.Record(c, a.Title, at) }, nil, func() {
		kit.TextActionBusy(c.Key("unarchive"), unarchiveLabel, locked, m.Busy[BusyBackup+"unarchive/"+a.ID]).OnClick(func() {
			m.unarchiveSelection(c, []string{a.ID})
		})
		kit.TextActionBusy(c.Key("delete"), deleteLabel, locked, m.Busy[BusyBackup+"delete/"+a.ID]).TextColor(p.Danger).OnClick(func() {
			m.prepareArchiveDeletion(c, a, []string{a.ID})
		})
	}).Focusable().Role(ui.RoleListItem).Label(a.Title).Cursor(ui.CursorPointer)
	selection := &m.backups.archiveSelection
	if row.Clicked() {
		selection.Click(a.ID, order, row.ClickModifiers())
	}
	menuTargets := ui.Local(row, "archive-menu-targets", func() []string { return nil })
	row.ContextMenu(func(menu *ui.Menu) {
		unarchive := menu.Item(unarchiveLabel).Disabled(locked)
		remove := menu.Item(deleteLabel).Danger().Disabled(locked)
		switch {
		case unarchive.Chosen():
			m.unarchiveSelection(c, *menuTargets)
		case remove.Chosen():
			m.prepareArchiveDeletion(c, a, *menuTargets)
		default:
			// MyGo rebuilds the native menu on choice, so keep its opening targets.
			wasSelected := selection.Has(a.ID)
			*menuTargets = selection.Context(a.ID, order)
			if !wasSelected {
				c.Invalidate()
			}
		}
	})
	selected := selection.Has(a.ID)
	row.AccessSelected(selected)
	if selected {
		row.Background(p.Selected()).Radius(p.Radius)
	}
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
	}
}
