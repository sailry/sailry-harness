//go:build integration && !windows

package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/internal/shipped"
	cryptossh "golang.org/x/crypto/ssh"
)

// Use the real SSH upload and publication script with an isolated filesystem,
// a fixture identity probe and a recording service manager.
func TestSSHLocalTerminalDeployment(t *testing.T) {
	t.Parallel()
	const (
		turso   = "libturso_sync_sdk_kit.so"
		library = "libghostty-vt.so"
		notice  = "licenses/source-notices/ghostty-MIT.txt"
	)
	base := t.TempDir()
	local, tools := filepath.Join(base, "local"), filepath.Join(base, "bin")
	paths := DeploymentOptions{
		ProgramRoot: filepath.Join(base, "current"), Profile: filepath.Join(base, "profile"),
		ServicePath: filepath.Join(base, "service"), CommandPath: filepath.Join(base, "command"),
	}
	write := func(root, name, body string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	version := "Sailry Host " + link.CurrentProductVersion()
	write(local, "sailry-host", "#!/bin/sh\necho '"+version+"'\n")
	write(local, turso, "database")
	write(local, notice, "fixture terminal notice")
	write(tools, "uname", "#!/bin/sh\necho Linux\n")
	write(tools, "id", "#!/bin/sh\necho 0\n")
	write(tools, "systemctl", `#!/bin/sh
echo "$*" >> services
case "$*" in *is-active*) test ! -e fail-service;; esac
`)
	if _, err := exec.LookPath("sha256sum"); err != nil {
		write(tools, "sha256sum", "#!/bin/sh\nexec shasum -a 256 \"$@\"\n")
	}
	node := protocol.NodeID{1}
	current, err := json.Marshal(installedIdentity{Node: node, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	run := func(expected *protocol.NodeID, corrupt string) error {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		stage := t.TempDir()
		const remoteStage = "/tmp/sailry-bootstrap-fixture"
		connection, _ := deploymentSSHExec(t, "SSH-2.0-fixture", func(command string, channel cryptossh.Channel, request *cryptossh.Request) {
			_ = request.Reply(true, nil)
			body, err := io.ReadAll(channel)
			if err != nil {
				t.Error(err)
				return
			}
			switch {
			case command == stageCommand:
				deploymentSSHResult(channel, remoteStage, "", 0)
				return
			case strings.HasPrefix(command, "python3 -I - "):
				deploymentSSHResult(channel, string(current), "", 0)
				return
			case command == "rm -rf -- '"+remoteStage+"'":
				deploymentSSHResult(channel, "", "", 0)
				return
			case strings.HasPrefix(command, "umask 077; set -C; cat > '"+remoteStage+"/"):
				if corrupt != "" && strings.HasSuffix(command, "/"+corrupt+"'") {
					body = []byte("damaged upload")
				}
			case command == "sh -s":
				body = bytes.ReplaceAll(body, []byte(remoteStage), []byte(stage))
			default:
				t.Errorf("unexpected SSH command: %s", command)
				return
			}
			cmd := exec.CommandContext(ctx, "/bin/sh", "-c", strings.ReplaceAll(command, remoteStage, stage))
			cmd.Dir = base
			cmd.Env = []string{"PATH=" + tools + ":" + os.Getenv("PATH")}
			cmd.Stdin = bytes.NewReader(body)
			out, err := cmd.CombinedOutput()
			if err != nil {
				if cmd.ProcessState == nil {
					t.Error(err)
					return
				}
				deploymentSSHResult(channel, "", string(out), uint32(cmd.ProcessState.ExitCode()))
				return
			}
			deploymentSSHResult(channel, string(out), "", 0)
		})
		defer connection.Close()
		return NewInstallations(paths).installLocal(ctx, connection, node, protocol.NewRequestID(), local, "linux-amd64", turso, paths, expected, nil)
	}
	seal := func(value string) {
		t.Helper()
		write(local, library, value)
		manifest := shipped.Seal{Version: 1, Target: "linux/amd64"}
		for _, name := range []string{turso, library} {
			entry, err := shipped.Record(local, name)
			if err != nil {
				t.Fatal(err)
			}
			manifest.Files = append(manifest.Files, entry)
		}
		writeHostSeal(t, local, manifest)
	}
	check := func(root, value string) {
		t.Helper()
		for name, want := range map[string]string{library: value, notice: "fixture terminal notice"} {
			path := filepath.Join(root, name)
			if got, err := os.ReadFile(path); err != nil || string(got) != want {
				t.Fatalf("%s = %q, %v; want %q", name, got, err, want)
			}
			if stat, err := os.Stat(path); err != nil || stat.Mode().Perm() != 0o600 {
				t.Fatalf("unexpected permissions for %s: %v, %v", name, stat, err)
			}
		}
	}
	seal("terminal v1")
	if err := run(nil, ""); err != nil {
		t.Fatal(err)
	}
	check(paths.ProgramRoot, "terminal v1")
	seal("terminal v2")
	serviceLog := filepath.Join(base, "services")
	before, err := os.ReadFile(serviceLog)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{library, filepath.Base(notice)} {
		if err := run(&node, file); err == nil {
			t.Fatalf("published corrupt %s", file)
		}
		if after, err := os.ReadFile(serviceLog); err != nil || !bytes.Equal(before, after) {
			t.Fatalf("corrupt %s affected the service: %s, %v", file, after, err)
		}
		check(paths.ProgramRoot, "terminal v1")
	}
	if err := run(&node, ""); err != nil {
		t.Fatal(err)
	}
	check(paths.ProgramRoot, "terminal v2")
	check(filepath.Join(base, ".sailry-previous"), "terminal v1")
	seal("terminal v3")
	write(base, "fail-service", "fail")
	var fault *protocol.Fault
	if err := run(&node, ""); !errors.As(err, &fault) || fault.Code != protocol.ErrorCodeOutcomeUnknown {
		t.Fatalf("service failure did not return an uncertain update: %v", err)
	}
	check(paths.ProgramRoot, "terminal v2")
	check(filepath.Join(base, ".sailry-previous"), "terminal v1")
}
