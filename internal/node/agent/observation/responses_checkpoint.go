package observation

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	checkpointName     = ".responses-handoff-v1"
	checkpointLifetime = 30 * time.Minute
	checkpointLimit    = 4 << 20
	itemWidth          = 32 + 4 + 1 // keyed digest, wire bytes, category
)

// ResponsesCheckpoint is a best-effort, single-use handoff between clean
// launches of an exclusively owned profile. It is not a model cache.
type ResponsesCheckpoint struct {
	profile string
	box     cipher.AEAD
}

func NewResponsesCheckpoint(profile string, seed [32]byte) *ResponsesCheckpoint {
	defer clear(seed[:])
	if profile == "" || seed == [32]byte{} {
		return nil
	}
	key, err := hkdf.Key(sha256.New, seed[:], []byte(filepath.Clean(profile)), "sailry.responses-handoff.v1", 32)
	if err != nil {
		return nil
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	box, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil
	}
	return &ResponsesCheckpoint{profile, box}
}

// Explicit allowlist: no request or response bodies, raw headers, endpoints,
// provider credentials or turn state. The random comparison key never enters
// a session, an export, or a protocol message.
type checkpointEntry struct {
	Completed                                                     time.Time
	Session                                                       protocol.SessionID
	Scope                                                         ResponsesScope
	Turn                                                          protocol.TurnID
	Request                                                       protocol.RequestID
	Attempt                                                       uint64
	InputTokens, Cached                                           *uint64
	Key, Instructions, Tools, CacheKey, Retention, Options, Other [32]byte
	Route, Affinity                                               [32]byte
	Major                                                         int
	Meter                                                         bool
	InstructionsBytes                                             uint64
	Items                                                         []byte
}

func validCheckpointTime(at, now time.Time) bool {
	return !at.IsZero() && !now.Before(at) && now.Sub(at) < checkpointLifetime
}

// Save runs once, after all request workers have settled. An interrupted write
// cannot authenticate, so no partial receipt can be mistaken for a valid one.
func (c *ResponsesCheckpoint) Save(history *ResponsesHistory, now time.Time) {
	if c == nil {
		return
	}
	var entries []checkpointEntry
	for _, h := range history.recent {
		r := h.receipt
		s, t := r.shape, r.transport
		if r.restored || s == nil || t == nil || t.status != 200 || !validCheckpointTime(h.completed, now) {
			continue
		}
		id, err := protocol.ParseRequestID(r.request)
		if err != nil || r.attempt == 0 || len(s.input) == 0 || len(s.input) > maxResponsesItems {
			continue
		}
		e := checkpointEntry{
			Completed: h.completed, Session: h.session, Scope: h.scope, Turn: r.turn,
			Request: id, Attempt: r.attempt, InputTokens: r.inputTokens, Cached: r.cached,
			Key: h.key, Instructions: s.instructions, Tools: s.tools, CacheKey: s.cacheKey, Retention: s.retention, Options: s.cacheOptions, Other: s.other,
			Route: t.route, Affinity: t.affinity, Major: t.major, Meter: s.runtimeMeter, InstructionsBytes: s.instructionsBytes,
			Items: make([]byte, 0, len(s.input)*itemWidth),
		}
		for _, item := range s.input {
			e.Items = append(e.Items, item.digest[:]...)
			e.Items = binary.LittleEndian.AppendUint32(e.Items, item.size)
			e.Items = append(e.Items, byte(item.kind))
		}
		entries = append(entries, e)
	}
	if len(entries) == 0 {
		return
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return
	}
	defer clear(raw)
	if len(raw)+c.box.Overhead() > checkpointLimit {
		return
	}
	data := c.box.Seal(nil, nil, raw, nil)
	root, err := os.OpenRoot(c.profile)
	if err != nil {
		return
	}
	defer root.Close()
	f, err := root.OpenFile(checkpointName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		_ = root.Remove(checkpointName)
	}
}

func (c *ResponsesCheckpoint) Restore(history *ResponsesHistory, now time.Time) {
	if c == nil || len(history.recent) != 0 {
		return
	}
	root, err := os.OpenRoot(c.profile)
	if err != nil {
		return
	}
	defer root.Close()
	info, err := root.Lstat(checkpointName)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	if info.Size() > checkpointLimit {
		_ = root.Remove(checkpointName)
		return
	}
	f, err := root.Open(checkpointName)
	if err != nil {
		return
	}
	if opened, err := f.Stat(); err != nil || !os.SameFile(info, opened) {
		_ = f.Close()
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, checkpointLimit+1))
	_ = f.Close()
	if root.Remove(checkpointName) != nil || err != nil || len(data) > checkpointLimit {
		return
	}
	raw, err := c.box.Open(nil, nil, data, nil)
	if err != nil {
		return
	}
	defer clear(raw)
	var entries []checkpointEntry
	if json.Unmarshal(raw, &entries) != nil || len(entries) > maxResponsesSessions {
		return
	}
	var restored []responsesHandoff
	seen := make(map[protocol.SessionID]bool)
	for _, e := range entries {
		if !validCheckpointTime(e.Completed, now) {
			continue
		}
		if seen[e.Session] || e.Session == (protocol.SessionID{}) || e.Turn == (protocol.TurnID{}) ||
			e.Key == [32]byte{} || e.Request == (protocol.RequestID{}) || e.Attempt == 0 || e.InstructionsBytes > maxResponsesBody ||
			len(e.Items) == 0 || len(e.Items)%itemWidth != 0 || len(e.Items) > maxResponsesItems*itemWidth {
			return
		}
		seen[e.Session] = true
		s := &ResponsesShape{
			runtimeMeter: e.Meter, instructions: e.Instructions, tools: e.Tools,
			cacheKey: e.CacheKey, retention: e.Retention, cacheOptions: e.Options, other: e.Other,
			instructionsBytes: e.InstructionsBytes, input: make([]responsesItem, len(e.Items)/itemWidth),
		}
		for i := range s.input {
			p := e.Items[i*itemWidth:]
			item := responsesItem{digest: [32]byte(p), size: binary.LittleEndian.Uint32(p[32:]), kind: responsesKind(p[itemWidth-1])}
			if int(item.kind) >= len(responseInputKinds) || item.size == 0 || s.inputItemBytes+uint64(item.size) > maxResponsesBody {
				return
			}
			s.input[i] = item
			s.inputItemBytes += uint64(item.size)
		}
		t := &ResponsesTransport{route: e.Route, affinity: e.Affinity, status: 200, major: e.Major}
		r := responsesReceipt{restored: true, request: e.Request.String(), attempt: e.Attempt, turn: e.Turn, cached: e.Cached, inputTokens: e.InputTokens, shape: s, transport: t}
		restored = append(restored, responsesHandoff{completed: e.Completed, session: e.Session, scope: e.Scope, key: e.Key, receipt: r})
	}
	history.recent = restored
}

func (trace *ResponsesTrace) RestartPending() bool {
	if trace == nil {
		return false
	}
	trace.mu.Lock()
	defer trace.mu.Unlock()
	return trace.pending != nil
}

// ConfirmRestart is called before serializing the first request. A rewind,
// deletion or newer unmeasured turn must not create a fictitious predecessor.
func (trace *ResponsesTrace) ConfirmRestart(previous *protocol.ConversationObservationRequest, now time.Time) {
	trace.mu.Lock()
	defer trace.mu.Unlock()
	h := trace.pending
	trace.pending = nil
	if h == nil || previous == nil || !validCheckpointTime(h.completed, now) || previous.ID != h.receipt.request || previous.Turn != h.receipt.turn || len(previous.Attempts) != 1 {
		return
	}
	last := previous.Attempts[0]
	if last.Index != h.receipt.attempt || last.Outcome != protocol.ConversationObservationOutcomeSucceeded || last.Status == nil || *last.Status != 200 || last.Transport != "http" {
		return
	}
	if last.Usage != nil && (h.receipt.inputTokens != nil && last.Usage.Input != *h.receipt.inputTokens || h.receipt.cached != nil && last.Usage.CachedInput != *h.receipt.cached) {
		return
	}
	trace.previous = h.receipt
}
