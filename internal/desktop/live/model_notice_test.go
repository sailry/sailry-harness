package live

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
	providersdesktop "github.com/sailry/sailry-harness/modules/providers/desktop"
)

func TestMountedModelControlKeepsSpecificModelAction(t *testing.T) {
	var got *view.ComposerNotice
	var spec view.ConversationSpec
	spec.SetModelControl(func(_ *ui.Context, _, _ string, _ bool, _ *bool, _ float32, hint *view.ComposerNotice, _ func(*ui.Context)) {
		got = hint
	})
	notice := &view.ComposerNotice{Text: "Select a Bot model", ModelHint: true, OnAction: func() {}}
	ctx := &composer.Context{HideModelPicker: true, Notice: notice, SelectModel: func() {}}
	bindMountedModelControl(nil, ctx, &spec, true)
	ctx.ModelControl(nil, "", "", false, nil, 0, ctx.ModelControlHint, nil)
	if got != notice || ctx.Notice != nil {
		t.Fatal("the custom model control must own the Bot action even with an empty catalog")
	}
	notice.ModelHint = false
	ctx.Notice = notice
	bindMountedModelControl(nil, ctx, &spec, true)
	ctx.ModelControl(nil, "", "", false, nil, 0, ctx.ModelControlHint, nil)
	if got != nil || ctx.Notice != notice {
		t.Fatal("unrelated guidance must remain in the tray")
	}
}

func TestExistingSessionAutoSelectsDefaultModelAndHidesTopBanner(t *testing.T) {
	// Case 1: existing session with no bound model + available provider model
	// auto-selects default model and shows no top warning banner.
	snap := conversationDefaultsSnapshot()
	sid := protocol.NewSessionID()
	snap.Sessions = []protocol.Session{{ID: sid}}
	source := &conversationTestTransport{snapshot: snap}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	assembly := shell.Assemble(providersdesktop.Register)
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs1.json")), assembly)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })

	mounted := &windowDockedConversation{
		runtime: r,
		spec: view.ConversationSpec{
			Session:          sid,
			HideModeControls: true,
		},
	}
	defer mounted.close()

	w := uitest.New(func(c *ui.Context) {
		r.drain(c)
		mountDockedTest(c, mounted, func() {
			ui.Column().Style(style.Size(style.Fill)).Children(func() { mounted.render(c) })
		})
	}, 720, 480, 1, "zh-CN", ui.TesterOptions{})
	defer w.Close()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		r.workers.Wait()
		w.Frame()
		if r.App.Composer(sid.String()).Model != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := r.App.Composer(sid.String()).Model; got == "" {
		t.Fatal("expected existing session to auto-select default configured model")
	}
	if w.HasText(i18n.In("zh-CN", "composer_notice_select_model")) {
		t.Fatalf("unexpected top select-model warning banner: %v", w.Texts())
	}

	// Case 2: zero configured models with visible inline model picker shows
	// inline "Select model" control instead of top yellow warning banner.
	emptySnap := protocol.Snapshot{}
	sid2 := protocol.NewSessionID()
	emptySnap.Sessions = []protocol.Session{{ID: sid2}}
	source2 := &conversationTestTransport{snapshot: emptySnap}
	controller2 := client.New(source2)
	if err := controller2.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller2.Close() })
	r2, err := NewWithAssembly(t.Context(), controller2, preferences.Open(filepath.Join(t.TempDir(), "prefs2.json")), assembly)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r2.workers.Wait(); _ = r2.Close() })

	mounted2 := &windowDockedConversation{
		runtime: r2,
		spec: view.ConversationSpec{
			Session:          sid2,
			HideModeControls: true,
		},
	}
	defer mounted2.close()

	w2 := uitest.New(func(c *ui.Context) {
		r2.drain(c)
		mountDockedTest(c, mounted2, func() {
			ui.Column().Style(style.Size(style.Fill)).Children(func() { mounted2.render(c) })
		})
	}, 720, 480, 1, "zh-CN", ui.TesterOptions{})
	defer w2.Close()
	for range 5 {
		r2.workers.Wait()
		w2.Frame()
		time.Sleep(10 * time.Millisecond)
	}
	if w2.HasText(i18n.In("zh-CN", "composer_notice_no_model")) {
		t.Fatalf("expected no top no-model warning banner when inline picker is visible: %v", w2.Texts())
	}
	if !w2.HasText(i18n.In("zh-CN", "composer_select_model")) {
		t.Fatalf("expected inline model button in bottom-right corner: %v", w2.Texts())
	}
}
