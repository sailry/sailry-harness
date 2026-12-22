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
	"github.com/sailry/sailry-harness/internal/protocol"
)

// StandingApprovalOperations lists common approval-gated tool operations
// offered by the Add standing approval dialog.
var StandingApprovalOperations = []protocol.ToolOperation{
	protocol.ToolOperationStartProjectTask,
	protocol.ToolOperationCreateProjectTodo,
	protocol.ToolOperationRunCommand,
	protocol.ToolOperationWriteFile,
	protocol.ToolOperationEditFile,
	protocol.ToolOperationDeleteFile,
	protocol.ToolOperationMoveFile,
	protocol.ToolOperationApplyChanges,
	protocol.ToolOperationControlBrowser,
	protocol.ToolOperationControlExternalBrowser,
	protocol.ToolOperationControlComputer,
}

// StandingApprovalRow is one standing approval grant projected for Settings › Permissions.
type StandingApprovalRow struct {
	ID          string
	Revision    uint64
	Module      string
	Operation   string
	ProjectID   string
	ProjectName string
	MaxUses     uint64 // 0 means unlimited
	Uses        uint64
	ExpiresAtMs int64 // 0 means never
	CreatedAtMs int64
	RevokedAtMs int64 // 0 means not revoked
	Note        string
	Active      bool
	Status      string // "active", "revoked", "expired", "exhausted"
}

// StandingApprovalProject names one project offered in the scope picker.
type StandingApprovalProject struct {
	ID   string
	Name string
}

// StandingApprovalDraft holds the Add standing approval dialog's editable state.
type StandingApprovalDraft struct {
	Module      string
	Operation   string
	ProjectID   string // empty selects all projects
	ExpiryIndex int    // 0=24h, 1=7d, 2=30d, 3=None
	MaxUsesIdx  int    // 0=10, 1=50, 2=Unlimited
	Note        string
}

func defaultStandingApprovalDraft() StandingApprovalDraft {
	return StandingApprovalDraft{
		Module:      "",
		Operation:   string(protocol.ToolOperationStartProjectTask),
		ProjectID:   "",
		ExpiryIndex: 1, // 7 days
		MaxUsesIdx:  0, // 10 uses
		Note:        "",
	}
}

// StandingApprovalsState holds the standing approvals list and dialog state on
// Settings › Permissions.
type StandingApprovalsState struct {
	Loaded      bool
	Loading     bool
	LoadFailed  bool
	Pending     bool
	LocalOnly   bool
	Unavailable bool
	ShowHistory bool
	Grants      []StandingApprovalRow
	Projects    []StandingApprovalProject
	DialogOpen  bool
	Draft       StandingApprovalDraft
}

// StandingApprovalActions connects the Settings › Permissions standing
// approvals section to the local Node.
type StandingApprovalActions struct {
	Create  func(StandingApprovalDraft)
	Revoke  func(id string, revision uint64)
	Refresh func()
}

func standingApprovalsSection(c *ui.Context, m *Model) {
	s := &m.StandingApprovals
	type listState struct{ localOnly, unavailable, loading, failed, history, pending bool }
	state := ObserveValue(m, func() listState {
		return listState{s.LocalOnly, s.Unavailable, s.Loading && !s.Loaded, s.LoadFailed && !s.Loaded, s.ShowHistory, s.Pending}
	})
	grants := ObserveRows(m, func() []StandingApprovalRow { return s.Grants })
	ui.Dynamic(func() {
		state()
		grants()
		standingApprovalList(c, m)
	})
	open := ObserveValue(m, func() bool { return s.DialogOpen })
	ui.Show(open, func() {
		pending := ObserveValue(m, func() bool { return s.Pending })
		projects := ObserveRows(m, func() []StandingApprovalProject { return s.Projects })
		ui.Dynamic(func() {
			pending()
			projects()
			standingApprovalAddDialog(c, m)
		})
	})
}

func standingApprovalList(c *ui.Context, m *Model) {
	s := &m.StandingApprovals
	t := func(k string, args ...any) string { return i18n.T(c, k, args...) }
	var active, history []StandingApprovalRow
	for _, g := range s.Grants {
		if g.Active {
			active = append(active, g)
		} else {
			history = append(history, g)
		}
	}
	kit.Group(c, "standing-approvals", t("standing_approvals_title"), t("standing_approvals_description"), func() {
		if s.LocalOnly || s.Unavailable {
			return
		}
		if len(history) > 0 {
			label := t("standing_approvals_show_history")
			kit.GhostLook(c, ui.ButtonBase().Key("history").Label(label), s.ShowHistory).Style(style.Height(28), style.PaddingX(8), style.Gap(6), style.Shrink(0)).Children(func() {
				ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true))
			}).OnClick(func() {
				defer m.Refresh()
				s.ShowHistory = !s.ShowHistory
			})
		}
		if s.Pending {
			kit.BusyAction(c, t("standing_approvals_add")).Key("add")
			return
		}
		kit.Action(c, icons.Plus, t("standing_approvals_add"), false).Key("add").OnClick(func() {
			defer m.Refresh()
			s.Draft = defaultStandingApprovalDraft()
			s.DialogOpen = true
		})
	}, func() {
		switch {
		case s.Unavailable:
			settingsTargetStatus(c, "connections_offline")
		case s.LocalOnly:
			kit.Result(c, kit.ResultProps{Icon: icons.Info, Title: t("standing_approvals_local_only"), Card: true})
		case s.Loading && !s.Loaded:
			kit.Result(c, kit.ResultProps{Status: kit.ResultInfo, Title: t("standing_approvals_loading"), Card: true})
		case s.LoadFailed && !s.Loaded:
			kit.Result(c, kit.ResultProps{
				Status: kit.ResultError,
				Title:  t("standing_approvals_load_failed"),
				Card:   true,
				Extra: func() {
					kit.Secondary(c, t("settings_retry")).Key("retry").OnClick(func() {
						defer m.Refresh()
						if m.StandingApprovalActions == nil || m.StandingApprovalActions.Refresh == nil {
							notice(c)
							return
						}
						m.StandingApprovalActions.Refresh()
					})
				},
			})
		case len(active) == 0 && (!s.ShowHistory || len(history) == 0):
			kit.Result(c, kit.ResultProps{Icon: icons.Inbox, Title: t("standing_approvals_empty"), Card: true})
		default:
			if len(active) > 0 {
				kit.Card(c, func() {
					for _, g := range active {
						standingApprovalRow(c, m, g, true)
					}
				})
			} else {
				kit.Result(c, kit.ResultProps{Icon: icons.Inbox, Title: t("standing_approvals_empty"), Card: true})
			}
			if s.ShowHistory && len(history) > 0 {
				p := theme.Of(c)
				ui.Column().Key("history-list").Style(style.Gap(8), style.Margin(4, 0, 0, 0)).Children(func() {
					ui.Text(t("standing_approvals_history_title")).Style(style.FontSize(kit.CaptionFont), style.TextColor(p.MutedForeground))
					kit.Card(c, func() {
						for _, g := range history {
							standingApprovalRow(c, m, g, false)
						}
					})
				})
			}
		}
	})
}

func standingApprovalRow(c *ui.Context, m *Model, g StandingApprovalRow, canRevoke bool) {
	t := func(k string, args ...any) string { return i18n.T(c, k, args...) }
	s := &m.StandingApprovals
	projectLabel := g.ProjectName
	if projectLabel == "" {
		if g.ProjectID != "" {
			projectLabel = g.ProjectID
		} else {
			projectLabel = t("standing_approvals_all_projects")
		}
	}
	title := g.Module + " · " + g.Operation
	var parts []string
	parts = append(parts, projectLabel)
	if g.MaxUses > 0 {
		parts = append(parts, t("standing_approvals_uses_bounded", "used", g.Uses, "max", g.MaxUses))
	} else {
		parts = append(parts, t("standing_approvals_uses_unbounded", "used", g.Uses))
	}
	if g.ExpiresAtMs > 0 {
		parts = append(parts, t("standing_approvals_expires_at", "time", time.UnixMilli(g.ExpiresAtMs).Local().Format("2006-01-02 15:04")))
	} else {
		parts = append(parts, t("standing_approvals_no_expiry"))
	}
	if g.Note != "" {
		parts = append(parts, g.Note)
	}
	kit.Row(c, g.ID, title, strings.Join(parts, " · "), func() {
		if canRevoke {
			small(c, "revoke", t("standing_approvals_revoke")).Disabled(s.Pending).OnClick(func() {
				defer m.Refresh()
				if m.StandingApprovalActions == nil || m.StandingApprovalActions.Revoke == nil {
					notice(c)
					return
				}
				m.StandingApprovalActions.Revoke(g.ID, g.Revision)
			})
			return
		}
		statusKey := "standing_approvals_status_expired"
		tone := kit.Neutral
		switch g.Status {
		case "revoked":
			statusKey = "standing_approvals_status_revoked"
			tone = kit.Negative
		case "exhausted":
			statusKey = "standing_approvals_status_exhausted"
			tone = kit.Caution
		}
		kit.Badge(c, t(statusKey), tone)
	})
}

func standingApprovalAddDialog(c *ui.Context, m *Model) {
	s := &m.StandingApprovals
	if !s.DialogOpen {
		return
	}
	t := func(k string, args ...any) string { return i18n.T(c, k, args...) }
	d := &s.Draft
	if d.Operation == "" {
		d.Operation = string(protocol.ToolOperationStartProjectTask)
	}
	opOptions := make([]string, 0, len(StandingApprovalOperations)+1)
	for _, op := range StandingApprovalOperations {
		opOptions = append(opOptions, string(op))
	}
	if !slices.Contains(opOptions, d.Operation) {
		opOptions = append(opOptions, d.Operation)
	}
	projLabels := make([]string, 0, len(s.Projects)+1)
	projValues := make([]string, 0, len(s.Projects)+1)
	projLabels = append(projLabels, t("standing_approvals_all_projects"))
	projValues = append(projValues, "")
	for _, proj := range s.Projects {
		label := proj.Name
		if label == "" {
			label = proj.ID
		}
		projLabels = append(projLabels, label)
		projValues = append(projValues, proj.ID)
	}
	expiryLabels := []string{
		t("standing_approvals_expiry_24h"),
		t("standing_approvals_expiry_7d"),
		t("standing_approvals_expiry_30d"),
		t("standing_approvals_expiry_none"),
	}
	maxUsesLabels := []string{
		"10",
		"50",
		t("standing_approvals_uses_unlimited"),
	}
	module, operation := bind(&d.Module), bind(&d.Operation)
	note, project, expiry, uses := bind(&d.Note), bind(&d.ProjectID), bind(&d.ExpiryIndex), bind(&d.MaxUsesIdx)
	ui.Watch(func() StandingApprovalDraft { m.observe(); return *d }, func(next, _ StandingApprovalDraft) {
		module.Set(next.Module)
		operation.Set(next.Operation)
		note.Set(next.Note)
		project.Set(next.ProjectID)
		expiry.Set(next.ExpiryIndex)
		uses.Set(next.MaxUsesIdx)
	})
	valid := func() bool { return strings.TrimSpace(module.Get()) != "" && strings.TrimSpace(operation.Get()) != "" }
	w := func() float32 { return DialogWidth(c, 560) }
	title := t("standing_approvals_add_title")
	kit.Dialog(c, bind(&s.DialogOpen, m.Refresh), func(panel ui.Element) {
		panel.Key("standing-approval-add").Style(style.Width(w)).Label(title)
		ui.Dynamic(func() {
			kit.DialogHeader(c, title)
			kit.DialogBody(c).Key("body").Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Gap(16)).Children(func() {
				kit.Field(c, "module", t("standing_approvals_module"), "", func() {
					ui.TextInput(module).MaxLength(64).Key("input").Label(t("standing_approvals_module")).
						Placeholder(t("standing_approvals_module_hint")).Style(style.Width(style.Fill)).Disabled(s.Pending)
				})
				kit.Field(c, "operation", t("standing_approvals_operation"), "", func() {
					el := kit.Select(c, "standing-approval-operation", t("standing_approvals_operation"), operation, opOptions, s.Pending).Key("select")
					el.Style(style.Width(style.Fill))
				})
				kit.Field(c, "project", t("standing_approvals_project"), "", func() {
					el := kit.Select(c, "standing-approval-project", t("standing_approvals_project"), project, projLabels, s.Pending, projValues).Key("select")
					el.Style(style.Width(style.Fill))
				})
				kit.Field(c, "expiry", t("standing_approvals_expiry"), "", func() {
					kit.Segmented(c, "standing-approval-expiry", expiry, expiryLabels, kit.SegmentedProps{Block: true, Disabled: s.Pending}).
						Label(t("standing_approvals_expiry"))
				})
				kit.Field(c, "max-uses", t("standing_approvals_max_uses"), "", func() {
					kit.Segmented(c, "standing-approval-max-uses", uses, maxUsesLabels, kit.SegmentedProps{Block: true, Disabled: s.Pending}).
						Label(t("standing_approvals_max_uses"))
				})
				kit.Field(c, "note", t("standing_approvals_note"), "", func() {
					ui.TextInput(note).MaxLength(500).Key("input").Label(t("standing_approvals_note")).
						Placeholder(t("standing_approvals_note_hint")).Style(style.Width(style.Fill)).Disabled(s.Pending)
				})
			})
			kit.DialogFooter(c, func() {
				kit.Secondary(c, t("settings_cancel")).Key("cancel").Disabled(s.Pending).OnClick(func() {
					defer m.Refresh()
					s.DialogOpen = false
				})
				kit.PrimaryBusy(c, t("standing_approvals_create"), false, s.Pending).Disabled(func() bool { return !valid() || s.Pending }).Key("create").OnClick(func() {
					defer m.Refresh()
					if !valid() || s.Pending {
						return
					}
					if m.StandingApprovalActions == nil || m.StandingApprovalActions.Create == nil {
						notice(c)
						s.DialogOpen = false
						return
					}
					m.StandingApprovalActions.Create(*d)
				})
			})
		})
	})
}
