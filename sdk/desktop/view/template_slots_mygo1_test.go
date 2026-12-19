//go:build mygo1

package view

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestRetainedTemplateSlots(t *testing.T) {
	const source = `
import { View, div } from "gpui-kit";
import { Button } from "gpui-component";
import { Header, Fixture } from "sailry";
import { Workspace } from "sailry/ui";
export default class extends View {
  init() { this.n = 0; }
  render() {
    const n = this.n;
    const content = n === 0 ? { title: "First title", actions: [{id:"run", icon:"phosphor:play", label:"Execute", disabled:true}] }
      : n === 1 ? {tabs:{id:"bar", items:[{id:"tab",label:"Next tab"}], selected:"tab"}} : {title:"Last title"};
    return Workspace.new("test", {navigation:n < 2 ? "resource" : "none", has_details:n < 2})
      .child(div().v_flex().child(Header.new("header", {content:JSON.stringify(content)}))
        .child(new Button("change").label("Change "+n).on_click((event,cx)=>{this.n++;cx.notify();})))
      .child(Fixture.new("details", {value:"Details "+n}))
      .child(div().child("Navigation "+n));
  }
}`
	var m *Mount
	var mounts, releases int
	var post func(*ui.Context)
	opts := Options{
		Template:    Template{Entry: "main.js", Files: map[string]string{"main.js": source}},
		Preferences: "test",
		Services:    Services{Wake: func() {}, Post: func(fn func(*ui.Context)) bool { post = fn; return true }},
		Register: func(Resources) Registration {
			return Registration{Release: func() { releases++ }, Components: []Component{{
				Module: "sailry", Name: "Fixture",
				Render: func(c *ui.Context, props map[string]json.RawMessage, details bool) (ui.Element, func(*ui.Context), error) {
					var value string
					if err := json.Unmarshal(props["value"], &value); err != nil {
						return ui.Element{}, nil, err
					}
					if !details {
						return ui.Box(), nil, nil
					}
					return ui.Text(value), func(*ui.Context) { ui.Text("Heading " + value) }, nil
				},
			}}}
		},
	}
	var window *ui.Context
	tt := ui.NewTester(func() {
		mounts++
		window = ui.Current()
		theme.Apply(window, "", theme.Light)
		var err error
		m, err = Open(t.Context(), window, opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			slots := m.Slots()
			slots.Title(window)
			slots.Header(window)
			ui.Column().Style(style.Height(240)).Children(func() { m.Render(window) })
			slots = m.Slots()
			if slots.Navigation == nil || slots.Details == nil || slots.PreferenceKey != "test" {
				t.Fatalf("missing workspace slots: %v", m.err)
			}
			slots.Navigation(window)
			slots.Details(window)
			heading := m.Slots().DetailsHeader
			if heading == nil {
				t.Fatalf("missing details heading: %v", m.err)
			}
			heading(window)
		})
	}, 680, 560)
	t.Cleanup(tt.Close)
	tt.Frame()
	check := func(texts ...string) {
		t.Helper()
		for _, text := range texts {
			if !tt.HasText(text) || mounts != 1 || m.Failed() {
				t.Fatalf("missing %q in %q, mounts=%d, failure=%v", text, tt.Texts(), mounts, m.err)
			}
		}
	}
	check("First title", "Navigation 0", "Details 0", "Heading Details 0", "Change 0")
	if button, found := tt.AccessByRole(ui.RoleButton, "Execute"); !found || !button.Disabled {
		t.Fatalf("missing disabled action: %+v", button)
	}
	if err := tt.Click("Change 0"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	check("Next tab", "Navigation 1", "Details 1", "Heading Details 1", "Change 1")
	if _, found := tt.AccessByRole(ui.RoleButton, "Execute"); found || tt.HasText("First title") || tt.HasText("Heading Details 0") {
		t.Fatal("stale title, action or details heading")
	}
	if err := tt.Click("Change 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	check("Last title", "Change 2")
	if slots := m.Slots(); slots.Navigation != nil || slots.Details != nil || slots.DetailsHeader != nil || tt.HasText("Heading Details 1") || tt.HasText("Navigation 1") {
		t.Fatal("hidden slots remained mounted")
	}
	if _, err := m.toast(context.Background(), []json.RawMessage{json.RawMessage(`{"id":"late","kind":"info","message":"Late"}`)}); err != nil || post == nil {
		t.Fatalf("posting template toast: %v", err)
	}
	m.Close()
	m.Close()
	post(window)
	tt.Frame()
	if releases != 1 || m.ctx.Err() == nil || m.Slots().Title != nil || tt.HasText("Last title") || tt.HasText("Late") {
		t.Fatal("closed template retained resources or processed a late post")
	}
}

func TestTemplateAsyncAndRenderFailure(t *testing.T) {
	const source = `
import { View, div } from "gpui-kit";
import { Button } from "gpui-component";
import { Header, load, theme } from "sailry";
export default class extends View {
  init(props,cx) {
    this.value = "Pending";
    cx.spawn(async cx => { this.value = await load(); cx.notify(); });
  }
  render() {
    if (this.failed) throw new Error("fixture render failure");
    const title = theme() ? this.value : "Missing theme";
    const actions = [{id:"open", label:title, icon:"phosphor:play"}];
    return div().child(Header.new("header", {content:JSON.stringify({title, actions})}))
      .child(new Button("fail").label("Fail").on_click((event,cx)=>{this.failed=true;cx.notify();}));
  }
}`
	ready := make(chan struct{})
	posted := make(chan func(*ui.Context), 4)
	load := func(ctx context.Context, _ []json.RawMessage) (json.RawMessage, error) {
		select {
		case <-ready:
			return json.RawMessage(`"Ready"`), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	opts := Options{
		Template: Template{Entry: "main.js", Files: map[string]string{"main.js": source}},
		Builtins: map[string][]string{"sailry": {"theme"}},
		Services: Services{Wake: func() {}, Post: func(apply func(*ui.Context)) bool { posted <- apply; return true }},
		Register: func(Resources) Registration {
			module := Module{Name: "sailry", Exports: []Export{{Name: "load", Async: load}}}
			return Registration{Exports: []Module{module}}
		},
	}
	var m *Mount
	var c *ui.Context
	tt := ui.NewTester(func() {
		c = ui.Current()
		theme.Apply(c, "", theme.Light)
		var err error
		m, err = Open(t.Context(), c, opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		ui.Column().Style(style.Size(style.Fill)).Children(func() {
			slots := m.Slots()
			slots.Title(c)
			slots.Header(c)
			m.Render(c)
		})
	}, 480, 320)
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText("Pending") {
		t.Fatalf("missing pending state: %q, %v", tt.Texts(), m.err)
	}
	close(ready)
	deadline := time.After(3 * time.Second)
	for !tt.HasText("Ready") {
		select {
		case apply := <-posted:
			apply(c)
			tt.Frame()
		case <-deadline:
			t.Fatalf("script did not resume: %q, %v", tt.Texts(), m.err)
		}
	}
	if _, found := tt.AccessByRole(ui.RoleButton, "Ready"); !found {
		t.Fatal("the async update did not refresh header actions")
	}
	if err := tt.Click("Fail"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !m.Failed() || m.Slots().Title != nil {
		t.Fatal("a later render failure did not retire the workspace")
	}
}
