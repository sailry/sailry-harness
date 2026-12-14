package hostctl

import (
	"context"
	"io"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/computerlaunch"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
)

type Options struct {
	Identity   identity.Desktop
	Assembly   moduleapi.Assembly
	Acceptance func(context.Context, []string) (int, error)
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
}

// Run owns process signal handling and runs the Host CLI until shutdown.
func Run(args []string, config Options, tray *Tray) (int, error) {
	computerlaunch.Trampoline()
	if tray != nil && (config.Stdin != nil || config.Stdout != nil || config.Stderr != nil) {
		tray = &Tray{}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return run(ctx, args, config, tray, cancel)
}

// RunContext leaves cancellation and signal handling with the caller.
func RunContext(ctx context.Context, args []string, config Options) (int, error) {
	computerlaunch.Trampoline()
	return run(ctx, args, config, &Tray{}, func() {})
}

// RunHeadlessContext rejects tray commands before opening the profile.
func RunHeadlessContext(ctx context.Context, args []string, config Options) (int, error) {
	computerlaunch.Trampoline()
	return run(ctx, args, config, nil, func() {})
}

func run(ctx context.Context, args []string, config Options, tray *Tray, restoreSignals func()) (int, error) {
	if config.Identity.Version != "" {
		link.SetProductVersion(config.Identity.Version)
	}
	if config.Stdin == nil {
		config.Stdin = os.Stdin
	}
	if config.Stdout == nil {
		config.Stdout = os.Stdout
	}
	if config.Stderr == nil {
		config.Stderr = os.Stderr
	}
	autoTray := tray.enabled() && (runtime.GOOS == "darwin" || runtime.GOOS == "windows") &&
		nonInteractiveGUIStdin(config.Stdin) && tray.Available(runtime.GOOS, os.Getenv)
	return RunCLI(ctx, args, config.Stdin, config.Stdout, config.Stderr, CLIHandlers{
		Identity: config.Identity,
		AutoTray: autoTray,
		Service: func(ctx context.Context, args []string) (int, error) {
			return runHostService(ctx, args, config, tray, restoreSignals)
		},
		Acceptance: config.Acceptance,
	})
}

func nonInteractiveGUIStdin(stdin io.Reader) bool {
	file, ok := stdin.(*os.File)
	if !ok || terminal(file) {
		return false
	}
	info, err := file.Stat()
	if err != nil {
		// Windows GUI launches without a console often have an invalid stdin handle.
		return true
	}
	return info.Mode()&os.ModeNamedPipe == 0 && !info.Mode().IsRegular()
}
