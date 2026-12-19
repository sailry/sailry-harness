package conversation

import (
	"slices"
	"strings"
	"testing"
)

func TestSavedReferencePieces(t *testing.T) {
	project := Reference{ID: "project", Label: "研究", Open: func() {}}
	role := Reference{ID: "role", Label: "@研究", Open: func() {}}
	longer := Reference{ID: "longer", Label: "研究 Lab", Open: func() {}}
	session := Reference{ID: "session", Label: "讨论", Open: func() {}}
	slashSkill := Reference{ID: "slash-skill", Label: "/PDF", Open: func() {}}
	legacySkill := Reference{ID: "legacy-skill", Label: "PDF", Open: func() {}}
	for _, row := range []struct {
		name, text       string
		refs             []Reference
		inline, detached []string
	}{
		{"unique in text order", "请看\u3000@研究\n再看 @讨论", []Reference{session, project}, []string{"project", "session"}, nil},
		{"slash skill and legacy @ skill", "请用 /PDF 和 @PDF 总结", []Reference{slashSkill, legacySkill}, []string{"slash-skill", "legacy-skill"}, nil},
		{"ambiguous prefix with another occurrence", "请看 @研究\n@研究所", []Reference{project}, nil, []string{"project"}},
		{"repeated text", "输入 @研究 与 @研究", []Reference{project}, nil, []string{"project"}},
		{"two targets, one spelling", "查看 @研究", []Reference{role, project}, nil, []string{"role", "project"}},
		{"overlapping labels", "查看 @研究 Lab", []Reference{longer, project}, nil, []string{"longer", "project"}},
		{"no isolated token", "路径 @研究.md", []Reference{project}, nil, []string{"project"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			pieces, detached := referencePieces(row.text, row.refs)
			var text strings.Builder
			var inlineIDs, detachedIDs []string
			for _, piece := range pieces {
				if piece.start != text.Len() {
					t.Fatalf("piece %q starts at byte %d, want %d", piece.text, piece.start, text.Len())
				}
				text.WriteString(piece.text)
				if piece.target != nil {
					inlineIDs = append(inlineIDs, piece.target.ID)
					if piece.text != referenceToken(piece.target.Label) {
						t.Fatalf("target %q covers %q", piece.target.ID, piece.text)
					}
				}
			}
			for _, ref := range detached {
				detachedIDs = append(detachedIDs, ref.ID)
			}
			if text.String() != row.text || !slices.Equal(inlineIDs, row.inline) || !slices.Equal(detachedIDs, row.detached) {
				t.Fatalf("text=%q inline=%v detached=%v; want text=%q inline=%v detached=%v", text.String(), inlineIDs, detachedIDs, row.text, row.inline, row.detached)
			}
		})
	}
}
