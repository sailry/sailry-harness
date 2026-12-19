//go:build mygo1

package desktop

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func Page() settings.NativePage {
	return settings.NativePage{
		Section: settings.Media,
		Group:   "settings_group_ai",
		Icon:    icons.Image,
		Order:   200,
		Render:  render,
	}
}

// A single shared model picker per registered capability. Legacy nodes
// publish only the media candidates. Neither route creates provider models.
func render(c *ui.Context, s *settings.State) {
	body := ui.Column().Key("capabilities").Style(style.Width(style.Fill))
	body.Children(func() { ui.Dynamic(func() { settings.Title(c, s); renderRows(c, s, body) }) })
}

func renderRows(c *ui.Context, s *settings.State, body ui.Element) {
	options := s.ModelOptions(s.ManagedNode)
	known := make(map[string]kit.ModelOption, len(options))
	for _, opt := range options {
		opt.Efforts, opt.DefaultEffort = nil, ""
		known[opt.ID] = opt
	}
	if s.AI != nil && len(s.AI.Saved.Capabilities) == 0 {
		return
	}
	controlWidth := min(264, max(112, (kit.CatalogWidth(c, body)-32)*.41))
	kit.Card(c, func() {
		if s.AI == nil {
			for i, k := range viewmodel.MediaKinds {
				modelRow(c, s, known, controlWidth, protocol.AICapability(k), i18n.T(c, mediaTitles[i]))
			}
			return
		}
		for _, k := range s.AI.Saved.Capabilities {
			modelRow(c, s, known, controlWidth, k, capabilityLabel(c, s.AI, k))
		}
	})
}

func modelRow(c *ui.Context, s *settings.State, known map[string]kit.ModelOption, controlWidth float32, k protocol.AICapability, title string) {
	kind := string(k)
	i := slices.Index(viewmodel.MediaKinds[:], kind)
	a := s.AI
	none := i18n.T(c, "ai_off")
	var models []kit.ModelOption
	offered := map[string]bool{}
	var selected, stored, unavailable string
	var saved protocol.AIBinding
	if a != nil {
		saved = a.Saved.Bindings[k]
	}
	if i >= 0 {
		none = i18n.T(c, "media_follow")
		selected = s.Media.Draft[i]
		for _, opt := range s.MediaOptions {
			if slices.Contains(opt.Kinds, kind) {
				models = append(models, mediaOption(known, opt))
				offered[opt.Key] = true
			} else if opt.Key == selected {
				stored = mediaOption(known, opt).Name
				unavailable = i18n.T(c, "media_model_unavailable")
			}
		}
		if selected != "" && s.MediaUnavailable[i] && selected == s.Media.Saved[i] {
			unavailable = i18n.T(c, "media_model_unavailable")
		}
	}
	routes := map[string]protocol.AIBinding{}
	if a != nil {
		for _, p := range a.Providers {
			for _, m := range p.Models {
				adapter, ok := modelAdapter(a.Saved, k, p, m)
				if !ok {
					continue
				}
				key := p.ID.String() + "/" + m.ID
				existing := offered[key]
				if existing && !strings.HasPrefix(adapter, "module:") && !(saved.Provider == p.ID && saved.Model == m.ID) {
					continue
				}
				routes[key] = protocol.AIBinding{Adapter: adapter, Model: m.ID, Provider: p.ID, ProviderRevision: p.Revision}
				if !existing {
					name := m.ID
					if m.DisplayName != nil && *m.DisplayName != "" {
						name = *m.DisplayName
					}
					opt := kit.ModelOption{ID: key, Name: name, Provider: p.Name}
					if configured, found := known[key]; found {
						opt = configured
					}
					models = append(models, opt)
				}
			}
		}
	}
	if saved.Model != "" {
		selected = saved.Provider.String() + "/" + saved.Model
		stored, unavailable = saved.Model, ""
		if route, ok := routes[selected]; !ok || route.ProviderRevision != saved.ProviderRevision || route.Adapter != saved.Adapter {
			selected = "unavailable/" + selected
			unavailable = i18n.T(c, "media_model_unavailable")
		}
	}
	disabled := s.Media.Pending || a != nil && a.Pending
	glyph := icons.Capabilities[kind]
	switch k {
	case protocol.AIOCR:
		glyph = icons.FileText
	case protocol.AIEmbedding:
		glyph = icons.Network
	case protocol.AIRerank:
		glyph = icons.List
	case protocol.AIDecision:
		glyph = icons.Brain
	case protocol.AITranscription:
		glyph = icons.Volume
	}
	if glyph == nil {
		glyph = icons.Cpu
	}
	lead := func() { ui.Icon(glyph).Style(style.FontSize(20), style.TextColor(theme.Of(c).SecondaryInk())) }
	description := ""
	if i >= 0 {
		description = i18n.T(c, mediaDescriptions[i])
	}
	kit.LeadRow(c, kind, lead, title, description, func() {
		kit.ModelSelect(c, kit.ModelSelectProps{Placement: "media", SelectionOwner: kind, Label: title, None: none, Models: models, Kinds: []kit.ModelKind{kit.ModelKindAll},
			Model: selected, Stored: stored, Unavailable: unavailable, Disabled: disabled,
			OnChange: func(id, _ string) {
				defer s.Refresh()
				if id == selected || s.AI != a || s.Media.Pending || a != nil && (a.Pending || a.Saved.Bindings[k] != saved) {
					return
				}
				if b, ok := routes[id]; ok {
					saveBinding(a, k, b)
					return
				}
				if i < 0 {
					if id == "" {
						saveBinding(a, k, protocol.AIBinding{})
					}
					return
				}
				if id != "" && !slices.ContainsFunc(s.MediaOptions, func(x viewmodel.MediaOption) bool { return x.Key == id && slices.Contains(x.Kinds, kind) }) {
					return
				}
				s.Media.Draft[i] = id
				if saved.Model != "" && s.Media.Saved[i] == id {
					saveBinding(a, k, protocol.AIBinding{})
					return
				}
				if saved.Model != "" && a.UseMedia != nil {
					a.UseMedia(k)
					return
				}
				if s.Live && s.SaveMedia != nil {
					s.SaveMedia()
				} else {
					settings.Report(c, s.Media.Commit(), settings.MediaMessages)
					if saved.Model != "" {
						saveBinding(a, k, protocol.AIBinding{})
					}
				}
			}}).Key("select-" + kind).Style(style.Width(controlWidth))
	})
}

// mediaOption is a media option as the model select offers it: the channel's
// model without efforts, or the provider and model from the option's label.
func mediaOption(known map[string]kit.ModelOption, option viewmodel.MediaOption) kit.ModelOption {
	if model, ok := known[option.Key]; ok {
		return model
	}
	provider, name, found := strings.Cut(option.Label, " · ")
	if !found {
		provider, name = "", option.Label
	}
	return kit.ModelOption{ID: option.Key, Name: name, Provider: provider}
}

// mediaTitles are the media rows' titles, in viewmodel.MediaKinds' order.
var mediaTitles = [4]string{"provider_cap_vision", "media_image", "media_video", "media_speech"}

var mediaDescriptions = [4]string{"media_vision_hint", "media_image_hint", "media_video_hint", "media_speech_hint"}
