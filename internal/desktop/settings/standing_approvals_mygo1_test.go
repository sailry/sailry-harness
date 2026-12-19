//go:build mygo1

package settings

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStandingApprovalsSectionRenderAndInteractions(t *testing.T) {
	m := NewModel(preview.SettingsData())
	m.Live = true
	now := time.Now()
	expires := now.Add(48 * time.Hour).UnixMilli()
	revokedAt := now.Add(-1 * time.Hour).UnixMilli()
	m.StandingApprovals = StandingApprovalsState{
		Loaded: true,
		Projects: []StandingApprovalProject{
			{ID: "proj-1", Name: "Alpha"},
		},
		Grants: []StandingApprovalRow{
			{
				ID:          "grant-active",
				Revision:    2,
				Module:      "assistant",
				Operation:   string(protocol.ToolOperationStartProjectTask),
				ProjectID:   "proj-1",
				ProjectName: "Alpha",
				MaxUses:     10,
				Uses:        3,
				ExpiresAtMs: expires,
				CreatedAtMs: now.Add(-2 * time.Hour).UnixMilli(),
				Note:        "auto-dispatch",
				Active:      true,
				Status:      "active",
			},
			{
				ID:          "grant-revoked",
				Revision:    3,
				Module:      "assistant",
				Operation:   string(protocol.ToolOperationCreateProjectTodo),
				Uses:        1,
				CreatedAtMs: now.Add(-5 * time.Hour).UnixMilli(),
				RevokedAtMs: revokedAt,
				Active:      false,
				Status:      "revoked",
			},
		},
	}

	var revokedID string
	var revokedRev uint64
	var createdDraft StandingApprovalDraft
	var created bool
	m.StandingApprovalActions = &StandingApprovalActions{
		Revoke: func(id string, revision uint64) {
			revokedID = id
			revokedRev = revision
		},
		Create: func(draft StandingApprovalDraft) {
			created = true
			createdDraft = draft
		},
	}

	tt := ui.NewTester(func() { c := ui.Current(); permissions(c, m) }, 900, 800)
	tt.SetLocale("en")
	tt.Frame()

	if !tt.HasText(i18n.In("en", "standing_approvals_title")) {
		t.Fatal("missing Standing approvals section title")
	}
	if !tt.HasText("assistant · project_tasks.start") {
		t.Fatal("missing active standing approval row")
	}
	// History is collapsed by default.
	if tt.HasText("assistant · project_tasks.create_todo") {
		t.Fatal("revoked standing approval should be hidden before toggling history")
	}

	// Click Revoke on active grant.
	if err := tt.Click(i18n.In("en", "standing_approvals_revoke")); err != nil {
		t.Fatalf("click revoke: %v", err)
	}
	tt.Frame()
	if revokedID != "grant-active" || revokedRev != 2 {
		t.Fatalf("revoke callback = (%q, %d), want (grant-active, 2)", revokedID, revokedRev)
	}

	// Toggle history on and verify revoked row appears.
	if err := tt.Click(i18n.In("en", "standing_approvals_show_history")); err != nil {
		t.Fatalf("click history: %v", err)
	}
	tt.Frame()
	if !tt.HasText("assistant · project_tasks.create_todo") || !tt.HasText(i18n.In("en", "standing_approvals_status_revoked")) {
		t.Fatal("revoked standing approval did not appear after toggling history")
	}

	// Open Add dialog: default module is blank so Create stays blocked until set.
	m.StandingApprovals.Draft = defaultStandingApprovalDraft()
	m.StandingApprovals.DialogOpen = true
	m.Refresh()
	tt.Frame()
	if !tt.HasText(i18n.In("en", "standing_approvals_add_title")) {
		t.Fatal("Add standing approval dialog did not render")
	}
	if err := tt.Click(i18n.In("en", "standing_approvals_create")); err == nil && created {
		t.Fatal("expected create with empty module to stay disabled")
	}
	m.StandingApprovals.Draft.Module = "assistant"
	m.Refresh()
	tt.Frame()
	if err := tt.Click(i18n.In("en", "standing_approvals_create")); err != nil {
		t.Fatalf("click create: %v", err)
	}
	tt.Frame()
	if !created || createdDraft.Module != "assistant" || createdDraft.Operation != string(protocol.ToolOperationStartProjectTask) {
		t.Fatalf("create callback = (%v, %+v)", created, createdDraft)
	}

	// Loading and failed states render feedback and retry action.
	refreshed := false
	m.StandingApprovalActions.Refresh = func() { refreshed = true }
	m.StandingApprovals = StandingApprovalsState{Loading: true}
	m.Refresh()
	tt.Frame()
	if !tt.HasText(i18n.In("en", "standing_approvals_loading")) {
		t.Fatal("loading standing approvals state did not render")
	}
	m.StandingApprovals = StandingApprovalsState{LoadFailed: true}
	m.Refresh()
	tt.Frame()
	if !tt.HasText(i18n.In("en", "standing_approvals_load_failed")) {
		t.Fatal("failed standing approvals state did not render")
	}
	clickButton(t, tt, i18n.In("en", "settings_retry"))
	if !refreshed {
		t.Fatal("retry button did not invoke Refresh")
	}

	// Remote node shows local-only notice and hides active list.
	m.StandingApprovals = StandingApprovalsState{LocalOnly: true}
	m.Refresh()
	tt.Frame()
	if !tt.HasText(i18n.In("en", "standing_approvals_local_only")) {
		t.Fatal("remote host did not show local-only notice")
	}
}
