package hostctl

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const LinkUsage = "Usage: sailry link <desktop pairing code> [--data-dir <profile>] [--pairing-service <HTTPS origin>]"

func RunLink(ctx context.Context, args []string, stdin *bufio.Reader, interactive bool, stdout, stderr io.Writer) error {
	return runLink(ctx, args, stdin, interactive, stdout, stderr, "")
}

func runLink(ctx context.Context, args []string, stdin *bufio.Reader, interactive bool, stdout, stderr io.Writer, defaultProfile string) error {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		_, err := fmt.Fprintln(stdout, LinkUsage)
		return err
	}
	flags := flag.NewFlagSet("link", flag.ContinueOnError)
	flags.SetOutput(stderr)
	profile := flags.String("data-dir", "", "Executor profile directory")
	origin := flags.String("pairing-service", link.DefaultPairingService, "Pairing service origin")
	var code string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		code, args = args[0], args[1:]
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() == 1 && code == "" {
		code = flags.Arg(0)
	} else if flags.NArg() != 0 {
		return errors.New(LinkUsage)
	}
	if code == "" {
		if !interactive {
			return errors.New(LinkUsage)
		}
		if _, err := fmt.Fprint(stdout, "Enter the executor pairing code from your desktop: "); err != nil {
			return err
		}
		line, err := stdin.ReadString('\n')
		if err != nil {
			return err
		}
		code = strings.TrimSpace(line)
	}
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return errors.New("enter the six-digit executor pairing code from your desktop")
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
	connection, err := connectControl(ctx, *profile)
	if err != nil {
		return errors.New("executor is not running")
	}
	defer connection.Close()
	stop := context.AfterFunc(ctx, func() { _ = connection.Close() })
	defer stop()
	if err := writeLine(connection, pairRequest{Version: 1, Command: "pair", Origin: *origin, Code: code}, 8192); err != nil {
		return err
	}
	line, err := readLine(bufio.NewReader(connection), 8192)
	if err != nil {
		return err
	}
	var response protocol.Result[protocol.NodeID, protocol.Fault]
	if err := protocol.DecodeAs(protocol.PeerData, line, &response); err != nil {
		return errors.New("invalid executor pairing response")
	}
	if response.Err != nil {
		return response.Err
	}
	if response.Ok == nil {
		return errors.New("executor pairing is unconfirmed")
	}
	_, err = fmt.Fprintln(stdout, "Executor connected to desktop.")
	return err
}
