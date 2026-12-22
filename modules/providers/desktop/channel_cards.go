package desktop

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// Keys describe the visible card, not the editor draft or its delivery revision.
type channelDisplay struct {
	name, brand, icon, api, model, modelError         string
	auth                                              preview.Auth
	models                                            int
	managed, readOnly, enabled, discovering, revealed bool
	status                                            string
	retry, card                                       bool
	usageIcon                                         *ui.SVG
}

type channelSummary struct {
	display channelDisplay
	lines   []settings.UsageLine
}

func (m *Controller) retryModels(ch *preview.Channel) bool {
	return m.Live && m.ProviderActions.SyncModels != nil && !ch.ConfigurationReadOnly && isAccountAuth(ch.Auth) && ch.SignedIn && (len(ch.Models) == 0 || ch.ModelError != "")
}

func defaultModelName(ch *preview.Channel) string {
	if ch.Default < 0 || ch.Default >= len(ch.Models) {
		return ""
	}
	model := ch.Models[ch.Default]
	if model.Name != "" {
		return model.Name
	}
	return model.ID
}

func (m *Controller) summary(key string, ch *preview.Channel, u *settings.ChannelUsage) channelSummary {
	d := channelDisplay{name: ch.Name, brand: ch.Brand, icon: ch.Icon, api: ch.API,
		model: defaultModelName(ch), modelError: ch.ModelError, auth: ch.Auth, models: len(ch.Models),
		managed: ch.Managed, readOnly: ch.ConfigurationReadOnly, enabled: ch.Enabled, discovering: ch.DiscoveringModels,
		revealed: m.revealed == key, status: ProviderStatus(ch), retry: m.retryModels(ch)}
	var lines []settings.UsageLine
	if u != nil {
		d.card = u.Card != nil
		d.usageIcon = u.Icon
		lines = slices.Clone(u.Lines)
	}
	return channelSummary{d, lines}
}

// Reserve the tallest visible slot across grid rows. A quota change only
// adjusts the other cards' minimum heights, leaving their controls mounted.
func (s channelSummary) height(line float32) float32 {
	var h float32
	if n := len(s.lines); n > 0 {
		h = line + float32(n-1)*(line+8)
	}
	d := s.display
	if d.discovering || d.status != "" || d.retry {
		if h > 0 {
			h += 14
		}
		if !d.discovering && d.status == "" {
			h += 32
		} else {
			h += line
		}
	}
	return h
}

type channelItem struct {
	channel *preview.Channel
	usage   *settings.ChannelUsage
	summary channelSummary
}

type channelList struct {
	keys  []string
	byKey map[string]channelItem
}

func (m *Controller) visibleChannels(c *ui.Context, brand, query string) channelList {
	channels := m.providerSettingsChannels()
	out := channelList{byKey: make(map[string]channelItem, len(channels))}
	for i := range channels {
		ch := &channels[i]
		if (brand != "" && ch.Brand != brand) || !matches(ch, query) {
			continue
		}
		key := channelKey(ch.Node, ch.ID)
		u := m.channelUsage(c, ch)
		out.keys = append(out.keys, key)
		out.byKey[key] = channelItem{ch, u, m.summary(key, ch, u)}
	}
	return out
}

func channelCards(c *ui.Context, m *Controller, items *ui.Memo[channelList], order *ui.Memo[[]string]) {
	line := max(float32(16), c.ShapeText("M", style.FontSize(kit.RowFont), 0).Height)
	height := ui.NewMemo(func() float32 {
		h := line
		for _, item := range items.Get().byKey {
			h = max(h, item.summary.height(line))
		}
		return h
	})
	ui.For(order.Get, func(key string) string { return key }, func(key string) {
		current := func() *preview.Channel { return items.Get().byKey[key].channel }
		usage := func() *settings.ChannelUsage { return items.Get().byKey[key].usage }
		card := ui.NewMemoFunc(func() channelSummary { return items.Get().byKey[key].summary }, func(a, b channelSummary) bool { return a.display == b.display && slices.Equal(a.lines, b.lines) })
		ui.Dynamic(func() {
			card.Get()
			if ch := ui.Untrack(current); ch != nil {
				drawChannel(c, m, ch, current, usage, height.Get)
			}
		})
	})
}
