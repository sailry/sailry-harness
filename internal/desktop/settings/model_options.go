package settings

import (
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func (m *Model) ChannelsAt(node string) []viewmodel.Channel {
	if m.ChannelsByNode != nil {
		return m.ChannelsByNode[node]
	}
	return m.Channels
}

// ModelOptionsFromChannels projects enabled channels into canonical
// kit.ModelOption entries with Mark, Brand, BrandName, Efforts and DefaultEffort
// populated consistently across settings, forms, and native modules.
func ModelOptionsFromChannels(channels []viewmodel.Channel, brandNames map[string]string) []kit.ModelOption {
	var out []kit.ModelOption
	for _, ch := range channels {
		if !ch.Enabled {
			continue
		}
		mark := icons.Brand(ch.Icon)
		if mark == nil {
			mark = icons.Brand(ch.Brand)
		}
		brandName := brandNames[ch.Brand]
		if brandName == "" {
			brandName = ch.BrandName
		}
		providerTag := ch.API
		if ch.Auth == viewmodel.AuthOAuth {
			providerTag = "OAuth"
		}
		for _, x := range ch.Models {
			var speedOpts []kit.ModelFeatureOption
			for _, f := range x.Features {
				if f.ID == "speed" {
					for _, opt := range f.Options {
						speedOpts = append(speedOpts, kit.ModelFeatureOption{ID: opt.ID, Name: opt.Name})
					}
					break
				}
			}
			brand := x.Brand
			if brand == "" {
				brand = ch.Brand
			}
			modelBrandName := brandNames[brand]
			if modelBrandName == "" && brand == ch.Brand {
				modelBrandName = brandName
			}
			out = append(out, kit.ModelOption{
				ID:            ch.ID + "/" + x.ID,
				Name:          x.Name,
				CanonicalID:   x.CanonicalID,
				CanonicalName: x.CanonicalName,
				Provider:      ch.Name,
				ProviderTag:   providerTag,
				Mark:          mark,
				Brand:         brand,
				BrandName:     modelBrandName,
				Kind:          kit.ModelKind(x.Kind),
				ReleaseDate:   x.ReleaseDate,
				Efforts:       slices.Clone(x.Efforts),
				DefaultEffort: x.DefaultEffort,
				SpeedOptions:  speedOpts,
				Badge:         x.Badge,
				BadgeTooltip:  x.BadgeTooltip, BadgeTooltipLocales: x.BadgeTooltipLocales,
			})
		}
	}
	return out
}

// SetTeamChannels updates the role and team editors together when their
// target Node's available models change.
func (m *Model) SetTeamChannels(channels []viewmodel.Channel) {
	m.TeamChannels = channels
	m.TeamModelOptions = ModelOptionsFromChannels(channels, nil)
	if catalog := m.view.teamCatalog; catalog != nil {
		catalog.Set(catalog.Peek() + 1)
	}
}

// ModelOptions returns the enabled channels' models as kit.ModelSelect offers
// them: identified by channel/model and grouped by channel and brand.
func (m *Model) ModelOptions(node string) []kit.ModelOption {
	return ModelOptionsFromChannels(m.ChannelsAt(node), m.modelBrandNames())
}

func (m *Model) modelBrandNames() map[string]string {
	node := m.managedNodeID()
	names := make(map[string]string, len(m.Brands))
	for _, brand := range m.Brands {
		if _, seen := names[brand.ID]; !seen && (node == "" || brand.Node == node) {
			names[brand.ID] = brand.Name
		}
	}
	channels := m.Channels
	if m.Live && (m.ChannelsByNode != nil || m.ManagedNode != "") {
		channels = m.ChannelsByNode[node]
	}
	for _, ch := range channels {
		if _, seen := names[ch.Brand]; seen || ch.Brand == "" {
			continue
		}
		name := ch.BrandName
		if name == "" {
			name = ch.Brand[strings.LastIndex(ch.Brand, ":")+1:]
		}
		names[ch.Brand] = name
	}
	return names
}

func (m *Model) modelOptions(node string) []kit.ModelOption { return m.ModelOptions(node) }
