package botdesktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAboveChatSlotKeys(t *testing.T) {
	cfg := defaultConfig()
	var keyed, legacy, clicks int
	connected := true
	label := ui.NewSignal("Initial")
	WithAboveChatSlotOn(func(ctx SlotContext) string {
		if !ctx.CanWrite {
			return ""
		}
		return ctx.Contact.Name
	}, func(_ *ui.Context, ctx SlotContext) {
		keyed++
		ui.Text(label.Get)
		ui.Button(ctx.Contact.Name).Disabled(!ctx.CanWrite).OnClick(func() { clicks++ })
	})(&cfg)
	WithAboveChatSlot(func(_ *ui.Context, ctx SlotContext) {
		legacy++
		ui.Text(ctx.Contact.Description)
	})(&cfg)
	p := newController(t.Context(), viewapi.Services{Connected: func() bool { return connected }}, func() bool { return true }, cfg, nil)
	defer p.close()
	ct := ContactView{Node: protocol.NodeID{1}, Key: "role:a", Name: "Alpha", Description: "Before"}
	p.contactByKey = map[string]ContactView{ct.Key: ct}
	tt := uitest.Fast(func(c *ui.Context) {
		ui.Column().Children(func() { p.renderAboveChat(c, ct) })
	}, 600, 320, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	button, ok := tt.AccessByRole(ui.RoleButton, "Alpha")
	if !ok {
		t.Fatal(tt.Texts())
	}
	tt.Press(button.Bounds.Center(), 0)
	next := ct
	next.Description = "After"
	p.contactByKey[ct.Key] = next
	for range 5 {
		p.publish()
		tt.Frame()
	}
	label.Set("Current")
	tt.Release(button.Bounds.Center())
	tt.Frame()
	if keyed != 1 || legacy != 6 || clicks != 1 || !tt.HasText("Current") || !tt.HasText("After") {
		t.Fatalf("keyed=%d legacy=%d clicks=%d texts=%q", keyed, legacy, clicks, tt.Texts())
	}
	next.Name = "Beta"
	p.contactByKey[ct.Key] = next
	p.publish()
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleButton, "Beta"); !ok || keyed != 2 {
		t.Fatal("slot did not acquire the latest contact")
	}
	connected = false
	for range 2 {
		p.publish()
		tt.Frame()
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, "Beta"); !ok || !b.Disabled || keyed != 4 {
		t.Fatal("empty slot keys must follow every delivery")
	}
}
