package node

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/program"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

const pluginProgramTimeout = 15 * time.Second
const pluginProgramCacheTTL = 120 * time.Second

type boundedProgramOutput struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (l *boundedProgramOutput) Write(p []byte) (int, error) {
	remaining := l.limit - l.buf.Len()
	if remaining <= 0 {
		l.exceeded = true
		return len(p), nil
	}
	if len(p) > remaining {
		l.buf.Write(p[:remaining])
		l.exceeded = true
		return len(p), nil
	}
	return l.buf.Write(p)
}

func (node *Node) runPluginProgram(ctx context.Context, request protocol.Request) (protocol.Output, error) {
	if request.Plugin == nil {
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "program execution requires plugin provenance"}
	}
	input, ok := request.Command.Data.(*protocol.CommandRunPluginProgramPayload)
	if !ok || input == nil || strings.TrimSpace(input.Program) == "" {
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "declared program id is required"}
	}
	info, err := node.plugins.manager.CapturedInfo(ctx, request.Plugin.Package)
	if err != nil {
		return protocol.Output{}, err
	}
	if info.Extension == nil || !slices.Contains(info.Extension.Actions, protocol.PluginActionRunPrograms) {
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodePermissionDenied, Message: "plugin may not run programs"}
	}
	index := slices.IndexFunc(info.Extension.Programs, func(declared protocol.PluginProgramDeclaration) bool {
		return declared.ID == input.Program
	})
	if index < 0 {
		return protocol.Output{}, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "declared program is unavailable"}
	}
	declared := info.Extension.Programs[index]
	keyBody, err := json.Marshal([]any{"plugin_program", request.Plugin.Package, declared.ID})
	if err != nil {
		return protocol.Output{}, err
	}
	value, err := node.providerResourceCached(ctx, blake3.Sum256(keyBody), pluginProgramCacheTTL, func() (protocol.PluginHttpResponse, error) {
		return node.executeDeclaredProgram(ctx, declared)
	})
	if err != nil {
		return protocol.Output{}, err
	}
	return protocol.Output{Kind: "plugin_http", Data: value}, nil
}

func (node *Node) executeDeclaredProgram(ctx context.Context, declared protocol.PluginProgramDeclaration) (protocol.PluginHttpResponse, error) {
	env := node.environment.TerminalValues()
	if len(env) == 0 {
		env = os.Environ()
	}
	search := map[string]string{}
	for _, entry := range env {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if runtime.GOOS == "windows" {
			name = strings.ToUpper(name)
		}
		if name == "PATH" || name == "PATHEXT" {
			search[name] = value
		}
	}
	executable, err := program.Resolve(declared.Command, search)
	if err != nil {
		return protocol.PluginHttpResponse{}, &protocol.Fault{
			Code:    protocol.ErrorCodeNotConfigured,
			Message: "declared program command was not found in PATH",
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, pluginProgramTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, executable, declared.Args...)
	cmdEnv := slices.Clone(env)
	for key, val := range declared.Env {
		cmdEnv = append(cmdEnv, key+"="+val)
	}
	cmd.Env = cmdEnv
	stdout := &boundedProgramOutput{limit: plugins.HTTPMaxBody}
	stderr := &boundedProgramOutput{limit: plugins.HTTPMaxBody}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = 2 * time.Second
	cleanup, err := program.StartGroup(cmd)
	if err != nil {
		return protocol.PluginHttpResponse{}, &protocol.Fault{
			Code:    protocol.ErrorCodeUnavailable,
			Message: "declared program failed: " + err.Error(),
		}
	}
	defer cleanup()
	if err := cmd.Wait(); err != nil {
		msg := strings.TrimSpace(stderr.buf.String())
		if msg == "" {
			msg = err.Error()
		}
		return protocol.PluginHttpResponse{}, &protocol.Fault{
			Code:    protocol.ErrorCodeUnavailable,
			Message: "declared program failed: " + msg,
		}
	}
	if stdout.exceeded {
		return protocol.PluginHttpResponse{}, &protocol.Fault{
			Code:    protocol.ErrorCodeUnavailable,
			Message: "declared program output exceeded limit",
		}
	}
	return protocol.PluginHttpResponse{Status: http.StatusOK, Body: stdout.buf.String()}, nil
}
