package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/node/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type AgentInstruction = contract.AgentInstruction
type AgentInvocation = contract.AgentInvocation

type AgentState struct {
	Session protocol.Session
	// Records can be shared across snapshots and must stay read-only.
	Records     []canonical.Record
	Context     canonical.Context
	LoadedTools []string
	Reviewed    bool
	// sequence is the last loaded record of history revision history.
	sequence, history uint64
	// HistoryBytes measures stored event bodies without re-encoding them.
	HistoryBytes uint64
	spare        *agentStateSpare
	// Only runtime snapshots can omit display maps or content covered by a handoff.
	replayPrefix, toolPrefix int
	omittedDisplays          bool
	releasedBytes            uint64
}

// A state can have several readers and independent extensions. Only one
// extension may use its backing array past the published read-only prefix.
// Other extensions fall back to an ordinary copy on append.
type agentStateSpare struct {
	claimed atomic.Bool
	records []canonical.Record
}

func (s *AgentState) appendRecords(records []canonical.Record) {
	if len(records) == 0 {
		return
	}
	if len(s.Records) == 0 {
		s.Records = records
	} else {
		if spare := s.spare; spare != nil && len(spare.records) == len(s.Records) &&
			&spare.records[0] == &s.Records[0] && spare.claimed.CompareAndSwap(false, true) {
			s.Records = spare.records
		}
		s.Records = append(s.Records, records...)
	}
	s.sealRecords()
}

func (s *AgentState) sealRecords() {
	s.spare = nil
	if cap(s.Records) > len(s.Records) {
		s.spare = &agentStateSpare{records: s.Records}
		s.Records = slices.Clip(s.Records)
	}
}

type AgentGuidance struct {
	Turn    protocol.QueuedTurn
	Message protocol.ConversationInput
}

func LoadAgentState(ctx context.Context, db *sql.Conn, session protocol.SessionID) (AgentState, error) {
	value, _, err := ExtendAgentState(ctx, db, session, AgentState{})
	return value, err
}

// ExtendAgentState loads a session's state, decoding only the records appended
// after previous, and reports how many leading records it shares with it.
// History only grows within one history revision; after a rewind, or for
// another session, everything is loaded again.
func ExtendAgentState(ctx context.Context, db *sql.Conn, session protocol.SessionID, previous AgentState) (AgentState, int, error) {
	// A caller requesting full history cannot reuse a reduced replay view.
	if previous.replayPrefix != 0 || previous.omittedDisplays {
		previous = AgentState{}
	}
	return extendAgentState(ctx, db, session, previous, false)
}

// ExtendAgentReplayState keeps the runtime's history, including receipts, tool
// pairs and usage. It omits UI display maps and, after a readable handoff,
// covered signatures and tool excerpts. A native-only checkpoint may still
// need the original messages to build a handoff on a model switch.
func ExtendAgentReplayState(ctx context.Context, db *sql.Conn, session protocol.SessionID, previous AgentState) (AgentState, error) {
	state, _, err := extendAgentState(ctx, db, session, previous, true)
	return state, err
}

// ReplayBytes counts only encoded history retained in the idle snapshot.
// Keep HistoryBytes intact for accounting and cold/full load comparisons.
func (s *AgentState) ReplayBytes() uint64 {
	return s.HistoryBytes - min(s.releasedBytes, s.HistoryBytes)
}

// A private append may still share message pointers with another snapshot.
// Detach only the modified message and its content, once per extension.
func (s *AgentState) editReplayMessage(shared []canonical.Record, i int, m *canonical.Message) *canonical.Message {
	if i >= len(shared) || shared[i].Data != m {
		return m
	}
	if &s.Records[0] == &shared[0] {
		s.Records = slices.Clip(slices.Clone(s.Records))
		s.spare = nil
	}
	clone := *m
	clone.Content = slices.Clone(m.Content)
	s.Records[i].Data = &clone
	return &clone
}

// A checkpoint can follow records retained for replay. Stop at its boundary,
// not at the checkpoint itself. A native window and its readable replacement
// can share a boundary. A retreating boundary requires a full reload.
func (s *AgentState) applyReplayCheckpoint(checkpoint *canonical.Compaction, shared []canonical.Record) bool {
	start := max(0, s.replayPrefix-1)
	prefix := s.Records[start : len(s.Records)-1]
	index := slices.IndexFunc(prefix, func(r canonical.Record) bool { return r.ID == checkpoint.Boundary })
	if index < 0 {
		return s.replayPrefix == 0
	}
	if !checkpoint.Readable() {
		return true
	}
	end := start + index + 1
	for i := s.replayPrefix; i < end; i++ {
		message, ok := s.Records[i].Data.(*canonical.Message)
		if !ok || message.Role != canonical.Assistant {
			continue
		}
		for j, block := range message.Content {
			thinking, ok := block.Data.(*canonical.Thinking)
			if !ok || thinking.Signature == nil {
				continue
			}
			s.releasedBytes += uint64(len(*thinking.Signature))
			if i >= len(shared) {
				thinking.Signature = nil
				continue
			}
			message = s.editReplayMessage(shared, i, message)
			clone := *thinking
			clone.Signature = nil
			message.Content[j].Data = &clone
		}
	}
	s.replayPrefix = end
	return true
}

func extendAgentState(ctx context.Context, db *sql.Conn, session protocol.SessionID, previous AgentState, replay bool) (AgentState, int, error) {
	value := AgentState{Records: []canonical.Record{}, LoadedTools: []string{}}
	var err error
	if replay {
		value.Session, err = readSessionDefinition(ctx, db, session)
	} else {
		value.Session, err = ReadSession(ctx, db, session)
	}
	if err != nil {
		return value, 0, err
	}
	if value.history, err = historyRevision(ctx, db, session); err != nil {
		return value, 0, err
	}
	reused, captured := 0, false
	if previous.Session.ID == session && previous.history == value.history {
		value.Records, value.sequence = slices.Clip(previous.Records), previous.sequence
		value.HistoryBytes, value.spare = previous.HistoryBytes, previous.spare
		value.replayPrefix, value.toolPrefix = previous.replayPrefix, previous.toolPrefix
		value.releasedBytes = previous.releasedBytes
		value.omittedDisplays = previous.omittedDisplays
		reused, captured = len(previous.Records), previous.Context.Captured
	}
	// On a cold read, decode directly into the final slice. A bounded count
	// over the membership index avoids repeated growth and checkpoint copies.
	// Extensions keep a private tail until it is ready to publish.
	var added []canonical.Record
	dst := &added
	if reused == 0 {
		var count int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM (SELECT 1 FROM conversation_events WHERE session=?1 LIMIT 65536)", session.String()).Scan(&count); err != nil {
			return AgentState{}, 0, err
		}
		value.Records = make([]canonical.Record, 0, count+min(count/4, 128))
		dst = &value.Records
	}
	rows, err := db.QueryContext(ctx, "SELECT h.sequence,e.body FROM conversation_events h JOIN agent_events e ON e.sequence=h.sequence WHERE h.session=?1 AND h.sequence>?2 ORDER BY h.sequence", session.String(), value.sequence)
	if err != nil {
		return value, 0, err
	}
	var decoder protocol.HistoryDecoder
	var body sql.RawBytes
	for rows.Next() {
		if err = rows.Scan(&value.sequence, &body); err != nil {
			rows.Close()
			return AgentState{}, 0, err
		}
		*dst = append(*dst, canonical.Record{})
		record := &(*dst)[len(*dst)-1]
		if err = decoder.Decode(body, record); err != nil {
			rows.Close()
			return AgentState{}, 0, err
		}
		// Only transcript projection uses these maps. Drop references on the
		// newly decoded record, keeping speakers, failure details and actual
		// calls. The decoder may share a map with other immutable records.
		if p := record.Metadata.Presentation; replay && p != nil && (p.Displays != nil || p.Groupings != nil || p.Tools != nil) {
			p.Displays, p.Groupings, p.Tools = nil, nil, nil
			value.omittedDisplays = true
		}
		if record.Metadata.Context != nil && record.Metadata.Context.Captured {
			captured = true
		}
		if record.Kind == "configuration" {
			if c, ok := record.Data.(*canonical.Configuration); ok && c.Context.Captured {
				captured = true
			}
		}
		value.HistoryBytes += uint64(len(body))
		if replay && record.Kind == "compaction" {
			// Release each covered segment as we read it, rather than keeping
			// every signature alive until the last row of a long session.
			checkpoint := record.Checkpoint()
			value.appendRecords(added)
			added = nil
			if checkpoint != nil && !value.applyReplayCheckpoint(checkpoint, previous.Records[:reused]) {
				if err := rows.Close(); err != nil {
					return AgentState{}, 0, err
				}
				return extendAgentState(ctx, db, session, AgentState{}, false)
			}
			if reused == 0 {
				value.trimReplayTools(nil)
			}
		}
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return AgentState{}, 0, err
	}
	if reused == 0 {
		value.sealRecords()
	}
	value.Context, value.LoadedTools, err = LoadAgentContext(ctx, db, session)
	value.Context.Captured = captured
	if err == nil {
		value.appendRecords(added)
		if replay && len(value.Records) > reused {
			value.trimReplayTools(previous.Records[:reused])
		}
	}
	return value, reused, err
}

const guideStatePrefix = "sailry.context.guide:"

// LoadAgentContext reads a session's materialized context and loaded tools
// without its history. Captured is derived from history and stays unset.
func LoadAgentContext(ctx context.Context, db *sql.Conn, session protocol.SessionID) (canonical.Context, []string, error) {
	value, loaded := canonical.Context{Guides: map[string]canonical.Guide{}}, []string{}
	rows, err := db.QueryContext(ctx, "SELECT key,body FROM agent_state WHERE owner=?1", session.String())
	if err != nil {
		return value, loaded, err
	}
	for rows.Next() {
		var key string
		var body []byte
		if err = rows.Scan(&key, &body); err != nil {
			rows.Close()
			return value, loaded, err
		}
		switch key {
		case sessionTitleKey:
			err = json.Unmarshal(body, &value.Title)
		case "sailry.context.policy":
			err = json.Unmarshal(body, &value.Policy)
		case "sailry.context.environment":
			err = json.Unmarshal(body, &value.Environment)
		case "sailry.context.personal":
			err = json.Unmarshal(body, &value.Personal)
		case "sailry.context.loaded_tools":
			err = json.Unmarshal(body, &loaded)
		default:
			if strings.HasPrefix(key, guideStatePrefix) {
				var guide canonical.Guide
				err = json.Unmarshal(body, &guide)
				value.Guides[key] = guide
			}
		}
		if err != nil {
			rows.Close()
			return value, loaded, err
		}
	}
	value.LoadedTools = &loaded
	return value, loaded, errors.Join(rows.Err(), rows.Close())
}

func activityEvent(ctx context.Context, db *sql.Conn, session protocol.SessionID) ([]protocol.Event, error) {
	return activityEventFor(ctx, db, session, nil)
}

func activityEventFor(ctx context.Context, db *sql.Conn, session protocol.SessionID, capture *protocol.ActivitySummary) ([]protocol.Event, error) {
	summary, err := readActivity(ctx, db, session)
	if err != nil {
		return nil, err
	}
	if capture != nil {
		*capture = summary
	}
	// The notice precedes the activity it explains, so a controller that
	// applies events one at a time sees it before the waiting transition.
	notices, err := waitingNotice(ctx, db, session, summary)
	if err != nil {
		return nil, err
	}
	return append(notices, protocol.Event{Kind: "conversation_changed", Data: protocol.EventConversationChangedPayload{Session: session, Activity: &summary}}), nil
}

// AppendCanonical preserves immutable record identity and updates only derived
// membership and materialized state in the caller's transaction.
func AppendCanonical(ctx context.Context, db *sql.Conn, session protocol.SessionID, record canonical.Record) (protocol.ConversationEntry, []protocol.Event, error) {
	return AppendCanonicalWithProvider(ctx, db, session, record, nil)
}

// AppendCanonicalWithProvider also prices reported usage from the provider that executed the request.
func AppendCanonicalWithProvider(ctx context.Context, db *sql.Conn, session protocol.SessionID, record canonical.Record, provider *protocol.ConversationProvider) (protocol.ConversationEntry, []protocol.Event, error) {
	if err := prepareCanonicalRecord(ctx, db, &record); err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if err := record.Validate(); err != nil {
		return protocol.ConversationEntry{}, nil, invalid(err.Error())
	}
	if err := captureCanonicalRecord(ctx, db, &record); err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if err := validateCanonicalAssets(ctx, db, record); err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if err := ValidateMCPElicitation(ctx, db, record); err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if len(record.ID) > 4096 {
		return protocol.ConversationEntry{}, nil, invalid("event identifier is invalid")
	}
	var owner string
	if err := db.QueryRowContext(ctx, "SELECT session FROM turns WHERE id=?1", record.Turn.String()).Scan(&owner); err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if owner != session.String() {
		return protocol.ConversationEntry{}, nil, invalid("event turn belongs to another session")
	}
	var previous []byte
	var sequence uint64
	found := true
	if err := db.QueryRowContext(ctx, "SELECT sequence,body FROM agent_events WHERE session=?1 AND id=?2", session.String(), record.ID).Scan(&sequence, &previous); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return protocol.ConversationEntry{}, nil, err
		}
		found = false
	}
	if err := captureAgentUsagePricing(ctx, db, &record, provider, previous); err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	body, err := encode(record)
	if err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if len(body) > protocol.MAX_FRAME_BYTES {
		return protocol.ConversationEntry{}, nil, invalid("event exceeds the history frame limit")
	}
	if found {
		var a, b any
		if json.Unmarshal(previous, &a) != nil || json.Unmarshal(body, &b) != nil {
			return protocol.ConversationEntry{}, nil, invalid("invalid stored conversation record")
		}
		aa, _ := json.Marshal(a)
		bb, _ := json.Marshal(b)
		if !bytes.Equal(aa, bb) {
			return protocol.ConversationEntry{}, nil, fault(protocol.ErrorCodeConflict, "event identifier already has different content")
		}
		entry, err := projectStoredEntry(ctx, db, record, sequence, nil)
		return entry, nil, err
	}
	if record.Kind == "compaction" {
		c := record.Data.(*canonical.Compaction)
		var present bool
		if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM conversation_events h JOIN agent_events e ON e.sequence=h.sequence WHERE h.session=?1 AND e.id=?2)", session.String(), c.Boundary).Scan(&present); err != nil {
			return protocol.ConversationEntry{}, nil, err
		}
		if !present {
			return protocol.ConversationEntry{}, nil, invalid("compaction boundary does not belong to this session")
		}
	}
	sequence, err = NextCounter(ctx, db, CounterAgentEvents)
	if err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO agent_events(sequence,session,id,turn,body) VALUES(?1,?2,?3,?4,?5)", sequence, session.String(), record.ID, record.Turn.String(), body); err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if err = insertAgentUsageRecord(ctx, db, sequence, session, record, provider); err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if _, err = db.ExecContext(ctx, "INSERT INTO conversation_events(session,sequence) VALUES(?1,?2)", session.String(), sequence); err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if err = applyCanonicalState(ctx, db, session, record); err != nil {
		return protocol.ConversationEntry{}, nil, err
	}
	if record.Provenance.Author == "user" {
		if _, err = db.ExecContext(ctx, "DELETE FROM agent_pending WHERE turn=?1", record.Turn.String()); err != nil {
			return protocol.ConversationEntry{}, nil, err
		}
		if err = bumpQueue(ctx, db, session); err != nil {
			return protocol.ConversationEntry{}, nil, err
		}
	}
	entry, err := projectStoredEntry(ctx, db, record, sequence, nil)
	if err != nil {
		return entry, nil, err
	}
	events, err := activityEvent(ctx, db, session)
	if err != nil {
		return entry, nil, err
	}
	settled, err := toolsCompleted(ctx, db, session, record, sequence)
	if err != nil {
		return entry, nil, err
	}
	notice, err := compactionNotice(ctx, db, session, record, sequence)
	return entry, append(append(events, settled...), notice...), err
}

func applyCanonicalState(ctx context.Context, db *sql.Conn, session protocol.SessionID, record canonical.Record) error {
	context := record.Metadata.Context
	if record.Kind == "configuration" {
		if c, ok := record.Data.(*canonical.Configuration); ok {
			context = &c.Context
		}
	}
	changes := map[string]json.RawMessage{}
	put := func(k string, v any) {
		if v == nil {
			return
		}
		b, _ := json.Marshal(v)
		changes[k] = b
	}
	if context != nil {
		if context.Title != nil {
			put(sessionTitleKey, *context.Title)
		}
		if context.Policy != nil {
			put("sailry.context.policy", *context.Policy)
		}
		if context.Environment != nil {
			put("sailry.context.environment", *context.Environment)
		}
		if context.Personal != nil {
			put("sailry.context.personal", *context.Personal)
		}
		for _, key := range context.RemovedGuides {
			if !strings.HasPrefix(key, guideStatePrefix) {
				continue
			}
			if _, err := db.ExecContext(ctx, "DELETE FROM agent_state WHERE owner=?1 AND key=?2", session.String(), key); err != nil {
				return err
			}
		}
		for k, v := range context.Guides {
			put(k, v)
		}
	}
	if state := record.Metadata.State; state != nil {
		for k, v := range state.Session {
			changes[k] = v
		}
		for k, v := range state.Application {
			changes["app:"+k] = v
		}
		for k, v := range state.User {
			changes["user:"+k] = v
		}
	}
	for key, body := range changes {
		if strings.HasPrefix(key, "temp:") || key == "sailry.context.loaded_tools" {
			continue
		}
		owner := session.String()
		if strings.HasPrefix(key, "app:") || strings.HasPrefix(key, "user:") {
			owner = ""
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO agent_state(owner,key,body) VALUES(?1,?2,?3) ON CONFLICT(owner,key) DO UPDATE SET body=excluded.body", owner, key, []byte(body)); err != nil {
			return err
		}
	}
	hasRequests := false
	if message := record.Message(); message != nil {
		for _, block := range message.Content {
			if _, ok := block.Data.(*canonical.ToolRequest); ok {
				hasRequests = true
				break
			}
		}
	}
	if !hasRequests && (context == nil || context.LoadedTools == nil) {
		return nil
	}
	var loaded []string
	var hadRow bool
	if value, err := readBody[[]string](ctx, db, "SELECT body FROM agent_state WHERE owner=?1 AND key='sailry.context.loaded_tools'", session.String()); err != nil {
		return err
	} else if value != nil {
		loaded = *value
		hadRow = true
	}
	beforeLen := len(loaded)
	changed := false
	if context != nil && context.LoadedTools != nil {
		if record.Kind == "compaction" {
			loaded = nil
			changed = true
		}
		for _, name := range *context.LoadedTools {
			if !slices.Contains(loaded, name) {
				loaded = append(loaded, name)
				changed = true
			}
		}
	}
	if hasRequests {
		for _, block := range record.Message().Content {
			if call, ok := block.Data.(*canonical.ToolRequest); ok && !slices.Contains(loaded, call.Name) {
				loaded = append(loaded, call.Name)
				changed = true
			}
		}
	}
	if changed || (!hadRow && (len(loaded) > 0 || context != nil && context.LoadedTools != nil)) || len(loaded) != beforeLen {
		if loaded == nil {
			loaded = []string{}
		}
		body, err := encode(loaded)
		if err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, "INSERT INTO agent_state(owner,key,body) VALUES(?1,'sailry.context.loaded_tools',?2) ON CONFLICT(owner,key) DO UPDATE SET body=excluded.body", session.String(), body)
		return err
	}
	return nil
}

func rebuildCanonicalState(ctx context.Context, db *sql.Conn, session protocol.SessionID) error {
	var named []byte
	err := db.QueryRowContext(ctx, "SELECT body FROM agent_state WHERE owner=?1 AND key=?2", session.String(), sessionTitleKey).Scan(&named)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if _, err = db.ExecContext(ctx, "DELETE FROM agent_state WHERE owner=?1 AND key NOT IN (?2,?3)", session.String(), sessionTitleKey, sessionExplicitRolesKey); err != nil {
		return err
	}
	records, err := readBodies[canonical.Record](ctx, db, "SELECT e.body FROM conversation_events h JOIN agent_events e ON e.sequence=h.sequence WHERE h.session=?1 ORDER BY h.sequence", session.String())
	if err != nil {
		return err
	}
	type stateEntry struct {
		owner string
		key   string
	}
	sessionID := session.String()
	values := map[stateEntry][]byte{}
	var loaded []string
	var hasLoaded bool
	put := func(key string, v any) {
		if v == nil || strings.HasPrefix(key, "temp:") || key == "sailry.context.loaded_tools" {
			return
		}
		b, _ := json.Marshal(v)
		owner := sessionID
		if strings.HasPrefix(key, "app:") || strings.HasPrefix(key, "user:") {
			owner = ""
		}
		values[stateEntry{owner: owner, key: key}] = b
	}
	for _, record := range records {
		recCtx := record.Metadata.Context
		if record.Kind == "configuration" {
			if c, ok := record.Data.(*canonical.Configuration); ok {
				recCtx = &c.Context
			}
		}
		if recCtx != nil {
			if recCtx.Title != nil {
				put(sessionTitleKey, *recCtx.Title)
			}
			if recCtx.Policy != nil {
				put("sailry.context.policy", *recCtx.Policy)
			}
			if recCtx.Environment != nil {
				put("sailry.context.environment", *recCtx.Environment)
			}
			if recCtx.Personal != nil {
				put("sailry.context.personal", *recCtx.Personal)
			}
			for _, key := range recCtx.RemovedGuides {
				if !strings.HasPrefix(key, guideStatePrefix) {
					continue
				}
				delete(values, stateEntry{owner: sessionID, key: key})
			}
			for k, v := range recCtx.Guides {
				put(k, v)
			}
		}
		if state := record.Metadata.State; state != nil {
			for key, body := range state.Session {
				if strings.HasPrefix(key, "temp:") || key == "sailry.context.loaded_tools" {
					continue
				}
				owner := sessionID
				if strings.HasPrefix(key, "app:") || strings.HasPrefix(key, "user:") {
					owner = ""
				}
				values[stateEntry{owner: owner, key: key}] = []byte(body)
			}
		}
		hasRequests := false
		if message := record.Message(); message != nil {
			for _, block := range message.Content {
				if _, ok := block.Data.(*canonical.ToolRequest); ok {
					hasRequests = true
					break
				}
			}
		}
		if hasRequests || (recCtx != nil && recCtx.LoadedTools != nil) {
			if recCtx != nil && recCtx.LoadedTools != nil {
				if record.Kind == "compaction" {
					loaded = nil
				}
				for _, name := range *recCtx.LoadedTools {
					if !slices.Contains(loaded, name) {
						loaded = append(loaded, name)
					}
				}
			}
			if hasRequests {
				for _, block := range record.Message().Content {
					if call, ok := block.Data.(*canonical.ToolRequest); ok && !slices.Contains(loaded, call.Name) {
						loaded = append(loaded, call.Name)
					}
				}
			}
			hasLoaded = true
		}
	}
	if named != nil {
		values[stateEntry{owner: sessionID, key: sessionTitleKey}] = named
	}
	for entry, body := range values {
		if _, err = db.ExecContext(ctx, "INSERT INTO agent_state(owner,key,body) VALUES(?1,?2,?3) ON CONFLICT(owner,key) DO UPDATE SET body=excluded.body", entry.owner, entry.key, body); err != nil {
			return err
		}
	}
	if hasLoaded {
		if loaded == nil {
			loaded = []string{}
		}
		body, err := encode(loaded)
		if err != nil {
			return err
		}
		if _, err = db.ExecContext(ctx, "INSERT INTO agent_state(owner,key,body) VALUES(?1,'sailry.context.loaded_tools',?2) ON CONFLICT(owner,key) DO UPDATE SET body=excluded.body", sessionID, body); err != nil {
			return err
		}
	}
	return nil
}
