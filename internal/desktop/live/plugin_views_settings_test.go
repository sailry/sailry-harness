package live

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPluginSettingsViewRecovery(t *testing.T) {
	const entryPath = "dev.sailry.platform/desktop/settings.js"
	const viewText = "Recovered custom settings"
	for _, tc := range []struct {
		name  string
		leave func(*shell.App)
	}{
		{"re-enter section", func(app *shell.App) { app.Settings.Open(settings.General) }},
		{"reopen Settings", func(app *shell.App) { app.Navigate(shell.ConversationPage) }},
		{"refresh from another Node", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := protocol.DefaultPluginInfo()
			info.Summary.Name, info.Summary.Digest = "settings-fixture", strings.Repeat("f", 64)
			info.Summary.Compatibility.Kind = "compatible"
			info.Extension = new(protocol.DefaultPluginExtension())
			info.Extension.Scope = protocol.PluginScopeHost
			info.Extension.SettingsPage = new(protocol.DefaultPluginDesktopSettings())
			info.Extension.SettingsPage.Navigation.Label = "Fixture settings"
			info.Extension.SettingsPage.Entry = new(entryPath)
			snapshot := protocol.DefaultSnapshot()
			snapshot.Node, snapshot.Plugins = protocol.NodeID{1}, []protocol.PluginSummary{info.Summary}
			source := &pluginViewTestNode{snapshot: snapshot, bundle: make(chan link.Response, 1), reads: make(chan protocol.Request, 4)}
			root := pluginWindowFixture(t, source)
			root.packages.infos[info.Summary.Name] = info

			otherSnapshot := protocol.DefaultSnapshot()
			otherSnapshot.Node = protocol.NodeID{2}
			other := pluginWindowFixture(t, &pluginViewTestNode{snapshot: otherSnapshot})
			other.parent, other.App, other.busy = root, root.App, map[string]bool{}
			root.bindings = map[string]*Runtime{otherSnapshot.Node.String(): other}
			root.App.Sidebar.Selected = "draft/first"
			root.App.Composer("draft/first").Host = otherSnapshot.Node.String()
			if root.selectedRuntime() != other {
				t.Fatal("Refresh must route to a different Node from the settings view")
			}

			section := pluginSettingsSection(root, info)
			root.App.Navigate(shell.SettingsPage)
			reference := packageReference(info.Summary)
			key := pluginMountKey{scope: pluginScopeKey{node: snapshot.Node, surface: "settings"}, role: "settings", name: reference.Name}
			bindPluginWindow(root, func() { root.resumeReadsOnReconnect(); other.resumeReadsOnReconnect() })
			tester := ui.NewTesterWith(func() { root.App.View(ui.Current()) }, 960, 600, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
			defer tester.Close()
			tester.SetLocale("en")
			refresh := func() {
				root.Refresh()
				other.workers.Wait()
				root.App.Notify()
				tester.Frame()
			}
			completeRead := func(response link.Response) {
				t.Helper()
				source.bundle <- response
				root.workers.Wait()
				select {
				case request := <-source.reads:
					payload, ok := detail[protocol.CommandReadPluginViewPayload](request.Command.Data)
					if request.Target != snapshot.Node || request.Command.Kind != "read_plugin_view" || !ok ||
						payload.Package != reference || payload.Surface.Kind != "settings" {
						t.Fatalf("view read changed scope: %+v", request)
					}
				default:
					t.Fatalf("expected one immutable settings view read: page=%s section=%s failed=%v mounts=%d texts=%v", root.App.Page, root.App.Settings.Section, root.activeFailedPluginSettingsView() != nil, len(root.pluginViews.mounts), tester.Texts())
				}
				root.App.Notify()
				tester.Frame()
			}
			framesWithoutRead := func() {
				t.Helper()
				generation := root.pluginViews.generation
				for range 3 {
					root.App.Notify()
					tester.Frame()
				}
				if root.pluginViews.generation != generation || len(source.reads) != 0 {
					t.Fatal("ordinary frames started another view read")
				}
			}

			root.App.Notify()
			tester.Frame()
			root.App.Settings.Open(section)
			root.App.Notify()
			tester.Frame()
			completeRead(link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "fixture view temporarily unavailable"}})
			failed := root.pluginViews.mounts[key]
			if failed == nil || faultCode(failed.failure) != protocol.ErrorCodeUnavailable || failed.ctx.Err() == nil ||
				!tester.HasText(i18n.In("en", "plugins_view_load_failed")) || tester.HasText(i18n.In("en", "chat_retry")) {
				t.Fatalf("expected a failed view without retry controls: %v", tester.Texts())
			}
			other.readsConnected = false
			framesWithoutRead()
			if root.pluginViews.mounts[key] != failed {
				t.Fatal("an unrelated reconnect or ordinary frame changed the failed view")
			}

			if tc.leave != nil {
				tc.leave(root.App)
				framesWithoutRead()
				root.App.Settings.Open(section)
				root.App.Navigate(shell.SettingsPage)
				root.App.Notify()
				tester.Frame()
			} else {
				refresh()
			}
			completeRead(link.Response{Output: protocol.Output{Kind: "plugin_view", Data: protocol.PluginDesktopBundle{
				Package: reference, Entry: entryPath,
				Files: map[string]string{entryPath: `import {View,div} from "gpui-kit";export default class extends View{render(){return div().child("` + viewText + `");}}`},
			}}})
			recovered := root.pluginViews.mounts[key]
			if recovered == nil || recovered == failed || recovered.locale != failed.locale || recovered.mounted == nil || !tester.HasText(viewText) {
				t.Fatalf("settings view did not recover in the same scope: %v", tester.Texts())
			}

			refresh()
			framesWithoutRead()
			root.App.Navigate(shell.ConversationPage)
			framesWithoutRead()
			root.App.Navigate(shell.SettingsPage)
			framesWithoutRead()
			if root.pluginViews.mounts[key] != recovered || !tester.HasText(viewText) {
				t.Fatal("refresh or re-entry changed the healthy settings mount")
			}
			if tc.leave == nil {
				// Render has marked the instance failed, but its Post has not run yet.
				if recovered.runtime == nil || recovered.host == nil || recovered.ctx.Err() != nil {
					t.Fatal("expected a live settings instance before render failure")
				}
				recovered.failure = failed.failure
				other.retryFailedReads()
				if root.pluginViews.mounts[key] != nil || recovered.ctx.Err() == nil || recovered.runtime != nil || recovered.host != nil || recovered.mounted != nil {
					t.Fatal("refresh orphaned a failed settings instance before deferred teardown")
				}
			}
		})
	}
}

func TestPluginSecretBindings(t *testing.T) {
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	root := pluginWindowFixture(t, &pluginViewTestNode{snapshot: snapshot})
	schema := &pluginSchemaSettings{fields: []viewmodel.Setting{{Name: "token", Title: "Token", Kind: "secret", Set: true}}, secrets: map[string]int{}}
	cat := i18n.New()
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, cat)
		ui.Column().Children(func() { root.bindPluginSchema(c, pluginSettingsEntry{owner: root}, schema) })
	}, 720, 400, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	before := len(tt.Remakes())
	for range 4 {
		root.App.Notify()
		tt.Frame()
	}
	tt.SetDark(true)
	tt.Frame()
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && strings.Contains(r.At, "plugin_views_settings.go:") {
			t.Fatalf("replaced secret form: %+v", r)
		}
	}
	tt.SetLocale("zh-CN")
	tt.Frame()
	for _, key := range []string{"plugins_settings_configured", "settings_save"} {
		if !tt.HasText(cat.In("zh-CN", key)) {
			t.Fatalf("missing %s: %q", key, tt.Texts())
		}
	}
}
