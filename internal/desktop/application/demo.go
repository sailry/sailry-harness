package application

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/process"
)

// DemoSeed populates an unseeded demo workspace after its Node starts and before
// the Desktop connects. It must finish synchronously and be safe to retry if it
// returns an error after writing any data.
type DemoSeed func(context.Context, DemoWorkspace) error

// DemoWorkspace contains only the product's demo data and local Node. A seed
// must use synthetic data and must not import a real profile or credentials.
type DemoWorkspace struct {
	Root        string     // Root of the private demo workspace.
	ProfileDir  string     // Isolated Node data directory, for product fixtures.
	ProjectRoot string     // Directory for synthetic project files.
	Node        *node.Node // The isolated Node, with its own profile and identity.
}

const (
	demoHome       = "sailry-harness-demos"
	demoOwnerFile  = ".sailry-demo-v1"
	demoSeededFile = ".sailry-demo-seeded-v1"
)

type demoProfile struct {
	root string
	seed DemoSeed
}

func prepareStartup(args []string, config Options) (startupOptions, error) {
	options, err := parseOptions(args)
	if err != nil || !options.Demo {
		return options, err
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return options, fmt.Errorf("desktop: locate demo workspace: %w", err)
	}
	options.demo, err = openDemoProfile(configDir, config.Identity.ID, config.DemoSeed)
	if err != nil {
		return options, fmt.Errorf("desktop: prepare demo workspace: %w", err)
	}
	return options, nil
}

func openDemoProfile(configDir, productID string, seed DemoSeed) (*demoProfile, error) {
	if productID == "" {
		productID = identity.DefaultDesktop().ID
	}
	if !plugins.ValidateName(productID) {
		return nil, errors.New("invalid execution product ID")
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
	root := filepath.Join(base, "product-"+productID)
	ownerPath := filepath.Join(root, demoOwnerFile)
	owner := "sailry-harness-demo-v1 " + productID + "\n"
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
	return &demoProfile{root: root, seed: seed}, nil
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

func (p *demoProfile) openPreferences() *preferences.Store {
	prefs := preferences.Open(filepath.Join(p.profileDir(), "desktop", "preferences.json"))
	// The demo opens at its workspace without requiring a model. This skips
	// only the automatic first-run guide, not the model settings section.
	prefs.Data.WelcomeSeen = new(true)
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
	if err := p.seed(ctx, DemoWorkspace{Root: p.root, ProfileDir: p.profileDir(), ProjectRoot: p.projectRoot(), Node: n}); err != nil {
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
