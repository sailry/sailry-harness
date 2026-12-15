//go:build !windows

package host

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	cryptossh "golang.org/x/crypto/ssh"
)

func TestExistingPairUsesPrivateSocket(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	expected, controller := protocol.NodeID{1}, protocol.NodeID{2}
	const code = "087249"
	for _, test := range []struct {
		name          string
		host, paired  protocol.NodeID
		mode          os.FileMode
		sent, success bool
		drop          string
	}{
		{"verified", expected, controller, 0600, true, true, ""},
		{"restarting", expected, controller, 0600, true, true, "node_hello"},
		{"lost reply", expected, controller, 0600, true, false, "pair"},
		{"wrong host", protocol.NodeID{3}, controller, 0600, false, false, ""},
		{"wrong controller", expected, protocol.NodeID{3}, 0600, true, false, ""},
		{"public socket", expected, controller, 0644, false, false, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			// Keep the socket path short on macOS.
			profile, err := os.MkdirTemp("/tmp", "pair-*")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(profile)
			paths := DeploymentOptions{ProgramRoot: filepath.Join(t.TempDir(), "Host's root"), Profile: profile}
			dir := filepath.Join(paths.ProgramRoot, "python", "bin")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(python, filepath.Join(dir, "python3.12")); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(profile, "control.sock")
			listener, err := net.Listen("unix", path)
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			if err := os.Chmod(path, test.mode); err != nil {
				t.Fatal(err)
			}
			done := make(chan bool, 1)
			go func() {
				sent := false
				drop := test.drop
				defer func() { done <- sent }()
				for {
					conn, err := listener.Accept()
					if err != nil {
						return
					}
					_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
					line, _ := bufio.NewReader(conn).ReadBytes('\n')
					var request struct {
						Version               int
						Command, Origin, Code string
					}
					if err := json.Unmarshal(line, &request); err != nil || request.Version != 1 {
						t.Error("invalid control request")
					}
					switch request.Command {
					case "node_hello":
						if drop == request.Command {
							drop = ""
							break
						}
						_ = json.NewEncoder(conn).Encode(map[string]any{"version": 1, "node": test.host, "body": map[string]string{"kind": "hello"}})
					case "pair":
						if sent || request.Code != code || request.Origin != link.DefaultPairingService {
							t.Error("invalid or repeated executor pairing request")
						}
						sent = true
						if drop == request.Command {
							break
						}
						_ = json.NewEncoder(conn).Encode(protocol.Result[protocol.NodeID, protocol.Fault]{Ok: &test.paired})
					default:
						t.Error("unrecognized control request")
					}
					_ = conn.Close()
				}
			}()
			client, commands := deploymentSSHExec(t, "SSH-2.0-fixture", func(command string, channel cryptossh.Channel, request *cryptossh.Request) {
				_ = request.Reply(true, nil)
				cmd := exec.CommandContext(ctx, "sh", "-c", command)
				cmd.Stdin, cmd.Stderr = channel, io.Discard
				out, err := cmd.Output()
				if err != nil {
					deploymentSSHResult(channel, "", "", 1)
					return
				}
				deploymentSSHResult(channel, string(out), "", 0)
			})
			ok := requestExistingPair(ctx, client, paths, expected, controller, code)
			_ = listener.Close()
			sent := <-done
			if sent != test.sent || ok != test.success {
				t.Fatalf("pair sent=%v success=%v", sent, ok)
			}
			if calls := commands(); len(calls) != 1 || strings.Contains(calls[0], code) {
				t.Fatal("unexpected SSH command count or code in process arguments")
			}
		})
	}
}
