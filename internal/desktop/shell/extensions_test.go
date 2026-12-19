//go:build !mygo1

package shell

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestWelcomeRendererAndRailBottomSlots(t *testing.T) {
	var sawSlotSize float32
	assembly := Assembly{
		EnableProjects: true,
		WelcomeRenderer: func(c *ui.Context, w WelcomeContext) bool {
			ui.Text(c, "Custom Product Welcome")
			w.RenderComposer()
			return true
		},
		RailBottomSlots: []RailBottomSlot{
			{
				ID:    "account-avatar",
				Order: 100,
				Render: func(c *ui.Context, ctx RailSlotContext) {
					sawSlotSize = ctx.ButtonSize
					ui.ButtonBase(c.Key("avatar")).Label("Account").Size(ctx.ButtonSize, ctx.ButtonSize)
				},
			},
			{
				ID:    "pre-host",
				Order: -10,
				Render: func(c *ui.Context, ctx RailSlotContext) {
					ui.ButtonBase(c.Key("pre")).Label("PreHost").Size(ctx.ButtonSize, ctx.ButtonSize)
				},
			},
		},
	}
	app := NewLiveWithAssembly(&viewmodel.Data{
		Workspace: &viewmodel.Workspace{},
	}, assembly)
	catalog := i18n.New()
	tt := ui.NewTester(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		app.rail(c, RailWidth)
	}, 120, 600)
	tt.SetLocale("en")
	tt.Frame()
	if sawSlotSize != RailButton {
		t.Fatalf("expected RailSlotContext.ButtonSize=%v, got %v", RailButton, sawSlotSize)
	}
	acc, okAcc := tt.Access("Account")
	pre, okPre := tt.Access("PreHost")
	set, okSet := tt.Access(catalog.In("en", "settings"))
	if !okAcc || !okPre || !okSet {
		t.Fatalf("expected rail slots and settings button: acc=%v pre=%v set=%v", okAcc, okPre, okSet)
	}
	if pre.Bounds.Y >= set.Bounds.Y {
		t.Fatalf("expected Order<0 slot above settings: pre.Y=%v set.Y=%v", pre.Bounds.Y, set.Bounds.Y)
	}
	if acc.Bounds.Y <= set.Bounds.Y {
		t.Fatalf("expected Order>=0 slot below settings: acc.Y=%v set.Y=%v", acc.Bounds.Y, set.Bounds.Y)
	}
}
