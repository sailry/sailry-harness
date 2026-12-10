package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	smartApprovalTimeout     = 15 * time.Second
	smartApprovalMaxTokens   = int64(256)
	smartApprovalMaxBytes    = 1024
	smartApprovalMaxArgBytes = 32768
	smartApprovalSystem      = `You are the sole automated security reviewer operating under Smart Permission. Evaluate one pending tool approval request and make a final binary decision — never escalate to manual human review.
Return STRICT JSON only: {"decision":"approve"|"deny","reason":"one short sentence"}
Rules:
- "approve": safe, routine, reversible, or clearly justified in-scope operations for the user's request (running tests, builds, linters, type checks, read-only shell/git inspection, read-only inspection or builds/tests involving linked local sibling repositories such as go.work or local path dependencies, local dev installs, safe diagnostic commands, requested workspace edits, creating or editing versioned studio documents, spreadsheets, or media assets inside the current project).
- "deny": destructive or irreversible external side effects (force push, unrequested rm -rf, deploying, billing/account actions), touching secrets/credentials/unrelated system files, clearly unsafe or out-of-scope operations, or whenever safety cannot be established.`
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
		reason := strings.TrimSpace(v.Reason)
		if reason == "" {
			reason = "Denied automatically by Smart Permission AI reviewer"
		}
		return "deny", reason, true
	default:
		return "", "", false
	}
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

func smartApprovalPrompt(inv *store.AgentInvocation, toolName string, arguments json.RawMessage) string {
	var b strings.Builder
	scope := "projectless conversation"
	if inv.Session.Project != nil {
		scope = "project conversation (project file edits are already allowed)"
	}
	fmt.Fprintf(&b, "Scope: %s\nTool: %s\n", scope, toolName)
	if msg := strings.TrimSpace(inv.Message.Text); msg != "" {
		msg = truncateUTF8Bytes(msg, 600)
		fmt.Fprintf(&b, "User request: %s\n", msg)
	}
	if args := strings.TrimSpace(string(arguments)); args != "" {
		args = truncateUTF8Bytes(args, smartApprovalMaxArgBytes)
		fmt.Fprintf(&b, "Arguments: %s\n", args)
	}
	b.WriteString("Reply with JSON only.")
	return b.String()
}

func (r *Runtime) reviewSmartApproval(x *execution, approval protocol.ConversationApproval, toolName string, arguments json.RawMessage) bool {
	inv := x.inv
	if inv == nil || inv.Provider == nil || r.model == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(x.ctx, smartApprovalTimeout)
	defer cancel()

	// Never let the automated reviewer approve arguments whose tail was
	// truncated out of its prompt; fail closed with an explicit denial.
	if len(strings.TrimSpace(string(arguments))) > smartApprovalMaxArgBytes {
		return r.resolveSmartApproval(x, inv, approval, "deny", "Smart Permission refused to auto-approve tool arguments exceeding automatic inspection limit")
	}

	binding, err := model.Capture(*inv.Provider, inv.Turn.Config, inv.Secret, approval.Session)
	if err != nil {
		return false
	}
	if inv.EffectiveCredential != nil {
		ref := *inv.EffectiveCredential
		binding.Config.Credential = &ref
	}
	binding.Discussion = inv.Session.IsSailryBotDiscussion()
	binding, output := model.Lightweight(binding, smartApprovalMaxTokens)
	languageModel, err := r.model(ctx, binding)
	if err != nil {
		return x.ctx.Err() != nil
	}
	if model.RouteOf(languageModel, binding.Session).Session {
		binding.Session = protocol.SessionID{}
		if languageModel, err = r.model(ctx, binding); err != nil {
			return x.ctx.Err() != nil
		}
	}
	req := canonical.NewRecord(approval.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, smartApprovalPrompt(inv, toolName, arguments))), r.clock.Now())
	call, err := model.BuildCall(binding, model.Request{System: smartApprovalSystem, Records: []canonical.Record{req}, MaxOutputTokens: &output})
	if err != nil {
		return false
	}
	var text strings.Builder
	collect := func(part fantasy.StreamPart) bool {
		if part.Type == fantasy.StreamPartTypeTextDelta && text.Len() < smartApprovalMaxBytes {
			text.WriteString(part.Delta)
		}
		return true
	}
	if err = model.Run(model.WithCooldown(ctx, r.cooldowns, model.CredentialCooldownKey(binding)), languageModel, call, model.SummaryPurpose, r.clock, nil, collect, nil); err != nil {
		return x.ctx.Err() != nil
	}
	decisionKind, reason, ok := parseSmartApprovalDecision(text.String())
	if !ok {
		decisionKind = "deny"
		reason = "Smart Permission AI reviewer returned an inconclusive verdict"
	}

	return r.resolveSmartApproval(x, inv, approval, decisionKind, reason)
}

func (r *Runtime) resolveSmartApproval(x *execution, inv *store.AgentInvocation, approval protocol.ConversationApproval, decisionKind, reason string) bool {
	r.decisions.Lock()
	defer r.decisions.Unlock()
	publication := r.LockPublication()
	defer publication()

	var resolved protocol.ConversationApproval
	var changed bool
	var alreadySettled bool
	err := r.db.Write(x.ctx, func(db *sql.Conn) error {
		cur, err := store.ReadApproval(x.ctx, db, approval.ID)
		if err != nil {
			return err
		}
		if cur.State != protocol.ConversationApprovalStatePending {
			alreadySettled = true
			return nil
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
	if err != nil {
		return x.ctx.Err() != nil
	}
	if alreadySettled {
		return true
	}
	if !changed {
		return false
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
	return true
}

func (r *Runtime) notifyManualApprovalFallback(x *execution, approval protocol.ConversationApproval) {
	publication := r.LockPublication()
	defer publication()
	var emitted bool
	err := r.db.Write(x.ctx, func(db *sql.Conn) error {
		events, err := store.NotifyWaitingApproval(x.ctx, db, approval.Session, approval.Turn, r.clock.Now())
		if err != nil || len(events) == 0 {
			return err
		}
		emitted = true
		_, err = store.RecordEvents(x.ctx, db, r.node, events)
		return err
	})
	if err != nil || !emitted {
		return
	}
	r.publish()
	r.RefreshCommitted(approval.Session)
}
