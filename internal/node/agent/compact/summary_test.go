package compact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/agent/tokens"
)

func TestSummaryCapFollowsWindow(t *testing.T) {
	for _, row := range []struct {
		name                     string
		context, modelOutput     uint64
		output, limit            uint64
		target, cut, absentLimit string
	}{
		{"4k window", 4096, 8000, 1024, 512, "under 384 tokens", "beyond 512 tokens", "4,000"},
		{"8k window", 8192, 8000, 2048, 1024, "under 768 tokens", "beyond 1,024 tokens", "4,000"},
		{"8k window with lower model output", 8192, 1024, 1024, 512, "under 384 tokens", "beyond 512 tokens", "4,000"},
		{"32k window is unchanged", 32000, 8000, 8000, 4000, "under 3,000 tokens", "beyond 4,000 tokens", ""},
		{"128k window is unchanged", 128000, 64000, 8000, 4000, "under 3,000 tokens", "beyond 4,000 tokens", ""},
		{"200k window is unchanged", 200000, 64000, 8000, 4000, "under 3,000 tokens", "beyond 4,000 tokens", ""},
		{"400k window", 400000, 64000, 16000, 8000, "under 6,000 tokens", "beyond 8,000 tokens", "4,000"},
		{"1M window", 1000000, 64000, 24000, 12000, "under 9,000 tokens", "beyond 12,000 tokens", "4,000"},
		{"2M window stays at the maximum", 2000000, 64000, 24000, 12000, "under 9,000 tokens", "beyond 12,000 tokens", "4,000"},
		{"model output bounds the cap", 1000000, 10000, 10000, 5000, "under 3,750 tokens", "beyond 5,000 tokens", "12,000"},
		{"small model output bounds the cap", 1000000, 4096, 4096, 2048, "under 1,536 tokens", "beyond 2,048 tokens", "12,000"},
	} {
		t.Run(row.name, func(t *testing.T) {
			output := min(Output(row.context), row.modelOutput)
			if output != row.output || Cap(row.context, output) != row.limit {
				t.Fatalf("output = %d, cap = %d, want %d and %d", output, Cap(row.context, output), row.output, row.limit)
			}
			prompt, err := Prepare(nil, row.context, output, "", 0)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(prompt, row.target) || !strings.Contains(prompt, row.cut) || strings.Contains(prompt, "{{") || row.absentLimit != "" && strings.Contains(prompt, row.absentLimit+" tokens") {
				t.Fatalf("prompt limits: %s", prompt[strings.Index(prompt, "Keep the whole handoff"):strings.Index(prompt, "## Output")])
			}
		})
	}
	t.Run("bound", func(t *testing.T) {
		work := strings.Repeat("Preserve state and complete the task. ", 600)
		var concepts []string
		for range 400 {
			concepts = append(concepts, strings.Repeat("Disposable reference ", 10))
		}
		document, _ := json.Marshal(map[string]any{"user_intent": []string{"Fix parser"}, "current_work": work, "technical_concepts": concepts})
		small, err := Parse(string(document), 4000)
		if err != nil {
			t.Fatal(err)
		}
		large, err := Parse(string(document), 12000)
		if err != nil {
			t.Fatal(err)
		}
		smallSize, largeSize := tokens.Text(small.Render()), tokens.Text(large.Render())
		if smallSize > 4000 || largeSize > 12000 || largeSize <= 4000 {
			t.Fatalf("rendered sizes = %d and %d", smallSize, largeSize)
		}
		if len(large.TechnicalConcepts) <= len(small.TechnicalConcepts) || large.CurrentWork == nil || *large.CurrentWork != work {
			t.Fatal("the larger cap kept no more of the handoff")
		}
	})
	t.Run("small cap bounds the rendered handoff", func(t *testing.T) {
		document, _ := json.Marshal(map[string]any{"user_intent": []string{"Fix parser"}, "current_work": strings.Repeat("Preserve state and complete the task. ", 600)})
		limit := Cap(4096, Output(4096))
		summary, err := Parse(string(document), limit)
		if err != nil {
			t.Fatal(err)
		}
		if size := tokens.Text(summary.Render()); size > limit || !strings.Contains(summary.Render(), "Fix parser") {
			t.Fatalf("rendered handoff is %d tokens under cap %d", size, limit)
		}
		if _, err := Parse(`{"user_intent":["Complete the remaining task"]}`, 1); err == nil {
			t.Fatal("accepted a handoff whose essential fields exceed the cap")
		}
	})
}

// Bound must arrive where dropping one entry at a time arrives.
func TestBoundMatchesStepwiseTrim(t *testing.T) {
	build := func() *Summary {
		s := &Summary{UserIntent: []string{"Fix parser"}, PendingTasks: []string{"Add regression tests"}}
		for i := range 40 {
			s.TechnicalConcepts = append(s.TechnicalConcepts, strings.Repeat("concept ", i%7+1))
			s.ErrorsAndFixes = append(s.ErrorsAndFixes, strings.Repeat("fault fixed ", i%5+1))
			s.ProblemSolving = append(s.ProblemSolving, strings.Repeat("step taken ", i%3+1))
		}
		return s
	}
	full := tokens.Text(build().Render())
	for _, limit := range []uint64{full, full - 1, full * 3 / 4, full / 2, full / 3, full / 8, 60, 20} {
		stepwise, bisected := build(), build()
		for tokens.Text(stepwise.Render()) > limit && stepwise.trim() {
		}
		bisected.Bound(limit)
		if stepwise.Render() != bisected.Render() {
			t.Fatalf("limit %d: bisection kept %d/%d/%d entries, stepwise %d/%d/%d", limit,
				len(bisected.TechnicalConcepts), len(bisected.ErrorsAndFixes), len(bisected.ProblemSolving),
				len(stepwise.TechnicalConcepts), len(stepwise.ErrorsAndFixes), len(stepwise.ProblemSolving))
		}
	}
}

func TestParseHandlesFencesProseTrailingCommasAndRenderedMarkdown(t *testing.T) {
	t.Run("uppercase JSON fence and trailing comma", func(t *testing.T) {
		raw := "Here is the updated handoff:\n```JSON\n{\n  \"user_intent\": [\"Review unpushed commits\",],\n  \"current_work\": \"Ready to review\",\n}\n```\n"
		s, err := Parse(raw, 4000)
		if err != nil {
			t.Fatalf("Parse failed: %v", err)
		}
		if len(s.UserIntent) != 1 || s.UserIntent[0] != "Review unpushed commits" || s.CurrentWork == nil || *s.CurrentWork != "Ready to review" {
			t.Fatalf("unexpected summary: %+v", s)
		}
	})
	t.Run("unlabeled fence and XML wrapper", func(t *testing.T) {
		for _, raw := range []string{
			"Updated handoff:\n```\n{\"user_intent\":[\"Ship fix\"],\"next_step\":\"Run tests\"}\n```",
			"<handoff>\n{\"user_intent\":[\"Ship fix\"],\"next_step\":\"Run tests\"}\n</handoff>",
		} {
			s, err := Parse(raw, 4000)
			if err != nil || len(s.UserIntent) != 1 || s.NextStep == nil || *s.NextStep != "Run tests" {
				t.Fatalf("Parse(%q) = (%+v, %v)", raw, s, err)
			}
		}
	})
	t.Run("rendered markdown handoff round-trip", func(t *testing.T) {
		work := "Implemented compaction fix and verified locally."
		next := "Review unpushed commits across the two example repositories."
		keyCode := "An example follows.\n```markdown\n## Next Steps\nKeep this heading inside the code.\n```\nEnd of snippet."
		orig := Summary{
			UserIntent:        []string{"Review recent unpushed changes"},
			PendingTasks:      []string{"Verify cross-repo compatibility"},
			UserMessages:      []string{"Never push without asking"},
			CurrentWork:       &work,
			ProblemSolving:    []string{"Kept sdk/desktop minimal by adding sdk/desktop/harness"},
			NextStep:          &next,
			Files:             []File{{Path: "internal/node/agent/compact/summary.go", Summary: "Hardened handoff parser", KeyCode: &keyCode}},
			TechnicalConcepts: []string{"commit 59ff234a6"},
		}
		rendered := orig.Render()
		parsed, err := Parse(rendered, 4000)
		if err != nil {
			t.Fatalf("Parse(rendered markdown) failed: %v\nrendered:\n%s", err, rendered)
		}
		if len(parsed.UserIntent) != 1 || len(parsed.PendingTasks) != 1 || len(parsed.UserMessages) != 1 ||
			parsed.CurrentWork == nil || len(parsed.ProblemSolving) != 1 || parsed.NextStep == nil ||
			len(parsed.Files) != 1 || parsed.Files[0].Path != "internal/node/agent/compact/summary.go" ||
			parsed.Files[0].KeyCode == nil || *parsed.Files[0].KeyCode != keyCode {
			t.Fatalf("markdown round-trip lost fields: %+v", parsed)
		}
	})
	t.Run("rendered markdown with embedded json example preserves full handoff", func(t *testing.T) {
		keyCode := `{"next_step":"example from the file"}`
		orig := Summary{
			UserIntent: []string{"Preserve full handoff"},
			Files:      []File{{Path: "testdata/sample.json", Summary: "Example payload fixture", KeyCode: &keyCode}},
		}
		rendered := orig.Render()
		parsed, err := Parse(rendered, 4000)
		if err != nil {
			t.Fatalf("Parse(rendered markdown with json key_code) failed: %v\nrendered:\n%s", err, rendered)
		}
		if len(parsed.UserIntent) != 1 || parsed.UserIntent[0] != "Preserve full handoff" {
			t.Fatalf("UserIntent = %#v, want [Preserve full handoff]", parsed.UserIntent)
		}
		if len(parsed.Files) != 1 || parsed.Files[0].Path != "testdata/sample.json" || parsed.Files[0].KeyCode == nil || *parsed.Files[0].KeyCode != keyCode {
			t.Fatalf("Files = %#v, want sample.json with embedded JSON key_code", parsed.Files)
		}
		if parsed.NextStep != nil {
			t.Fatalf("NextStep = %q, want nil (embedded JSON example hijacked handoff)", *parsed.NextStep)
		}
	})
	t.Run("prose-prefixed unfenced json and numbered/Chinese markdown", func(t *testing.T) {
		rawJSON := "好的，交接摘要如下：\n{\"user_intent\":[\"继续迁移\"],\"next_step\":\"运行测试\"}\n"
		s, err := Parse(rawJSON, 4000)
		if err != nil || len(s.UserIntent) != 1 || s.UserIntent[0] != "继续迁移" || s.NextStep == nil || *s.NextStep != "运行测试" {
			t.Fatalf("Parse(prose+json) = (%+v, %v)", s, err)
		}
		numbered := "## 1. Goal\n- Finish migration\n\n## 2. Current State\nHalfway done.\n\n## 3. Next Steps\nRun verification.\n"
		s, err = Parse(numbered, 4000)
		if err != nil || len(s.UserIntent) != 1 || s.CurrentWork == nil || s.NextStep == nil {
			t.Fatalf("Parse(numbered markdown) = (%+v, %v)", s, err)
		}
		chinese := "## 一、目标\n- 完成 callie_migration\n\n**当前状态**\n已完成基础结构迁移。\n\n### 下一步\n执行回归测试。\n\n**关键文件**\n- `internal/node/agent/compact/summary.go`: 增强摘要解析\n"
		s, err = Parse(chinese, 4000)
		if err != nil || len(s.UserIntent) != 1 || s.CurrentWork == nil || s.NextStep == nil || len(s.Files) != 1 {
			t.Fatalf("Parse(Chinese markdown) = (%+v, %v)", s, err)
		}
	})
	t.Run("rejects malformed json and non-handoff prose", func(t *testing.T) {
		for _, invalid := range []string{
			`{"user_intent":["unfinished`,
			`{}`,
			` `,
			`A quoted example {"user_intent":["Wrong"]} is not a handoff`,
			"Sure, I can review your recent unpushed commits right now.",
			"## Summary\nJust a regular single-heading reply without handoff structure.",
			"Your account has been suspended. Submit Appeal: https://antigravity.google.com/appeal",
		} {
			if _, err := Parse(invalid, 4000); err == nil {
				t.Fatalf("Parse(%q) unexpectedly succeeded", invalid)
			}
		}
	})
}
