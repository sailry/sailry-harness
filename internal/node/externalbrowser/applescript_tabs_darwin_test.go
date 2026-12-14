package externalbrowser

import (
	"context"
	"testing"
)

func TestAppleScriptTabOwnership(t *testing.T) {
	as := &appleScriptSession{windowID: "1", tabID: "2", ownedTabs: map[string]bool{"1:2": true, "1:3": true}}
	calls := 0
	as.runScript = func(context.Context, string, ...string) (string, error) { calls++; return "1:2\n1:3\n4:5", nil }
	_, err := as.execute(t.Context(), "switch_window", map[string]any{"handle": "4:5"})
	requireDenied(t, err)
	if calls != 0 || as.tabID != "2" {
		t.Fatal("visited user tab")
	}
	out, err := as.execute(t.Context(), "list_windows", nil)
	if err != nil || len(out["windows"].([]map[string]any)) != 2 {
		t.Fatal("unowned tab listed")
	}
	if _, err := as.execute(t.Context(), "switch_window", map[string]any{"handle": "1:3"}); err == nil || as.tabID != "2" {
		t.Fatal("failed switch replaced the selected tab")
	}
	if _, err := as.execute(t.Context(), "close_window", nil); err != nil || as.tabID != "" {
		t.Fatal("implicit switch")
	}
}
