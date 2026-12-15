package host

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	cryptossh "golang.org/x/crypto/ssh"
)

// An existing service may have other controllers or no --bootstrap flag.
// Invite it as an executor, preserving its identity and existing pairings.
func pairExisting(ctx context.Context, connection *cryptossh.Client, endpoint *link.Link, paths DeploymentOptions, expected protocol.NodeID, version string) (link.EndpointAddress, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	failure := installFault(protocol.ErrorCodeOutcomeUnknown, "Host installed but pairing could not be confirmed", protocol.SSHPairingUnconfirmed)
	local, err := endpoint.Address(ctx)
	if err != nil || local.ID == expected {
		return link.EndpointAddress{}, failure
	}
	session, err := endpoint.ShareForRole(ctx, link.DefaultPairingService, link.PairingExecutor)
	if err != nil {
		return link.EndpointAddress{}, failure
	}
	defer session.Close()
	for {
		state, err := session.Next(ctx)
		if err != nil {
			return link.EndpointAddress{}, failure
		}
		if state.Kind == "preparing" || state.Kind == "retrying" {
			continue
		}
		// Never redeem a second invitation after a request could have changed trust.
		if state.Kind != "ready" || !requestExistingPair(ctx, connection, paths, expected, local.ID, state.Code) {
			return link.EndpointAddress{}, failure
		}
		break
	}
	if err := confirmUpdate(ctx, endpoint, expected, version); err != nil {
		return link.EndpointAddress{}, failure
	}
	peers, err := endpoint.Peers(ctx)
	if err == nil {
		for _, peer := range peers {
			if peer.ID == expected {
				return peer, nil
			}
		}
	}
	return link.EndpointAddress{}, failure
}

// Use the same private control request as "sailry link". Send the code only
// on SSH stdin, never in a process argument, remote file or diagnostic.
func requestExistingPair(ctx context.Context, connection *cryptossh.Client, paths DeploymentOptions, expected, controller protocol.NodeID, code string) bool {
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return false
	}
	python, err := shellQuote(paths.ProgramRoot + "/python/bin/python3.12")
	if err != nil {
		return false
	}
	script, _ := shellQuote(existingPairScript)
	body, err := json.Marshal(map[string]any{
		"profile": paths.Profile, "expected": expected,
		"request": map[string]any{"version": 1, "command": "pair", "origin": link.DefaultPairingService, "code": code},
	})
	if err != nil {
		return false
	}
	reply, err := commandSSH(ctx, connection, sshInstaller, python+" -I -c "+script, bytes.NewReader(body))
	var result protocol.Result[protocol.NodeID, protocol.Fault]
	return err == nil && protocol.DecodeAs(protocol.PeerData, []byte(reply), &result) == nil && result.Ok != nil && *result.Ok == controller
}

// Service startup can finish after the installer exits. Only the read-only
// hello is retried. Both connections must reach the same private socket.
const existingPairScript = `
import json, os, socket, stat, sys, time

args = json.load(sys.stdin)
path = os.path.join(args["profile"], "control.sock")
def exchange(request, timeout, identity=None):
    with socket.socket(socket.AF_UNIX) as conn:
        conn.settimeout(timeout)
        info = os.lstat(path)
        if not stat.S_ISSOCK(info.st_mode) or info.st_uid != os.geteuid() or info.st_mode & 0o077:
            sys.exit(1)
        if identity is not None and not os.path.samestat(info, identity):
            sys.exit(1)
        conn.connect(path)
        if not os.path.samestat(info, os.lstat(path)):
            sys.exit(1)
        conn.sendall(json.dumps(request).encode() + b"\n")
        with conn.makefile("rb") as stream:
            line = stream.readline(8193)
        if not line:
            raise ConnectionResetError
        if len(line) > 8192 or not line.endswith(b"\n"):
            sys.exit(1)
        return json.loads(line), info

deadline = time.monotonic() + 25
while True:
    try:
        hello, info = exchange({"version": 1, "command": "node_hello"}, 5)
        break
    except (FileNotFoundError, ConnectionRefusedError, ConnectionResetError, TimeoutError):
        if time.monotonic() >= deadline:
            sys.exit(1)
        time.sleep(0.25)
if hello.get("version") != 1 or hello.get("body", {}).get("kind") != "hello" or hello.get("node") != args["expected"]:
    sys.exit(1)
result, _ = exchange(args["request"], 45, info)
print(json.dumps(result))
`
