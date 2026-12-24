package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	desktopassembly "github.com/sailry/sailry-harness/internal/assembly/desktop"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/desktop/live"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDesktopDemoRejectsConflictingOptions(t *testing.T) {
	t.Parallel()
	for _, extra := range [][]string{
		{"--data-dir", "/real-profile"}, {"--preview"}, {"--relay", startupRelay},
		{"--acceptance-ui", "--acceptance-dir", "/acceptance"}, {"--acceptance-dir", "/acceptance"},
		{"--acceptance-socket", "/control"}, {"--acceptance-mode", "ui"}, {"--acceptance-replay", "/recordings"},
	} {
		if _, err := parseOptions(append([]string{"--demo"}, extra...)); err == nil || !strings.Contains(err.Error(), "--demo") {
			t.Errorf("conflicting arguments %v: %v", extra, err)
		}
	}
	for _, bad := range [][]string{
		{"--demo-lang", "en"},
		{"--demo-reset"},
		{"--demo", "--demo-lang", "klingon"},
	} {
		if _, err := parseOptions(bad); err == nil {
			t.Errorf("invalid demo arguments %v should have failed", bad)
		}
	}
}

func TestDesktopDemoLangResetAndSeedHelpers(t *testing.T) {
	isolateDesktopDemoConfig(t)
	var seenLocales []string
	var seededSession protocol.SessionID
	config := Options{
		Identity: identity.Desktop{ID: "example-bilingual", DefaultProfile: filepath.Join(t.TempDir(), "regular")},
		DemoSeed: func(ctx context.Context, w DemoWorkspace) error {
			seenLocales = append(seenLocales, w.Locale)
			dir := filepath.Join(w.ProjectRoot, "demo-repo")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			out, err := w.DoJSON(ctx, "create_project", map[string]any{
				"name":       "Demo " + w.Locale,
				"path":       dir,
				"source":     map[string]any{"kind": "local"},
				"appearance": protocol.DefaultProjectsAppearance(),
			})
			if err != nil {
				return err
			}
			proj := out.Data.(protocol.Project)
			sess, lastTurn, err := w.SeedSession(ctx, DemoSession{
				Project: &proj.ID,
				Title:   "Seeded " + w.Locale,
				Turns:   []DemoTurn{{User: "Hello", Assistant: "World (" + w.Locale + ")"}},
			})
			if err != nil {
				return err
			}
			if _, err := w.SeedProjectTaskWork(ctx, DemoTaskWork{
				Project: proj.ID,
				Session: &sess.ID,
				Turn:    &lastTurn,
				Title:   "Task " + w.Locale,
				Message: "Seeded task work",
				State:   protocol.ProjectTaskWorkNeedsInput,
				Detail:  "Confirm focus order?",
			}); err != nil {
				return err
			}
			if _, err := w.PublishNotification(ctx, protocol.NotificationDraft{
				Title:   "Notice " + w.Locale,
				Message: "Waiting for reply",
				Kind:    protocol.NotificationKindInfo,
				Session: &sess.ID,
			}); err != nil {
				return err
			}
			seededSession = sess.ID
			return nil
		},
	}

	zh, zhProfile := startDemoTestDesktop(t, []string{"--demo", "--demo-lang", "zh"}, config)
	if zh.Preferences.Data.Language == nil || *zh.Preferences.Data.Language != "chinese" {
		t.Fatalf("zh demo language preference = %v", zh.Preferences.Data.Language)
	}
	if !strings.HasSuffix(zhProfile.root, "product-example-bilingual-zh-CN") {
		t.Fatalf("zh demo root = %s", zhProfile.root)
	}
	if len(zh.Client.Snapshot().Projects) != 1 || zh.Client.Snapshot().Projects[0].Name != "Demo zh-CN" {
		t.Fatalf("zh demo projects = %+v", zh.Client.Snapshot().Projects)
	}
	if len(zh.Client.Snapshot().Sessions) != 1 || zh.Client.Snapshot().Sessions[0].ID != seededSession || zh.Client.Snapshot().Sessions[0].Activity.Title != "Seeded zh-CN" {
		t.Fatalf("zh demo sessions = %+v", zh.Client.Snapshot().Sessions)
	}
	convOut, err := zh.Client.Do(t.Context(), protocol.Command{
		Kind: "read_conversation",
		Data: protocol.CommandReadConversationPayload{Session: seededSession, Limit: 20},
	})
	if err != nil {
		t.Fatalf("read seeded conversation: %v", err)
	}
	history := convOut.Data.(protocol.ConversationHistory)
	if len(history.Page.Entries) < 2 {
		t.Fatalf("seeded conversation entries = %d, want >= 2", len(history.Page.Entries))
	}
	workOut, err := zh.Client.Do(t.Context(), protocol.Command{
		Kind: "list_project_task_work",
		Data: protocol.ListProjectTaskWorkInput{Limit: new(uint16(10))},
	})
	if err != nil {
		t.Fatalf("list seeded project task work: %v", err)
	}
	workPage := workOut.Data.(protocol.ProjectTaskWorkPage)
	if len(workPage.Tasks) != 1 || workPage.Tasks[0].Title != "Task zh-CN" {
		t.Fatalf("seeded project task work = %+v", workPage.Tasks)
	}
	if err := zh.Close(); err != nil {
		t.Fatal(err)
	}

	en, enProfile := startDemoTestDesktop(t, []string{"--demo", "--demo-lang", "en"}, config)
	if en.Preferences.Data.Language == nil || *en.Preferences.Data.Language != "english" {
		t.Fatalf("en demo language preference = %v", en.Preferences.Data.Language)
	}
	if enProfile.root == zhProfile.root || len(en.Client.Snapshot().Projects) != 1 || en.Client.Snapshot().Projects[0].Name != "Demo en" {
		t.Fatalf("en demo did not isolate from zh: root=%s projects=%+v", enProfile.root, en.Client.Snapshot().Projects)
	}
	if err := en.Close(); err != nil {
		t.Fatal(err)
	}

	// --demo-reset re-seeds the zh-CN workspace cleanly without affecting en.
	zhReset, _ := startDemoTestDesktop(t, []string{"--demo", "--demo-lang", "zh-CN", "--demo-reset"}, config)
	if err := zhReset.Close(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(seenLocales, []string{"zh-CN", "en", "zh-CN"}) {
		t.Fatalf("seen demo locales = %v", seenLocales)
	}
}

func TestDesktopDemoLifecycle(t *testing.T) {
	configDir := isolateDesktopDemoConfig(t)
	config := Options{Identity: identity.Desktop{ID: "example-alpha", DefaultProfile: filepath.Join(t.TempDir(), "regular")}}
	calls := 0
	seed := func(name string) DemoSeed {
		return func(ctx context.Context, w DemoWorkspace) error {
			calls++
			if w.Node.Link() != nil || filepath.Dir(w.ProjectRoot) != w.Root || filepath.Dir(w.ProfileDir) != w.Root {
				return fmt.Errorf("seed did not receive an isolated local workspace: %+v", w)
			}
			owner, err := core.AcquireProfile(w.ProfileDir)
			if owner != nil {
				_ = owner.Close()
			}
			var busy *core.ProfileInUseError
			if !errors.As(err, &busy) {
				return fmt.Errorf("seed ran outside Node ownership: %v", err)
			}
			dir := filepath.Join(w.ProjectRoot, "example")
			if err := os.Mkdir(dir, 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte(name), 0o600); err != nil {
				return err
			}
			controller := client.New(link.NewLocal(w.Node.ID(), w.Node.ID(), w.Node))
			defer controller.Close()
			_, err = controller.Do(ctx, demoProjectCommand(dir, name))
			return err
		}
	}
	config.DemoSeed = seed("Alpha fixture")

	preview, _ := startDemoTestDesktop(t, []string{"--preview"}, config)
	if preview.Node != nil || calls != 0 {
		t.Fatalf("preview initialized Node or seed: %v, %d", preview.Node, calls)
	}
	ordinary, _ := startDemoTestDesktop(t, nil, config)
	if ordinary.Path != config.Identity.DefaultProfile || calls != 0 || len(ordinary.Client.Snapshot().Projects) != 0 {
		t.Fatalf("ordinary startup used demo state: path %q, callback calls %d, projects %v", ordinary.Path, calls, ordinary.Client.Snapshot().Projects)
	}
	if _, err := ordinary.Client.Do(t.Context(), demoProjectCommand(t.TempDir(), "Regular only")); err != nil {
		t.Fatal(err)
	}
	ordinaryID := ordinary.Node.ID()
	if err := ordinary.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(configDir, demoHome)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ordinary and preview startup touched the demo namespace: %v", err)
	}

	alpha, alphaProfile := startDemoTestDesktop(t, []string{"--demo"}, config)
	alphaID := alpha.Node.ID()
	if calls != 1 || alphaID == ordinaryID || alpha.Path != alphaProfile.profileDir() || alpha.Network != nil || alpha.reports != nil {
		t.Fatalf("first demo was not separately seeded: calls %d, path %q, node %s", calls, alpha.Path, alphaID)
	}
	projects := alpha.Client.Snapshot().Projects
	if len(projects) != 1 || projects[0].Name != "Alpha fixture" {
		t.Fatalf("first Desktop Client snapshot did not see only the demo seed: %+v", projects)
	}
	alphaProject := projects[0]
	if _, err := alpha.Client.Do(t.Context(), protocol.Command{Kind: "update_project", Data: protocol.CommandUpdateProjectPayload{
		Expected: alphaProject, Name: "Edited by user", Path: alphaProject.Path, Appearance: alphaProject.Appearance,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(alphaProject.Path, "notes.txt"), []byte("User notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	busyOptions, err := prepareStartup([]string{"--demo"}, config)
	if err != nil {
		t.Fatal(err)
	}
	other, err := openBackend(t.Context(), busyOptions, config.Identity, config.Host)
	if other != nil {
		_ = other.Close()
	}
	var busy *core.ProfileInUseError
	if !errors.As(err, &busy) || calls != 1 {
		t.Fatalf("concurrent demo startup bypassed the Node lock: calls %d, %v", calls, err)
	}
	if err := alpha.Close(); err != nil {
		t.Fatal(err)
	}

	betaConfig := config
	betaConfig.Identity.ID, betaConfig.DemoSeed = "example-beta", seed("Beta fixture")
	beta, betaProfile := startDemoTestDesktop(t, []string{"--demo"}, betaConfig)
	if calls != 2 || betaProfile.root == alphaProfile.root || beta.Node.ID() == alphaID || beta.Node.ID() == ordinaryID {
		t.Fatalf("second product reused demo state: calls %d, alpha %s, beta %s", calls, alphaProfile.root, betaProfile.root)
	}
	if projects := beta.Client.Snapshot().Projects; len(projects) != 1 || projects[0].Name != "Beta fixture" {
		t.Fatalf("second product did not get its own data: %+v", projects)
	}
	if err := beta.Close(); err != nil {
		t.Fatal(err)
	}

	alphaAgain, alphaAgainProfile := startDemoTestDesktop(t, []string{"--demo"}, config)
	if calls != 2 || alphaAgainProfile.root != alphaProfile.root || alphaAgain.Node.ID() != alphaID {
		t.Fatalf("relaunch recreated or reseeded the demo: calls %d, path %q", calls, alphaAgain.Path)
	}
	if projects := alphaAgain.Client.Snapshot().Projects; len(projects) != 1 || projects[0].ID != alphaProject.ID || projects[0].Name != "Edited by user" {
		t.Fatalf("relaunch did not preserve project edits: %+v", projects)
	}
	if body, err := os.ReadFile(filepath.Join(alphaProject.Path, "notes.txt")); err != nil || string(body) != "User notes" {
		t.Fatalf("relaunch did not preserve edited files: %q, %v", body, err)
	}
	if err := alphaAgain.Close(); err != nil {
		t.Fatal(err)
	}
	ordinaryAgain, _ := startDemoTestDesktop(t, nil, config)
	if projects := ordinaryAgain.Client.Snapshot().Projects; calls != 2 || ordinaryAgain.Node.ID() != ordinaryID || len(projects) != 1 || projects[0].Name != "Regular only" {
		t.Fatalf("demo modified the regular profile: callback calls %d, projects %+v", calls, projects)
	}
}

func TestDesktopDemoSeedFailureRetries(t *testing.T) {
	isolateDesktopDemoConfig(t)
	config := Options{Identity: identity.Desktop{ID: "example-retry", LegacyProfile: filepath.Join(t.TempDir(), "invalid")}}
	if err := os.WriteFile(config.Identity.LegacyProfile, []byte("not a profile"), 0o600); err != nil {
		t.Fatal(err)
	}
	blank, profile := startDemoTestDesktop(t, []string{"--demo"}, config)
	if len(blank.Client.Snapshot().Projects) != 0 {
		t.Fatal("a demo with no seed opened fixture data")
	}
	id := blank.Node.ID()
	if err := blank.Close(); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(profile.profileDir(), demoSeededFile)
	failure := errors.New("fixture failed")
	config.DemoSeed = func(_ context.Context, w DemoWorkspace) error {
		if err := os.WriteFile(filepath.Join(w.ProjectRoot, "attempt.txt"), []byte("partial synthetic data"), 0o600); err != nil {
			return err
		}
		return failure
	}
	options, err := prepareStartup([]string{"--demo"}, config)
	if err != nil {
		t.Fatal(err)
	}
	backend, err := openBackend(t.Context(), options, config.Identity, config.Host)
	if backend != nil {
		_ = backend.Close()
	}
	if !errors.Is(err, failure) || !strings.Contains(err.Error(), "seed demo workspace") {
		t.Fatalf("seed failure was not visible: %v", err)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed seed marked the workspace complete: %v", err)
	}
	config.DemoSeed = func(_ context.Context, w DemoWorkspace) error {
		if w.Root != profile.root || w.Node.ID() != id {
			return errors.New("retry replaced the demo")
		}
		_, err := os.Stat(filepath.Join(w.ProjectRoot, "attempt.txt"))
		return err
	}
	startDemoTestDesktop(t, []string{"--demo"}, config)
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("successful retry was not marked complete: %v", err)
	}
}

func TestDesktopDemoUsesWindowLanguage(t *testing.T) {
	isolateDesktopDemoConfig(t)
	// A launcher can have a different locale from the system display language.
	other := "zh-CN"
	if preferenceLocale(nil) == other {
		other = "en"
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		t.Setenv(key, other)
	}
	// Linux resolves the window language from the environment at launch.
	want := preferenceLocale(nil)
	var seeded string
	config := Options{
		Identity: identity.Desktop{ID: "example-system-language", DefaultProfile: filepath.Join(t.TempDir(), "regular")},
		DemoSeed: func(_ context.Context, w DemoWorkspace) error {
			seeded = w.Locale
			return nil
		},
	}
	regular, _ := startDemoTestDesktop(t, nil, config)
	bot := protocol.DefaultBotTemplateForLocale(want)
	if roles := regular.Client.Snapshot().Roles; len(roles) != 1 || roles[0].Name != bot.Name || roles[0].Description != bot.Description || seeded != "" {
		t.Fatalf("ordinary first launch did not seed the %q starter Bot alone", want)
	}
	if err := regular.Close(); err != nil {
		t.Fatal(err)
	}
	demo, _ := startDemoTestDesktop(t, []string{"--demo"}, config)
	if seeded != want || demo.Preferences.Data.Language != nil {
		t.Fatalf("bare demo seeded %q, want window language %q without an override", seeded, want)
	}
}

func TestDesktopDemoSkipsFirstRunModelGuide(t *testing.T) {
	isolateDesktopDemoConfig(t)
	config := Options{
		Identity: identity.Desktop{ID: "example-onboarding", DefaultProfile: filepath.Join(t.TempDir(), "regular")},
		Assembly: desktopassembly.Harness(),
	}
	regular, _ := startDemoTestDesktop(t, nil, config)
	makeWindow := func(backend *desktopBackend) *live.Runtime {
		t.Helper()
		if len(backend.Client.Snapshot().Providers) != 0 {
			t.Fatal("onboarding test requires a Node without a provider")
		}
		root, err := live.NewWithAssembly(t.Context(), backend.Client, backend.Preferences, config.Assembly)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = root.Close() })
		return root
	}
	firstRun := makeWindow(regular)
	if !firstRun.App.Welcome.Open || firstRun.App.Welcome.Seen || firstRun.App.ProviderUI == nil {
		t.Fatal("ordinary first run did not open the model guide")
	}
	if err := firstRun.Close(); err != nil {
		t.Fatal(err)
	}
	if err := regular.Close(); err != nil {
		t.Fatal(err)
	}
	regularPrefs, err := os.ReadFile(regular.Preferences.Path)
	if err != nil {
		t.Fatal(err)
	}

	demo, _ := startDemoTestDesktop(t, []string{"--demo"}, config)
	window := makeWindow(demo)
	if window.App.Welcome.Open || window.App.Page == shell.SettingsPage {
		t.Fatal("demo opened onboarding instead of the workspace")
	}
	if window.App.ProviderUI == nil || !window.App.Settings.HasSection(settings.Providers) {
		t.Fatal("demo removed the model settings page")
	}
	window.App.Navigate(shell.SettingsPage)
	window.App.Settings.Open(settings.Providers)
	if window.App.Settings.Section != settings.Providers {
		t.Fatal("could not open model settings in demo mode")
	}
	if got, err := os.ReadFile(regular.Preferences.Path); err != nil || !bytes.Equal(got, regularPrefs) {
		t.Fatalf("demo launch changed regular preferences: %v", err)
	}
}

func TestDesktopDemoDoesNotClaimExistingDirectories(t *testing.T) {
	t.Parallel()
	configDir := t.TempDir()
	if _, err := openDemoProfile(configDir, "../real", nil); err == nil {
		t.Fatal("accepted an unsafe product ID")
	}
	root := filepath.Join(configDir, demoHome, "product-existing")
	if err := core.PrivateDirectory(root); err != nil {
		t.Fatal(err)
	}
	if _, err := openDemoProfile(configDir, "existing", nil); err == nil || !strings.Contains(err.Error(), "unmarked") {
		t.Fatalf("existing directory was not refused: %v", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("modified the existing directory: %v, %v", entries, err)
	}

	p, err := openDemoProfile(configDir, "symlink-test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p.profileDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, p.profileDir()); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating symlinks requires Windows privileges: %v", err)
		}
		t.Fatal(err)
	}
	if _, err := openDemoProfile(configDir, "symlink-test", nil); err == nil {
		t.Fatal("accepted a symlink to an external Node profile")
	}
}

func TestDesktopDemoRuntimeOptions(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "not-a-demo-ssh-agent")
	p, err := openDemoProfile(t.TempDir(), "example", nil)
	if err != nil {
		t.Fatal(err)
	}
	native := new(mygo.Application)
	p.configureMyGo(native)
	for name, dir := range map[mygo.PathName]string{mygo.PathUserData: "desktop", mygo.PathCache: "cache", mygo.PathLogs: "logs"} {
		if path, err := native.Path(name); err != nil || path != filepath.Join(p.root, dir) {
			t.Fatalf("native %s is not isolated: %q, %v", name, path, err)
		}
	}
	options := node.Options{MCP: &mcp.Options{Warm: true}, Network: startupScope(nil)}
	p.configureNode(&options)
	if options.Network != nil || options.MCP != nil || options.ProjectRoot != p.projectRoot() || options.Telemetry.Lookup("SAILRY_TELEMETRY") != "off" {
		t.Fatal("demo inherited production Node startup options")
	}
	env := options.Environment.TerminalValues()
	if !slices.Contains(env, "HOME="+filepath.Join(p.root, "home")) || slices.Contains(env, "SSH_AUTH_SOCK=not-a-demo-ssh-agent") {
		t.Fatalf("demo Node inherited the regular shell environment: %v", env)
	}
}

func startDemoTestDesktop(t *testing.T, args []string, config Options) (*desktopBackend, *demoProfile) {
	t.Helper()
	options, err := prepareStartup(args, config)
	if err != nil {
		t.Fatal(err)
	}
	backend, err := openBackend(t.Context(), options, config.Identity, config.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := backend.Close(); err != nil {
			t.Error(err)
		}
	})
	return backend, options.demo
}

func isolateDesktopDemoConfig(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	switch runtime.GOOS {
	case "darwin":
		t.Setenv("HOME", root)
	case "windows":
		t.Setenv("APPDATA", root)
	default:
		t.Setenv("XDG_CONFIG_HOME", root)
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if relative, err := filepath.Rel(root, configDir); err != nil || !filepath.IsLocal(relative) {
		t.Fatalf("test configuration directory is not isolated: %q, %v", configDir, err)
	}
	return configDir
}

func demoProjectCommand(path, name string) protocol.Command {
	return protocol.Command{Kind: "create_project", Data: protocol.ProjectsDraft{
		Name: name, Path: path, Source: protocol.ProjectsSource{Kind: "local"}, Appearance: protocol.DefaultProjectsAppearance(),
	}}
}

func TestDesktopDemoSeedSessionAppendWithToolCalls(t *testing.T) {
	isolateDesktopDemoConfig(t)
	var seededSession protocol.SessionID
	var seededProject protocol.ProjectID
	config := Options{
		Identity: identity.Desktop{ID: "example-tool-cards", DefaultProfile: filepath.Join(t.TempDir(), "regular")},
		DemoSeed: func(ctx context.Context, w DemoWorkspace) error {
			dir := filepath.Join(w.ProjectRoot, "docs-demo")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			out, err := w.DoJSON(ctx, "create_project", map[string]any{
				"name":       "Docs Demo",
				"path":       dir,
				"source":     map[string]any{"kind": "local"},
				"appearance": protocol.DefaultProjectsAppearance(),
			})
			if err != nil {
				return err
			}
			proj := out.Data.(protocol.Project)
			seededProject = proj.ID
			sess, _, err := w.SeedSession(ctx, DemoSession{
				Project: &proj.ID,
				Title:   "Docs Demo Chat",
			})
			if err != nil {
				return err
			}
			seededSession = sess.ID
			args, err := json.Marshal(map[string]any{
				"project_id": proj.ID.String(),
				"title":      "发布会简报",
				"format":     "md",
			})
			if err != nil {
				return err
			}
			res, err := json.Marshal(map[string]any{
				"id":         "doc-demo-1",
				"project_id": proj.ID.String(),
				"title":      "发布会简报",
				"format":     "md",
				"revision":   1,
			})
			if err != nil {
				return err
			}
			_, _, err = w.SeedSession(ctx, DemoSession{
				Session: &sess.ID,
				Turns: []DemoTurn{{
					User:      "帮我起草发布会简报",
					Assistant: "已为你起草发布会简报。",
					ToolCalls: []DemoToolCall{{
						Name:      "create_document",
						Arguments: args,
						Result:    res,
					}},
				}},
			})
			if err != nil {
				return err
			}
			// Appending to a projectless session (NULL worktree) must also succeed.
			projectless, _, err := w.SeedSession(ctx, DemoSession{Title: "Projectless Demo Chat"})
			if err != nil {
				return err
			}
			_, _, err = w.SeedSession(ctx, DemoSession{
				Session: &projectless.ID,
				Turns:   []DemoTurn{{User: "hi", Assistant: "hello"}},
			})
			return err
		},
	}

	demo, _ := startDemoTestDesktop(t, []string{"--demo", "--demo-lang", "zh"}, config)
	convOut, err := demo.Client.Do(t.Context(), protocol.Command{
		Kind: "read_conversation",
		Data: protocol.CommandReadConversationPayload{Session: seededSession, Limit: 20},
	})
	if err != nil {
		t.Fatalf("read seeded conversation: %v", err)
	}
	history := convOut.Data.(protocol.ConversationHistory)
	calls := client.ToolCalls(history.Page)
	if len(calls) != 1 {
		t.Fatalf("seeded tool calls = %d, want 1", len(calls))
	}
	call := calls[0]
	if call.Name != "create_document" || call.State != "returned" {
		t.Fatalf("seeded tool call = %+v, want create_document returned", call)
	}
	if call.Reference == nil || call.Summary == nil || !call.Summary.HasDetails {
		t.Fatalf("seeded tool call missing details: ref=%+v summary=%+v", call.Reference, call.Summary)
	}
	detail, err := demo.Client.ReadToolDetail(t.Context(), *call.Reference)
	if err != nil {
		t.Fatalf("read seeded tool detail: %v", err)
	}
	var gotArgs, gotRes map[string]any
	if err := json.Unmarshal(detail.Arguments, &gotArgs); err != nil {
		t.Fatalf("unmarshal detail arguments: %v", err)
	}
	if detail.Result == nil {
		t.Fatalf("seeded tool detail result is nil")
	}
	if err := json.Unmarshal(*detail.Result, &gotRes); err != nil {
		t.Fatalf("unmarshal detail result: %v", err)
	}
	if gotArgs["project_id"] != seededProject.String() || gotArgs["format"] != "md" {
		t.Fatalf("detail arguments = %+v", gotArgs)
	}
	if gotRes["id"] != "doc-demo-1" || gotRes["project_id"] != seededProject.String() || gotRes["format"] != "md" {
		t.Fatalf("detail result = %+v", gotRes)
	}
}
