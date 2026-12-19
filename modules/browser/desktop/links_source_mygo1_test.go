//go:build mygo1

package desktop

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestBrowserConversationLinkUsesActionOpenBrowser(t *testing.T) {
	const address = "https://source.invalid/"
	assembly := shell.Assemble(Register)
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
	available := true
	var fallbackNavigations []string
	app.BindPanelResources(assembly, shell.PanelResourceHost{
		BindBrowser: func() {},
		BrowserNavigation: shell.BrowserNavigation{
			Available: func() bool { return available },
			Navigate: func(_, link string) bool {
				fallbackNavigations = append(fallbackNavigations, link)
				return true
			},
		},
	})
	openCalls := 0
	var openErr error
	target := shell.LinkTarget{Route: shell.LinkRoute{Kind: shell.LinkScheme, Name: "https"}, URL: address}
	actions := shell.LinkActions{OpenBrowser: func() error {
		openCalls++
		return openErr
	}}
	var gotErr error
	var gotHandled bool
	var dispatch func()
	tester := ui.NewTester(func() {
		c := ui.Current()
		dispatch = func() {
			gotHandled, gotErr = app.DispatchLink(c, target, actions)
		}
	}, 320, 240)
	t.Cleanup(tester.Close)
	dispatch()
	tester.Frame()
	if !gotHandled || gotErr != nil || openCalls != 1 || len(fallbackNavigations) != 0 || len(app.Panel.Tabs) != 0 || len(tester.OpenedURLs()) != 0 {
		t.Fatalf("bound OpenBrowser: handled=%v err=%v calls=%d fallback=%v tabs=%v external=%v",
			gotHandled, gotErr, openCalls, fallbackNavigations, app.Panel.Tabs, tester.OpenedURLs())
	}

	expectedErr := errors.New("browser open denied")
	openErr = expectedErr
	dispatch()
	tester.Frame()
	if !gotHandled || !errors.Is(gotErr, expectedErr) || openCalls != 2 || len(fallbackNavigations) != 0 || len(tester.OpenedURLs()) != 0 {
		t.Fatalf("OpenBrowser error should propagate without fallback: handled=%v err=%v calls=%d fallback=%v external=%v",
			gotHandled, gotErr, openCalls, fallbackNavigations, tester.OpenedURLs())
	}

	openErr = nil
	target.External = true
	dispatch()
	tester.Frame()
	target.External, available = false, false
	dispatch()
	tester.Frame()
	if openCalls != 2 || len(fallbackNavigations) != 0 || !slices.Equal(tester.OpenedURLs(), []string{address, address}) {
		t.Fatalf("external or unavailable should bypass OpenBrowser: calls=%d fallback=%v external=%v",
			openCalls, fallbackNavigations, tester.OpenedURLs())
	}
}
