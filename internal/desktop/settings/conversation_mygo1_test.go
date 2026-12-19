//go:build mygo1

package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestConversationLimits(t *testing.T) {
	m := NewLive()
	m.Open(Conversation)
	m.ExecutionSettingsStatus = "permission_denied"
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		Page(c, m, nil, Look{})
	}, 1100, 900)
	tester.SetLocale("en")
	tester.Frame()
	threshold, concurrency := i18n.In("en", "settings_compaction_threshold"), i18n.In("en", "teams_concurrency")
	for _, label := range []string{threshold, concurrency} {
		if _, ok := tester.AccessByRole(ui.RoleSlider, label); ok || !tester.HasText(label) {
			t.Fatalf("expected an unavailable row for %q before loading the host", label)
		}
	}
	slider := func(label string) ui.AccessInfo {
		t.Helper()
		m.Refresh()
		tester.Frame()
		x, ok := tester.AccessByRole(ui.RoleSlider, label)
		if !ok {
			t.Fatalf("no %q slider: %q", label, tester.Texts())
		}
		return x
	}
	m.Compaction, m.Concurrency = stored(80.0), stored(4.0)
	if !slider(threshold).Disabled || !slider(concurrency).Disabled {
		t.Fatal("live settings without save actions are editable")
	}
	var percent, children float64
	m.SaveCompaction = func() { percent = m.Compaction.Draft }
	m.SaveConcurrency = func() { children = m.Concurrency.Draft }
	a, b := slider(threshold), slider(concurrency)
	if a.Disabled || b.Disabled || a.Bounds.Y >= b.Bounds.Y || !tester.HasText(i18n.In("en", "teams_concurrency_description")) {
		t.Fatalf("conversation limits: %+v, %+v, %q", a, b, tester.Texts())
	}
	tester.ClickAt(ui.Point{X: a.Bounds.X + 1, Y: a.Bounds.Y + a.Bounds.H/2})
	tester.Frame()
	tester.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W - 1, Y: b.Bounds.Y + b.Bounds.H/2})
	tester.Frame()
	if percent != 50 || children != 16 || !tester.HasText("50%") || !tester.HasText("16") {
		t.Fatalf("saved threshold %v and concurrency %v, text %q", percent, children, tester.Texts())
	}
	m.ConcurrencyReadOnly = true
	if !slider(concurrency).Disabled || slider(threshold).Disabled {
		t.Fatal("a plugin source must only lock the concurrency setting")
	}
	m.ConcurrencyReadOnly = false
	m.Compaction.Pending, m.Concurrency.Pending = true, true
	if !slider(threshold).Disabled || !slider(concurrency).Disabled {
		t.Fatal("pending conversation limits are editable")
	}
}
