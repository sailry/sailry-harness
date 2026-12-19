package model

import (
	"net/http"
	"strings"

	"charm.land/fantasy"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const responsesTurnHeader = "X-Codex-Turn-State"

type responsesTurnScope struct {
	provider protocol.ProviderID
	session  protocol.SessionID
	turn     protocol.TurnID
}

func responsesScope(b Binding) responsesTurnScope {
	return responsesTurnScope{provider: b.Provider.ID, session: b.Session, turn: b.Turn}
}

// Only the Responses streaming path participates. Discovery, summaries using a
// separate client, and native compaction never inherit another stream's state.
func (model *sdkModel) prepareResponsesRoute(r *http.Request, call fantasy.Call) bool {
	scope := model.config.responsesScope
	params, _ := call.ProviderOptions[parametersKey].(*callParameters)
	if scope.session == (protocol.SessionID{}) || scope.turn == (protocol.TurnID{}) || params == nil || params.responsesScope != scope {
		return false
	}
	if params.Body["prompt_cache_key"] != scope.session.String() {
		return false
	}
	id := scope.session.String()
	// Explicit provider or request overrides take precedence, including empty
	// headers. Do not combine a custom identity with a learned route.
	for _, name := range []string{"Session-Id", "Thread-Id", "X-Session-Affinity", "X-Session-Id"} {
		if values := r.Header.Values(name); values != nil && (len(values) != 1 || values[0] != id) {
			return false
		}
	}
	r.Header.Set("Session-Id", id)
	r.Header.Set("Thread-Id", id)
	if r.Header.Values(responsesTurnHeader) != nil || len(call.Headers) != 0 {
		return false
	}
	if route := model.turnRoute.Load(); route != nil {
		r.Header.Set(responsesTurnHeader, *route)
	}
	return true
}

// A successful provider response may establish an opaque route for this turn.
// The first valid value wins. Never persist it or put it in the prompt.
func (model *sdkModel) rememberResponsesRoute(headers http.Header) {
	values := headers.Values(responsesTurnHeader)
	if len(values) != 1 || model.turnRoute.Load() != nil {
		return
	}
	value := values[0]
	if len(value) == 0 || len(value) > 4096 || strings.TrimSpace(value) != value {
		return
	}
	for i := range len(value) {
		if value[i] < ' ' || value[i] > '~' {
			return
		}
	}
	model.turnRoute.CompareAndSwap(nil, &value)
}
