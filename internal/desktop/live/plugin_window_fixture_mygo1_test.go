//go:build mygo1

package live

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pluginViewTestNode struct {
	snapshot protocol.Snapshot
	bundle   chan link.Response
	reads    chan protocol.Request
	updates  chan protocol.Update
	files    chan *pluginViewTestSubscription
}

type pluginViewTestSubscription struct {
	initial *protocol.Snapshot
	closed  chan struct{}
	once    sync.Once
	updates <-chan protocol.Update
}

func (source *pluginViewTestNode) Open(context.Context, protocol.NodeID, protocol.StreamID) (link.Stream, error) {
	return nil, errors.New("fixture streams are unavailable")
}

func (source *pluginViewTestNode) Dispatch(_ context.Context, _ protocol.NodeID, request protocol.Request) (link.Admission, error) {
	switch request.Command.Kind {
	case "read_plugin_view", "read_plugin_settings", "read_plugin_value":
	default:
		return link.Admission{}, errors.New("unexpected fixture command")
	}
	if source.bundle == nil {
		return link.Admission{}, errors.New("unexpected fixture command")
	}
	if source.reads != nil {
		source.reads <- request
	}
	return link.Admission{Receipt: protocol.Receipt{ID: request.ID}, Completion: source.bundle}, nil
}

func (source *pluginViewTestNode) Subscribe(ctx context.Context, _ protocol.NodeID, topic protocol.Topic) (link.Subscription, error) {
	if topic.Kind == "files" && source.files != nil {
		stream := &pluginViewTestSubscription{closed: make(chan struct{})}
		select {
		case source.files <- stream:
			return stream, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if topic.Kind != "node" {
		return nil, errors.New("fixture supports only Node observation")
	}
	initial := source.snapshot
	return &pluginViewTestSubscription{initial: &initial, closed: make(chan struct{}), updates: source.updates}, nil
}

func (subscription *pluginViewTestSubscription) Next(ctx context.Context) (protocol.Update, error) {
	if subscription.initial != nil {
		initial := *subscription.initial
		subscription.initial = nil
		return protocol.Update{Kind: "snapshot", Data: initial}, nil
	}
	select {
	case update := <-subscription.updates:
		return update, nil
	case <-ctx.Done():
		return protocol.Update{}, ctx.Err()
	case <-subscription.closed:
		return protocol.Update{}, context.Canceled
	}
}

func (subscription *pluginViewTestSubscription) Close() error {
	subscription.once.Do(func() { close(subscription.closed) })
	return nil
}

func pluginWindowFixture(t testing.TB, source *pluginViewTestNode, modules ...shell.Module) *Runtime {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	controller := client.New(link.NewLocal(source.snapshot.Node, source.snapshot.Node, source))
	if err := controller.Start(ctx); err != nil {
		cancel()
		t.Fatal(err)
	}
	data := &viewmodel.Data{Workspace: &viewmodel.Workspace{}}
	for _, id := range []string{"draft/first", "draft/second"} {
		data.Unassigned = append(data.Unassigned, &viewmodel.Conversation{ID: id, Node: controller.Target().String()})
	}
	assembly := shell.Assembly{EnableProjects: true}
	if len(modules) > 0 {
		assembly = shell.Assemble(modules...)
	}
	app := shell.NewLiveWithAssembly(data, assembly)
	root := &Runtime{
		ctx: ctx, cancel: cancel, controller: controller, packages: newPackageState(),
		busy: map[string]bool{}, uncertain: map[string]protocol.Request{},
		App: app, Preferences: preferences.Open(filepath.Join(t.TempDir(), "preferences.json")),
	}
	for _, draft := range data.Unassigned {
		root.App.Composer(draft.ID).Host = controller.Target().String()
	}
	root.App.Hooks.MountWindow = root.mountWindow
	root.initPluginViews()
	t.Cleanup(func() {
		root.closePluginViews()
		cancel()
		root.workers.Wait()
		root.observers.Wait()
		_ = controller.Close()
	})
	return root
}

func pluginViewRunQueue(root *Runtime) {
	root.mu.Lock()
	queued := root.queue
	root.queue = nil
	root.mu.Unlock()
	for _, apply := range queued {
		apply(nil)
	}
}

func bindPluginWindow(root *Runtime, before func()) {
	root.App.Hooks.MountWindow = root.mountWindow
	root.App.Hooks.BeforeFrame = func(c *ui.Context) {
		root.mu.Lock()
		queued := root.queue
		root.queue = nil
		root.mu.Unlock()
		for _, apply := range queued {
			apply(c)
		}
		if before != nil {
			before()
		}
		root.pluginViewsFrame(c)
	}
	root.App.Hooks.AfterFrame = root.pluginViewsAfterFrame
}
