package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Conversation limits follow the selected user and host independently of
// the machine-wide execution settings and any installed model editor.
func (r *Runtime) bindConversationSettings() settings.WindowBinding {
	return settings.WindowBinding{
		KeepOnOutage: true,
		Mount: func(target settings.PageTarget) settings.PageBinding {
			owner := r.runtimeFor(target.Node)
			if owner.teams == nil {
				owner.initTeams()
			}
			m := target.Model
			saveCompaction := func() {
				if target.Current() {
					owner.saveCompaction()
				}
			}
			saveConcurrency := func() {
				if target.Current() {
					owner.saveConcurrency()
				}
			}
			read := func() {
				owner.compactionObserved = owner.snapshot().CompactionSettingsRevision
				owner.fetchCompaction()
				owner.readTeamSettings()
			}
			read()
			return settings.PageBinding{
				Follow: func() {
					m.SaveCompaction, m.SaveConcurrency = saveCompaction, saveConcurrency
					owner.followCompaction()
					owner.followTeamSettings()
				},
				Recover: read,
				Suspend: func(string) { m.SaveCompaction, m.SaveConcurrency = nil, nil },
				Close: func() {
					m.SaveCompaction, m.SaveConcurrency = nil, nil
					m.Compaction = settings.Stored[float64]{}
					m.Concurrency, m.ConcurrencyReadOnly = settings.Stored[float64]{}, false
					owner.teams.settingsUnknown = nil
				},
			}
		},
	}
}

// A read answered before a save can arrive after the save's answer. Keep
// the latest revision and preserve any draft the user is editing.
func (r *Runtime) fetchCompaction() {
	page := r.currentSettingsPage(settings.Conversation)
	if page == nil {
		return
	}
	r.readPageCommand(page.target, protocol.Command{Kind: "read_compaction_settings"}, func(c *ui.Context, result protocol.Output, err error) {
		if err != nil {
			r.reportKeys(c, err, "compaction_settings_load_failed", "compaction_settings_conflict", "compaction_settings_load_failed")
			return
		}
		value, ok := detail[protocol.ConversationCompactionSettings](result.Data)
		field := &r.App.Settings.Compaction
		if !ok || field.Pending || value.Revision < field.Revision {
			return
		}
		if field.Draft == field.Saved {
			field.Draft = float64(value.Percent)
		}
		field.Saved, field.Revision = float64(value.Percent), value.Revision
	})
}

// followCompaction reads the threshold again when the Node reports a
// revision newer than the one the pages hold, as another controller's save
// is. A save under way or a draft waits, as in the reference.
func (r *Runtime) followCompaction() {
	field := &r.App.Settings.Compaction
	revision := r.snapshot().CompactionSettingsRevision
	if field.Pending || field.Draft != field.Saved || revision == r.compactionObserved {
		return
	}
	r.compactionObserved = revision
	if field.Revision < revision {
		r.fetchCompaction()
	}
}

func (r *Runtime) saveCompaction() {
	s := &r.App.Settings.Compaction
	page := r.currentSettingsPage(settings.Conversation)
	if page == nil || s.Pending || s.Saved == 0 {
		return
	}
	draft := s.Draft
	revision := s.Revision
	s.Pending = true
	command := protocol.Command{Kind: "save_compaction_settings", Data: protocol.ConversationCompactionSettings{Revision: revision, Percent: uint8(draft)}}
	request := r.executeScoped("", command, func(c *ui.Context, out protocol.Output, err error) {
		// The outcome is a toast wherever the pages are; the slider is this
		// Node's only while they show it.
		shown := page.retained()
		if shown {
			s.Pending = false
		}
		if err != nil {
			r.reportKeys(c, err, "compaction_settings_failed", "compaction_settings_conflict", "compaction_settings_unknown")
			return
		}
		if !shown {
			return
		}
		if value, ok := detail[protocol.ConversationCompactionSettings](out.Data); ok {
			s.Saved = float64(value.Percent)
			s.Revision = value.Revision
		} else {
			r.fetchCompaction()
		}
	})
	if request == (protocol.RequestID{}) {
		s.Pending = false
	}
}
