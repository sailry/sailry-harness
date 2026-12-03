package hostctl

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"

	"github.com/sailry/sailry-harness/internal/core"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const ServiceUsage = "Usage: sailry serve [--data-dir <absolute private directory>] [--bind <IP:port> | --internet | --relay <libp2p multiaddr> ...] [--bootstrap] [--tray | --headless] [--telemetry on|off]\nDefaults to ~/.sailry-go and loopback. Without a saved selection, --internet listens directly. No interactive Agent. Pairing is opt-in."

type ServiceOptions struct {
	Profile         string
	explicitProfile bool
	Network         link.NetworkScope
	Bootstrap       bool
	Tray            *bool
	Telemetry       *bool
}

// Environment reads the process environment for the Node's telemetry. The
// `--telemetry off` choice answers as the environment opt-out; `on` adds
// nothing, so an environment opt-out and the saved preference keep precedence.
func (options ServiceOptions) Environment(name string) string {
	if name == "SAILRY_TELEMETRY" && options.Telemetry != nil && !*options.Telemetry {
		return "off"
	}
	return os.Getenv(name)
}

func ParseService(args []string) (ServiceOptions, bool, error) {
	return parseService(args, "")
}

func parseService(args []string, profile string) (ServiceOptions, bool, error) {
	options := ServiceOptions{Network: link.NetworkScope{Bind: "127.0.0.1:0"}}
	if len(args) != 0 && (args[0] == "--help" || args[0] == "-h") {
		if len(args) != 1 {
			return options, false, errors.New("--help cannot be combined with other options")
		}
		return options, true, nil
	}
	seen := map[string]bool{}
	for index := 0; index < len(args); index++ {
		flag := args[index]
		if seen[flag] && flag != "--relay" {
			return options, false, errors.New("unknown or repeated option; use --help for usage")
		}
		seen[flag] = true
		switch flag {
		case "--internet":
			options.Network.Internet = true
		case "--bootstrap":
			options.Bootstrap = true
		case "--tray":
			enabled := true
			options.Tray = &enabled
		case "--headless":
			enabled := false
			options.Tray = &enabled
		case "--data-dir", "--bind", "--relay", "--telemetry":
			if index+1 == len(args) {
				return options, false, errors.New(flag + " requires a value")
			}
			index++
			value := args[index]
			switch flag {
			case "--data-dir":
				if !filepath.IsAbs(value) {
					return options, false, errors.New("--data-dir must be an absolute path")
				}
				options.Profile = value
				options.explicitProfile = true
			case "--bind":
				if _, err := netip.ParseAddrPort(value); err != nil {
					return options, false, errors.New("--bind requires a valid IP:port address")
				}
				options.Network.Bind = value
			case "--relay":
				options.Network.Relays = append(options.Network.Relays, value)
			case "--telemetry":
				if value != "on" && value != "off" {
					return options, false, errors.New("--telemetry requires on or off")
				}
				enabled := value == "on"
				options.Telemetry = &enabled
			}
		default:
			return options, false, errors.New("unknown or repeated option; use --help for usage")
		}
	}
	if seen["--tray"] && seen["--headless"] {
		return options, false, errors.New("choose only one of --tray or --headless")
	}
	if seen["--bind"] && (options.Network.Internet || len(options.Network.Relays) > 0) || options.Network.Internet && len(options.Network.Relays) > 0 {
		return options, false, errors.New("choose only one of --bind, --internet or --relay")
	}
	if seen["--tray"] && !seen["--bind"] && !options.Network.Internet && len(options.Network.Relays) == 0 {
		options.Network.Internet = true
	}
	if len(options.Network.Relays) > 0 {
		relays, err := link.NetworkRelayURLs(context.Background(), protocol.NetworkSelection{
			Kind: "custom", Data: protocol.NetworkSelectionCustomPayload{Relays: options.Network.Relays},
		})
		if err != nil {
			return options, false, fmt.Errorf("--relay: %w", err)
		}
		options.Network.Relays = relays
	}
	if options.Network.Internet || len(options.Network.Relays) > 0 {
		options.Network.Bind = ""
	}
	if options.Profile == "" {
		var err error
		options.Profile, err = resolveProfile(profile)
		if err != nil {
			return options, false, err
		}
	}
	return options, false, nil
}

func resolveProfile(profile string) (string, error) {
	if profile == "" {
		return core.DefaultDataDir()
	}
	return identity.ResolveProfile(profile)
}

func validateOrigin(origin string) error {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Path != "" && parsed.Path != "/" {
		return errors.New("invalid pairing service origin")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme == "http" {
		// Link accepts plain HTTP only for a loopback address literal, which
		// needs no name resolution.
		if ip := net.ParseIP(parsed.Hostname()); ip != nil && ip.IsLoopback() {
			return nil
		}
	}
	return errors.New("pairing service requires HTTPS or loopback HTTP")
}
