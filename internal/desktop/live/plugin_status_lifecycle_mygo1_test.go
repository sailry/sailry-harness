//go:build mygo1

package live

import (
	"errors"
	"testing"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestHiddenPluginStatusLifetime(t *testing.T) {
	cancelled := 0
	cancel := func() { cancelled++ }
	pending := &pluginStatusPending{active: true}
	r := &Runtime{pluginStatus: map[string]*pluginStatusFeed{
		"idle":    {cancel: cancel},
		"pending": {cancel: cancel, pending: map[string]*pluginStatusPending{"button": pending}},
		"popover": {cancel: cancel, open: map[string]bool{"detail": true}},
	}}
	views := &pluginViewState{registries: map[pluginScopeKey]*pluginContributionOwner{}}
	r.pluginViews = views
	r.App = shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})
	scope := pluginScopeKey{surface: "composer"}
	registry := plugins.NewRegistry(plugins.RegistryOptions{})
	defer registry.Close()
	owner := &pluginContributionOwner{key: scope, owner: r, registry: registry}
	views.registries[scope] = owner
	shown := ui.NewSignal(2)
	mounts, unmounts := 0, 0
	tester := ui.NewTester(func() {
		r.App.View(ui.Current())
		ui.For(func() []int { return []int{1, 2}[:shown.Get()] }, func(i int) int { return i }, func(int) {
			r.holdPluginRegistry(registry)
			mounts++
			ui.OnCleanup(func() { unmounts++ })
		})
	}, 800, 600)
	defer tester.Close()
	tester.Frame()
	r.pluginStatus["visible"] = &pluginStatusFeed{cancel: cancel}
	owner.status = r.pluginStatus["visible"]
	r.pluginStatusAfterFrame()
	if cancelled != 3 || r.pluginStatus["idle"] != nil || len(r.pluginStatus) != 3 || r.pluginStatus["visible"].cancel == nil {
		t.Fatal("expected only visible status to keep watching and idle status to be discarded")
	}
	if r.pluginStatus["pending"].pending["button"] != pending || !r.pluginStatus["popover"].open["detail"] {
		t.Fatal("lost request identity or open popover on switch")
	}
	for range 3 {
		r.App.Notify()
		tester.Frame()
		r.pluginStatusAfterFrame()
	}
	if cancelled != 3 || mounts != 2 || unmounts != 0 || owner.visits != 2 {
		t.Fatal("ordinary notifications released a visible status owner")
	}
	shown.Set(1)
	tester.Frame()
	r.pluginStatusAfterFrame()
	if cancelled != 3 || owner.visits != 1 || unmounts != 1 {
		t.Fatal("closing one of two status presentations released the subscription")
	}
	shown.Set(0)
	tester.Frame()
	if owner.visits != 0 || unmounts != 2 {
		t.Fatal("the last presentation did not release its registry")
	}
	clear(r.pluginStatus["pending"].pending)
	clear(r.pluginStatus["popover"].open)
	r.pluginStatusAfterFrame()
	if cancelled != 4 || len(r.pluginStatus) != 0 {
		t.Fatal("settled and unmounted status retained")
	}
}

func TestPluginCardPresentationOwners(t *testing.T) {
	r := &Runtime{App: shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})}
	// A removed card is ineligible for another read, but every remaining
	// presentation must retain the same failure until the final dismissal.
	card := &pluginCardInstance{owner: r, failure: errors.New("failed"), attempted: true}
	shown := ui.NewSignal(2)
	tester := ui.NewTester(func() {
		c := ui.Current()
		ui.Box().Style(sty.Size(0)).Children(func() { r.App.View(c) })
		ui.For(func() []int { return []int{0, 1}[:shown.Get()] }, func(i int) int { return i }, func(i int) { ui.Column().Key(i).Children(func() { r.renderPluginCard(c, card) }) })
	}, 600, 420)
	defer tester.Close()
	tester.Frame()
	for range 3 {
		r.App.Notify()
		tester.Frame()
	}
	if card.visits != 2 || !card.attempted {
		t.Fatal("model sync released a mounted card")
	}
	shown.Set(1)
	tester.Frame()
	if card.visits != 1 || !card.attempted || card.failure == nil {
		t.Fatal("hiding a pane reset the other pane's attempt")
	}
	shown.Set(0)
	tester.Frame()
	if card.visits != 0 || card.inView != 0 || card.attempted || card.failure != nil {
		t.Fatal("last card presentation retained visibility or failure state")
	}
}
