// Package acp runs conversations on an external Agent Client Protocol agent.
// The host supplies an already connected, full-duplex transport. This package
// never starts a process, opens a network connection or runs the agent's tools.
package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	wire "github.com/coder/acp-go-sdk"
	"github.com/sailry/sailry-harness/sdk/runtime"
)

var (
	ErrClosed = errors.New("acp: connection closed")
	ErrBusy   = errors.New("acp: session already running")
	ErrModel  = errors.New("acp: model not offered by the agent")
)

// Options describes one connection to an agent. Use a separate connection
// for each trust boundary. ACP sessions can share an agent's credentials.
type Options struct {
	// Cwd is the absolute working directory sent to the agent on session/new.
	Cwd string
	// AuthMethod optionally selects an advertised agent-managed login.
	AuthMethod string
	// Permission receives the host session ID and the original ACP request.
	// Return exactly one advertised option ID. An absent callback, empty
	// choice or invalid option never approves a tool. Callbacks may run
	// concurrently and must return promptly when their context is cancelled.
	Permission func(context.Context, string, wire.RequestPermissionRequest) wire.PermissionOptionId
	// MCPServers optionally configures MCP servers on every new remote session.
	MCPServers []wire.McpServer
	// SystemMeta optionally attaches `_meta` fields to every session/new request.
	SystemMeta map[string]any
}

// Client multiplexes host sessions over a single negotiated ACP connection.
type Client struct {
	transport       io.ReadWriteCloser
	conn            *wire.ClientSideConnection
	opts            Options
	canClose        bool
	supportsHTTPMCP bool
	once            sync.Once
	closeErr        error

	mu     sync.Mutex
	local  map[string]*session
	remote map[wire.SessionId]*session
}

var _ runtime.Runtime = (*Client)(nil)

// session state is protected by Client.mu. Each live turn exclusively owns
// its session, including creation and any model change before prompting.
type session struct {
	id        wire.SessionId
	config    []wire.SessionConfigOption
	active    *turn
	toolCalls map[wire.ToolCallId]wire.SessionUpdateToolCall
}

type turn struct {
	local     string
	ctx       context.Context
	cancel    context.CancelFunc
	events    chan message
	prompting bool
}

type message struct {
	update   *wire.SessionUpdate
	response wire.PromptResponse
	err      error
}

// New takes ownership of transport even on initialization failure. Close
// must unblock pending reads and writes. The context bounds initialization
// only. The returned client stays connected until closed or disconnected.
func New(ctx context.Context, transport io.ReadWriteCloser, opts Options) (*Client, error) {
	if transport == nil {
		return nil, errors.New("acp: missing transport")
	}
	c := &Client{transport: transport, opts: opts, local: make(map[string]*session), remote: make(map[wire.SessionId]*session)}
	if !filepath.IsAbs(opts.Cwd) {
		_ = c.Close()
		return nil, errors.New("acp: an absolute working directory is required")
	}
	if err := ctx.Err(); err != nil {
		_ = c.Close()
		return nil, err
	}
	c.conn = wire.NewClientSideConnection(callbacks{c}, transport, transport)
	// The SDK's writes are synchronous, including the initial handshake.
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	err := c.initialize(ctx)
	stop()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	go func() { <-c.conn.Done(); _ = c.Close() }()
	return c, nil
}

func (c *Client) initialize(ctx context.Context) error {
	info, err := c.conn.Initialize(ctx, wire.InitializeRequest{
		ProtocolVersion: wire.ProtocolVersionNumber,
		ClientInfo:      &wire.Implementation{Name: "sailry-runtime", Version: "1"},
	})
	if err != nil {
		return fmt.Errorf("acp: initialize: %w", err)
	}
	if info.ProtocolVersion != wire.ProtocolVersionNumber {
		return fmt.Errorf("acp: unsupported protocol version %d", info.ProtocolVersion)
	}
	c.canClose = info.AgentCapabilities.SessionCapabilities.Close != nil
	c.supportsHTTPMCP = info.AgentCapabilities.McpCapabilities.Http
	if c.opts.AuthMethod == "" {
		return nil
	}
	for _, method := range info.AuthMethods {
		if method.Agent != nil && method.Agent.Id == c.opts.AuthMethod {
			_, err := c.conn.Authenticate(ctx, wire.AuthenticateRequest{MethodId: c.opts.AuthMethod})
			return err
		}
	}
	return errors.New("acp: agent did not advertise the requested login method")
}

// SupportsHTTPMCP reports whether the connected agent advertised HTTP MCP support.
func (c *Client) SupportsHTTPMCP() bool {
	return c.supportsHTTPMCP
}

// SetMCPServers updates the MCP server definitions passed on subsequent new
// remote sessions, letting hosts inspect SupportsHTTPMCP after New before Run.
func (c *Client) SetMCPServers(servers []wire.McpServer) {
	c.mu.Lock()
	c.opts.MCPServers = slices.Clone(servers)
	c.mu.Unlock()
}

// Close interrupts live turns and releases the transport exactly once.
func (c *Client) Close() error {
	c.once.Do(func() {
		c.mu.Lock()
		for _, s := range c.local {
			if s.active != nil {
				s.active.cancel()
			}
		}
		c.local = nil
		c.remote = nil
		c.mu.Unlock()
		c.closeErr = c.transport.Close()
	})
	return c.closeErr
}

// Run streams one prompt. Distinct host sessions may run concurrently.
// Same-session overlap returns ErrBusy. An interrupted prompt retires that
// remote session so delayed updates cannot reach the next turn.
func (c *Client) Run(ctx context.Context, req runtime.Request, emit runtime.Emit) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(req.SessionID) == "" || req.Text == "" || emit == nil {
		return errors.New("acp: session ID, text and event receiver are required")
	}
	c.mu.Lock()
	if c.local == nil {
		c.mu.Unlock()
		return ErrClosed
	}
	s := c.local[req.SessionID]
	if s == nil {
		s = &session{}
		c.local[req.SessionID] = s
	}
	if s.active != nil {
		c.mu.Unlock()
		return ErrBusy
	}
	live, cancel := context.WithCancel(ctx)
	t := &turn{local: req.SessionID, ctx: live, cancel: cancel, events: make(chan message, 8)}
	s.active = t
	c.mu.Unlock()
	finished := make(chan struct{})
	defer func() {
		c.mu.Lock()
		if s.id == "" || live.Err() != nil {
			delete(c.local, t.local)
			if s.id != "" && c.remote != nil {
				// Keep the ID reserved until the agent confirms closure.
				c.remote[s.id] = nil
				if c.canClose {
					go func() {
						// The SDK sends session/cancel before returning from Prompt.
						<-finished
						c.closeRemote(s.id)
					}()
				}
			}
		}
		s.active = nil
		s.toolCalls = nil
		cancel()
		c.mu.Unlock()
	}()

	// The SDK waits for all preceding notifications before returning a
	// response. Queue both in the same bounded channel to preserve order
	// while accommodating short bursts without stalling other sessions.
	go func() {
		defer close(finished)
		response, err := c.prompt(t, s, req)
		select {
		case t.events <- message{response: response, err: err}:
		case <-live.Done():
		}
	}()
	for live.Err() == nil {
		select {
		case <-live.Done():
		case m := <-t.events:
			if live.Err() != nil {
				break
			}
			if m.update == nil {
				return m.complete(emit)
			}
			event, err := eventFor(*m.update)
			if err == nil {
				err = emit(event)
			}
			if err != nil {
				cancel()
				return err
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return ErrClosed
}

func (m message) complete(emit runtime.Emit) error {
	if m.err != nil {
		return m.err
	}
	if m.response.StopReason == "" {
		return errors.New("acp: missing stop reason")
	}
	data, err := json.Marshal(m.response)
	if err != nil {
		return err
	}
	return emit(runtime.Event{Kind: runtime.Done, Status: string(m.response.StopReason), Data: data})
}

func (c *Client) prompt(t *turn, s *session, req runtime.Request) (wire.PromptResponse, error) {
	var zero wire.PromptResponse
	if err := t.ctx.Err(); err != nil {
		return zero, err
	}
	if s.id == "" {
		c.mu.Lock()
		mcpServers := slices.Clone(c.opts.MCPServers)
		sysMeta := c.opts.SystemMeta
		c.mu.Unlock()
		if mcpServers == nil {
			mcpServers = []wire.McpServer{}
		}
		newSession, err := c.conn.NewSession(t.ctx, wire.NewSessionRequest{Cwd: c.opts.Cwd, McpServers: mcpServers, Meta: sysMeta})
		if err != nil {
			return zero, err
		}
		id := newSession.SessionId
		c.mu.Lock()
		if _, duplicate := c.remote[id]; duplicate || strings.TrimSpace(string(id)) == "" {
			c.mu.Unlock()
			return zero, errors.New("acp: missing or duplicate remote session ID")
		}
		if err := t.ctx.Err(); err != nil {
			// The turn can end as the agent allocates the session.
			if c.remote != nil {
				c.remote[id] = nil
				if c.canClose {
					go c.closeRemote(id)
				}
			}
			c.mu.Unlock()
			return zero, err
		}
		s.id, s.config = id, newSession.ConfigOptions
		c.remote[id] = s
		c.mu.Unlock()
	}
	if req.Model != "" {
		if err := c.selectModel(t.ctx, s, req.Model); err != nil {
			return zero, err
		}
	}
	c.mu.Lock()
	if t.ctx.Err() != nil {
		c.mu.Unlock()
		return zero, t.ctx.Err()
	}
	t.prompting = true
	c.mu.Unlock()
	// ClientSideConnection.Prompt sends session/cancel when ctx ends.
	response, err := c.conn.Prompt(t.ctx, wire.PromptRequest{SessionId: s.id, Prompt: []wire.ContentBlock{wire.TextBlock(req.Text)}})
	c.mu.Lock()
	t.prompting = false
	c.mu.Unlock()
	return response, err
}

func (c *Client) closeRemote(id wire.SessionId) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := c.conn.CloseSession(ctx, wire.CloseSessionRequest{SessionId: id}); err == nil {
		c.mu.Lock()
		delete(c.remote, id)
		c.mu.Unlock()
	}
}
