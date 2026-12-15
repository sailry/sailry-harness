package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// DemoSeed populates an unseeded demo workspace after its Node starts and before
// the Desktop connects. It must finish synchronously and be safe to retry if it
// returns an error after writing any data.
type DemoSeed func(context.Context, DemoWorkspace) error

type (
	DemoToolCall = node.DemoToolCall
	DemoTurn     = node.DemoTurn
	DemoSession  = node.DemoSession
	DemoTaskWork = node.DemoTaskWork
)

// DemoWorkspace contains only the product's demo data and local Node. A seed
// must use synthetic data and must not import a real profile or credentials.
type DemoWorkspace struct {
	Root        string     // Root of the private demo workspace.
	ProfileDir  string     // Isolated Node data directory, for product fixtures.
	ProjectRoot string     // Directory for synthetic project files.
	Locale      string     // Active demo locale (e.g., "en" or "zh-CN").
	Node        *node.Node // The isolated Node, with its own profile and identity.
}

// Do dispatches one local command against the isolated demo Node and awaits its
// completion without requiring internal client/link imports.
func (w DemoWorkspace) Do(ctx context.Context, command protocol.Command) (protocol.Output, error) {
	if w.Node == nil {
		return protocol.Output{}, errors.New("demo workspace has no running Node")
	}
	req := protocol.NewRequest(w.Node.ID(), command)
	admitted, err := w.Node.Dispatch(ctx, w.Node.ID(), req)
	if err != nil {
		return protocol.Output{}, err
	}
	select {
	case resp, ok := <-admitted.Completion:
		if !ok {
			return protocol.Output{}, errors.New("demo command completion closed")
		}
		if resp.Fault != nil {
			return protocol.Output{}, &link.FaultError{Fault: *resp.Fault}
		}
		return resp.Output, nil
	case <-ctx.Done():
		return protocol.Output{}, ctx.Err()
	}
}

// DoJSON encodes a documented command payload as JSON, decodes it through the
// strict protocol command decoder, and executes it against the demo Node.
func (w DemoWorkspace) DoJSON(ctx context.Context, kind string, payload any) (protocol.Output, error) {
	envelope := map[string]any{"kind": kind}
	if payload != nil {
		envelope["data"] = payload
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return protocol.Output{}, err
	}
	var cmd protocol.Command
	if err := protocol.DecodeAs(protocol.PeerCommand, raw, &cmd); err != nil {
		return protocol.Output{}, fmt.Errorf("decode %s: %w", kind, err)
	}
	return w.Do(ctx, cmd)
}

// SeedSession creates a real persisted session with completed synthetic turns
// in the isolated demo Node so screenshots show authentic conversations.
func (w DemoWorkspace) SeedSession(ctx context.Context, spec DemoSession) (protocol.Session, protocol.TurnID, error) {
	if w.Node == nil {
		return protocol.Session{}, protocol.TurnID{}, errors.New("demo workspace has no running Node")
	}
	return w.Node.SeedDemoSession(ctx, spec)
}

// SeedProjectTaskWork persists a synthetic ProjectTaskWork record in SQLite so
// list_project_task_work and Kanban board cards share canonical Node state.
func (w DemoWorkspace) SeedProjectTaskWork(ctx context.Context, spec DemoTaskWork) (protocol.ProjectTaskWork, error) {
	if w.Node == nil {
		return protocol.ProjectTaskWork{}, errors.New("demo workspace has no running Node")
	}
	return w.Node.SeedDemoProjectTaskWork(ctx, spec)
}

// PublishNotification records one durable notification in the isolated demo Node.
func (w DemoWorkspace) PublishNotification(ctx context.Context, draft protocol.NotificationDraft) (protocol.NotificationNotice, error) {
	if w.Node == nil {
		return protocol.NotificationNotice{}, errors.New("demo workspace has no running Node")
	}
	return w.Node.PublishDemoNotification(ctx, draft)
}

const (
	demoHome       = "sailry-harness-demos"
	demoOwnerFile  = ".sailry-demo-v1"
	demoSeededFile = ".sailry-demo-seeded-v1"
)

type demoProfile struct {
	root string
	lang string // Optional explicit --demo-lang override (canonical locale).
	seed DemoSeed
}

var demoLocalePreferences = map[string]string{
	"en":    "english",
	"zh-CN": "chinese",
	"zh-TW": "traditional_chinese",
	"ja":    "japanese",
	"ko":    "korean",
	"fr":    "french",
	"de":    "german",
	"es":    "spanish",
	"pt-BR": "portuguese_brazil",
	"ru":    "russian",
}

func normalizeDemoLocale(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	lower := strings.ToLower(strings.ReplaceAll(trimmed, "_", "-"))
	switch lower {
	case "en", "en-us", "en-gb", "english":
		return "en", true
	case "zh", "zh-cn", "zh-hans", "chinese":
		return "zh-CN", true
	case "zh-tw", "zh-hk", "zh-hant", "traditional-chinese":
		return "zh-TW", true
	case "ja", "japanese":
		return "ja", true
	case "ko", "korean":
		return "ko", true
	case "fr", "french":
		return "fr", true
	case "de", "german":
		return "de", true
	case "es", "spanish":
		return "es", true
	case "pt", "pt-br", "portuguese-brazil":
		return "pt-BR", true
	case "ru", "russian":
		return "ru", true
	default:
		return "", false
	}
}

// Accept one local installation target. Nested HTTPS query parameters
// must be escaped so that they cannot add options to the outer link.
func pluginInstallTarget(scheme, raw string) string {
	if scheme == "" || len(raw) > 25<<10 {
		return ""
	}
	query, ok := strings.CutPrefix(raw, scheme+"://plugin-install?")
	if !ok || strings.ContainsAny(query, "&#\r\n") {
		return ""
	}
	if id, ok := strings.CutPrefix(query, "id="); ok && plugins.ValidateName(id) {
		return id
	}
	if encoded, ok := strings.CutPrefix(query, "url="); ok {
		if target, err := url.QueryUnescape(encoded); err == nil && plugins.ValidateInstallURL(target) {
			return target
		}
	}
	return ""
}

func prepareStartup(args []string, config Options) (startupOptions, error) {
	// MyGo reads os.Args itself on launch and when forwarding to another
	// instance. Consume only a standalone, valid URL for flag parsing.
	if len(args) == 1 {
		if id := pluginInstallTarget(config.PluginInstallScheme, args[0]); id != "" {
			return startupOptions{pluginInstall: id}, nil
		}
	}
	options, err := parseOptions(args)
	if err != nil || !options.Demo {
		return options, err
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return options, fmt.Errorf("desktop: locate demo workspace: %w", err)
	}
	options.demo, err = openDemoProfileWithOptions(configDir, config.Identity.ID, options.DemoLang, options.DemoReset, config.DemoSeed)
	if err != nil {
		return options, fmt.Errorf("desktop: prepare demo workspace: %w", err)
	}
	return options, nil
}

func openDemoProfile(configDir, productID string, seed DemoSeed) (*demoProfile, error) {
	return openDemoProfileWithOptions(configDir, productID, "", false, seed)
}

func openDemoProfileWithOptions(configDir, productID, lang string, reset bool, seed DemoSeed) (*demoProfile, error) {
	if productID == "" {
		productID = identity.DefaultDesktop().ID
	}
	if !plugins.ValidateName(productID) {
		return nil, errors.New("invalid execution product ID")
	}
	if lang != "" {
		normalized, ok := normalizeDemoLocale(lang)
		if !ok {
			return nil, fmt.Errorf("unsupported demo language %q", lang)
		}
		lang = normalized
	}
	if !filepath.IsAbs(configDir) {
		return nil, errors.New("configuration directory must be absolute")
	}
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return nil, err
	}
	// Resolve the system path (e.g. /var on macOS) but never follow a link
	// from the managed demo directories to an existing profile.
	canonical, err := filepath.EvalSymlinks(configDir)
	if err != nil {
		return nil, err
	}
	base := filepath.Join(canonical, demoHome)
	if err := core.PrivateDirectory(base); err != nil {
		return nil, err
	}
	// The prefix also keeps Windows device names from being used as paths.
	dirName := "product-" + productID
	ownerTag := productID
	if lang != "" {
		dirName += "-" + lang
		ownerTag += "-" + lang
	}
	root := filepath.Join(base, dirName)
	ownerPath := filepath.Join(root, demoOwnerFile)
	owner := "sailry-harness-demo-v1 " + ownerTag + "\n"
	if reset {
		if info, err := os.Lstat(root); err == nil {
			if !info.IsDir() {
				return nil, fmt.Errorf("demo workspace must not be a symbolic link or non-directory: %s", root)
			}
			owned, err := hasDemoMarker(ownerPath, owner)
			if err != nil {
				return nil, err
			}
			if !owned {
				return nil, fmt.Errorf("refusing to reset an unmarked demo workspace: %s", root)
			}
			if err := os.RemoveAll(root); err != nil {
				return nil, err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if err := os.Mkdir(root, 0o700); err == nil {
		if err := os.WriteFile(ownerPath, []byte(owner), 0o600); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	info, err := os.Lstat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("demo workspace must not be a symbolic link or non-directory: %s", root)
	}
	owned, err := hasDemoMarker(ownerPath, owner)
	if err != nil {
		return nil, err
	}
	if !owned {
		return nil, fmt.Errorf("refusing to open an unmarked demo workspace: %s", root)
	}
	if err := core.PrivateDirectory(root); err != nil {
		return nil, err
	}
	for _, dir := range []string{"profile", "projects", "desktop", "cache", "logs", "home"} {
		if err := core.PrivateDirectory(filepath.Join(root, dir)); err != nil {
			return nil, err
		}
	}
	return &demoProfile{root: root, lang: lang, seed: seed}, nil
}

func hasDemoMarker(path, expected string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode().IsRegular() && info.Size() == int64(len(expected)) {
		body, err := os.ReadFile(path)
		if err != nil {
			return false, err
		}
		if string(body) == expected {
			return true, nil
		}
	}
	return false, fmt.Errorf("invalid demo workspace marker: %s", path)
}

func (p *demoProfile) profileDir() string { return filepath.Join(p.root, "profile") }

func (p *demoProfile) projectRoot() string { return filepath.Join(p.root, "projects") }

func (p *demoProfile) activeLocale() string {
	if p.lang != "" {
		return p.lang
	}
	var env []string
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			env = append(env, value)
		}
	}
	if len(env) > 0 {
		return i18n.MatchPreferred(env...)
	}
	return i18n.Languages[0]
}

func (p *demoProfile) openPreferences() *preferences.Store {
	prefs := preferences.Open(filepath.Join(p.profileDir(), "desktop", "preferences.json"))
	// The demo opens at its workspace without requiring a model. This skips
	// only the automatic first-run guide, not the model settings section.
	prefs.Data.WelcomeSeen = new(true)
	if p.lang != "" {
		if prefLang, ok := demoLocalePreferences[p.lang]; ok {
			prefs.Data.Language = new(prefLang)
		}
	}
	return prefs
}

func (p *demoProfile) configureMyGo(app *mygo.Application) {
	app.SetPath(mygo.PathUserData, filepath.Join(p.root, "desktop"))
	app.SetPath(mygo.PathCache, filepath.Join(p.root, "cache"))
	app.SetPath(mygo.PathLogs, filepath.Join(p.root, "logs"))
}

func (p *demoProfile) configureNode(options *node.Options) {
	options.Network = nil
	options.ProjectRoot = p.projectRoot()
	options.MCP = nil // no background MCP warmup
	options.Telemetry.Lookup = func(key string) string {
		if key == "SAILRY_TELEMETRY" {
			return "off"
		}
		return ""
	}
	// Do not capture the user's login shell, tokens, proxies or SSH agent.
	home := filepath.Join(p.root, "home")
	tmp := filepath.Join(p.root, "cache")
	env := []string{"HOME=" + home, "USERPROFILE=" + home, "TMPDIR=" + tmp, "TEMP=" + tmp, "TMP=" + tmp}
	for _, key := range []string{"PATH", "PATHEXT", "LANG", "LC_ALL", "LC_CTYPE", "SystemRoot", "SystemDrive", "COMSPEC"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	environment := process.NewEnvironment(env)
	options.Environment = &environment
}

// seedNode runs under the started Node's profile lock. Only a successful
// callback marks the workspace complete; a later launch can retry an error.
func (p *demoProfile) seedNode(ctx context.Context, n *node.Node) error {
	if p.seed == nil {
		return nil
	}
	marker := filepath.Join(p.profileDir(), demoSeededFile)
	if done, err := hasDemoMarker(marker, ""); err != nil || done {
		return err
	}
	workspace := DemoWorkspace{
		Root:        p.root,
		ProfileDir:  p.profileDir(),
		ProjectRoot: p.projectRoot(),
		Locale:      p.activeLocale(),
		Node:        n,
	}
	if err := p.seed(ctx, workspace); err != nil {
		return fmt.Errorf("desktop: seed demo workspace: %w", err)
	}
	file, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("desktop: mark demo workspace seeded: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("desktop: mark demo workspace seeded: %w", errors.Join(err, os.Remove(marker)))
	}
	return nil
}
