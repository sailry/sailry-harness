package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	smartApprovalTimeout   = 15 * time.Second
	smartApprovalMaxTokens = int64(256)
	smartApprovalMaxBytes  = 1024
	smartApprovalSystem    = `You are a security pre-reviewer operating under Smart Permission. Evaluate one pending tool approval request and decide whether it is safe to auto-approve, should be denied, or must be escalated to the human user.
Return STRICT JSON only: {"decision":"approve"|"deny"|"ask","reason":"one short sentence"}
Rules:
- "approve": safe, routine, reversible, clearly in-scope operations (running tests, builds, linters, type checks, read-only shell/git inspection, local dev package installs, safe diagnostic commands).
- "deny": clearly unsafe, out of scope, touches secrets/credentials/unrelated system files, or destructive without user request.
- "ask": irreversible or external side effects (git push, force push, deploy, rm -rf, deleting data outside the workspace, modifying system/credential configs, billing/account actions) or whenever you are uncertain.`
)

type smartApprovalVerdict struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason"`
}

func parseSmartApprovalDecision(raw string) (decision, reason string, ok bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", false
	}
	if start := strings.Index(s, "{"); start >= 0 {
		if end := strings.LastIndex(s, "}"); end > start {
			s = s[start : end+1]
		}
	}
	var v smartApprovalVerdict
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return "", "", false
	}
	switch strings.ToLower(strings.TrimSpace(v.Decision)) {
	case "approve":
		return "approve", strings.TrimSpace(v.Reason), true
	case "deny":
		return "deny", strings.TrimSpace(v.Reason), true
	case "ask":
		return "ask", strings.TrimSpace(v.Reason), true
	default:
		return "", "", false
	}
}

func smartApprovalPrompt(inv *store.AgentInvocation, toolName string, arguments json.RawMessage) string {
	var b strings.Builder
	scope := "projectless conversation"
	if inv.Session.Project != nil {
		scope = "project conversation (project file edits are already allowed)"
	}
	fmt.Fprintf(&b, "Scope: %s\nTool: %s\n", scope, toolName)
	if msg := strings.TrimSpace(inv.Message.Text); msg != "" {
		if len(msg) > 600 {
			msg = msg[:600] + "..."
		}
		fmt.Fprintf(&b, "User request: %s\n", msg)
	}
	if args := strings.TrimSpace(string(arguments)); args != "" {
		if len(args) > 1500 {
			args = args[:1500] + "..."
		}
		fmt.Fprintf(&b, "Arguments: %s\n", args)
	}
	b.WriteString("Reply with JSON only.")
	return b.String()
}

func (r *Runtime) reviewSmartApproval(x *execution, approval protocol.ConversationApproval, toolName string, arguments json.RawMessage) {
	inv := x.inv
	if inv == nil || inv.Provider == nil || r.model == nil {
		return
	}
	ctx, cancel := context.WithTimeout(x.ctx, smartApprovalTimeout)
	defer cancel()

	binding, err := model.Capture(*inv.Provider, inv.Turn.Config, inv.Secret, approval.Session)
	if err != nil {
		return
	}
	if inv.EffectiveCredential != nil {
		ref := *inv.EffectiveCredential
		binding.Config.Credential = &ref
	}
	binding.Discussion = inv.Session.IsSailryBotDiscussion()
	binding, output := model.Lightweight(binding, smartApprovalMaxTokens)
	languageModel, err := r.model(ctx, binding)
	if err != nil {
		return
	}
	if model.RouteOf(languageModel, binding.Session).Session {
		binding.Session = protocol.SessionID{}
		if languageModel, err = r.model(ctx, binding); err != nil {
			return
		}
	}
	req := canonical.NewRecord(approval.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, smartApprovalPrompt(inv, toolName, arguments))), r.clock.Now())
	call, err := model.BuildCall(binding, model.Request{System: smartApprovalSystem, Records: []canonical.Record{req}, MaxOutputTokens: &output})
	if err != nil {
		return
	}
	var text strings.Builder
	collect := func(part fantasy.StreamPart) bool {
		if part.Type == fantasy.StreamPartTypeTextDelta && text.Len() < smartApprovalMaxBytes {
			text.WriteString(part.Delta)
		}
		return true
	}
	if err = model.Run(model.WithCooldown(ctx, r.cooldowns, model.CredentialCooldownKey(binding)), languageModel, call, model.SummaryPurpose, r.clock, nil, collect, nil); err != nil {
		return
	}
	decisionKind, reason, ok := parseSmartApprovalDecision(text.String())
	if !ok || (decisionKind != "approve" && decisionKind != "deny") {
		return
	}

	r.decisions.Lock()
	defer r.decisions.Unlock()
	publication := r.LockPublication()
	defer publication()

	var resolved protocol.ConversationApproval
	var changed bool
	err = r.db.Write(x.ctx, func(db *sql.Conn) error {
		cur, err := store.ReadApproval(x.ctx, db, approval.ID)
		if err != nil || cur.State != protocol.ConversationApprovalStatePending {
			return err
		}
		dec := protocol.ConversationDecision{Kind: decisionKind}
		if decisionKind == "deny" && reason != "" {
			r := reason
			dec = protocol.ConversationDecision{Kind: "deny_with_reason", Data: &r}
		}
		var events []protocol.Event
		resolved, events, err = store.ResolveApproval(x.ctx, db, protocol.CommandResolveApprovalPayload{
			Session:  approval.Session,
			Approval: approval.ID,
			Decision: dec,
		})
		if err != nil {
			return err
		}
		changed = true
		_, err = store.RecordEvents(x.ctx, db, r.node, events)
		return err
	})
	if err != nil || !changed {
		return
	}
	r.publish()
	r.feed.Publish(resolved.Session, protocol.ConversationChange{Kind: "approval", Data: resolved})
	if inv.Session.Delegation != nil && *inv.Session.Delegation != nil {
		r.RefreshCommitted((*inv.Session.Delegation).Session, inv.Run.Turn)
	}
	select {
	case x.wake <- struct{}{}:
	default:
	}
}
