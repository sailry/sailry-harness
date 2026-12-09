package node

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSanitizeRoleSkillTextPassesValidation(t *testing.T) {
	longChineseDesc := strings.Repeat("面向中国执业律师与中小企业法务的一体化办案工作台。\n\t", 20)
	name := sanitizeRoleSkillText("技能封装大师\n\tExtra", 120, "skill")
	desc := sanitizeRoleSkillText(longChineseDesc, 480, name)
	if !utf8.ValidString(desc) || len(desc) > 512 {
		t.Fatalf("sanitized description invalid UTF-8 or too long: bytes=%d", len(desc))
	}
	if strings.ContainsAny(desc, "\n\r\t") {
		t.Fatalf("sanitized description still contains control chars: %q", desc)
	}
	if _, err := store.ValidateRoleSkill(protocol.RoleSkill{
		ID:          sanitizeRoleSkillID("skill-packager"),
		Name:        name,
		Description: desc,
		Content:     "# Skill\nGuidance body.",
	}); err != nil {
		t.Fatalf("expected sanitized skill to pass ValidateRoleSkill, got: %v", err)
	}
}
