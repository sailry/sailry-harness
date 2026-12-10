package bot

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

var (
	ErrChannelNotFound  = errors.New("channel not found")
	ErrRevisionConflict = errors.New("revision conflict")
)

// ChannelReceipt records an admitted inbound IM message so duplicate deliveries
// are ignored and completed turns can route their reply back to the exact chat
// and thread.
type ChannelReceipt struct {
	ChannelID  string          `json:"channel_id"`
	EventID    string          `json:"event_id"`
	ExternalID string          `json:"external_id,omitempty"`
	Target     string          `json:"target,omitempty"`
	ThreadID   string          `json:"thread_id,omitempty"`
	ReplyTo    string          `json:"reply_to,omitempty"`
	SenderID   string          `json:"sender_id,omitempty"`
	Turn       protocol.TurnID `json:"turn,omitzero"`
	CreatedAt  int64           `json:"created_at,omitempty"`
}

// ChannelEffect is a queued outbound IM delivery (typically a turn_reply).
type ChannelEffect struct {
	ID         string          `json:"id"`
	ChannelID  string          `json:"channel_id"`
	Event      string          `json:"event"`
	ExternalID string          `json:"external_id,omitempty"`
	Target     string          `json:"target,omitempty"`
	ThreadID   string          `json:"thread_id,omitempty"`
	ReplyTo    string          `json:"reply_to,omitempty"`
	Title      string          `json:"title,omitempty"`
	Summary    string          `json:"summary,omitempty"`
	Detail     string          `json:"detail,omitempty"`
	Turn       protocol.TurnID `json:"turn,omitzero"`
	Delivered  bool            `json:"delivered,omitempty"`
	Attempts   int             `json:"attempts,omitempty"`
	LastError  string          `json:"last_error,omitempty"`
	CreatedAt  int64           `json:"created_at,omitempty"`
	UpdatedAt  int64           `json:"updated_at,omitempty"`
}

type storeData struct {
	Version            int                            `json:"version"`
	ContactPermissions map[string]protocol.Permission `json:"contact_permissions,omitempty"`
	PinnedContacts     map[string]int64               `json:"pinned_contacts,omitempty"`
	Channels           []ChannelConfig                `json:"channels,omitempty"`
	IMCursors          map[string]string              `json:"im_cursors,omitempty"`
	Receipts           []ChannelReceipt               `json:"receipts,omitempty"`
	Effects            []ChannelEffect                `json:"effects,omitempty"`
}

const (
	storeFileName    = "bot.json"
	maxStoredReceipt = 512
	maxStoredEffects = 256
)

// Store persists profile-local Bot/Group settings and IM channel state.
type Store struct {
	mu   sync.Mutex
	path string
}

// NewStore opens a profile-local Bot store under profileDir.
func NewStore(profileDir string) *Store {
	return &Store{path: filepath.Join(profileDir, storeFileName)}
}

func (s *Store) loadLocked() (storeData, error) {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return storeData{Version: 1}, nil
		}
		return storeData{}, err
	}
	var data storeData
	if err := json.Unmarshal(raw, &data); err != nil {
		return storeData{}, err
	}
	if data.Version == 0 {
		data.Version = 1
	}
	return data, nil
}

func (s *Store) saveLocked(data storeData) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data.Version = 1
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// ContactPermission returns the saved execution permission for target, or
// protocol.PermissionSmart when unset.
func (s *Store) ContactPermission(target string) protocol.Permission {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := NormalizeContactKey(target)
	if key == "" {
		return protocol.PermissionSmart
	}
	data, err := s.loadLocked()
	if err != nil {
		return protocol.PermissionSmart
	}
	if perm, ok := data.ContactPermissions[key]; ok && validPermission(perm) {
		return perm
	}
	return protocol.PermissionSmart
}

// ContactPermissions returns a copy of all saved contact permissions.
func (s *Store) ContactPermissions() (map[string]protocol.Permission, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	if len(data.ContactPermissions) == 0 {
		return map[string]protocol.Permission{}, nil
	}
	return maps.Clone(data.ContactPermissions), nil
}

// SetContactPermission saves the execution permission (ask/smart/full) for a
// Bot or Group contact.
func (s *Store) SetContactPermission(target string, perm protocol.Permission) error {
	key := NormalizeContactKey(target)
	if key == "" {
		return errors.New("invalid contact key")
	}
	if !validPermission(perm) {
		return errors.New("invalid permission value")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return err
	}
	if data.ContactPermissions == nil {
		data.ContactPermissions = map[string]protocol.Permission{}
	}
	if data.ContactPermissions[key] == perm {
		return nil
	}
	data.ContactPermissions[key] = perm
	return s.saveLocked(data)
}

// PinnedContacts returns a copy of all pinned contact keys mapped to their
// pin timestamp (Unix milliseconds).
func (s *Store) PinnedContacts() (map[string]int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	if len(data.PinnedContacts) == 0 {
		return map[string]int64{}, nil
	}
	return maps.Clone(data.PinnedContacts), nil
}

// SetContactPinned pins or unpins a Bot or Group contact in the sidebar.
func (s *Store) SetContactPinned(target string, pinned bool) error {
	key := NormalizeContactKey(target)
	if key == "" {
		return errors.New("invalid contact key")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return err
	}
	if pinned {
		if data.PinnedContacts == nil {
			data.PinnedContacts = map[string]int64{}
		}
		data.PinnedContacts[key] = time.Now().UnixMilli()
	} else if data.PinnedContacts != nil {
		delete(data.PinnedContacts, key)
	}
	return s.saveLocked(data)
}

func validPermission(p protocol.Permission) bool {
	return p == protocol.PermissionAsk || p == protocol.PermissionSmart || p == protocol.PermissionFull
}

// ListChannels returns all stored channels (including secrets for Node-internal
// driver execution). Call PublicChannel() before returning to clients.
func (s *Store) ListChannels() ([]ChannelConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	out := make([]ChannelConfig, len(data.Channels))
	for i, ch := range data.Channels {
		ch.Config = maps.Clone(ch.Config)
		ch.ExternalMembers = slices.Clone(ch.ExternalMembers)
		ch.ConfiguredSecrets = slices.Clone(ch.ConfiguredSecrets)
		out[i] = ch
	}
	return out, nil
}

// ListPublicChannels returns all stored channels with secret credentials redacted.
func (s *Store) ListPublicChannels() ([]ChannelConfig, error) {
	channels, err := s.ListChannels()
	if err != nil {
		return nil, err
	}
	for i := range channels {
		channels[i] = channels[i].PublicChannel()
	}
	return channels, nil
}

// SaveChannel creates or updates a ChannelConfig with revision CAS and secret
// retention on edit. Returns the saved config with secrets redacted.
func (s *Store) SaveChannel(in ChannelConfig, expectedRevision uint64) (ChannelConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return ChannelConfig{}, err
	}
	now := time.Now().UnixMilli()
	in.TargetRecipient = NormalizeContactKey(in.TargetRecipient)
	in.Name = strings.TrimSpace(in.Name)
	in.Target = strings.TrimSpace(in.Target)
	in.OwnerExternalID = strings.TrimSpace(in.OwnerExternalID)
	in.Config = maps.Clone(in.Config)
	in.ConfiguredSecrets = nil

	if in.ID == "" {
		if expectedRevision != 0 {
			return ChannelConfig{}, ErrRevisionConflict
		}
		if err := in.Validate(); err != nil {
			return ChannelConfig{}, err
		}
		in.ID = newID()
		in.Revision = 1
		in.CreatedAt = now
		in.UpdatedAt = now
		data.Channels = append(data.Channels, in)
		if err := s.saveLocked(data); err != nil {
			return ChannelConfig{}, err
		}
		return in.PublicChannel(), nil
	}

	idx := slices.IndexFunc(data.Channels, func(c ChannelConfig) bool { return c.ID == in.ID })
	if idx < 0 {
		return ChannelConfig{}, ErrChannelNotFound
	}
	old := data.Channels[idx]
	if expectedRevision != old.Revision {
		return ChannelConfig{}, ErrRevisionConflict
	}
	in.RetainChannelSecrets(old)
	if err := in.Validate(); err != nil {
		return ChannelConfig{}, err
	}
	in.Revision = old.Revision + 1
	in.CreatedAt = old.CreatedAt
	in.UpdatedAt = now
	data.Channels[idx] = in
	if err := s.saveLocked(data); err != nil {
		return ChannelConfig{}, err
	}
	return in.PublicChannel(), nil
}

// DeleteChannel removes a channel by ID and expected revision.
func (s *Store) DeleteChannel(id string, expectedRevision uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return err
	}
	idx := slices.IndexFunc(data.Channels, func(c ChannelConfig) bool { return c.ID == id })
	if idx < 0 {
		return ErrChannelNotFound
	}
	if expectedRevision != 0 && data.Channels[idx].Revision != expectedRevision {
		return ErrRevisionConflict
	}
	data.Channels = slices.Delete(data.Channels, idx, idx+1)
	return s.saveLocked(data)
}

// IMCursor reads the persisted polling cursor for an IM account.
func (s *Store) IMCursor(account string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return "", err
	}
	return data.IMCursors[account], nil
}

// SaveIMCursor persists the polling cursor for an IM account.
func (s *Store) SaveIMCursor(account, cursor string) error {
	if !validChannelValue(cursor, 8192) {
		return errors.New("invalid channel cursor")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return err
	}
	if data.IMCursors[account] == cursor {
		return nil
	}
	if data.IMCursors == nil {
		data.IMCursors = map[string]string{}
	}
	data.IMCursors[account] = cursor
	return s.saveLocked(data)
}

// RecordReceipt records an inbound IM event if not already recorded.
// Returns (true, nil) if newly recorded, (false, nil) if duplicate.
func (s *Store) RecordReceipt(r ChannelReceipt) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return false, err
	}
	for _, existing := range data.Receipts {
		if existing.ChannelID == r.ChannelID && existing.EventID == r.EventID {
			return false, nil
		}
	}
	if r.CreatedAt == 0 {
		r.CreatedAt = time.Now().UnixMilli()
	}
	data.Receipts = append(data.Receipts, r)
	if len(data.Receipts) > maxStoredReceipt {
		data.Receipts = data.Receipts[len(data.Receipts)-maxStoredReceipt:]
	}
	if err := s.saveLocked(data); err != nil {
		return false, err
	}
	return true, nil
}

// DeleteReceipt removes an uncommitted inbound IM receipt so a transient
// admission failure can be retried on redelivery instead of being lost.
func (s *Store) DeleteReceipt(channelID, eventID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return err
	}
	kept := data.Receipts[:0]
	removed := false
	for _, existing := range data.Receipts {
		if existing.ChannelID == channelID && existing.EventID == eventID {
			removed = true
			continue
		}
		kept = append(kept, existing)
	}
	if !removed {
		return nil
	}
	data.Receipts = kept
	return s.saveLocked(data)
}

// BindReceiptTurn attaches a queued TurnID to an already-recorded receipt.
func (s *Store) BindReceiptTurn(channelID, eventID string, turn protocol.TurnID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return err
	}
	for i := len(data.Receipts) - 1; i >= 0; i-- {
		if data.Receipts[i].ChannelID == channelID && data.Receipts[i].EventID == eventID {
			data.Receipts[i].Turn = turn
			return s.saveLocked(data)
		}
	}
	return nil
}

// FindReceiptByTurn looks up the IM channel and receipt that triggered turn.
func (s *Store) FindReceiptByTurn(turn protocol.TurnID) (ChannelConfig, ChannelReceipt, bool, error) {
	if turn == (protocol.TurnID{}) {
		return ChannelConfig{}, ChannelReceipt{}, false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return ChannelConfig{}, ChannelReceipt{}, false, err
	}
	for i := len(data.Receipts) - 1; i >= 0; i-- {
		r := data.Receipts[i]
		if r.Turn != turn {
			continue
		}
		for _, ch := range data.Channels {
			if ch.ID == r.ChannelID {
				ch.Config = maps.Clone(ch.Config)
				ch.ExternalMembers = slices.Clone(ch.ExternalMembers)
				return ch, r, true, nil
			}
		}
		return ChannelConfig{}, r, false, nil
	}
	return ChannelConfig{}, ChannelReceipt{}, false, nil
}

// QueueTurnReplyEffect enqueues an outbound plain-text IM reply for a completed
// turn, deduplicated by (ChannelID, Turn).
func (s *Store) QueueTurnReplyEffect(ch ChannelConfig, r ChannelReceipt, turn protocol.TurnID, text string) (ChannelEffect, bool, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return ChannelEffect{}, false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return ChannelEffect{}, false, err
	}
	for _, existing := range data.Effects {
		if existing.ChannelID == ch.ID && existing.Turn == turn && existing.Event == "turn_reply" {
			return existing, false, nil
		}
	}
	now := time.Now().UnixMilli()
	eff := ChannelEffect{
		ID:         newID(),
		ChannelID:  ch.ID,
		Event:      "turn_reply",
		ExternalID: r.ExternalID,
		Target:     r.Target,
		ThreadID:   r.ThreadID,
		ReplyTo:    r.ReplyTo,
		Summary:    text,
		Turn:       turn,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	data.Effects = append(data.Effects, eff)
	if len(data.Effects) > maxStoredEffects {
		data.Effects = data.Effects[len(data.Effects)-maxStoredEffects:]
	}
	if err := s.saveLocked(data); err != nil {
		return ChannelEffect{}, false, err
	}
	return eff, true, nil
}

// PendingEffects returns undelivered outbound effects for channelID.
func (s *Store) PendingEffects(channelID string) ([]ChannelEffect, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	var out []ChannelEffect
	for _, eff := range data.Effects {
		if eff.ChannelID == channelID && !eff.Delivered && eff.Attempts < 5 {
			out = append(out, eff)
		}
	}
	return out, nil
}

// MarkEffectDelivered marks an outbound effect as delivered.
func (s *Store) MarkEffectDelivered(effectID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return err
	}
	for i := range data.Effects {
		if data.Effects[i].ID == effectID {
			data.Effects[i].Delivered = true
			data.Effects[i].LastError = ""
			data.Effects[i].UpdatedAt = time.Now().UnixMilli()
			return s.saveLocked(data)
		}
	}
	return nil
}

// MarkEffectFailed records a failed delivery attempt on an outbound effect.
func (s *Store) MarkEffectFailed(effectID, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := s.loadLocked()
	if err != nil {
		return err
	}
	for i := range data.Effects {
		if data.Effects[i].ID == effectID {
			data.Effects[i].Attempts++
			data.Effects[i].LastError = TruncateUTF8Bytes(errMsg, 256)
			data.Effects[i].UpdatedAt = time.Now().UnixMilli()
			return s.saveLocked(data)
		}
	}
	return nil
}
