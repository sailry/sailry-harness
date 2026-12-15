package hostctl

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const shareUsage = `Usage: sailry share [--relay current|auto|direct|<preset-id>|<address>] [--data-dir <profile>] [--pairing-service <HTTPS origin>]

Run on the Host and enter the six-digit code in Desktop under Settings > Devices > Add.
Without --relay, a terminal prompts for a relay and scripts keep the current network.
Auto saves the fastest responding preset. Direct disables relays. Network changes persist.
Use the Host tray on Windows.`

type shareRequest struct {
	Version uint8           `json:"version"`
	Command string          `json:"command"`
	Origin  string          `json:"origin"`
	Target  protocol.NodeID `json:"target"`
}

// The Host owns the invitation. Disconnecting the CLI cancels the session
// through the control connection's context. Tickets stay inside the Host.
func serveShare(ctx context.Context, line []byte, writer io.Writer, endpoint *link.Link, transport link.Transport) error {
	var request shareRequest
	if len(line) > 8192 || protocol.DecodeObject(line, &request, []string{"version", "command", "origin", "target"}, true) != nil ||
		request.Version != 1 || request.Command != "share" || validateOrigin(request.Origin) != nil {
		return errors.New("invalid Host sharing request")
	}
	if endpoint == nil || transport == nil || transport.Target() != request.Target {
		return writeLine(writer, link.ShareState{Kind: "failed", Fault: &protocol.Fault{Code: protocol.ErrorCodeWrongTarget, Message: "Host changed. Run sailry share again."}}, 8192)
	}
	session, err := endpoint.ShareForRole(ctx, request.Origin, link.PairingHost)
	if err != nil {
		return writeLine(writer, link.ShareState{Kind: "failed", Fault: asFault(err)}, 8192)
	}
	defer session.Close()
	for {
		state, err := session.Next(ctx)
		if err != nil {
			return writeLine(writer, link.ShareState{Kind: "failed", Fault: asFault(err)}, 8192)
		}
		if err := writeLine(writer, state, 8192); err != nil {
			return err
		}
		if state.Kind == "paired" || state.Kind == "closed" {
			return nil
		}
	}
}

func runShare(ctx context.Context, args []string, input *bufio.Reader, interactive bool, stdout, stderr io.Writer, defaultProfile string) error {
	flags := flag.NewFlagSet("share", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stdout, shareUsage) }
	profile := flags.String("data-dir", "", "Host profile directory")
	origin := flags.String("pairing-service", link.DefaultPairingService, "Pairing service origin")
	relay := flags.String("relay", "", "Relay selection")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New(shareUsage)
	}
	if err := validateOrigin(*origin); err != nil {
		return err
	}
	if *profile == "" {
		var err error
		*profile, err = resolveProfile(defaultProfile)
		if err != nil {
			return err
		}
	} else if !filepath.IsAbs(*profile) {
		return errors.New("--data-dir must be an absolute path")
	}
	if !link.RemoteAvailable {
		return errors.New("this Host build does not include remote connections")
	}
	if runtime.GOOS == "windows" {
		return errors.New("use Share in the Host tray on Windows")
	}
	transport, err := Connect(ctx, *profile)
	if err != nil {
		return fmt.Errorf("cannot connect to Host. Run sailry start first: %w", err)
	}
	controller := client.New(transport)
	defer controller.Close()
	if *relay == "" && !interactive {
		*relay = "current"
	}
	if *relay != "current" {
		if err := selectShareRelay(ctx, controller, *relay, input, stdout); err != nil {
			if errors.Is(err, errShareQuit) {
				return nil
			}
			return err
		}
	}
	connection, err := connectControl(ctx, *profile)
	if err != nil {
		return err
	}
	defer connection.Close()
	stop := context.AfterFunc(ctx, func() { _ = connection.Close() })
	defer stop()
	if err := writeLine(connection, shareRequest{Version: 1, Command: "share", Origin: *origin, Target: transport.Target()}, 8192); err != nil {
		return err
	}
	return showShare(ctx, bufio.NewReader(connection), stdout, stderr)
}

func showShare(ctx context.Context, reader *bufio.Reader, stdout, stderr io.Writer) error {
	if _, err := fmt.Fprintln(stdout, "Enter the code in Desktop under Settings > Devices > Add. Codes refresh automatically. Press Ctrl+C to stop."); err != nil {
		return err
	}
	for {
		line, err := readLine(reader, 8192)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("Host stopped sharing. Check the Host version and service status: %w", err)
		}
		var state link.ShareState
		if err := json.Unmarshal(line, &state); err != nil {
			return err
		}
		switch state.Kind {
		case "preparing":
			continue
		case "ready":
			if len(state.Code) != 6 || strings.Trim(state.Code, "0123456789") != "" || state.ExpiresAtMS == 0 {
				return errors.New("invalid Host pairing code")
			}
			_, err = fmt.Fprintf(stdout, "Pairing code: %s (expires at %s)\n", state.Code, time.UnixMilli(int64(state.ExpiresAtMS)).Format("15:04:05 MST"))
		case "retrying":
			_, err = fmt.Fprintf(stderr, "Pairing service: %v\n", state.Fault)
		case "paired":
			_, err = fmt.Fprintln(stdout, "Desktop connected.")
			return err
		case "closed":
			return errors.New("Host sharing ended before pairing")
		default:
			if state.Fault != nil {
				return state.Fault
			}
			return errors.New("invalid Host sharing response")
		}
		if err != nil {
			return err
		}
	}
}
