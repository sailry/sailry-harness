package hostctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/localmodels"
	"github.com/sailry/sailry-harness/internal/node"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/node/mcp"
	"github.com/sailry/sailry-harness/internal/node/telemetry"
)

// Tray supplies the optional graphical companion. The command and service
// implementation depend only on these hooks.
type Tray struct {
	Available func(string, func(string) string) bool
	Supported func(string, func(string) string) bool
	Run       func(context.Context, identity.Desktop, string, bool, *node.Node) error
}

// A nil tray denotes a headless binary. A graphical build with redirected
// streams keeps the existing CLI semantics and suppresses its UI.
func (t *Tray) enabled() bool { return t != nil && t.Run != nil }

func runHostService(ctx context.Context, args []string, config Options, tray *Tray, restoreSignals func()) (int, error) {
	options, help, err := parseService(args, config.Identity.DefaultProfile)
	if err != nil {
		return 1, err
	}
	if help {
		usage := ServiceUsage
		if tray == nil {
			usage = strings.Replace(usage, "--tray | ", "", 1)
		}
		if config.Identity.DefaultProfile != "" {
			usage = strings.Replace(usage, "~/.sailry-go", config.Identity.DefaultProfile, 1)
		}
		_, err := fmt.Fprintln(config.Stdout, usage)
		return 0, err
	}
	if options.Tray != nil && *options.Tray {
		if tray == nil {
			return 1, errors.New("tray unavailable in headless host")
		}
		if tray.enabled() && !tray.Supported(runtime.GOOS, os.Getenv) {
			return 1, errors.New("desktop tray requires a graphical session")
		}
	}
	if !options.explicitProfile {
		if err := node.MigrateLegacyProfile(ctx, config.Identity.LegacyProfile, options.Profile); err != nil {
			return 1, err
		}
	}
	closeLogs, logErr := logging.Install(options.Profile, "host")
	if logErr != nil {
		_, _ = fmt.Fprintln(config.Stderr, config.Identity.HostRelease.Package().Binary()+": continuing without a diagnostic log:", logErr)
	} else {
		defer closeLogs()
	}
	execution, err := node.StartWithOptions(ctx, options.Profile, node.Options{
		Headless:        true,
		MCP:             &mcp.Options{Warm: true},
		Network:         &options.Network,
		LocalModels:     localmodels.Options{Capabilities: node.LocalModelCapabilities()},
		Telemetry:       telemetry.Options{Product: config.Identity.ID, Version: config.Identity.Version, Application: "host", Lookup: options.Environment},
		HostRelease:     config.Identity.HostRelease,
		ProductID:       config.Identity.ID,
		SoftwareVersion: config.Identity.Version,
		Assembly:        config.Assembly,
	})
	if err != nil {
		return 1, err
	}
	// Only the owner of the profile may consume or truncate its crash trace.
	if logErr == nil {
		crash, catchErr := telemetry.CatchCrashes(filepath.Join(logging.Directory(), "host"))
		if catchErr != nil {
			_, _ = fmt.Fprintln(config.Stderr, "Host crash traces:", catchErr)
		} else {
			defer debug.SetCrashOutput(nil, debug.CrashOptions{})
		}
		execution.Telemetry().ReportCrash(crash)
	}
	result := serve(ctx, execution, options, config, tray)
	// Restore default signals so another interrupt ends a stuck shutdown.
	restoreSignals()
	shutdown := execution.Stop(context.Background())
	if result != nil {
		if shutdown != nil {
			_, _ = fmt.Fprintln(config.Stderr, "Host shutdown failed: "+shutdown.Error())
		}
		return 1, result
	}
	if shutdown != nil {
		return 1, shutdown
	}
	_, err = fmt.Fprintln(config.Stdout, "Node stopped")
	return 0, err
}

func serve(ctx context.Context, execution *node.Node, options ServiceOptions, config Options, tray *Tray) error {
	endpoint := execution.Link()
	if err := endpoint.Online(ctx); err != nil {
		return err
	}
	if _, err := execution.Snapshot(ctx); err != nil {
		return err
	}
	scoped, cancel := context.WithCancel(ctx)
	var owners sync.WaitGroup
	defer func() { cancel(); owners.Wait() }()
	failures := make(chan error, 1)
	start := func(action func() error) {
		owners.Add(1)
		go func() {
			defer owners.Done()
			if err := action(); err != nil && scoped.Err() == nil {
				select {
				case failures <- err:
				default:
				}
			}
		}()
	}
	if runtime.GOOS != "windows" {
		transport := link.NewLocal(execution.ID(), execution.ID(), execution)
		control, err := Listen(options.Profile, endpoint, transport)
		if err != nil {
			return err
		}
		defer control.Close()
		start(func() error { return control.Serve(scoped) })
	}
	address, err := endpoint.Address(ctx)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(address)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(config.Stdout, "Node ready: %s (only paired peers are authorized)\nLink address: %s\n", options.Profile, encoded); err != nil {
		return err
	}
	if options.Bootstrap {
		start(func() error { return Bootstrap(scoped, options.Profile, endpoint) })
	}
	if shouldRunTray(options, tray) {
		uiCtx, stopUI := context.WithCancel(ctx)
		defer stopUI()
		var (
			failureMu sync.Mutex
			bgErr     error
		)
		go func() {
			select {
			case <-uiCtx.Done():
			case err := <-failures:
				failureMu.Lock()
				bgErr = err
				failureMu.Unlock()
				stopUI()
			}
		}()
		uiErr := tray.Run(uiCtx, config.Identity, options.Profile, options.explicitProfile, execution)
		failureMu.Lock()
		defer failureMu.Unlock()
		if bgErr != nil {
			return bgErr
		}
		return uiErr
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-failures:
		return err
	}
}

func shouldRunTray(options ServiceOptions, tray *Tray) bool {
	if !tray.enabled() {
		return false
	}
	if options.Tray != nil {
		return *options.Tray
	}
	return tray.Available(runtime.GOOS, os.Getenv)
}
