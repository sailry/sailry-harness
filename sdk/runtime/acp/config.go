package acp

import (
	"context"
	"fmt"
	"slices"

	wire "github.com/coder/acp-go-sdk"
)

func modelOption(config []wire.SessionConfigOption, model string) *wire.SessionConfigOptionSelect {
	matches := func(option wire.SessionConfigSelectOption) bool { return string(option.Value) == model }
	for _, opt := range config {
		sel := opt.Select
		if sel == nil || sel.Id == "" || (sel.Category == nil && sel.Id != "model") || (sel.Category != nil && *sel.Category != wire.SessionConfigOptionCategoryModel) {
			continue
		}
		if string(sel.CurrentValue) == model {
			return sel
		}
		if list := sel.Options.Ungrouped; list != nil && slices.ContainsFunc(*list, matches) {
			return sel
		}
		if groups := sel.Options.Grouped; groups != nil {
			for _, group := range *groups {
				if slices.ContainsFunc(group.Options, matches) {
					return sel
				}
			}
		}
	}
	return nil
}

func (c *Client) selectModel(ctx context.Context, s *session, model string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	option := modelOption(s.config, model)
	c.mu.Unlock()
	if option == nil {
		return fmt.Errorf("%w: %q", ErrModel, model)
	}
	if string(option.CurrentValue) == model {
		return nil
	}
	response, err := c.conn.SetSessionConfigOption(ctx, wire.SetSessionConfigOptionRequest{
		ValueId: &wire.SetSessionConfigOptionValueId{SessionId: s.id, ConfigId: option.Id, Value: wire.SessionConfigValueId(model)},
	})
	if err != nil {
		return err
	}
	c.mu.Lock()
	s.config = response.ConfigOptions
	c.mu.Unlock()
	if selected := modelOption(response.ConfigOptions, model); selected == nil || string(selected.CurrentValue) != model {
		return fmt.Errorf("acp: model change to %q was not confirmed", model)
	}
	return nil
}
