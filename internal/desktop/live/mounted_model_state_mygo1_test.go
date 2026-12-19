//go:build mygo1

package live

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	providers "github.com/sailry/sailry-harness/modules/providers/desktop"
)

type mountedModelStateTransport struct {
	conversationTestTransport
	nodeErr error
}

func (s *mountedModelStateTransport) Subscribe(ctx context.Context, topic protocol.Topic) (link.Subscription, error) {
	if topic.Kind == "node" && s.nodeErr != nil {
		return nil, s.nodeErr
	}
	return s.conversationTestTransport.Subscribe(ctx, topic)
}

func testMountedModelComposer(t *testing.T, nodeErr error, pending bool) (*Runtime, *ui.Tester) {
	t.Helper()
	snapshot := selectionSnapshot()
	source := &mountedModelStateTransport{conversationTestTransport: conversationTestTransport{snapshot: snapshot}, nodeErr: nodeErr}
	controller := client.New(source)
	if err := controller.Start(t.Context()); !errors.Is(err, nodeErr) {
		t.Fatalf("start: %v, want %v", err, nodeErr)
	}
	t.Cleanup(func() { _ = controller.Close() })
	assembly := shell.Assembly{}
	providers.Register(&assembly)
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), assembly)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	host := &windowViewHost{runtime: r}
	mount := host.mountConversation(view.ConversationSpec{
		Association: &view.ConversationAssociation{Namespace: "studio", Kind: "document", ID: "model-state"},
		Profile:     &view.ComposerProfile{RequireTools: true, HideDevelopment: true},
		ComposerToolbarCompact: func(c *ui.Context) {
			ui.ButtonBase().Label("Studio options").Style(style.Size(80, 32))
		},
	})
	t.Cleanup(mount.Close)
	if !mount.FillPrompt("preserve this draft") {
		t.Fatal("failed to fill the mounted composer")
	}
	window := uitest.New(func(c *ui.Context) {
		if pending {
			// Bind the dock to the shell's ordinary change signal. Keep the
			// projection under test control: drain would project any queued
			// snapshot before the dock could observe the revision mismatch.
			r.App.Hooks.BeforeFrame = nil
			r.App.Hooks.AfterFrame = nil
			mountRuntimeOwner(c, r)
		}
		mount.RenderComposer(c)
	}, 380, 360, 1, "zh-CN", ui.TesterOptions{})
	t.Cleanup(window.Close)
	return r, window
}

func TestMountedComposerEmptyModelOpensRegisteredModelsPage(t *testing.T) {
	r, window := testMountedModelComposer(t, nil, false)
	window.Frame()
	window.Frame()
	const label, tip = "暂无模型", "打开模型管理"
	button, ok := window.AccessByRole(ui.RoleButton, label)
	if !ok || button.Disabled || !window.HasText(label) || button.Description != tip {
		t.Fatalf("missing actionable no-model button: %+v; texts: %q", button, window.Texts())
	}
	old := i18n.In("zh-CN", "chat_config_unavailable")
	window.MoveTo(ui.Point{X: button.Bounds.X + button.Bounds.W/2, Y: button.Bounds.Y + button.Bounds.H/2})
	window.Frame()
	window.Advance(time.Second)
	window.Frame()
	if !window.HasText(tip) || window.HasText(old) {
		t.Fatalf("expected only the model-management hint: %q", window.Texts())
	}
	send, ok := window.AccessByRole(ui.RoleButton, "发送")
	if !ok || !send.Disabled {
		t.Fatalf("send is not disabled in a filled draft without models: %+v", send)
	}
	click(t, window, ui.RoleButton, label)
	if r.App.Page != shell.SettingsPage || r.App.Settings.Section != settings.Providers || r.App.Settings.ManagedNode != "" {
		t.Fatalf("wrong destination: %q/%q (node %q)", r.App.Page, r.App.Settings.Section, r.App.Settings.ManagedNode)
	}
}

func TestMountedComposerModelPendingAndErrorAreNotEmpty(t *testing.T) {
	for _, tc := range []struct {
		name, label string
		err         error
	}{
		{"projection pending", "正在加载模型", nil},
		{"reconnecting", "正在连接", &protocol.Fault{Code: protocol.ErrorCodeBusy, Message: "retry"}},
		{"node fault", "不可用", &protocol.Fault{Code: protocol.ErrorCodeInternal, Message: "cannot read snapshot"}},
		{"transport error", "不可用", errors.New("cannot read snapshot")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, window := testMountedModelComposer(t, tc.err, tc.err == nil)
			if tc.err == nil {
				// Simulate a provider change between projection and this mount's draw.
				r.modelProjection.source.providers++
				r.App.Notify()
			}
			window.Frame()
			window.Frame()
			if !window.HasText(tc.label) || window.HasText("暂无模型") {
				t.Fatalf("want %q and no empty offer: %q", tc.label, window.Texts())
			}
			if tc.err == nil {
				r.projectModels()
				r.App.Notify()
				window.Frame()
				if _, ok := window.AccessByRole(ui.RoleButton, "暂无模型"); !ok {
					t.Fatalf("completed projection should show the empty offer: %q", window.Texts())
				}
			}
		})
	}
}
