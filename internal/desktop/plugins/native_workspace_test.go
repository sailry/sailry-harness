package plugins

import (
	"encoding/json"
	"errors"
	"testing"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestCollapsedActivityCard(t *testing.T) {
	native := NewNativeBinding(t.Context())
	defer native.close()
	components, err := NativeComponents(native)
	if err != nil {
		t.Fatal(err)
	}
	_, mounted := runtimeFixture(t, `
import {View,div} from 'gpui-kit';
import {Collapse,CollapseSlot,CardButton} from 'sailry/ui';
export default class Example extends View {
  render(){
    return Collapse.new('group',{label:'Project',default_open:true,variant:'plain'})
      .child(CollapseSlot.new('heading',{variant:'header'}).child(div().child('Project')))
      .child(CollapseSlot.new('body',{variant:'content'}).child(CardButton.new('card',{label:'Activity'}).child(div().child('Task'))));
  }
}`, RuntimeBindings{Components: components})
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.System)
		if _, err := mounted.Render(c); err != nil {
			t.Fatal(err)
		}
	}, 480, 320)
	defer tester.Close()
	tester.Frame()
	for _, dark := range []bool{true, false} {
		tester.SetDark(dark)
		for _, visible := range []bool{false, true} {
			if err := tester.Click("Project"); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			if tester.HasText("Task") != visible {
				t.Fatalf("card visibility: want %t, got %q", visible, tester.Texts())
			}
		}
	}
	if reads := tester.Untracked(); len(reads) != 0 {
		t.Fatalf("untracked activity card reads: %v", reads)
	}
}

func TestActivityCardHoverSwap(t *testing.T) {
	native := NewNativeBinding(t.Context())
	defer native.close()
	components, err := NativeComponents(native)
	if err != nil {
		t.Fatal(err)
	}
	_, mounted := runtimeFixture(t, `
import {View} from 'gpui-kit';
import {CardButton,HoverSwap,ClampedText} from 'sailry/ui';
export default class Example extends View {
  render(){
    return CardButton.new('card',{label:'Activity'})
      .child(HoverSwap.new('swap',{group:'card'})
        .child(ClampedText.new('normal',{text:'Normal'}))
        .child(ClampedText.new('hovered',{text:'Hovered'})));
  }
}`, RuntimeBindings{Components: components})
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.System)
		if _, err := mounted.Render(c); err != nil {
			t.Fatal(err)
		}
	}, 480, 320)
	defer tester.Close()
	tester.Frame()
	for _, dark := range []bool{true, false} {
		tester.SetDark(dark)
		check := func(hovered bool) {
			t.Helper()
			if tester.HasExactText("Normal") != !hovered || tester.HasExactText("Hovered") != hovered {
				t.Fatalf("activity card dark=%t hovered=%t: got %q", dark, hovered, tester.Texts())
			}
		}
		check(false)
		if err := tester.Hover("Activity"); err != nil {
			t.Fatal(err)
		}
		check(true)
		tester.MoveTo(ui.Point{X: -1, Y: -1})
		check(false)
	}
	if reads := tester.Untracked(); len(reads) != 0 {
		t.Fatalf("untracked hover swap reads: %v", reads)
	}
}

func TestWorkspaceDeferredScrollMeasurement(t *testing.T) {
	native := NewNativeBinding(t.Context())
	defer native.close()
	var details func(*ui.Context) error
	var snapshots int
	native.Details = func(render func(*ui.Context) error) { details = render; snapshots++ }
	components, err := NativeComponents(native)
	if err != nil {
		t.Fatal(err)
	}
	_, mounted := runtimeFixture(t, `
import {View, div} from 'gpui-kit';
import {Button} from 'gpui-component';
import {Workspace} from 'sailry/ui';
export default class Example extends View {
  render(){
    if(this.plain) return div().child('Plain');
    const toggle=new Button('toggle').label('Toggle').on_click((_,cx)=>{this.plain=true;cx.notify();});
    return Workspace.new('project',{has_details:true}).child(div().child(toggle))
      .child(div().size_full().overflow_y_scroll().child(div().min_h('100%').child('Details')));
  }
}`, RuntimeBindings{Components: components})
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(sty.Size(sty.Fill)).Children(func() {
			ui.Column().Style(sty.Width(300), sty.Height(sty.Fill)).Children(func() {
				if _, err := mounted.Render(c); err != nil {
					t.Fatal(err)
				}
			})
			ui.Column().Style(sty.Width(300), sty.Height(sty.Fill)).Children(func() {
				ui.Dynamic(func() {
					mounted.revision.Get()
					if details != nil {
						if err := details(c); err != nil {
							t.Fatal(err)
						}
					}
				})
			})
		})
	}, 600, 420)
	defer tt.Close()
	for range 6 {
		tt.Frame()
	}
	settled := snapshots
	for range 6 {
		tt.Frame()
	}
	if !tt.HasText("Details") || len(mounted.scrollBoxes) == 0 || snapshots != settled {
		t.Fatalf("unstable deferred scroll: snapshots=%d -> %d boxes=%v text=%v", settled, snapshots, mounted.scrollBoxes, tt.Texts())
	}
	if err := tt.Click("Toggle"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if details != nil || len(mounted.scrollBoxes) != 0 || !tt.HasText("Plain") {
		t.Fatal("removed workspace retained its deferred slot")
	}
}

func TestWorkspaceRemovedFromSnapshot(t *testing.T) {
	native := NewNativeBinding(t.Context())
	defer native.close()
	var navigation, details func(*ui.Context) error
	invalidations := 0
	native.Invalidate = func() { invalidations++ }
	native.Navigation = func(render func(*ui.Context) error) { navigation = render }
	native.Details = func(render func(*ui.Context) error) { details = render }
	components, err := NativeComponents(native)
	if err != nil {
		t.Fatal(err)
	}
	_, mounted := runtimeFixture(t, `
import {View,div} from "gpui-kit";
import {Button} from "gpui-component";
import {Workspace} from "sailry/ui";
export default class Example extends View {
  render(){
    const toggle=new Button("toggle").label("Toggle").on_click((_,cx)=>{this.plain=!this.plain;cx.notify();});
    if(this.plain) return div().v_flex().child("Plain").child(toggle);
    return Workspace.new("project",{navigation:"resource",has_details:true})
      .child(div().child(toggle)).child(div().child("Details")).child(div().child("Navigation"));
  }
}`, RuntimeBindings{Components: components})
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		if _, err := mounted.Render(c); err != nil {
			t.Fatal(err)
		}
	}, 600, 420)
	defer tester.Close()
	tester.Frame()
	for pass := range 2 {
		if navigation == nil || details == nil || native.WorkspaceLayout().ID != "project" {
			t.Fatalf("workspace did not publish both sidebars on pass %d: %+v", pass, native.WorkspaceLayout())
		}
		native.SetDetailsHeading(func(*ui.Context) error { return nil })
		before := invalidations
		if err := tester.Click("Toggle"); err != nil {
			t.Fatal(err)
		}
		for range 3 {
			tester.Frame()
		}
		if native.state.detailsHeading != nil || native.state.navigationID != 0 || invalidations != before+1 {
			t.Fatalf("workspace cleanup: heading %t, navigation %d, invalidations %d", native.state.detailsHeading != nil, native.state.navigationID, invalidations-before)
		}
		if !tester.HasText("Plain") || navigation != nil || details != nil || native.WorkspaceLayout() != (WorkspaceLayout{}) {
			t.Fatalf("plain page retained workspace: navigation %v, details %v, layout %+v, texts %q", navigation != nil, details != nil, native.WorkspaceLayout(), tester.Texts())
		}
		if err := tester.Click("Toggle"); err != nil {
			t.Fatal(err)
		}
		tester.Frame()
	}
}

// TestWorkspaceLayout asserts that resource navigation and details are
// supplied to the Shell and never drawn twice inside the page.
func TestWorkspaceLayout(t *testing.T) {
	label := func(id uint64, text string) *NativeElement {
		props, _ := json.Marshal([]any{map[string]any{"text": text}})
		return &NativeElement{ID: id, Module: "test", Export: "Label", Props: props}
	}
	draw := func(t *testing.T, native *NativeBinding, props string, sidebar, navigation *func(*ui.Context) error) *ui.Tester {
		calls := map[uint64]int{}
		workspace := &NativeElement{ID: 1, Module: "sailry/ui", Export: "Workspace", Props: json.RawMessage(props),
			Children: []*NativeElement{label(2, "Content"), label(3, "Details"), label(4, "Navigation")}}
		workspace.RenderChild = func(view *ui.Context, element *NativeElement) (ui.Element, error) {
			calls[element.ID]++
			if calls[element.ID] != 1 {
				t.Fatalf("element %d rendered twice in one frame", element.ID)
			}
			var text []map[string]string
			if err := json.Unmarshal(element.Props, &text); err != nil {
				return ui.Element{}, err
			}
			return ui.Text(text[0]["text"]).Key(element.ID), nil
		}
		tester := ui.NewTester(func() {
			view := ui.Current()
			clear(calls)
			theme.Apply(view, "", theme.Light)
			ui.Row().Style(sty.Size(sty.Fill)).Children(func() {
				var nav ui.Element
				if navigation != nil {
					nav = ui.Column().Key("navigation").Style(sty.Width(240))
				}
				ui.Column().Key("page").Style(sty.Grow(1), sty.Basis(0)).Children(func() {
					ui.Dynamic(func() {
						if _, err := native.renderLayout(view, *workspace, func() {
							for _, child := range workspace.Children {
								_, _ = workspace.RenderChild(view, child)
							}
						}, nil); err != nil {
							t.Fatal(err)
						}
					})
				})
				if navigation != nil && *navigation != nil {
					nav.Children(func() {
						if err := (*navigation)(view); err != nil {
							t.Fatal(err)
						}
					})
				}
				if sidebar != nil && *sidebar != nil {
					ui.Column().Key("sidebar").Style(sty.Width(320)).Children(func() {
						if err := (*sidebar)(view); err != nil {
							t.Fatal(err)
						}
					})
				}
			})
		}, 1000, 600)
		tester.Frame()
		tester.Frame()
		return tester
	}
	find := func(t *testing.T, tester *ui.Tester, text string) ui.Rect {
		t.Helper()
		bounds, ok := tester.Find(text)
		if !ok {
			t.Fatalf("missing %q", text)
		}
		return bounds
	}
	const resource = `["workspace",{"has_details":true,"navigation":"resource","min_navigation_width":200}]`
	t.Run("navigation and details leave the page", func(t *testing.T) {
		native := NewNativeBinding(t.Context())
		var sidebar, navigation func(*ui.Context) error
		native.Details = func(render func(*ui.Context) error) { sidebar = render }
		native.Navigation = func(render func(*ui.Context) error) { navigation = render }
		tester := draw(t, &native, resource, &sidebar, &navigation)
		navigationBounds, content, details := find(t, tester, "Navigation"), find(t, tester, "Content"), find(t, tester, "Details")
		if navigationBounds.X != 0 || content.X != 240 || content.Y != navigationBounds.Y {
			t.Fatalf("navigation=%+v content=%+v, want navigation only in the Shell slot", navigationBounds, content)
		}
		if details.X < 680 || details.Y != content.Y {
			t.Fatalf("details=%+v, want them in the sidebar", details)
		}
	})
	t.Run("details stay in the page without a sidebar", func(t *testing.T) {
		native := NewNativeBinding(t.Context())
		tester := draw(t, &native, resource, nil, nil)
		content, details := find(t, tester, "Content"), find(t, tester, "Details")
		if details.X != content.X || details.Y <= content.Y {
			t.Fatalf("content=%+v details=%+v, want the details under the content", content, details)
		}
		if tester.HasText("Navigation") {
			t.Fatal("resource navigation was drawn inside the page without a Shell slot")
		}
	})
	t.Run("no details and no navigation", func(t *testing.T) {
		native := NewNativeBinding(t.Context())
		supplied := true
		native.Details = func(render func(*ui.Context) error) { supplied = render != nil }
		tester := draw(t, &native, `["workspace",{"has_details":false,"navigation":"none"}]`, nil, nil)
		content, details, navigation := find(t, tester, "Content"), find(t, tester, "Details"), find(t, tester, "Navigation")
		if supplied || details.Y <= content.Y || navigation.Y <= details.Y || navigation.X != content.X {
			t.Fatalf("supplied=%v content=%+v details=%+v navigation=%+v, want one column and no sidebar details", supplied, content, details, navigation)
		}
	})
	t.Run("changed navigation invalidates once", func(t *testing.T) {
		native := NewNativeBinding(t.Context())
		invalidated := 0
		native.Invalidate = func() { invalidated++ }
		draw(t, &native, resource, nil, nil)
		if invalidated != 1 {
			t.Fatalf("stable navigation requested %d frames, want one", invalidated)
		}
		layout := native.WorkspaceLayout()
		if layout.ID != "workspace" || layout.MinNavigationWidth != 200 || layout.MinDetailsWidth != 260 || layout.DefaultDetailsWidth != 400 {
			t.Fatalf("workspace constraints: %+v", layout)
		}
	})
}

func TestPanelHeader(t *testing.T) {
	for _, test := range []struct {
		name, size string
		height     float32
	}{{"default", "", 48}, {"table row", "row", 32}} {
		t.Run(test.name, func(t *testing.T) {
			native := NewNativeBinding(t.Context())
			tester := ui.NewTester(func() {
				view := ui.Current()
				theme.Apply(view, "", theme.Light)
				view.Root().Style(sty.Background(func() sty.Color { return theme.Of(view).Muted }))
				props, _ := json.Marshal([]any{"header", map[string]any{"size": test.size, "bordered": true, "surface": "content"}})
				ui.Dynamic(func() {
					ui.Column().Style(sty.Size(sty.Fill), sty.Padding(8)).Children(func() {
						header, err := native.renderLayout(view, NativeElement{Export: "PanelHeader", Props: props}, func() {
							ui.Row().Key("contents").Style(sty.Width(sty.Fill), sty.MinWidth(0)).Children(func() {
								ui.Text("Panel title").Style(sty.Grow(1), sty.SingleLine(true))
								kit.IconButton(view, icons.Close, "Close", 28, false).Key("close")
							})
						}, nil)
						if err != nil {
							t.Fatal(err)
						}
						header.Role(ui.RoleGroup).Label("Panel header")
					})
				})
			}, 420, 220)
			tester.Frame()
			tester.Frame()
			group, exists := tester.AccessByRole(ui.RoleGroup, "Panel header")
			if !exists {
				t.Fatal("PanelHeader is missing")
			}
			bounds := group.Bounds
			button, ok := tester.AccessByRole(ui.RoleButton, "Close")
			if bounds.H != test.height || !ok || button.Bounds.H != 28 || button.Bounds.Y < bounds.Y || button.Bounds.Y+button.Bounds.H > bounds.Y+bounds.H {
				t.Fatalf("header=%v button=%v, want fixed height %v with fitting controls", bounds, button.Bounds, test.height)
			}
			frame := tester.Image()
			content := frame.RGBAAt(int(bounds.X+2), int(bounds.Y+2))
			for _, point := range [][2]int{{int(bounds.X), int(bounds.Y + 2)}, {int(bounds.X + bounds.W - 1), int(bounds.Y + 2)}, {int(bounds.X + 2), int(bounds.Y)}} {
				if pixel := frame.RGBAAt(point[0], point[1]); pixel != content {
					t.Fatal("PanelHeader has a top or side border")
				}
			}
			if frame.RGBAAt(int(bounds.X+2), int(bounds.Y+bounds.H-1)) == content || frame.RGBAAt(1, 1) == content {
				t.Fatal("PanelHeader is missing its bottom border or content surface")
			}
		})
	}
}

func TestHeaderKeepsValidContent(t *testing.T) {
	native := NewNativeBinding(t.Context())
	accepted, invalidations := "", 0
	native.Header = func(content json.RawMessage) error {
		var header map[string]any
		_ = json.Unmarshal(content, &header)
		if header["title"] == nil {
			return errors.New("invalid header title")
		}
		accepted = string(content)
		return nil
	}
	native.Invalidate = func() { invalidations++ }
	content := ui.NewSignal(`{"title":"First"}`)
	tester := ui.NewTester(func() {
		view := ui.Current()
		ui.DynamicOn(content.Get, func(value string) {
			props, _ := json.Marshal([]any{"header", map[string]any{"content": value}})
			if _, err := native.renderHeader(view, NativeElement{Props: props}, nil, nil); err != nil {
				t.Fatal(err)
			}
		})
	}, 300, 200)
	tester.Frame()
	for _, value := range []string{`{`, `{"actions":[]}`} {
		content.Set(value)
		tester.Frame()
		if accepted != `{"title":"First"}` || string(native.state.header) != accepted || invalidations != 1 {
			t.Fatal("invalid content replaced the last valid header")
		}
	}
	content.Set(`{"title":"Second"}`)
	tester.Frame()
	if accepted != content.Peek() || invalidations != 2 {
		t.Fatal("a valid header did not recover after invalid content")
	}
}

// TestDetailsHeaderJoinsSidebar asserts that the details' first full
// PanelHeader is drawn in the Shell sidebar's header, not as a row of the
// details, and that a row header and headers outside the details stay put.
func TestDetailsHeaderJoinsSidebar(t *testing.T) {
	header := func(props string) *NativeElement {
		tabs, _ := json.Marshal([]any{map[string]any{"text": "Tabs"}})
		element := &NativeElement{ID: 1, Module: "sailry/ui", Export: "PanelHeader", Props: json.RawMessage(props),
			Children: []*NativeElement{{ID: 2, Module: "test", Export: "Label", Props: tabs}}}
		element.RenderChild = func(view *ui.Context, child *NativeElement) (ui.Element, error) {
			return ui.Text("Tabs").Key(child.ID), nil
		}
		return element
	}
	draw := func(t *testing.T, props string, details bool) (*NativeBinding, *ui.Tester) {
		native := NewNativeBinding(t.Context())
		element := header(props)
		tester := ui.NewTester(func() {
			view := ui.Current()
			theme.Apply(view, "", theme.Light)
			ui.Dynamic(func() {
				native.state.detailsHeading, native.state.drawingDetails = nil, details
				if _, err := native.renderLayout(view, *element, func() {
					for _, child := range element.Children {
						_, _ = element.RenderChild(view, child)
					}
				}, nil); err != nil {
					t.Fatal(err)
				}
				native.state.drawingDetails = false
			})
		}, 400, 200)
		tester.Frame()
		return &native, tester
	}
	t.Run("full header moves", func(t *testing.T) {
		native, tester := draw(t, `["header",{"bordered":true}]`, true)
		if native.DetailsHeading() == nil || tester.HasText("Tabs") {
			t.Fatalf("heading claimed %v, texts %q: want the header's content in the sidebar header only", native.DetailsHeading() != nil, tester.Texts())
		}
		sidebar := ui.NewTester(func() {
			view := ui.Current()
			theme.Apply(view, "", theme.Light)
			ui.Row().Style(sty.Height(48)).Children(func() {
				if err := native.DetailsHeading()(view); err != nil {
					t.Fatal(err)
				}
			})
		}, 400, 48)
		sidebar.Frame()
		if !sidebar.HasText("Tabs") {
			t.Fatalf("the sidebar header shows %q", sidebar.Texts())
		}
	})
	for name, c := range map[string]struct {
		props   string
		details bool
	}{"row header stays": {`["header",{"size":"row"}]`, true}, "page header stays": {`["header",{}]`, false}} {
		t.Run(name, func(t *testing.T) {
			native, tester := draw(t, c.props, c.details)
			if native.DetailsHeading() != nil || !tester.HasText("Tabs") {
				t.Fatalf("heading claimed %v, texts %q: want the header in place", native.DetailsHeading() != nil, tester.Texts())
			}
		})
	}
}

func TestWorkspaceRetainsFileTreeDuringBodyChanges(t *testing.T) {
	native := NewNativeBinding(t.Context())
	defer native.close()
	revision := ui.NewSignal(uint64(0))
	var details func(*ui.Context) error
	native.Details = func(render func(*ui.Context) error) { details = render }
	components, err := NativeComponents(native)
	if err != nil {
		t.Fatal(err)
	}
	_, mounted := runtimeFixture(t, `
import {View,div} from "gpui-kit";
import {Button} from "gpui-component";
import {Workspace,PanelHeader,Menu,IconButton,NativeContextMenu,ResourceTree} from "sailry/ui";
export default class Example extends View {
  render(){
    const update = new Button("update").label("Update body").on_click((_,cx)=>{this.n=(this.n||0)+1;cx.notify()});
    const label = this.n>=4 ? "revised.go" : "original.go";
    const body = div().child(update).child("Document "+(this.n||0));
    const header = PanelHeader.new("heading",{}).child(Menu.new("create",{label:"Create",items:[]}))
      .child(IconButton.new("search",{label:"Search files",icon:"search"}));
    const tree = ResourceTree.new("files",{items:JSON.stringify([{id:"entry",label}])});
    const sidebar = div().v_flex().child(header).child(NativeContextMenu.new("root",{items:[]}).child(tree));
    return Workspace.new("project",{has_details:true}).child(body).child(sidebar);
  }
}`, RuntimeBindings{Components: components})
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(sty.Size(sty.Fill)).Children(func() {
			ui.Column().Style(sty.Width(300), sty.Height(sty.Fill)).Children(func() {
				if _, err := mounted.Render(c); err != nil {
					t.Fatal(err)
				}
			})
			ui.Column().Style(sty.Width(300), sty.Height(sty.Fill)).Children(func() {
				ui.Dynamic(func() {
					if revision.Get() != 0 && details != nil {
						if err := details(c); err != nil {
							t.Fatal(err)
						}
					}
				})
			})
		})
	}, 620, 420)
	defer tt.Close()
	tt.Frame()
	start := native.WorkspaceSlotRevision()
	revision.Set(start)
	tt.Frame()
	if start == 0 || details == nil || !tt.HasText("original.go") {
		t.Fatal("missing file panel")
	}
	for i := range 4 {
		if err := tt.Click("Update body"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		revision.Set(native.WorkspaceSlotRevision())
		tt.Frame()
		if i < 3 && native.WorkspaceSlotRevision() != start {
			t.Fatal("body-only update replaced file panel")
		}
	}
	if native.WorkspaceSlotRevision() != start+1 || !tt.HasText("Document 4") || !tt.HasText("revised.go") || tt.HasText("original.go") {
		t.Fatalf("missing file panel or document change: %v", tt.Texts())
	}
}
