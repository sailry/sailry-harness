package live

import (
	"bytes"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A translucent stale fill also changes pixels when the window under it
// changes. Compare the retained control with a fresh one in the same theme.
func TestPluginRetainedTheme(t *testing.T) {
	for _, kind := range []string{"context menu", "fallback card"} {
		t.Run(kind, func(t *testing.T) {
			r := &Runtime{}
			label := protocol.PluginDesktopNavigation{Label: "Example"}
			card := &pluginCardInstance{summary: protocol.PluginCardSummary{Fallback: label}}
			var entry plugins.ContributionEntry
			entry.Declaration = protocol.PluginUiContribution{Kind: "menu", Slot: protocol.PluginUiSlotContext, Label: label}
			entry.State.Enabled = true
			generation := ui.NewSignal(0)
			tt := ui.NewTesterWith(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.System)
				ui.Column().Style(style.Size(style.Fill), style.Background(func() style.Color { return theme.Of(c).Background })).Children(func() {
					ui.DynamicOn(generation.Get, func(int) {
						if kind == "context menu" {
							r.renderPluginControl(c, nil, entry, false)
						} else {
							r.renderPluginCard(c, card)
						}
					})
				})
			}, 480, 100, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
			t.Cleanup(tt.Close)
			sample := func() []byte {
				tt.Frame()
				tt.Advance(time.Second)
				if !tt.HasText(label.Label) {
					t.Fatalf("missing content: %q", tt.Texts())
				}
				return bytes.Clone(tt.Image().Pix)
			}
			tt.SetDark(false)
			light := sample()
			tt.SetDark(true)
			retained := sample()
			generation.Set(1)
			if bytes.Equal(light, retained) || !bytes.Equal(retained, sample()) {
				t.Fatal("switching themes left stale plugin colors")
			}
		})
	}
}
