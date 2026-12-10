package bot

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// IMChannelStatus reports the live connection state of one IM channel worker.
type IMChannelStatus struct {
	ChannelKey    string `json:"channel_key"`
	ConnectionKey string `json:"connection_key"`
	Connected     bool   `json:"connected"`
	BotName       string `json:"bot_name,omitempty"`
	LastError     string `json:"last_error,omitempty"`
	UpdatedAt     int64  `json:"updated_at,omitempty"`
}

// StateSnapshot is returned by the "get_state" native module action.
type StateSnapshot struct {
	ContactPermissions map[string]protocol.Permission `json:"contact_permissions"`
	PinnedContacts     map[string]int64               `json:"pinned_contacts,omitempty"`
	Channels           []ChannelConfig                `json:"channels"`
	BuiltinDrivers     []ChannelDriver                `json:"builtin_drivers"`
	ChannelStatuses    []IMChannelStatus              `json:"channel_statuses,omitempty"`
}

// ChannelKind distinguishes built-in IM drivers from plugin-supplied channels.
type ChannelKind string

const (
	ChannelKindBuiltin ChannelKind = "channel"
	ChannelKindPlugin  ChannelKind = "plugin"
)

// ExternalMemberRole classifies an external IM participant.
type ExternalMemberRole string

const (
	ExternalMemberOwner  ExternalMemberRole = "owner"
	ExternalMemberMember ExternalMemberRole = "member"
)

// ExternalMember binds an external IM user ID to a local role.
type ExternalMember struct {
	ID   string             `json:"id"`
	Name string             `json:"name,omitempty"`
	Role ExternalMemberRole `json:"role"`
}

// ChannelDriver describes the configuration a built-in IM transport requires.
type ChannelDriver struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Fields         []string `json:"fields"`
	OptionalFields []string `json:"optional_fields,omitempty"`
	QRLogin        bool     `json:"qr_login,omitempty"`
}

// ChannelDrivers lists all built-in external IM channel transports supported by
// Harness modules/bot. Issue/feedback trackers (GitHub, Linear, Sentry) belong
// in product modules such as Sailry Code, never here.
var ChannelDrivers = []ChannelDriver{
	{ID: "feishu", Label: "Feishu", Fields: []string{"app_id", "app_secret"}},
	{ID: "wecom", Label: "WeCom", Fields: []string{"bot_id", "secret"}},
	{ID: "weixin", Label: "WeChat (ClawBot)", Fields: []string{"bot_token"}, OptionalFields: []string{"bot_id", "base_url"}, QRLogin: true},
	{ID: "dingtalk", Label: "DingTalk", Fields: []string{"app_id", "app_secret"}},
	{ID: "slack", Label: "Slack", Fields: []string{"app_token", "bot_token"}},
	{ID: "discord", Label: "Discord", Fields: []string{"bot_token"}},
	{ID: "telegram", Label: "Telegram", Fields: []string{"bot_token"}},
}

// BuiltinChannelDriver looks up a built-in IM driver by ID.
func BuiltinChannelDriver(id string) (ChannelDriver, bool) {
	for _, driver := range ChannelDrivers {
		if driver.ID == id {
			return driver, true
		}
	}
	return ChannelDriver{}, false
}

// ChannelSecretField reports whether config key holds a secret credential.
func ChannelSecretField(key string) bool {
	return strings.HasSuffix(key, "secret") || strings.HasSuffix(key, "token")
}

// ChannelConfig stores one external IM channel binding for a Bot or Group.
type ChannelConfig struct {
	ID                 string            `json:"id"`
	Revision           uint64            `json:"revision"`
	Kind               ChannelKind       `json:"kind"`
	Driver             string            `json:"driver,omitempty"`
	PackageID          string            `json:"package_id,omitempty"`
	Name               string            `json:"name,omitempty"`
	Target             string            `json:"target,omitempty"`
	TargetRecipient    string            `json:"target_recipient"`
	Enabled            bool              `json:"enabled"`
	Config             map[string]string `json:"config,omitempty"`
	ConfiguredSecrets  []string          `json:"configured_secrets,omitempty"`
	AllowOwnerCommands bool              `json:"allow_owner_commands,omitempty"`
	OwnerExternalID    string            `json:"owner_external_id,omitempty"`
	ExternalMembers    []ExternalMember  `json:"external_members,omitempty"`
	CreatedAt          int64             `json:"created_at,omitempty"`
	UpdatedAt          int64             `json:"updated_at,omitempty"`
}

// ChannelKey returns the canonical package/driver key for status lookups.
func (c ChannelConfig) ChannelKey() string {
	if c.Kind == ChannelKindBuiltin {
		return "builtin:" + c.Driver
	}
	return c.PackageID
}

// PublicChannel returns a copy of c with all secret credentials removed from
// Config and recorded only by key name in ConfiguredSecrets.
func (c ChannelConfig) PublicChannel() ChannelConfig {
	c.ExternalMembers = slices.Clone(c.ExternalMembers)
	c.ConfiguredSecrets = slices.Clone(c.ConfiguredSecrets)
	if c.Kind != ChannelKindBuiltin {
		c.Config = maps.Clone(c.Config)
		return c
	}
	c.Config = maps.Clone(c.Config)
	for key := range c.Config {
		if ChannelSecretField(key) {
			c.ConfiguredSecrets = append(c.ConfiguredSecrets, key)
			delete(c.Config, key)
		}
	}
	slices.Sort(c.ConfiguredSecrets)
	c.ConfiguredSecrets = slices.Compact(c.ConfiguredSecrets)
	return c
}

// RetainChannelSecrets preserves existing secret credentials when an edit
// leaves secret fields blank for the same driver and app/bot identity.
func (c *ChannelConfig) RetainChannelSecrets(old ChannelConfig) {
	if c.Kind != ChannelKindBuiltin || old.Kind != c.Kind || old.Driver != c.Driver {
		return
	}
	for _, id := range []string{"app_id", "bot_id"} {
		if old.Config[id] != c.Config[id] {
			return
		}
	}
	if c.Config == nil {
		c.Config = map[string]string{}
	}
	for key, value := range old.Config {
		if ChannelSecretField(key) && c.Config[key] == "" {
			c.Config[key] = value
		}
	}
}

// IMAccountKey returns a stable, non-secret hash identifying the underlying
// IM bot connection so multiple bindings can share one socket/cursor.
func (c ChannelConfig) IMAccountKey() string {
	id := c.Config["app_id"]
	switch c.Driver {
	case "wecom":
		id = c.Config["bot_id"]
	case "weixin":
		id = c.Config["bot_id"]
		if id == "" {
			id = c.Config["bot_token"]
		}
	case "telegram":
		id, _, _ = strings.Cut(c.Config["bot_token"], ":")
	case "discord":
		id = c.Config["bot_token"]
	case "slack":
		id = c.Config["app_token"]
	}
	sum := sha256.Sum256([]byte(c.Driver + "\x00" + id))
	return hex.EncodeToString(sum[:16])
}

// ExternalMemberByID resolves senderID against ExternalMembers (and legacy
// OwnerExternalID).
func (c ChannelConfig) ExternalMemberByID(senderID string) (ExternalMember, bool) {
	senderID = strings.TrimSpace(senderID)
	if senderID == "" {
		return ExternalMember{}, false
	}
	for _, m := range c.ExternalMembers {
		if m.ID == senderID {
			return m, true
		}
	}
	if c.OwnerExternalID != "" && c.OwnerExternalID == senderID {
		return ExternalMember{ID: senderID, Role: ExternalMemberOwner}, true
	}
	return ExternalMember{}, false
}

// Validate checks a ChannelConfig before persistence.
func (c ChannelConfig) Validate() error {
	targetRecipient := NormalizeContactKey(c.TargetRecipient)
	if targetRecipient == "" || (!strings.HasPrefix(targetRecipient, "team:") && !strings.HasPrefix(targetRecipient, "role:")) {
		return errors.New("select a Bot or Group for this channel")
	}
	if c.Name != "" && !validChannelValue(c.Name, 128) {
		return errors.New("invalid channel name")
	}
	if c.Target != "" && !validChannelValue(c.Target, 128) {
		return errors.New("invalid channel target")
	}
	if c.OwnerExternalID != "" && !validChannelValue(c.OwnerExternalID, 128) {
		return errors.New("invalid owner external ID")
	}
	seenMembers := map[string]bool{}
	for _, m := range c.ExternalMembers {
		if !validChannelValue(m.ID, 128) || seenMembers[m.ID] {
			return errors.New("invalid or duplicate external member")
		}
		if m.Role != ExternalMemberOwner && m.Role != ExternalMemberMember {
			return errors.New("invalid external member role")
		}
		if m.Name != "" && !validChannelValue(m.Name, 128) {
			return errors.New("invalid external member name")
		}
		seenMembers[m.ID] = true
	}
	switch c.Kind {
	case ChannelKindBuiltin:
		d, ok := BuiltinChannelDriver(c.Driver)
		if !ok || c.PackageID != "" {
			return errors.New("select a built-in IM channel driver")
		}
		for _, key := range d.Fields {
			if !validChannelValue(c.Config[key], 512) {
				return errors.New("missing or invalid channel setting: " + key)
			}
		}
		for key, val := range c.Config {
			if slices.Contains(d.Fields, key) {
				continue
			}
			if slices.Contains(d.OptionalFields, key) {
				if val != "" && !validChannelValue(val, 512) {
					return errors.New("invalid channel setting: " + key)
				}
				continue
			}
			return errors.New("unknown channel setting: " + key)
		}
		return nil
	case ChannelKindPlugin:
		if !validChannelValue(c.PackageID, 128) || c.Driver != "" {
			return errors.New("select a channel plugin package")
		}
		return nil
	default:
		return errors.New("unsupported channel kind")
	}
}

func validChannelValue(v string, maxBytes int) bool {
	s := strings.TrimSpace(v)
	return s != "" && len(s) <= maxBytes && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}
