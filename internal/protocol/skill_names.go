package protocol

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ValidSkillName checks the name declared in SKILL.md.
func ValidSkillName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") || strings.Contains(name, "--") {
		return false
	}
	for _, value := range name {
		if value != '-' && (!unicode.IsLetter(value) && !unicode.IsNumber(value) || unicode.IsUpper(value)) {
			return false
		}
	}
	return true
}

// GeneratedSkillPrefix recognizes repository, imported and registry package
// names, including long digests copied incorrectly in older tool calls. This
// is a spelling check only. Access still requires a captured package.
func GeneratedSkillPrefix(owner string) string {
	for _, prefix := range []string{"skill-import-", "skillhub-", "skill-"} {
		digest, ok := strings.CutPrefix(owner, prefix)
		if ok && len(digest) >= 24 && len(digest) <= 64 && strings.Trim(digest, "0123456789abcdefABCDEF") == "" {
			return prefix
		}
	}
	return ""
}

// SkillDisplayName hides opaque package IDs in historical tool rows without
// changing the stored call or removing human-readable package qualifiers.
func SkillDisplayName(key string) string {
	owner, name, ok := strings.Cut(key, ":")
	if !ok || GeneratedSkillPrefix(owner) == "" || !ValidSkillName(name) {
		return key
	}
	return name
}
