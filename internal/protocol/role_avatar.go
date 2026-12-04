// Hand-maintained v1 protocol declarations; keep them consistent with the fixtures and tolerance tests.

package protocol

import (
	"hash/fnv"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/portraits"
)

// RoleAvatarPrefix starts a role's or a team's icon that names a generated
// avatar: the prefix and the seed the Desktop draws the picture from,
// "avatar-k3f9x2a1".
// Icons stored before the pictures were generated, such as "avatar-fox",
// are seeds as well.
const RoleAvatarPrefix = "avatar-"

// RoleAvatarSeed is the seed of a role icon that names a generated avatar:
// 1 to 32 lowercase ASCII letters and digits after RoleAvatarPrefix.
func RoleAvatarSeed(icon string) (string, bool) {
	if len(icon) <= len(RoleAvatarPrefix) || len(icon) > len(RoleAvatarPrefix)+32 || icon[:len(RoleAvatarPrefix)] != RoleAvatarPrefix {
		return "", false
	}
	seed := icon[len(RoleAvatarPrefix):]
	for _, c := range []byte(seed) {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return "", false
		}
	}
	return seed, true
}

// BotAvatarPrefix identifies a Bot portrait stored in Appearance.Icon.
const BotAvatarPrefix = "bot-"

// BotAvatarDefaultColor selects a shape's own Runeglow Flat preset color.
const BotAvatarDefaultColor = "default"

// All 21 official Runeglow Flat body shapes in stable order.
var botAvatarShapes = []string{
	"clover", "flower", "triangle", "square", "blob", "ghost", "circle",
	"drop", "star", "droid", "mech", "alien", "hexagon", "cat",
	"cloud", "pill", "pebble", "puddle", "dot", "planet", "spark",
}
var botAvatarColors = []string{"blue", "violet", "magenta", "pink", "red", "coral", "apricot", "yellow", "lime", "green", "teal", "silver"}

// Faced shapes used when seeding default bot avatars (excluding bare "dot").
var botAvatarSeedShapes = []string{
	"clover", "flower", "triangle", "square", "blob", "ghost", "circle",
	"drop", "star", "droid", "mech", "alien", "hexagon", "cat",
	"cloud", "pill", "pebble", "puddle", "planet", "spark",
}

// BotAvatarShapes and BotAvatarColors list portrait choices in their stable order.
func BotAvatarShapes() []string { return slices.Clone(botAvatarShapes) }
func BotAvatarColors() []string { return slices.Clone(botAvatarColors) }

func ParseBotAvatar(icon string) (shape, color string, ok bool) {
	rest, ok := strings.CutPrefix(icon, BotAvatarPrefix)
	if !ok {
		return "", "", false
	}
	shape, color, ok = strings.Cut(rest, "-")
	if !ok || !slices.Contains(botAvatarShapes, shape) || (color != BotAvatarDefaultColor && !slices.Contains(botAvatarColors, color)) {
		return "", "", false
	}
	return shape, color, true
}

func ValidBotAvatar(icon string) bool {
	if _, ok := portraits.Lookup(icon); ok {
		return true
	}
	_, _, ok := ParseBotAvatar(icon)
	return ok
}

func BotAvatarFor(seed string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(seed))
	shape := botAvatarSeedShapes[int(h.Sum32())%len(botAvatarSeedShapes)]
	return BotAvatarPrefix + shape + "-" + BotAvatarDefaultColor
}
