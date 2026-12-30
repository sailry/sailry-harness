package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	wire "github.com/coder/acp-go-sdk"
	"github.com/sailry/sailry-harness/sdk/runtime"
)

// Use both sides of the ACP codec so these tests also cover wire ordering,
// cancellation notifications and the shape of the negotiated capabilities.
type agent struct {
	wire.Agent
	conn                      *wire.AgentSideConnection
	init                      wire.InitializeResponse
	prompt                    func(context.Context, wire.PromptRequest) (wire.PromptResponse, error)
	sessions, changes, logins atomic.Int32
	cancelled, closed         chan wire.SessionId
	duplicate                 bool
}

func newAgent() *agent {
	a := &agent{
		init: wire.InitializeResponse{
			ProtocolVersion: wire.ProtocolVersionNumber,
			AuthMethods:     []wire.AuthMethod{{Agent: &wire.AuthMethodAgent{Id: "login", Name: "Login"}}},
		},
		cancelled: make(chan wire.SessionId, 4),
		closed:    make(chan wire.SessionId, 4),
	}
	a.init.AgentCapabilities.SessionCapabilities.Close = &wire.SessionCloseCapabilities{}
	return a
}

func (a *agent) Initialize(_ context.Context, p wire.InitializeRequest) (wire.InitializeResponse, error) {
	caps := p.ClientCapabilities
	if caps.Fs.ReadTextFile || caps.Fs.WriteTextFile || caps.Terminal || p.ProtocolVersion != wire.ProtocolVersionNumber {
		return wire.InitializeResponse{}, errors.New("unexpected handshake")
	}
	return a.init, nil
}
func (a *agent) Authenticate(_ context.Context, p wire.AuthenticateRequest) (wire.AuthenticateResponse, error) {
	if p.MethodId != "login" {
		return wire.AuthenticateResponse{}, errors.New("unexpected login method")
	}
	a.logins.Add(1)
	return wire.AuthenticateResponse{}, nil
}
func models(current wire.SessionConfigValueId) []wire.SessionConfigOption {
	option := wire.NewSessionConfigOptionSelect(current, wire.SessionConfigSelectOptions{
		Grouped: &wire.SessionConfigSelectOptionsGrouped{{Group: "g", Name: "Available", Options: []wire.SessionConfigSelectOption{{Name: "Fast", Value: "fast"}, {Name: "Deep", Value: "deep"}}}},
	})
	category := wire.SessionConfigOptionCategoryModel
	option.Select.Id, option.Select.Name, option.Select.Category = "engine", "Model", &category
	return []wire.SessionConfigOption{option}
}
func (a *agent) NewSession(_ context.Context, p wire.NewSessionRequest) (wire.NewSessionResponse, error) {
	if p.Cwd != "/example" || len(p.McpServers) != 0 {
		return wire.NewSessionResponse{}, errors.New("unexpected cwd or MCP servers")
	}
	n := a.sessions.Add(1)
	if a.duplicate {
		n = 1
	}
	return wire.NewSessionResponse{SessionId: wire.SessionId(fmt.Sprintf("r%d", n)), ConfigOptions: models("fast")}, nil
}
func (a *agent) SetSessionConfigOption(_ context.Context, p wire.SetSessionConfigOptionRequest) (wire.SetSessionConfigOptionResponse, error) {
	v := p.ValueId
	if v == nil || v.SessionId != "r1" || v.ConfigId != "engine" || v.Value != "deep" {
		return wire.SetSessionConfigOptionResponse{}, errors.New("unexpected model request")
	}
	a.changes.Add(1)
	return wire.SetSessionConfigOptionResponse{ConfigOptions: models(v.Value)}, nil
}
func (a *agent) Prompt(ctx context.Context, p wire.PromptRequest) (wire.PromptResponse, error) {
	if a.prompt != nil {
		return a.prompt(ctx, p)
	}
	return end, a.send(ctx, p.SessionId, wire.UpdateAgentMessageText(string(p.SessionId)+"/"+p.Prompt[0].Text.Text))
}
func (a *agent) send(ctx context.Context, id wire.SessionId, updates ...wire.SessionUpdate) error {
	for _, update := range updates {
		if err := a.conn.SessionUpdate(ctx, wire.SessionNotification{SessionId: id, Update: update}); err != nil {
			return err
		}
	}
	return nil
}
func (a *agent) Cancel(_ context.Context, p wire.CancelNotification) error {
	a.cancelled <- p.SessionId
	return nil
}
func (a *agent) CloseSession(_ context.Context, p wire.CloseSessionRequest) (wire.CloseSessionResponse, error) {
	a.closed <- p.SessionId
	return wire.CloseSessionResponse{}, nil
}

var end = wire.PromptResponse{StopReason: wire.StopReasonEndTurn}

func connect(t *testing.T, a *agent, opts Options) (*Client, context.Context) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	host, peer := net.Pipe()
	t.Cleanup(func() { _ = peer.Close() })
	a.conn = wire.NewAgentSideConnection(a, peer, peer)
	opts.Cwd = "/example"
	c, err := New(ctx, host, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, ctx
}

func receive[T any](t *testing.T, ctx context.Context, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-ctx.Done():
		t.Fatal("timed out waiting for agent")
		var zero T
		return zero
	}
}
func discard(runtime.Event) error { return nil }

func TestSessionModelAndOrderedEvents(t *testing.T) {
	a := newAgent()
	a.prompt = func(ctx context.Context, p wire.PromptRequest) (wire.PromptResponse, error) {
		if p.Prompt[0].Text.Text != "hello" || p.SessionId != "r1" {
			return end, errors.New("incorrect prompt")
		}
		return end, a.send(ctx, p.SessionId, wire.UpdateAgentMessageText("first"),
			wire.StartToolCall("id", "Read", wire.WithStartStatus(wire.ToolCallStatusPending)),
			wire.UpdateToolCall("id", wire.WithUpdateStatus(wire.ToolCallStatusCompleted)), wire.UpdateAgentThoughtText("plan"), wire.UpdateAgentMessageText("last"))
	}
	c, ctx := connect(t, a, Options{AuthMethod: "login"})
	req := runtime.Request{SessionID: "host", Text: "hello", Model: "missing"}
	if err := c.Run(ctx, req, discard); !errors.Is(err, ErrModel) {
		t.Fatalf("unsupported model: %v", err)
	}
	req.Model = "deep"
	for range 2 {
		var got []runtime.Event
		err := c.Run(ctx, req, func(e runtime.Event) error {
			if e.Kind != runtime.Text && !json.Valid(e.Data) {
				t.Errorf("missing event data on %q", e.Kind)
			}
			e.Data = nil
			got = append(got, e)
			return nil
		})
		want := []runtime.Event{{Kind: runtime.Text, Text: "first"}, {Kind: runtime.Tool, Name: "Read", ID: "id", Status: "pending"}, {Kind: runtime.Tool, ID: "id", Status: "completed"}, {Kind: runtime.Update, Name: "agent_thought_chunk"}, {Kind: runtime.Text, Text: "last"}, {Kind: runtime.Done, Status: "end_turn"}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, err %v", got, err)
		}
	}
	if a.logins.Load() != 1 || a.sessions.Load() != 1 || a.changes.Load() != 1 {
		t.Fatal("login, session or model selection repeated")
	}
}

func TestConcurrentRoutingAndCancellation(t *testing.T) {
	a := newAgent()
	started := make(chan struct{})
	a.prompt = func(ctx context.Context, p wire.PromptRequest) (wire.PromptResponse, error) {
		if p.SessionId == "r1" {
			close(started)
			<-ctx.Done()
			return wire.PromptResponse{StopReason: wire.StopReasonCancelled}, nil
		}
		if err := a.send(ctx, "r1", wire.UpdateAgentMessageText("stale")); err != nil {
			return end, err
		}
		return end, a.send(ctx, p.SessionId, wire.UpdateAgentMessageText(string(p.SessionId)))
	}
	c, ctx := connect(t, a, Options{})
	first, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, 1)
	req := runtime.Request{SessionID: "a", Text: "wait"}
	go func() { errs <- c.Run(first, req, discard) }()
	receive(t, ctx, started)
	if err := c.Run(ctx, req, discard); !errors.Is(err, ErrBusy) {
		t.Fatalf("overlap: %v", err)
	}
	check := func(id, want string) {
		t.Helper()
		var text string
		err := c.Run(ctx, runtime.Request{SessionID: id, Text: "ping"}, func(e runtime.Event) error { text += e.Text; return nil })
		if err != nil || text != want {
			t.Fatalf("session %q: text %q err %v", id, text, err)
		}
	}
	check("b", "r2")
	cancel()
	if err := receive(t, ctx, errs); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	if receive(t, ctx, a.cancelled) != "r1" || receive(t, ctx, a.closed) != "r1" {
		t.Fatal("wrong session interrupted")
	}
	check("a", "r3")
	check("b", "r2")
}

func TestPermissionPolicy(t *testing.T) {
	allow := wire.PermissionOption{OptionId: "grant", Name: "Allow once", Kind: wire.PermissionOptionKindAllowOnce}
	deny := wire.PermissionOption{OptionId: "reject", Name: "Reject once", Kind: wire.PermissionOptionKindRejectOnce}
	both := []wire.PermissionOption{allow, deny}
	for _, tc := range []struct {
		name         string
		options      []wire.PermissionOption
		choice, want wire.PermissionOptionId
		calls        int32
	}{
		{"no callback", both, "", "reject", 0},
		{"no safe default", []wire.PermissionOption{allow}, "", "", 0},
		{"explicit grant", both, "grant", "grant", 1},
		{"invalid choice", both, "other", "", 1},
		{"duplicate options", []wire.PermissionOption{allow, allow}, "grant", "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAgent()
			var calls atomic.Int32
			opts := Options{}
			if tc.choice != "" {
				opts.Permission = func(ctx context.Context, id string, r wire.RequestPermissionRequest) wire.PermissionOptionId {
					if id != "local" || r.ToolCall.ToolCallId != "tool" || ctx.Err() != nil {
						t.Errorf("bad callback: %q %+v", id, r)
					}
					calls.Add(1)
					return tc.choice
				}
			}
			request := wire.RequestPermissionRequest{SessionId: "r1", ToolCall: wire.ToolCallUpdate{ToolCallId: "tool"}, Options: tc.options}
			a.prompt = func(ctx context.Context, p wire.PromptRequest) (wire.PromptResponse, error) {
				resp, err := a.conn.RequestPermission(ctx, request)
				if err != nil {
					return end, err
				}
				if tc.want == "" {
					if resp.Outcome.Cancelled == nil {
						return end, errors.New("expected cancelled")
					}
				} else if resp.Outcome.Selected == nil || resp.Outcome.Selected.OptionId != tc.want {
					return end, errors.New("wrong selection")
				}
				return end, nil
			}
			c, ctx := connect(t, a, opts)
			if err := c.Run(ctx, runtime.Request{SessionID: "local", Text: "check"}, discard); err != nil {
				t.Fatal(err)
			}
			for _, id := range []wire.SessionId{"r1", "unknown"} {
				req := request
				req.SessionId = id
				resp, err := a.conn.RequestPermission(ctx, req)
				if err != nil || resp.Outcome.Cancelled == nil {
					t.Fatalf("permission outside prompt: %+v %v", resp, err)
				}
			}
			if calls.Load() != tc.calls {
				t.Fatalf("callback count %d", calls.Load())
			}
		})
	}
}

func TestRejectHostAccessAndDuplicateSessions(t *testing.T) {
	a := newAgent()
	a.duplicate = true
	c, ctx := connect(t, a, Options{})
	for _, id := range []string{"first", "other", "first"} {
		err := c.Run(ctx, runtime.Request{SessionID: id, Text: "check"}, discard)
		if (err == nil) != (id == "first") {
			t.Fatalf("session %q: %v", id, err)
		}
	}
	if a.logins.Load() != 0 {
		t.Fatal("unexpected login")
	}
	if _, err := a.conn.ReadTextFile(ctx, wire.ReadTextFileRequest{SessionId: "r1", Path: "/not-exposed"}); err == nil {
		t.Fatal("file access accepted")
	}
	if _, err := a.conn.CreateTerminal(ctx, wire.CreateTerminalRequest{SessionId: "r1", Command: "unexpected"}); err == nil {
		t.Fatal("terminal access accepted")
	}
}

func TestCloseAndEmitFailure(t *testing.T) {
	for _, closing := range []bool{false, true} {
		t.Run(fmt.Sprintf("close=%t", closing), func(t *testing.T) {
			a := newAgent()
			release := make(chan struct{})
			defer close(release)
			a.prompt = func(ctx context.Context, p wire.PromptRequest) (wire.PromptResponse, error) {
				if err := a.send(ctx, p.SessionId, wire.UpdateAgentMessageText("partial")); err != nil {
					return end, err
				}
				select {
				case <-ctx.Done():
				case <-release:
				}
				return end, nil
			}
			c, ctx := connect(t, a, Options{})
			req := runtime.Request{SessionID: "host", Text: "one"}
			failure := errors.New("stop")
			got := 0
			err := c.Run(ctx, req, func(e runtime.Event) error {
				got++
				if closing {
					return c.Close()
				}
				return failure
			})
			if got != 1 {
				t.Fatalf("events after interruption: %d", got)
			}
			if closing {
				if !errors.Is(err, ErrClosed) {
					t.Fatalf("close: %v", err)
				}
			} else if !errors.Is(err, failure) || receive(t, ctx, a.cancelled) != "r1" {
				t.Fatalf("emit error: %v", err)
			}
			if c.Close() != nil || !errors.Is(c.Run(ctx, req, discard), ErrClosed) {
				t.Fatal("expected idempotent shutdown")
			}
		})
	}
}

func TestFailedHandshake(t *testing.T) {
	for _, version := range []bool{false, true} {
		a := newAgent()
		method := "unknown"
		if version {
			method = "login"
			a.init.ProtocolVersion++
		}
		host, peer := net.Pipe()
		t.Cleanup(func() { _ = peer.Close() })
		conn := wire.NewAgentSideConnection(a, peer, peer)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		t.Cleanup(cancel)
		c, err := New(ctx, host, Options{Cwd: "/example", AuthMethod: method})
		if c != nil || err == nil || a.logins.Load() != 0 {
			t.Fatal("unsafe handshake")
		}
		receive(t, ctx, conn.Done())
	}
}

func TestIndependentEventConsumers(t *testing.T) {
	a := newAgent()
	a.prompt = func(ctx context.Context, p wire.PromptRequest) (wire.PromptResponse, error) {
		u := wire.UpdateAgentMessageText(string(p.SessionId))
		return end, a.send(ctx, p.SessionId, u, u, u)
	}
	c, ctx := connect(t, a, Options{})
	blocked := make(chan struct{})
	resume := make(chan struct{})
	errs := make(chan error, 1)
	go func() {
		var text string
		err := c.Run(ctx, runtime.Request{SessionID: "first", Text: "one"}, func(e runtime.Event) error {
			if text == "" {
				close(blocked)
				select {
				case <-resume:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			text += e.Text
			return nil
		})
		if err == nil && text != "r1r1r1" {
			err = fmt.Errorf("wrong first events %q", text)
		}
		errs <- err
	}()
	receive(t, ctx, blocked)
	var text string
	err := c.Run(ctx, runtime.Request{SessionID: "second", Text: "two"}, func(e runtime.Event) error { text += e.Text; return nil })
	close(resume)
	if err != nil || text != "r2r2r2" {
		t.Fatalf("second session: %q %v", text, err)
	}
	if err := receive(t, ctx, errs); err != nil {
		t.Fatal(err)
	}
}

type blockedTransport struct {
	net.Conn
	started chan struct{}
	closes  atomic.Int32
}

func (b *blockedTransport) Write(p []byte) (int, error) {
	select {
	case <-b.started:
	default:
		close(b.started)
	}
	return b.Conn.Write(p)
}
func (b *blockedTransport) Close() error {
	b.closes.Add(1)
	return b.Conn.Close()
}

func TestCancelBlockedHandshake(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	host, peer := net.Pipe()
	defer peer.Close()
	transport := &blockedTransport{Conn: host, started: make(chan struct{})}
	init, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := New(init, transport, Options{Cwd: "/example"}); result <- err }()
	receive(t, ctx, transport.started)
	cancel()
	if err := receive(t, ctx, result); !errors.Is(err, context.Canceled) || transport.closes.Load() != 1 {
		t.Fatalf("got %v, closed %d times", err, transport.closes.Load())
	}
}

func TestPermissionCancelledWithTurn(t *testing.T) {
	a := newAgent()
	a.prompt = func(ctx context.Context, p wire.PromptRequest) (wire.PromptResponse, error) {
		_, err := a.conn.RequestPermission(ctx, wire.RequestPermissionRequest{SessionId: p.SessionId, ToolCall: wire.ToolCallUpdate{ToolCallId: "t"}, Options: []wire.PermissionOption{{Kind: wire.PermissionOptionKindAllowOnce, OptionId: "yes", Name: "Yes"}}})
		return end, err
	}
	started, stopped := make(chan struct{}), make(chan struct{})
	c, ctx := connect(t, a, Options{Permission: func(ctx context.Context, _ string, _ wire.RequestPermissionRequest) wire.PermissionOptionId {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ""
	}})
	prompt, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- c.Run(prompt, runtime.Request{SessionID: "local", Text: "one"}, discard) }()
	receive(t, ctx, started)
	cancel()
	if err := receive(t, ctx, result); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	receive(t, ctx, stopped)
}

func TestRemoteConfigChangeAppliesToNextTurn(t *testing.T) {
	a := newAgent()
	a.prompt = func(ctx context.Context, p wire.PromptRequest) (wire.PromptResponse, error) {
		config := wire.NewSessionConfigOptionSelect("deep", wire.SessionConfigSelectOptions{
			Ungrouped: &wire.SessionConfigSelectOptionsUngrouped{{Name: "Deep", Value: "deep"}},
		})
		config.Select.Id, config.Select.Name = "model", "Model"
		update := wire.SessionUpdate{ConfigOptionUpdate: &wire.SessionConfigOptionUpdate{ConfigOptions: []wire.SessionConfigOption{config}}}
		return end, a.send(ctx, p.SessionId, update)
	}
	c, ctx := connect(t, a, Options{})
	req := runtime.Request{SessionID: "local", Text: "choose", Model: "fast"}
	if err := c.Run(ctx, req, discard); err != nil {
		t.Fatal(err)
	}
	if err := c.Run(ctx, req, discard); !errors.Is(err, ErrModel) {
		t.Fatalf("retired model accepted: %v", err)
	}
	req.Model = "deep"
	if err := c.Run(ctx, req, discard); err != nil || a.changes.Load() != 0 {
		t.Fatalf("remote selection ignored: %v", err)
	}
}

type mcpCapturingAgent struct {
	agent
	gotReq wire.NewSessionRequest
}

func (a *mcpCapturingAgent) NewSession(_ context.Context, p wire.NewSessionRequest) (wire.NewSessionResponse, error) {
	a.gotReq = p
	n := a.sessions.Add(1)
	return wire.NewSessionResponse{SessionId: wire.SessionId(fmt.Sprintf("r%d", n)), ConfigOptions: models("fast")}, nil
}

func TestNewSessionPassesMCPServersSystemMetaAndHTTPMCPCapability(t *testing.T) {
	a := &mcpCapturingAgent{agent: *newAgent()}
	a.init.AgentCapabilities.McpCapabilities.Http = true
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	host, peer := net.Pipe()
	t.Cleanup(func() { _ = peer.Close() })
	a.conn = wire.NewAgentSideConnection(a, peer, peer)
	servers := []wire.McpServer{{
		Http: &wire.McpServerHttpInline{
			Type:    "http",
			Name:    "local",
			Url:     "http://127.0.0.1:12345/mcp",
			Headers: []wire.HttpHeader{{Name: "Authorization", Value: "Bearer tok"}},
		},
	}}
	meta := map[string]any{"systemPrompt": "test instructions"}
	c, err := New(ctx, host, Options{Cwd: "/example", SystemMeta: meta})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if !c.SupportsHTTPMCP() {
		t.Fatal("expected SupportsHTTPMCP() == true")
	}
	c.SetMCPServers(servers)
	if err := c.Run(ctx, runtime.Request{SessionID: "local", Text: "hi"}, discard); err != nil {
		t.Fatal(err)
	}
	if len(a.gotReq.McpServers) != 1 || a.gotReq.McpServers[0].Http == nil || a.gotReq.McpServers[0].Http.Name != "local" {
		t.Fatalf("unexpected McpServers: %+v", a.gotReq.McpServers)
	}
	if got := a.gotReq.Meta["systemPrompt"]; got != "test instructions" {
		t.Fatalf("unexpected Meta: %+v", a.gotReq.Meta)
	}
}

func TestRequestPermissionHydratesToolCallContext(t *testing.T) {
	a := newAgent()
	var gotReq wire.RequestPermissionRequest
	opts := Options{
		Permission: func(_ context.Context, _ string, r wire.RequestPermissionRequest) wire.PermissionOptionId {
			gotReq = r
			return "allow_once"
		},
	}
	a.prompt = func(ctx context.Context, p wire.PromptRequest) (wire.PromptResponse, error) {
		if err := a.conn.SessionUpdate(ctx, wire.SessionNotification{
			SessionId: p.SessionId,
			Update: wire.SessionUpdate{
				ToolCall: &wire.SessionUpdateToolCall{
					SessionUpdate: "tool_call",
					ToolCallId:    "tc-hydrate",
					Title:         "local: ping",
					Status:        wire.ToolCallStatusInProgress,
					RawInput:      map[string]any{"server": "local", "tool": "ping"},
					Meta:          map[string]any{"is_mcp_tool_call": true},
				},
			},
		}); err != nil {
			return end, err
		}
		resp, err := a.conn.RequestPermission(ctx, wire.RequestPermissionRequest{
			SessionId: p.SessionId,
			ToolCall:  wire.ToolCallUpdate{ToolCallId: "tc-hydrate"},
			Options: []wire.PermissionOption{
				{OptionId: "allow_once", Name: "Allow", Kind: wire.PermissionOptionKindAllowOnce},
				{OptionId: "cancel", Name: "Cancel", Kind: wire.PermissionOptionKindRejectOnce},
			},
		})
		if err != nil {
			return end, err
		}
		if resp.Outcome.Selected == nil || resp.Outcome.Selected.OptionId != "allow_once" {
			return end, errors.New("expected allow_once")
		}
		return end, nil
	}
	c, ctx := connect(t, a, opts)
	if err := c.Run(ctx, runtime.Request{SessionID: "local", Text: "check"}, discard); err != nil {
		t.Fatal(err)
	}
	if gotReq.ToolCall.Title == nil || *gotReq.ToolCall.Title != "local: ping" {
		t.Fatalf("expected hydrated Title, got %+v", gotReq.ToolCall.Title)
	}
	rawIn, ok := gotReq.ToolCall.RawInput.(map[string]any)
	if !ok || rawIn["server"] != "local" || rawIn["tool"] != "ping" {
		t.Fatalf("expected hydrated RawInput, got %#v", gotReq.ToolCall.RawInput)
	}
	if gotReq.ToolCall.Meta["is_mcp_tool_call"] != true {
		t.Fatalf("expected hydrated Meta, got %#v", gotReq.ToolCall.Meta)
	}
}
