// Package loop supplies an opt-in, in-memory tool loop for embedded products.
// There are no implicit models, tools, prompts, files, or network services.
package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/sailry/sailry-harness/sdk/kernel"
	"github.com/sailry/sailry-harness/sdk/runtime"
)

var (
	ErrNoModel = errors.New("no matching model registered")
	ErrBusy    = errors.New("session already running")
	ErrClosed  = errors.New("loop closed")
	ErrDenied  = errors.New("tool call was not authorized")
	ErrLimit   = errors.New("turn step limit reached")
)

// Input is a snapshot for one model step. Returning a Call asks the host
// to authorize and execute a tool, then continue with an updated snapshot.
type Input struct {
	SessionID, Model string
	Prompts          []string
	Tools            []Definition
	Messages         []Message
}
type Message struct{ Role, Text, CallID, Name, Arguments string }
type Call struct{ ID, Name, Arguments string }
type Definition struct{ Name, Description, Schema string }
type Model func(context.Context, Input, func(string) error) (*Call, error)
type Prompt func(context.Context, runtime.Request) (string, error)

// Schema is passed to the model. Execute must validate the tool-specific
// fields, types and constraints before acting on the JSON object.
type Tool struct {
	Definition
	Execute func(context.Context, string, Call) (string, error)
}
type Options struct {
	DefaultModel string
	MaxSteps     int
	// Authorize is mandatory for all tool calls. It receives the exact
	// immutable arguments that will be passed to the tool.
	Authorize func(context.Context, runtime.Request, Call) error
}

// Module selects this loop by ID. Providers register Model, Prompt and Tool
// values using kernel.Provide. Prompt and tool IDs sort lexicographically.
func Module(id string, o Options) kernel.Module {
	if o.MaxSteps == 0 {
		o.MaxSteps = 16
	}
	m := runtime.Module(id, func(s *kernel.Scope) (runtime.Runtime, error) {
		ctx, cancel := context.WithCancel(s.Context())
		return &Loop{id: id, kit: s.Kit(), opts: o, ctx: ctx, cancel: cancel, sessions: map[string]*session{}}, nil
	})
	m.Validate = func(k *kernel.Kit) error {
		if o.MaxSteps < 1 {
			return errors.New("invalid step limit")
		}

		for _, id := range kernel.Names[Tool](k) {
			tool, _ := kernel.Lookup[Tool](k, id)
			if tool.Execute == nil || tool.Name != id || !validObject(tool.Schema) {
				return fmt.Errorf("invalid tool %q", id)
			}
		}

		return nil
	}
	return m
}

type session struct {
	history []Message
	busy    bool
}

// Loop allows independent sessions to run concurrently. Each history has
// a single writer. Close cancels and drains all turns before discarding it.
type Loop struct {
	id       string
	kit      *kernel.Kit
	opts     Options
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	sessions map[string]*session
	wg       sync.WaitGroup
}

func (l *Loop) Close() error {
	l.mu.Lock()
	l.cancel()
	l.sessions = nil
	l.mu.Unlock()
	l.wg.Wait()
	return nil
}

// Forget releases the local history once its owner no longer needs it.
func (l *Loop) Forget(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.sessions[id]; s != nil && s.busy {
		return ErrBusy
	}
	delete(l.sessions, id)
	return nil
}

func (l *Loop) Run(ctx context.Context, r runtime.Request, emit runtime.Emit) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.SessionID == "" || emit == nil {
		return errors.New("session and event sink required")
	}
	if r.Model == "" {
		r.Model = l.opts.DefaultModel
	}
	selected := runtime.BeginStep(ctx, "select", l.id)
	model, ok := kernel.Lookup[Model](l.kit, r.Model)
	if !ok || model == nil {
		selected(ErrNoModel)
		return ErrNoModel
	}
	selected(nil)
	l.mu.Lock()
	if l.ctx.Err() != nil {
		l.mu.Unlock()
		return ErrClosed
	}
	s := l.sessions[r.SessionID]
	if s == nil {
		s = &session{}
		l.sessions[r.SessionID] = s
	}
	if s.busy {
		l.mu.Unlock()
		return ErrBusy
	}
	s.busy = true
	l.wg.Add(1)
	l.mu.Unlock()
	defer func() { l.mu.Lock(); s.busy = false; l.mu.Unlock(); l.wg.Done() }()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(l.ctx, cancel)()
	in := Input{SessionID: r.SessionID, Model: r.Model}
	for _, id := range kernel.Names[Prompt](l.kit) {
		p, _ := kernel.Lookup[Prompt](l.kit, id)
		if p == nil {
			return fmt.Errorf("nil prompt %q", id)
		}
		done := runtime.BeginStep(ctx, "prompt", kernel.Owner[Prompt](l.kit, id))
		text, err := p(ctx, r)
		done(err)
		if err != nil {
			return err
		}
		if text != "" {
			in.Prompts = append(in.Prompts, text)
		}
	}
	catalog := runtime.BeginStep(ctx, "catalog", l.id)
	for _, id := range kernel.Names[Tool](l.kit) {
		t, _ := kernel.Lookup[Tool](l.kit, id)
		in.Tools = append(in.Tools, t.Definition)
	}
	catalog(nil)
	messages := append(slices.Clone(s.history), Message{Role: "user", Text: r.Text})
	seen := make(map[string]bool)
	for step := 0; step < l.opts.MaxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		snapshot := in
		snapshot.Messages = slices.Clone(messages)
		snapshot.Tools = slices.Clone(in.Tools)
		snapshot.Prompts = slices.Clone(in.Prompts)
		var reply strings.Builder
		var delivery error
		modeled := runtime.BeginStep(ctx, "model", kernel.Owner[Model](l.kit, r.Model))
		call, err := model(ctx, snapshot, func(chunk string) error {
			if delivery != nil {
				return delivery
			}
			if delivery = ctx.Err(); delivery != nil {
				return delivery
			}
			reply.WriteString(chunk)
			delivery = emit(runtime.Event{Kind: runtime.Text, Text: chunk})
			return delivery
		})
		if delivery != nil {
			modeled(delivery)
			return delivery
		}
		modeled(err)
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		msg := Message{Role: "assistant", Text: reply.String()}
		if call == nil {
			s.history = append(messages, msg)
			return emit(runtime.Event{Kind: runtime.Done, Status: "end_turn"})
		}
		c := *call
		t, ok := kernel.Lookup[Tool](l.kit, c.Name)
		if !ok || c.ID == "" || seen[c.ID] || !validObject(c.Arguments) {
			return fmt.Errorf("invalid tool call %q", c.Name)
		}
		if step+1 == l.opts.MaxSteps {
			return ErrLimit
		}
		seen[c.ID] = true
		approved := runtime.BeginStep(ctx, "authorize", l.id)
		if l.opts.Authorize == nil {
			approved(ErrDenied)
			return ErrDenied
		}
		if err := l.opts.Authorize(ctx, r, c); err != nil {
			approved(err)
			return errors.Join(ErrDenied, err)
		}
		approved(nil)
		if err := ctx.Err(); err != nil {
			return err
		}
		event := runtime.Event{Kind: runtime.Tool, ID: c.ID, Name: c.Name, Status: "running"}
		if err = emit(event); err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		executed := runtime.BeginStep(ctx, "tool", kernel.Owner[Tool](l.kit, c.Name))
		output, err := t.Execute(ctx, r.SessionID, c)
		executed(err)
		if err != nil {
			return err
		}
		msg.CallID, msg.Name, msg.Arguments = c.ID, c.Name, c.Arguments
		messages = append(messages, msg, Message{Role: "tool", Text: output, CallID: c.ID, Name: c.Name})
		// Retain a completed action even if a later model step is interrupted.
		s.history = messages
		event.Status = "completed"
		if err = emit(event); err != nil {
			return err
		}
	}
	return ErrLimit
}

func validObject(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), "{") && json.Valid([]byte(value))
}
