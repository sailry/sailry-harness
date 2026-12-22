package desktop

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// Keep the switch and the menu mounted during quota and model deliveries.
type channelHeader struct {
	name, brand, icon, api               string
	auth                                 preview.Auth
	managed, readOnly, enabled, revealed bool
}

type channelAttention struct {
	modelError, status string
	discovering, retry bool
}

func (m *Controller) attention(ch *preview.Channel) channelAttention {
	if ch == nil {
		return channelAttention{}
	}
	return channelAttention{modelError: ch.ModelError, status: ProviderStatus(ch), discovering: ch.DiscoveringModels, retry: m.retryModels(ch)}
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

// Reserve the tallest visible slot across grid rows. A quota change only
// adjusts the other cards' minimum heights, leaving their controls mounted.
func (m *Controller) height(item channelItem, line float32) float32 {
	var h float32
	if u := item.usage; u != nil && len(u.Lines) > 0 {
		n := len(u.Lines)
		h = line + float32(n-1)*(line+8)
	}
	d := m.attention(item.channel)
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
		out.byKey[key] = channelItem{ch, u}
	}
	return out
}

func channelCards(c *ui.Context, m *Controller, items *ui.Memo[channelList], order *ui.Memo[[]string]) {
	line := max(float32(16), c.ShapeText("M", style.FontSize(kit.RowFont), 0).Height)
	height := ui.NewMemo(func() float32 {
		h := line
		for _, item := range items.Get().byKey {
			h = max(h, m.height(item, line))
		}
		return h
	})
	ui.For(order.Get, func(key string) string { return key }, func(key string) {
		current := func() *preview.Channel { return items.Get().byKey[key].channel }
		usage := func() *settings.ChannelUsage { return items.Get().byKey[key].usage }
		header := ui.NewMemo(func() channelHeader {
			ch := current()
			if ch == nil {
				return channelHeader{}
			}
			return channelHeader{name: ch.Name, brand: ch.Brand, icon: ch.Icon, api: ch.API, auth: ch.Auth,
				managed: ch.Managed, readOnly: ch.ConfigurationReadOnly, enabled: ch.Enabled, revealed: m.revealed == key}
		})
		ui.Dynamic(func() {
			header.Get()
			if ch := ui.Untrack(current); ch != nil {
				drawChannel(c, m, ch, current, usage, height.Get)
			}
		})
	})
}
