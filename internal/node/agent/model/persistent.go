package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type PersistentMode = providers.PersistentMode

const (
	PersistentManaged   = providers.PersistentManaged
	PersistentCodex     = providers.PersistentCodex
	PersistentResponses = providers.PersistentResponses
)

func PersistentModeFor(binding Binding) PersistentMode {
	if binding.Discussion {
		return PersistentManaged
	}
	return providers.PersistentModeFor(binding.Provider, metadata(binding))
}

// Keep the directive and its clearing message at the same authority on replay,
// even after a turn ends. Only the engine may mark a dedicated context record.
// Check the final projection so edited text cannot inherit the original role.
func longTaskDirective(binding *Binding, record *canonical.Record, message *canonical.Message, text string) bool {
	rt := record.Metadata.Runtime
	if rt == nil || !rt.TurnContext || rt.UserVisible || !rt.AgentVisible || rt.Notes == nil ||
		record.Kind != "message" || record.Provenance.Author != "assistant" || record.Metadata.Input != nil ||
		message.Role != canonical.User || len(message.Content) != 1 || message.PartCount != 1 {
		return false
	}
	ctx := rt.Notes.Context
	if ctx == nil || ctx.LongTaskDirective == "" || len(ctx.Parts) != 1 || ctx.Parts["long_task"] == "" || len(ctx.Retained) != 0 {
		return false
	}
	switch PersistentModeFor(*binding) {
	case PersistentCodex, PersistentResponses:
		return ctx.LongTaskDirective == canonical.LongTaskDirectiveDigest(text)
	}
	return false
}

// PersistentBudgetFor returns the provider's advertised duration. The engine
// owns the local deadline and never renews it on a provider's behalf.
func PersistentBudgetFor(binding Binding) time.Duration {
	switch PersistentModeFor(binding) {
	case PersistentCodex:
		return time.Duration(metadata(binding).Capabilities.Persistent.BudgetSeconds) * time.Second
	case PersistentResponses:
		return 24 * time.Hour
	}
	return 0
}

type persistentFallback struct {
	parameters  callParameters
	temperature *float64
}

func (params *callParameters) configurePersistent(binding Binding, call *fantasy.Call, mode PersistentMode) {
	fallback := &persistentFallback{parameters: *params, temperature: call.Temperature}
	switch mode {
	case PersistentCodex:
		// Codex resolves its local Persistent selection to disabled. The
		// engine owns developer guidance and the root turn's time budget.
		params.Body = maps.Clone(params.Body)
		params.Body["reasoning"] = map[string]any{"effort": "disabled"}
		params.Body["include"] = []string{"reasoning.encrypted_content"}
		call.Temperature = nil
	case PersistentResponses:
		if binding.Session == (protocol.SessionID{}) || binding.Turn == (protocol.TurnID{}) {
			return
		}
		params.Persistent = &persistentRequest{Scope: persistentScope(binding), Outputs: make(map[int]persistentOutput)}
	default:
		return
	}
	params.managed = fallback
}

// A fallback consumes the single existing HTTP resend. Require a structured
// rejection of an option we added. General errors, ambiguous diagnostics and
// follow-up requests must keep the originally selected route.
func persistentRejected(call fantasy.Call, err error) bool {
	params, _ := call.ProviderOptions[parametersKey].(*callParameters)
	if params == nil || params.managed == nil || nativeRequest(call) != nil {
		return false
	}
	var provider *fantasy.ProviderError
	if !errors.As(err, &provider) || provider.StatusCode != 400 && provider.StatusCode != 422 {
		return false
	}
	var body struct {
		Error struct{ Code, Param string } `json:"error"`
	}
	if json.Unmarshal(provider.ResponseBody, &body) != nil {
		return false
	}
	switch body.Error.Code {
	case "unsupported_parameter", "unknown_parameter", "unsupported_value":
	default:
		return false
	}
	if params.Persistent == nil {
		return body.Error.Code == "unsupported_value" && body.Error.Param == "reasoning.effort"
	}
	switch body.Error.Param {
	case "reasoning.experimental", "reasoning.experimental.persistent", "reasoning.experimental.persistent.deadline":
		return true
	case fmt.Sprintf("tools[%d].type", len(call.Tools)):
		return body.Error.Code == "unsupported_value"
	}
	return false
}

// ManagedPersistentCall restores the user's ordinary inference parameters
// after a first-request rejection while retaining the same prompt and tools.
func ManagedPersistentCall(call fantasy.Call) fantasy.Call {
	params, _ := call.ProviderOptions[parametersKey].(*callParameters)
	if params == nil || params.managed == nil {
		return call
	}
	call.ProviderOptions = maps.Clone(call.ProviderOptions)
	call.ProviderOptions[parametersKey] = &params.managed.parameters
	call.Temperature = params.managed.temperature
	return call
}
