package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	// followUpTimeout bounds the whole request, its retries included.
	followUpTimeout = 20 * time.Second
	followUpCount   = 3
	followUpRunes   = 60
	followUpOutput  = 1024
	// The request reads about 4 KiB of the turn: the user's message and the
	// final reply, nothing else of the history.
	followUpUserBytes  = 1024
	followUpReplyBytes = 3072
	followUpRawBytes   = 16 << 10
)

const followUpInstruction = `You suggest what the user is likely to say next to an AI assistant.
Reply with only a JSON array of at most 3 strings, or [] when nothing fits.
Each string is one message the user would send next, written from the user's point of view in the language of the user's last message.
Keep each to at most 20 CJK characters or 10 words, on one line, without numbering, quotes or trailing punctuation.
Do not answer for the assistant or repeat what was already settled.`

var followUpNumbering = regexp.MustCompile(`^(?:[-*•·]|\d{1,2}[.)、:：])\s*`)

// followUpTurn reports whether a completed main turn earns suggestions: the
// user's own task, not a notice, a package continuation, or a turn a module,
// wake or external channel admitted.
func followUpTurn(inv *store.AgentInvocation, run protocol.ConversationRun) bool {
	return run.Status == protocol.ConversationStatusCompleted && run.Kind == protocol.ConversationRunKindTask &&
		!run.Notice && run.Continuation == nil && run.TurnOrigin == nil &&
		inv.Run.TurnOrigin == nil && inv.Message.ExternalSender == nil && inv.Provider != nil
}

// suggestFollowUps asks a model for what the user might send after a
// completed turn and records it on that turn. It runs beside the queue, so
// neither the turn nor its successor waits for it, and a failure only logs.
func (r *Runtime) suggestFollowUps(inv *store.AgentInvocation, run protocol.ConversationRun) {
	ctx, cancel := context.WithTimeout(store.WithCapturedUser(store.WithUser(r.ctx, inv.User), inv.StorageUser), followUpTimeout)
	defer cancel()
	suggestions, err := r.requestFollowUps(ctx, inv, run)
	if err == nil && len(suggestions) > 0 {
		err = r.saveFollowUps(ctx, run, suggestions)
	}
	if err != nil && r.ctx.Err() == nil {
		logging.Emit(slog.LevelDebug, slog.String("area", "agent"), slog.String("operation", "follow_up_suggestions"), slog.String("phase", logging.Failed),
			slog.String("session", run.Session.String()), slog.String("turn", run.Turn.String()), slog.String("exception", err.Error()))
	}
}

func (r *Runtime) requestFollowUps(ctx context.Context, inv *store.AgentInvocation, run protocol.ConversationRun) ([]string, error) {
	var settings protocol.ConversationSuggestionSettings
	var reply string
	var binding model.Binding
	configured := false
	err := r.db.Read(ctx, func(db *sql.Conn) error {
		var err error
		if settings, err = store.ReadSuggestionSettings(ctx, db); err != nil || !settings.Enabled {
			return err
		}
		session, err := store.ReadSession(ctx, db, run.Session)
		if err != nil || session.Archived {
			settings.Enabled = false
			return err
		}
		if reply, err = store.ReadTurnReply(ctx, db, run.Session, run.Turn); err != nil || strings.TrimSpace(reply) == "" || settings.Model == nil {
			return err
		}
		binding, configured, err = store.SuggestionBinding(ctx, db, r.node, *settings.Model, run.Session)
		return err
	})
	if err != nil || !settings.Enabled || strings.TrimSpace(reply) == "" {
		return nil, err
	}
	if settings.Model != nil && !configured {
		return nil, errors.New("suggestion model is unavailable")
	}
	if !configured {
		// The turn's own model with the credential its last request used.
		if binding, err = model.Capture(*inv.Provider, inv.Turn.Config, inv.Secret, run.Session); err != nil {
			return nil, err
		}
		if inv.EffectiveCredential != nil {
			reference := *inv.EffectiveCredential
			binding.Config.Credential = &reference
		}
	}
	binding.Discussion = inv.Session.IsSailryBotDiscussion()
	binding, output := model.Lightweight(binding, followUpOutput)
	languageModel, err := r.model(ctx, binding)
	if err != nil {
		return nil, err
	}
	if model.RouteOf(languageModel, binding.Session).Session {
		// An agent session of its own leaves the one holding the history.
		binding.Session = protocol.SessionID{}
		if languageModel, err = r.model(ctx, binding); err != nil {
			return nil, err
		}
	}
	request := canonical.NewRecord(run.Turn, "message", canonical.NewMessage(canonical.User, canonical.Text(0, followUpPrompt(inv.Message.Text, reply))), r.clock.Now())
	call, err := model.BuildCall(binding, model.Request{System: followUpInstruction, Records: []canonical.Record{request}, MaxOutputTokens: &output})
	if err != nil {
		return nil, err
	}
	var text strings.Builder
	collect := func(part fantasy.StreamPart) bool {
		if part.Type == fantasy.StreamPartTypeTextDelta && text.Len() < followUpRawBytes {
			text.WriteString(part.Delta)
		}
		return true
	}
	if err = model.Run(model.WithCooldown(ctx, r.cooldowns, model.CredentialCooldownKey(binding)), languageModel, call, model.SummaryPurpose, r.clock, nil, collect, nil); err != nil {
		return nil, err
	}
	return parseFollowUps(text.String()), nil
}

// saveFollowUps records the suggestions while their turn is still the
// conversation's latest and refreshes the conversation's observers.
func (r *Runtime) saveFollowUps(ctx context.Context, run protocol.ConversationRun, suggestions []string) error {
	unlock := r.LockPublication()
	defer unlock()
	var ok bool
	if err := r.db.Write(ctx, func(db *sql.Conn) error {
		var err error
		_, ok, err = store.SaveTurnSuggestions(ctx, db, run.Turn, suggestions)
		return err
	}); err != nil || !ok {
		return err
	}
	r.RefreshCommitted(run.Session)
	return nil
}

func followUpPrompt(user, reply string) string {
	var prompt strings.Builder
	if user = clipFollowUpText(strings.TrimSpace(user), followUpUserBytes); user != "" {
		prompt.WriteString("User's last message:\n<user>\n" + user + "\n</user>\n\n")
	}
	prompt.WriteString("Assistant's reply:\n<assistant>\n" + clipFollowUpText(strings.TrimSpace(reply), followUpReplyBytes) + "\n</assistant>")
	return prompt.String()
}

// clipFollowUpText keeps at most limit bytes on rune boundaries: the opening
// third and the closing rest, where a reply states its outcome or asks.
func clipFollowUpText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	const gap = "\n…\n"
	head := (limit - len(gap)) / 3
	start, end := head, len(text)-(limit-len(gap)-head)
	for start > 0 && !utf8.RuneStart(text[start]) {
		start--
	}
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end++
	}
	return text[:start] + gap + text[end:]
}

// parseFollowUps reads the model's JSON array, inside a code fence or among
// prose, and keeps at most three distinct single-line prompts.
func parseFollowUps(raw string) []string {
	if open := strings.Index(raw, "```"); open >= 0 {
		body := raw[open+3:]
		if line := strings.IndexByte(body, '\n'); line >= 0 {
			body = body[line+1:]
		}
		if closing := strings.Index(body, "```"); closing >= 0 {
			body = body[:closing]
		}
		raw = body
	}
	start, end := strings.Index(raw, "["), strings.LastIndex(raw, "]")
	if start < 0 || end < start {
		return nil
	}
	var values []any
	if json.Unmarshal([]byte(raw[start:end+1]), &values) != nil {
		return nil
	}
	var result []string
	seen := map[string]bool{}
	for _, value := range values {
		text, ok := value.(string)
		if !ok {
			continue
		}
		text = cleanFollowUp(text)
		key := strings.ToLower(text)
		if text == "" || seen[key] {
			continue
		}
		seen[key] = true
		if result = append(result, text); len(result) == followUpCount {
			break
		}
	}
	return result
}

func cleanFollowUp(text string) string {
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	text = followUpNumbering.ReplaceAllString(text, "")
	text = strings.Trim(text, `"'“”‘’「」『』`+"`")
	if runes := []rune(text); len(runes) > followUpRunes {
		text = string(runes[:followUpRunes])
	}
	return strings.TrimRightFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune(`.,;:!?…。，；：！？、~～·"'“”‘’「」『』`, r)
	})
}
