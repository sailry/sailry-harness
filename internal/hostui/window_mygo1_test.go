//go:build mygo1

package hostui

import (
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestWindowUpdatesCoalesceAndDetach(t *testing.T) {
	var updates windowUpdates
	mount := func(read func() int) *ui.Tester {
		return uitest.Fast(func(c *ui.Context) {
			bindWindow(c, &updates, read, func(_ *ui.Context, model *ui.Store[int]) {
				ui.Textf("%d", ui.NewMemo(model.Get))
			})
		}, 200, 80, "en")
	}
	reads := 0
	first := mount(func() int { reads++; return reads })
	var workers sync.WaitGroup
	for range 32 {
		workers.Go(func() { updates.notify(nil) })
	}
	workers.Wait()
	first.Frame()
	if reads != 2 || !first.HasText("2") {
		first.Close()
		t.Fatalf("initial and coalesced snapshot reads = %d, want 2", reads)
	}
	updates.notify(nil)
	secondReads := 0
	second := mount(func() int {
		secondReads++
		if secondReads == 2 {
			updates.notify(nil)
		}
		return secondReads
	})
	first.Frame()
	first.Close()
	if reads != 2 {
		second.Close()
		t.Fatalf("stale binding refreshed: %d", reads)
	}
	updates.notify(nil)
	second.Frame()
	second.Frame()
	if secondReads != 3 || !second.HasText("3") {
		second.Close()
		t.Fatalf("update during snapshot lost: got %d reads, want 3", secondReads)
	}
	second.Close()
	if updates.current.Load() != nil {
		t.Fatal("closed window retained its update binding")
	}
	updates.notify(nil)
}

func TestShareRelayDraftSurvivesLiveUpdates(t *testing.T) {
	sc := NewShareController(t.Context(), "Host", nil, nil, "", nil, nil)
	t.Cleanup(sc.Destroy)
	sc.model.SelectedNodeID = "custom"
	sc.model.CustomError = "Invalid relay"
	sc.model.Code = "123456"
	sc.model.StateKind = "ready"
	sc.model.RemainingSeconds = 30
	var applied string
	sc.model.OnApplyCustom = func(address string) { applied = address }
	sc.copyClipboard = func(string) {}
	tt := uitest.Fast(sc.mount, 760, 960, "en")
	t.Cleanup(tt.Close)
	if !tt.HasText("Invalid relay") {
		t.Fatal("missing relay error")
	}
	var input ui.AccessInfo
	for _, item := range tt.AccessAll() {
		if item.Placeholder != "" {
			input = item
			break
		}
	}
	if input.Name != "Custom Relay" {
		t.Fatalf("custom relay input = %+v", input)
	}
	tt.ClickAt(input.Bounds.Center())
	tt.Type("relay")
	tt.Frame()
	if sc.model.CustomAddress != "relay" || tt.HasText("Invalid relay") {
		t.Fatalf("draft not updated: %q", sc.model.CustomAddress)
	}
	ms := uint64(24)
	sc.model.Nodes[0].LatencyMS = &ms
	sc.model.RemainingSeconds--
	sc.invalidate()
	tt.SetDark(true)
	tt.Frame()
	if !tt.HasText("24 ms") || !tt.HasText(TextIn("en", "hostui_share_state_ready", "seconds", 29)) {
		t.Fatal("missing live updates")
	}
	tt.Type(".example")
	if err := tt.Click("Apply Node"); err != nil {
		t.Fatal(err)
	}
	if applied != "relay.example" {
		t.Fatalf("lost draft or focus: %q", applied)
	}
	if err := tt.Click("Copy Code"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Copied") {
		t.Fatal("missing copy feedback")
	}
	sc.Hide()
	sc.mu.Lock()
	pending := sc.copyTimer != nil
	sc.mu.Unlock()
	if pending {
		t.Fatal("hidden share window retained the copy timer")
	}
	sc.model.LoopbackOnly = true
	sc.model.StateKind = "failed"
	sc.invalidate()
	tt.Frame()
	if tt.HasText("Apply Node") || !tt.HasText(TextIn("en", "hostui_share_loopback_notice")) || !tt.HasText(TextIn("en", "hostui_share_state_failed")) {
		t.Fatal("missing loopback-only state or pairing failure")
	}
	if copyButton, ok := tt.AccessByRole(ui.RoleButton, "Copy Code"); !ok || !copyButton.Disabled {
		t.Fatal("failed pairing still allows copy")
	}
}
