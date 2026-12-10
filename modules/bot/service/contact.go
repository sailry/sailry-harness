// Package bot stores profile-local Bot/Group settings, contact execution
// permissions, and external IM channel configurations independently of
// session history or product-specific task boards.
package bot

import (
	"strings"
	"unicode"

	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	// ModuleID is the stable native Node module ID for Harness modules/bot.
	ModuleID = "bot"

	// DefaultAssociationNamespace is the default native discussion namespace
	// owned by Harness modules/bot. Products may override it for profile
	// compatibility via botnode.WithAssociationNamespace.
	DefaultAssociationNamespace = "sailry-bot"

	// BotDeskAssociation identifies a 1-on-1 Bot contact conversation.
	BotDeskAssociation = "bot_desk"

	// SquadDeskAssociation identifies a multi-Bot Group conversation.
	SquadDeskAssociation = "squad_desk"

	// DefaultBotID identifies the built-in default Bot when present.
	DefaultBotID = "default"

	// DefaultGroupID identifies the built-in default group whose members
	// automatically track all configured roles.
	DefaultGroupID = "default"

	// DefaultGroupContactKey is the canonical contact key for the built-in default group.
	DefaultGroupContactKey = "team:" + DefaultGroupID
)

// NormalizeContactKey canonicalizes a contact key ("role:<uuid>", "team:<uuid>",
// or "bot:<id>"). It returns "" for unrecognized values.
func NormalizeContactKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	kind, id, ok := strings.Cut(s, ":")
	if !ok {
		return ""
	}
	id = strings.TrimSpace(id)
	switch kind {
	case "role":
		parsed, err := protocol.ParseRoleID(id)
		if err != nil || parsed == (protocol.RoleID{}) {
			return ""
		}
		return "role:" + parsed.String()
	case "team":
		if id == DefaultGroupID {
			return DefaultGroupContactKey
		}
		parsed, err := protocol.ParseTeamID(id)
		if err != nil || parsed == (protocol.TeamID{}) {
			return ""
		}
		return "team:" + parsed.String()
	case "bot":
		if !validBotID(id) {
			return ""
		}
		return "bot:" + id
	default:
		return ""
	}
}

func validBotID(id string) bool {
	return id != "" && len(id) <= 64 && !strings.Contains(id, ":") &&
		strings.IndexFunc(id, unicode.IsSpace) < 0 && !strings.ContainsFunc(id, unicode.IsControl)
}

// TruncateUTF8Bytes truncates s to at most maxBytes without splitting a UTF-8 rune.
func TruncateUTF8Bytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && (s[n]&0xc0) == 0x80 {
		n--
	}
	return s[:n]
}

// ValidSenderAvatar reports whether raw is a safe https avatar URL.
func ValidSenderAvatar(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 2048 || strings.ContainsFunc(s, unicode.IsControl) || strings.ContainsFunc(s, unicode.IsSpace) {
		return false
	}
	return strings.HasPrefix(s, "https://")
}
