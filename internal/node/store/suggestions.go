package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/sailry/sailry-harness/internal/node/agent/model"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ReadSuggestionSettings returns the current user's follow-up suggestion
// settings. Suggestions are on until the user saves otherwise.
func ReadSuggestionSettings(ctx context.Context, db *sql.Conn) (protocol.ConversationSuggestionSettings, error) {
	value, err := readPersonalSetting[protocol.ConversationSuggestionSettings](ctx, db, "suggestions")
	if err != nil || value == nil {
		return protocol.DefaultConversationSuggestionSettings(), err
	}
	return *value, nil
}

// EnsureDefaultSuggestionsDisabled writes Enabled=false when no personal
// suggestions setting has been saved yet, so products that opt out avoid
// background follow-up model requests by default while honoring explicit
// user changes in Settings.
func EnsureDefaultSuggestionsDisabled(ctx context.Context, db *sql.Conn) error {
	value, err := readPersonalSetting[protocol.ConversationSuggestionSettings](ctx, db, "suggestions")
	if err != nil || value != nil {
		return err
	}
	body, err := encode(protocol.ConversationSuggestionSettings{Enabled: false})
	if err != nil {
		return err
	}
	return writePersonalSetting(ctx, db, "suggestions", body)
}

func SaveSuggestionSettings(ctx context.Context, db *sql.Conn, input protocol.ConversationSuggestionSettings) (protocol.ConversationSuggestionSettings, []protocol.Event, error) {
	current, err := ReadSuggestionSettings(ctx, db)
	if err != nil {
		return protocol.ConversationSuggestionSettings{}, nil, err
	}
	if err = checkRevision(current.Revision, input.Revision); err != nil {
		return protocol.ConversationSuggestionSettings{}, nil, err
	}
	stored := protocol.ConversationSuggestionSettings{Enabled: input.Enabled}
	if input.Model != nil {
		choice := *input.Model
		if choice.Provider == (protocol.ProviderID{}) || choice.Model == "" {
			return protocol.ConversationSuggestionSettings{}, nil, invalid("suggestion model requires a provider and a model")
		}
		// A kept choice may already be unavailable; only a new one has to run.
		if current.Model == nil || *current.Model != choice {
			provider, err := suggestionProvider(ctx, db, choice)
			if err != nil {
				return protocol.ConversationSuggestionSettings{}, nil, err
			}
			if provider == nil {
				return protocol.ConversationSuggestionSettings{}, nil, fault(protocol.ErrorCodeNotConfigured, "suggestion model is unavailable")
			}
		}
		stored.Model = &choice
	}
	if stored.Revision, err = nextRevision(input.Revision); err != nil {
		return protocol.ConversationSuggestionSettings{}, nil, err
	}
	body, err := encode(stored)
	if err != nil {
		return protocol.ConversationSuggestionSettings{}, nil, err
	}
	if err = writePersonalSetting(ctx, db, "suggestions", body); err != nil {
		return protocol.ConversationSuggestionSettings{}, nil, err
	}
	return stored, []protocol.Event{{Kind: "suggestion_settings_changed", Data: protocol.EventSuggestionSettingsChangedPayload{Revision: stored.Revision}}}, nil
}

// suggestionProvider captures the chosen provider while it is enabled,
// listed and still offers the model; nil otherwise.
func suggestionProvider(ctx context.Context, db *sql.Conn, choice protocol.ConversationSuggestionModel) (*protocol.ConversationProvider, error) {
	saved, err := readProviderConfiguration(ctx, db, choice.Provider)
	if err != nil {
		return nil, err
	}
	if saved == nil || !saved.Listed || saved.Provider == nil || !saved.Provider.Enabled {
		return nil, nil
	}
	provider, err := CaptureProvider(ctx, db, *saved.Provider)
	if err != nil {
		// A provider whose channel declaration no longer resolves cannot run.
		return nil, nil
	}
	if len(provider.Models) > 0 && !slices.ContainsFunc(provider.Models, func(entry protocol.ConversationModel) bool { return entry.ID == choice.Model }) {
		return nil, nil
	}
	return &provider, nil
}

// SuggestionBinding binds the configured suggestion model to its current
// credential. ok is false when that model can no longer run.
func SuggestionBinding(ctx context.Context, db *sql.Conn, node protocol.NodeID, choice protocol.ConversationSuggestionModel, session protocol.SessionID) (binding model.Binding, ok bool, err error) {
	provider, err := suggestionProvider(ctx, db, choice)
	if err != nil || provider == nil {
		return model.Binding{}, false, err
	}
	binding, err = ResolveMediaBinding(ctx, db, node, *provider, choice.Model, session)
	return binding, err == nil, err
}

// SaveTurnSuggestions records follow-up prompts on a completed task turn
// that is still the latest run of an active session: guidance it joined
// does not count as later. ok is false, and nothing is written, otherwise.
func SaveTurnSuggestions(ctx context.Context, db *sql.Conn, turn protocol.TurnID, suggestions []string) (protocol.ConversationRun, bool, error) {
	run, err := ReadAgentRun(ctx, db, turn)
	if err != nil || run.Kind != protocol.ConversationRunKindTask || run.Status != protocol.ConversationStatusCompleted || len(suggestions) == 0 {
		return run, false, err
	}
	var superseded bool
	err = db.QueryRowContext(ctx, `SELECT s.state!='active' OR EXISTS(SELECT 1 FROM agent_runs a JOIN turns t ON t.id=a.turn
		WHERE t.session=s.id AND a.turn!=?2 AND json_extract(a.body,'$.sequence')>?3 AND coalesce(json_extract(a.body,'$.joined'),'')!=?2)
		FROM sessions s WHERE s.id=?1`, run.Session.String(), turn.String(), run.Sequence).Scan(&superseded)
	if errors.Is(err, sql.ErrNoRows) {
		return run, false, nil
	}
	if err != nil || superseded {
		return run, false, err
	}
	run.Suggestions = slices.Clone(suggestions)
	if err = putAgentRun(ctx, db, run); err != nil {
		return run, false, err
	}
	return run, true, nil
}
