package shell

import (
	"context"
	"os"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

const testBotPaneKind panes.Kind = "test-bot"

func newMultiKindSplitTestApp() (*App, map[string]bool) {
	bots := map[string]bool{"bot-alpha": true, "bot-beta": true}
	asm := TestHarnessAssembly()
	asm.EnableProjects = true
	if !asm.HasWorkspacePane(panes.Terminal) {
		asm.RegisterWorkspacePane(TerminalWorkspacePane())
	}
	if !asm.HasWorkspacePane(testBotPaneKind) {
		asm.RegisterWorkspacePane(WorkspacePane{
			Kind: testBotPaneKind,
			Icon: icons.Bot,
			Exists: func(_ *App, id string) bool {
				return bots[id]
			},
			Title: func(_ *App, _ *ui.Context, id string) string {
				if id == "bot-alpha" {
					return "Alpha Bot"
				}
				return "Beta Bot"
			},
			Render: func(_ *App, c *ui.Context, id string) {
				ui.Dynamic(func() {
					p := theme.Of(c)
					ui.Column().Key("bot-body-"+id).Style(style.Grow(1), style.Padding(16), style.Gap(8)).Children(func() {
						ui.Text("Bot workspace: "+id).Key("title").Style(style.FontSize(15), style.TextColor(p.Foreground))
						ui.Text("Shared right panel ready").Key("hint").Style(style.FontSize(13), style.TextColor(p.MutedForeground))
					})
				})
			},
			Close: func(_ *App, id string) {
				delete(bots, id)
			},
		})
	}
	a := NewWithAssembly(preview.Load(), asm)
	a.Sidebar.Selected = a.Data.Projects[0].Conversations[0].ID
	return a, bots
}

func TestSplitChildTabKeepsParentAcrossFocus(t *testing.T) {
	a, _ := newMultiKindSplitTestApp()
	left := session(a.Data.Projects[0].Conversations[0].ID)
	right := session(a.Data.Projects[1].Conversations[0].ID)
	if !a.panes.Drop(left, right, panes.Right) {
		t.Fatal("split")
	}
	a.focusPane(right)
	a.MountPanel()
	host := a.CapturePanelHost(right.ID)
	a.focusPane(left)
	a.MountPanel()
	if !a.OpenScopedPanel(host, func(s *panel.State) { s.ShowChild("child-right", "Right child") }) {
		t.Fatal("lost parent during open")
	}
	child := panel.Tab{Kind: panel.Subagent, ID: "child-right"}
	other := panel.Tab{Kind: panel.Subagent, ID: "child-left"}
	if !a.OpenScopedPanel(a.CapturePanelHost(left.ID), func(s *panel.State) { s.ShowChild(other.ID, "Left child") }) {
		t.Fatal("lost left parent")
	}
	for _, pane := range []panes.Target{right, left, right} {
		a.focusPane(pane)
		a.MountPanel()
		for _, tab := range []panel.Tab{other, child} {
			a.Panel.Show(tab)
			if a.PanelOwner() != pane.ID || a.PanelTabOwner(child) != right.ID || a.PanelTabOwner(other) != left.ID || !a.PanelHostOwnsTab(host, child) || len(a.Panel.Tabs) != 2 {
				t.Fatalf("pane=%v tabs=%v child owner=%q", pane, a.Panel.Tabs, a.PanelTabOwner(child))
			}
		}
	}
}

func TestMultiKindSplitSessionBotTerminal(t *testing.T) {
	a, _ := newMultiKindSplitTestApp()
	tt := uitest.New(a.View, 1440, 880, 1, "", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()

	sessA := session(a.Data.Projects[0].Conversations[0].ID)
	botB := panes.Target{Kind: testBotPaneKind, ID: "bot-alpha"}
	termID := a.sampleWorkspaceTerminal(a.Data.Projects[1].ID)
	termC := panes.Target{Kind: panes.Terminal, ID: termID}

	if !a.panes.Drop(sessA, botB, panes.Right) {
		t.Fatal("failed to split Session + Bot")
	}
	if !a.panes.Drop(botB, termC, panes.Right) {
		t.Fatal("failed to split Bot + Terminal")
	}
	a.focusPane(sessA)
	a.Notify()
	tt.Frame()

	displayed := a.panes.Displayed()
	if displayed == nil {
		t.Fatal("expected active 3-pane split group")
	}
	if got := displayed.Targets(); len(got) != 3 {
		t.Fatalf("split targets = %v, want 3", got)
	}
	if !tt.HasText("Alpha Bot") || !tt.HasText("Bot workspace: bot-alpha") {
		t.Fatalf("bot pane did not render in split: %v", tt.Texts())
	}

	// Focusing each pane kind keeps the 3-pane split displayed.
	for _, target := range []panes.Target{botB, termC, sessA} {
		a.focusPane(target)
		a.Notify()
		tt.Frame()
		if a.panes.Active != target {
			t.Fatalf("active pane = %v, want %v", a.panes.Active, target)
		}
		if a.panes.Displayed() == nil {
			t.Fatalf("split disappeared when focusing %v", target)
		}
	}
}

func TestSplitMergedRightPanelOwnershipAndProjectBinding(t *testing.T) {
	a, _ := newMultiKindSplitTestApp()
	tt := uitest.New(a.View, 1440, 880, 1, "", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()

	sessID := a.Data.Projects[0].Conversations[0].ID
	sessA := session(sessID)
	termID := a.sampleWorkspaceTerminal(a.Data.Projects[1].ID)
	termB := panes.Target{Kind: panes.Terminal, ID: termID}
	botC := panes.Target{Kind: testBotPaneKind, ID: "bot-alpha"}

	fileA := panel.Tab{Kind: panel.Files, ID: "main.go"}
	termTabB := panel.Tab{Kind: panel.Terminal, ID: "term-b-1"}
	termTabB2 := panel.Tab{Kind: panel.Terminal, ID: "term-b-2"}
	docC := panel.Tab{Kind: panel.Kind("doc"), ID: "bot-report"}

	// Open fileA on standalone Session A first.
	a.focusPane(sessA)
	a.RevealConversationPanel()
	a.Panel.Show(fileA)
	a.Notify()
	tt.Frame()

	// Form 3-way split: Session A | Terminal B | Bot C.
	if !a.panes.Drop(sessA, termB, panes.Right) {
		t.Fatal("failed to dock Terminal B")
	}
	if !a.panes.Drop(termB, botC, panes.Right) {
		t.Fatal("failed to dock Bot C")
	}
	a.focusPane(termB)
	a.Notify()
	tt.Frame()

	// Switching focus to Terminal B keeps merged right panel open with fileA.
	if !a.PanelOpen || !slices.Equal(a.Panel.Tabs, []panel.Tab{fileA}) {
		t.Fatalf("merged panel after entering split: open=%v tabs=%v", a.PanelOpen, a.Panel.Tabs)
	}
	if a.Panel.TabOwner == nil {
		t.Fatal("expected TabOwner callback in split mode")
	}

	// Open termTabB while focused on Terminal B -> attributed to Terminal B.
	a.Panel.Show(termTabB)
	a.Notify()
	tt.Frame()
	if !slices.Equal(a.ConversationTabs(panePanelKey(termB)), []panel.Tab{termTabB}) {
		t.Fatalf("Terminal B tabs = %v, want [%v]", a.ConversationTabs(panePanelKey(termB)), termTabB)
	}

	// Open docC via CapturePanelHost + OpenScopedPanel for Bot C even while Terminal B is focused!
	botScope := panePanelKey(botC)
	host := a.CapturePanelHost(botScope)
	if host == (PanelHost{}) || !a.ShowsPanelHost(host) {
		t.Fatalf("CapturePanelHost(%q) failed in split: %+v", botScope, host)
	}
	if !a.OpenScopedPanel(host, func(s *panel.State) {
		s.OpenModuleTab(docC, panel.ModuleTab{Title: "Bot Report", Icon: icons.FileText})
	}) {
		t.Fatal("OpenScopedPanel failed for Bot C in split")
	}
	tt.Frame()
	if !a.PanelHostOwnsTab(host, docC) {
		t.Fatal("expected Bot C PanelHost to own docC")
	}
	if !slices.Equal(a.ConversationTabs(botScope), []panel.Tab{docC}) {
		t.Fatalf("Bot C tabs = %v, want [%v]", a.ConversationTabs(botScope), docC)
	}

	// All 3 tabs are merged in the shared strip.
	if len(a.Panel.Tabs) != 3 {
		t.Fatalf("merged strip tabs = %v, want 3", a.Panel.Tabs)
	}

	// Clicking fileA (owned by Session A) while Terminal B is focused binds Session A's project!
	a.focusPane(termB)
	a.Panel.Show(fileA)
	a.Notify()
	tt.Frame()
	if got := a.PanelTarget(); got != sessA {
		t.Fatalf("PanelTarget() = %v, want %v", got, sessA)
	}
	if gotPr, wantPr := a.panels.project, a.Projects.Of(a.Data.Projects[0].ID); gotPr != wantPr {
		t.Fatalf("bound project mismatch when viewing Session A tab while Terminal B focused")
	}

	// Opening termTabB2 while focused on Terminal B attributes it to Terminal B only.
	a.Panel.Show(termTabB2)
	a.Notify()
	tt.Frame()
	if got := a.ConversationTabs(panePanelKey(termB)); !slices.Equal(got, []panel.Tab{termTabB, termTabB2}) {
		t.Fatalf("Terminal B tabs = %v, want [termTabB, termTabB2]", got)
	}
	if got := a.ConversationTabs(sessID); !slices.Equal(got, []panel.Tab{fileA}) {
		t.Fatalf("Session A tabs polluted = %v, want [fileA]", got)
	}

	// Closing termTabB2 removes it only from Terminal B.
	a.Panel.Close(termTabB2)
	a.Notify()
	tt.Frame()
	if got := a.ConversationTabs(panePanelKey(termB)); !slices.Equal(got, []panel.Tab{termTabB}) {
		t.Fatalf("Terminal B tabs after close = %v, want [termTabB]", got)
	}
	if got := a.ConversationTabs(sessID); !slices.Equal(got, []panel.Tab{fileA}) {
		t.Fatalf("Session A tabs changed after closing Terminal B tab: %v", got)
	}

	// Detach Terminal B: Session A + Bot C remain split with ONLY their tabs.
	if !a.panes.Detach(termB) {
		t.Fatal("failed to detach Terminal B")
	}
	a.focusPane(sessA)
	a.Notify()
	tt.Frame()
	if slices.Contains(a.Panel.Tabs, termTabB) {
		t.Fatalf("detached Terminal B tab leaked into remaining split: %v", a.Panel.Tabs)
	}
	if !slices.Contains(a.Panel.Tabs, fileA) || !slices.Contains(a.Panel.Tabs, docC) {
		t.Fatalf("remaining split missing A or C tabs: %v", a.Panel.Tabs)
	}
	// Terminal B's parked panel still has ONLY termTabB.
	if got := a.ConversationTabs(panePanelKey(termB)); !slices.Equal(got, []panel.Tab{termTabB}) {
		t.Fatalf("detached Terminal B parked tabs = %v, want [termTabB]", got)
	}

	// Dissolve remaining split: Session A stands alone with ONLY fileA and TabOwner == nil.
	if !a.panes.Detach(botC) {
		t.Fatal("failed to detach Bot C")
	}
	a.focusPane(sessA)
	a.Notify()
	tt.Frame()
	if a.Panel.TabOwner != nil {
		t.Fatal("expected TabOwner == nil after dissolving split")
	}
	if !slices.Equal(a.Panel.Tabs, []panel.Tab{fileA}) {
		t.Fatalf("standalone Session A tabs = %v, want [fileA]", a.Panel.Tabs)
	}
	if got := a.ConversationTabs(botScope); !slices.Equal(got, []panel.Tab{docC}) {
		t.Fatalf("standalone Bot C parked tabs = %v, want [docC]", got)
	}
}

func TestSplitMergedPanelPrefsPersistence(t *testing.T) {
	a, _ := newMultiKindSplitTestApp()
	tt := uitest.New(a.View, 1280, 820, 1, "", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()

	sess1 := a.Data.Projects[0].Conversations[0].ID
	sess2 := a.Data.Projects[1].Conversations[0].ID
	t1, t2 := session(sess1), session(sess2)
	file1 := panel.Tab{Kind: panel.Files, ID: "one.go"}
	file2 := panel.Tab{Kind: panel.Files, ID: "two.go"}

	a.focusPane(t1)
	a.RevealConversationPanel()
	a.Panel.Show(file1)
	a.Notify()
	tt.Frame()

	if !a.panes.Drop(t1, t2, panes.Right) {
		t.Fatal("failed to split sessions")
	}
	a.focusPane(t2)
	a.Notify()
	tt.Frame()
	a.Panel.Show(file2)
	a.Notify()
	tt.Frame()

	prefs := a.Prefs()
	if !slices.Equal(prefs.Panels[sess1].Tabs, []panel.Tab{file1}) {
		t.Fatalf("saved prefs.Panels[sess1] = %v, want [%v]", prefs.Panels[sess1].Tabs, file1)
	}
	if !slices.Equal(prefs.Panels[sess2].Tabs, []panel.Tab{file2}) {
		t.Fatalf("saved prefs.Panels[sess2] = %v, want [%v]", prefs.Panels[sess2].Tabs, file2)
	}
	if len(prefs.PanelTabs) != 0 || prefs.PanelOf != "" {
		t.Fatalf("split prefs should not duplicate merged strip into PanelTabs/PanelOf: %+v", prefs)
	}
}

func TestDragOntoNativePagePromotesToSplit(t *testing.T) {
	const botPage Page = "page:bot"
	var asm Assembly
	asm.EnableProjects = true
	asm.RegisterWorkspacePane(WorkspacePane{
		Kind:   testBotPaneKind,
		Icon:   icons.Bot,
		Exists: func(_ *App, id string) bool { return id == "bot-alpha" },
		Title:  func(_ *App, _ *ui.Context, _ string) string { return "Alpha Bot" },
		Render: func(_ *App, c *ui.Context, _ string) { ui.Text("Bot Pane") },
		Close:  func(_ *App, _ string) {},
	})
	asm.WorkspacePages = append(asm.WorkspacePages, NativePage{
		Page: botPage,
		Feature: Feature{
			ID: string(botPage), Icon: icons.Bot, Label: "bot_page_title", DefaultPinned: true,
		},
		BindWindow: func(_ WindowContext) WindowBinding {
			return WindowBinding{
				Render: func(c *ui.Context) { ui.Text("Standalone Bot Page") },
				WorkspaceTarget: func() (panes.Target, bool) {
					return panes.Target{Kind: testBotPaneKind, ID: "bot-alpha"}, true
				},
			}
		},
	})
	a := NewWithAssembly(preview.Load(), asm)
	a.Preview = false
	a.Sidebar.Selected = a.Data.Projects[0].Conversations[0].ID
	a.BindWindow(context.Background())
	defer a.CloseWindowBindings()
	a.Navigate(botPage)

	tt := uitest.New(a.View, 1280, 820, 1, "", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	if a.Page != botPage {
		t.Fatalf("page = %v, want %v", a.Page, botPage)
	}
	sess := session(a.Sidebar.Selected)
	botTarget := panes.Target{Kind: testBotPaneKind, ID: "bot-alpha"}
	a.dropPane(nil, botTarget, sess, "", panes.Right)
	if a.Page != ConversationPage {
		t.Fatalf("after dropping onto native page: page = %v, want ConversationPage", a.Page)
	}
	if g := a.panes.Displayed(); g == nil || len(g.Targets()) != 2 {
		t.Fatalf("expected 2-pane split after drop onto native page, got %v", g)
	}
}

// The external test package supplies the optional OCR module without an import cycle.
var TestRegisterOCR func(*Assembly)

// TestVisualQASnapshots renders high-value UI states to $SAILRY_SNAPSHOTS for
// automated visual QA inspection. Skips immediately when SAILRY_SNAPSHOTS is unset.
func TestVisualQASnapshots(t *testing.T) {
	if os.Getenv("SAILRY_SNAPSHOTS") == "" {
		t.Skip("SAILRY_SNAPSHOTS not set")
	}

	// 1. Dark mode: 3-pane multi-kind split (Session + Bot + Terminal) with merged right panel.
	t.Run("SplitMultiKindDark", func(t *testing.T) {
		a, _ := newMultiKindSplitTestApp()
		a.Mode = theme.Dark
		opts := opaque
		opts.Dark = true
		tt := uitest.New(a.View, 1720, 960, 1, "zh-CN", opts)
		t.Cleanup(tt.Close)
		tt.Frame()

		sessA := session(a.Data.Projects[0].Conversations[0].ID)
		botB := panes.Target{Kind: testBotPaneKind, ID: "bot-alpha"}
		termID := a.sampleWorkspaceTerminal(a.Data.Projects[1].ID)
		termC := panes.Target{Kind: panes.Terminal, ID: termID}

		a.focusPane(sessA)
		a.RevealConversationPanel()
		a.PanelWidth = 480
		a.Panel.Show(panel.Tab{Kind: panel.Files, ID: "README.md"})
		a.Notify()
		tt.Frame()

		a.panes.Drop(sessA, botB, panes.Right)
		a.panes.Drop(botB, termC, panes.Right)
		a.focusPane(botB)
		a.Notify()
		tt.Frame()

		botHost := a.CapturePanelHost(panePanelKey(botB))
		a.OpenScopedPanel(botHost, func(s *panel.State) {
			s.OpenModuleTab(panel.Tab{Kind: panel.Kind("doc"), ID: "bot-brief"}, panel.ModuleTab{
				Title: "Release Brief",
				Icon:  icons.FileText,
				Render: func(c *ui.Context) {
					ui.Column().Key("brief").Style(style.Padding(16), style.Gap(8)).Children(func() {
						ui.Text("Bot Release Brief").Style(style.FontSize(15), style.Dynamic(func() style.Attr { return style.TextColor(theme.Of(c).Foreground) }))
						ui.Text("Owned by Alpha Bot inside shared split panel.").Style(style.FontSize(13), style.Dynamic(func() style.Attr { return style.TextColor(theme.Of(c).MutedForeground) }))
					})
				},
			})
		})
		a.focusPane(termC)
		a.Notify()
		tt.Frame()
		a.Panel.Show(panel.Tab{Kind: panel.Terminal, ID: "term-panel-1"})
		a.focusPane(sessA)
		a.Panel.Show(panel.Tab{Kind: panel.Files, ID: "README.md"})
		a.Notify()
		tt.Frame()
		settle(tt)
		snapshot(t, tt, "01-split-multi-kind-dark")
	})

	// 2. Light mode: 2-pane split (Session + Bot) + merged right panel + sidebar details.
	t.Run("SplitMultiKindLight", func(t *testing.T) {
		a, _ := newMultiKindSplitTestApp()
		a.Mode = theme.Light
		a.Sidebar.TwoLine = true
		opts := opaque
		opts.Dark = false
		tt := uitest.New(a.View, 1440, 900, 1, "zh-CN", opts)
		t.Cleanup(tt.Close)
		tt.Frame()

		sessA := session(a.Data.Projects[0].Conversations[0].ID)
		botB := panes.Target{Kind: testBotPaneKind, ID: "bot-alpha"}

		a.focusPane(sessA)
		a.RevealConversationPanel()
		a.Panel.Show(panel.Tab{Kind: panel.Files, ID: "README.md"})
		a.Notify()
		tt.Frame()

		a.panes.Drop(sessA, botB, panes.Right)
		a.focusPane(botB)
		a.Notify()
		tt.Frame()

		botHost := a.CapturePanelHost(panePanelKey(botB))
		a.OpenScopedPanel(botHost, func(s *panel.State) {
			s.OpenModuleTab(panel.Tab{Kind: panel.Kind("doc"), ID: "bot-notes"}, panel.ModuleTab{
				Title: "Bot Notes",
				Icon:  icons.FileText,
				Render: func(c *ui.Context) {
					ui.Column().Key("notes").Style(style.Padding(16), style.Gap(8)).Children(func() {
						ui.Text("Bot Notes").Style(style.FontSize(15), style.Dynamic(func() style.Attr { return style.TextColor(theme.Of(c).Foreground) }))
						ui.Text("Merged right panel tab attributed to Alpha Bot.").Style(style.FontSize(13), style.Dynamic(func() style.Attr { return style.TextColor(theme.Of(c).MutedForeground) }))
					})
				},
			})
		})
		tt.Frame()
		settle(tt)
		snapshot(t, tt, "02-split-multi-kind-light")
	})

	// 3. Dark mode: single conversation verifying header Overview +N -M & composer.
	t.Run("ConversationHeaderAndComposer", func(t *testing.T) {
		a, _ := newMultiKindSplitTestApp()
		a.Mode = theme.Dark
		a.Sidebar.TwoLine = true
		opts := opaque
		opts.Dark = true
		tt := uitest.New(a.View, 1440, 900, 1, "zh-CN", opts)
		t.Cleanup(tt.Close)
		tt.Frame()
		settle(tt)
		snapshot(t, tt, "03-conversation-header-and-composer")
	})

	// 4. Dark mode: Local Models (OCR) settings page (flat single-line list, English hubs, info icon).
	t.Run("SettingsLocalModelsDark", func(t *testing.T) {
		assembly := TestHarnessAssembly()
		if !slices.ContainsFunc(assembly.SettingsPages, func(p settings.NativePage) bool { return p.Section == settings.OCR }) {
			TestRegisterOCR(&assembly)
		}
		a := NewWithAssembly(preview.Load(), assembly)
		a.Mode = theme.Dark
		// Builds without ONNX omit the OCR preview fixtures as well as the page.
		ocr := &a.Settings.Model.OCR
		ocr.Models = []preview.LocalModel{
			{ID: "ppocr", Name: "PP-OCRv5", Repo: "PaddlePaddle/PP-OCRv5_mobile", Status: preview.ModelInstalled},
			{ID: "got", Name: "GOT-OCR 2.0", Repo: "stepfun-ai/GOT-OCR2_0", Status: preview.ModelInstalled},
		}
		ocr.Catalog = append(slices.Clone(ocr.Models),
			preview.LocalModel{ID: "florence", Name: "Florence-2", Repo: "microsoft/Florence-2-base", Status: preview.ModelDownloading, Percent: 42},
			preview.LocalModel{ID: "trocr", Name: "TrOCR", Repo: "microsoft/trocr-base-printed", Status: preview.ModelMissing},
		)
		ocr.Tab = 1 // Available
		a.Navigate(SettingsPage)
		a.Settings.Open(settings.OCR)
		opts := opaque
		opts.Dark = true
		tt := uitest.New(a.View, 1360, 880, 1, "zh-CN", opts)
		t.Cleanup(tt.Close)
		tt.Frame()
		settle(tt)
		// TrOCR is catalog-only: neither General nor Installed can show it.
		row, found := tt.AccessNamed("TrOCR")
		if a.Settings.Section != settings.OCR || ocr.Tab != 1 || !found || row.Offscreen || row.Bounds.W <= 0 || row.Bounds.H <= 0 {
			t.Fatalf("expected visible Available OCR catalog, section=%q tab=%d row=%+v texts=%q", a.Settings.Section, ocr.Tab, row, tt.Texts())
		}
		snapshot(t, tt, "04-settings-local-models-dark")
	})
}

func TestSplitPanelsKeepSamePathInDifferentProjects(t *testing.T) {
	a, _ := newMultiKindSplitTestApp()
	tt := uitest.New(a.View, 1440, 880, 1, "", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	left := session(a.Data.Projects[0].Conversations[0].ID)
	right := session(a.Data.Projects[1].Conversations[0].ID)
	main := panel.Tab{Kind: panel.Files, ID: "README.md"}
	a.focusPane(left)
	a.RevealConversationPanel()
	a.Panel.Show(main)
	a.Notify()
	tt.Frame()
	if !a.panes.Drop(left, right, panes.Right) {
		t.Fatal("failed to split")
	}
	a.focusPane(right)
	a.Notify()
	tt.Frame()
	if !a.PanelOpen {
		t.Fatal("expected open panel")
	}
	host := a.CapturePanelHost(right.ID)
	if !a.OpenScopedPanel(host, func(s *panel.State) { s.Show(main) }) {
		t.Error("unable to open right panel")
	}
	tt.Frame()
	if a.PanelTarget() != right || !a.PanelHostOwnsTab(host, main) {
		t.Errorf("requested %v README.md, actual owner %v, tabs on right %v", right, a.PanelTarget(), a.ConversationTabs(right.ID))
	}
	if len(a.Panel.Tabs) != 2 || !slices.Equal(a.ConversationTabs(left.ID), []panel.Tab{main}) || !slices.Equal(a.ConversationTabs(right.ID), []panel.Tab{main}) {
		t.Fatalf("expected two independent tabs for one relative path, got %v", a.Panel.Tabs)
	}
	lp, rp := a.Projects.Of(a.Data.Projects[0].ID), a.Projects.Of(a.Data.Projects[1].ID)
	var saves []string
	for key, pr := range map[string]*panel.Project{"left": lp, "right": rp} {
		pr.Actions = &panel.Actions{SaveFile: func(_ *ui.Context, path, text string) {
			saves = append(saves, key+"/"+path+"="+text)
			pr.SavedFile(path, text)
		}}
		pr.SetFile(main.ID, "original")
		pr.SetFileWritable(main.ID, true)
		pr.FileChanged(main.ID, key)
	}
	if !a.project().SaveUnsaved(nil) || !slices.Equal(saves, []string{"right/README.md=right"}) {
		t.Fatalf("right tab saved the wrong draft: %v", saves)
	}
	a.ShowConversationTab(left.ID, main)
	a.Notify()
	tt.Frame()
	if !a.project().SaveUnsaved(nil) || !slices.Equal(saves, []string{"right/README.md=right", "left/README.md=left"}) {
		t.Fatalf("left draft did not survive the tab switch: %v", saves)
	}
	if !a.panes.Drop(left, right, panes.Left) {
		t.Fatal("failed to reorder split")
	}
	a.Notify()
	tt.Frame()
	if a.PanelTarget() != left {
		t.Fatalf("reordering panes switched active project to %v", a.PanelTarget())
	}
	if !a.OpenScopedPanel(host, func(s *panel.State) { s.Show(main) }) {
		t.Fatal("failed to reactivate right tab")
	}
	a.Panel.Close(a.Panel.Active)
	a.Notify()
	tt.Frame()
	if a.PanelTarget() != left || len(a.ConversationTabs(right.ID)) != 0 || len(a.ConversationTabs(left.ID)) != 1 {
		t.Fatalf("closing right tab changed the left workspace: %v", a.Panel.Tabs)
	}
	a.togglePanel()
	if a.PanelOpen {
		t.Errorf("header toggle ignored (owner=%q, mounted=%q)", a.panelOwner(), a.panels.mounted)
	}
}

func TestSplitBackgroundFileUsesOwningProject(t *testing.T) {
	a, _ := newMultiKindSplitTestApp()
	tt := uitest.New(a.View, 1440, 880, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	left := session(a.Data.Projects[0].Conversations[0].ID)
	right := session(a.Data.Projects[1].Conversations[0].ID)
	x := panel.Tab{Kind: panel.Files, ID: "left.go"}
	y := panel.Tab{Kind: panel.Files, ID: "right.go"}
	a.focusPane(left)
	a.RevealConversationPanel()
	a.Panel.Show(x)
	a.Notify()
	tt.Frame()
	if !a.panes.Drop(left, right, panes.Right) {
		t.Fatal("failed to split")
	}
	a.focusPane(left)
	a.Notify()
	tt.Frame()
	if !a.OpenScopedPanel(a.CapturePanelHost(right.ID), func(s *panel.State) { s.Show(y) }) {
		t.Fatal("scoped open failed")
	}
	tt.Frame()
	lp, rp := a.Projects.Of(a.Data.Projects[0].ID), a.Projects.Of(a.Data.Projects[1].ID)
	if slices.Contains(lp.Files.Open(), y.ID) || !slices.Contains(rp.Files.Open(), y.ID) {
		t.Fatalf("opened file in wrong project: left=%v right=%v", lp.Files.Open(), rp.Files.Open())
	}
	lp.Actions = &panel.Actions{}
	lp.SetFile(x.ID, "file draft")
	lp.SetFileWritable(x.ID, true)
	lp.FileChanged(x.ID, "edited")
	a.Panel.Close(x)
	a.Notify()
	tt.Frame()
	settle(tt)
	if !tt.HasText(i18n.In("en", "files_discard_title")) || a.PanelTarget() != left || !slices.Contains(lp.Files.Open(), x.ID) {
		t.Fatal("closing a dirty background file must prompt in its own project")
	}
}

func TestDropScopedChangeKeepsOtherWorkspace(t *testing.T) {
	a, _ := newMultiKindSplitTestApp()
	tt := ui.NewTester(func() { a.View(ui.Current()) }, 1440, 880)
	t.Cleanup(tt.Close)
	tt.Frame()
	left := session(a.Data.Projects[0].Conversations[0].ID)
	right := session(a.Data.Projects[1].Conversations[0].ID)
	tab := panel.Tab{Kind: panel.Changes, ID: "main.go"}
	a.focusPane(left)
	a.RevealConversationPanel()
	a.Panel.Show(tab)
	a.Notify()
	tt.Frame()
	if !a.panes.Drop(left, right, panes.Right) {
		t.Fatal("failed to split")
	}
	a.Notify()
	tt.Frame()
	lh, rh := a.CapturePanelHost(left.ID), a.CapturePanelHost(right.ID)
	if !a.OpenScopedPanel(rh, func(s *panel.State) { s.Show(tab) }) || !a.PanelHostOwnsTab(lh, tab) || !a.PanelHostOwnsTab(rh, tab) {
		t.Fatalf("expected two change tabs, got %v", a.Panel.Tabs)
	}
	a.DropScopedPanelTab(lh, tab)
	a.Notify()
	tt.Frame()
	if a.PanelHostOwnsTab(lh, tab) || !a.PanelHostOwnsTab(rh, tab) || a.PanelTarget() != right || len(a.Panel.Tabs) != 1 {
		t.Fatalf("retiring the left source disturbed the right tab: %v", a.Panel.Tabs)
	}
	a.DropScopedPanelTab(rh, tab)
	a.Notify()
	tt.Frame()
	if len(a.Panel.Tabs) != 0 || a.PanelOpen {
		t.Fatalf("last retired change did not close: %v", a.Panel.Tabs)
	}
}
