// Hand-maintained v1 protocol declarations; keep them consistent with the fixtures and tolerance tests.

package protocol

import (
	"hash/fnv"
	"slices"
	"strings"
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

// The order is part of the stable seed-to-portrait mapping.
var botAvatarShapes = []string{"droid", "mech", "alien", "cat", "ghost", "cloud", "circle", "square", "hexagon", "triangle", "star", "flower", "drop", "pill", "planet", "spark"}
var botAvatarColors = []string{"blue", "violet", "magenta", "pink", "red", "coral", "apricot", "yellow", "lime", "green", "teal", "silver"}

// BotAvatarShapes and BotAvatarColors list portrait choices in their stable order.
func BotAvatarShapes() []string { return slices.Clone(botAvatarShapes) }
func BotAvatarColors() []string { return slices.Clone(botAvatarColors) }

func ParseBotAvatar(icon string) (shape, color string, ok bool) {
	rest, ok := strings.CutPrefix(icon, BotAvatarPrefix)
	if !ok {
		return "", "", false
	}
	shape, color, ok = strings.Cut(rest, "-")
	if !ok || !slices.Contains(botAvatarShapes, shape) || !slices.Contains(botAvatarColors, color) {
		return "", "", false
	}
	return shape, color, true
}

func ValidBotAvatar(icon string) bool {
	_, _, ok := ParseBotAvatar(icon)
	return ok
}

func BotAvatarFor(seed string) string {
	hash := fnv.New32a()
	hash.Write([]byte(seed))
	n := hash.Sum32()
	return BotAvatarPrefix + botAvatarShapes[n%uint32(len(botAvatarShapes))] + "-" + botAvatarColors[(n/97)%uint32(len(botAvatarColors))]
}
