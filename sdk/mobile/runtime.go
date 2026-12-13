// Package mobile gives native Go clients the same controller, connections,
// observers and command settlement semantics as the mobile bridge.
package mobile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/sailry/sailry-harness/internal/mobile"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type Fault = protocol.Fault

// Runtime owns all handles returned by Call. It may be used concurrently.
type Runtime struct {
	bridge  *mobile.Runtime
	next    atomic.Uint64
	pending sync.Map
	once    sync.Once
}

func New() *Runtime {
	r := new(Runtime)
	r.bridge = mobile.New(func(id uint64, body []byte) {
		if ch, ok := r.pending.LoadAndDelete(id); ok {
			ch.(chan []byte) <- body
		}
	})
	return r
}

// Call invokes a mobile bridge method. Owner zero is the root. A successful
// creation transfers ownership even when cancellation races its completion.
// Close individual handles with "close", or close the entire runtime.
func (r *Runtime) Call(ctx context.Context, owner uint64, method string, args, dest any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var data []byte
	if args != nil {
		var err error
		data, err = json.Marshal(args)
		if err != nil {
			return err
		}
	}
	id := r.next.Add(1)
	replies := make(chan []byte, 1)
	r.pending.Store(id, replies)
	if !r.bridge.Invoke(owner, method, data, id) {
		r.pending.Delete(id)
		return errors.New("mobile runtime is closed")
	}
	// The bridge always emits one reply for an accepted call, including
	// cancelled calls. Drain it before releasing the caller's ownership.
	stop := context.AfterFunc(ctx, func() { r.bridge.Cancel(id) })
	defer stop()
	reply := <-replies
	if len(reply) > 0 && reply[0] == 0 {
		// Observers can return their already encoded view without an envelope.
		reply = reply[1:]
	} else {
		var envelope struct {
			OK    bool
			Error *Fault
			Value json.RawMessage
		}
		if err := json.Unmarshal(reply, &envelope); err != nil {
			return err
		}
		if envelope.Error != nil {
			if envelope.Error.Code == protocol.ErrorCodeCancelled && ctx.Err() != nil {
				return ctx.Err()
			}
			return envelope.Error
		}
		if !envelope.OK {
			return errors.New("invalid mobile response")
		}
		reply = envelope.Value
	}
	if dest == nil {
		return nil
	}
	// Keep sequence numbers and revisions exact when a view is decoded
	// into an untyped object and later submitted in a command.
	decoder := json.NewDecoder(bytes.NewReader(reply))
	decoder.UseNumber()
	return decoder.Decode(dest)
}

// Close cancels in-flight work and releases all handles before returning.
func (r *Runtime) Close() error {
	r.once.Do(func() { r.bridge.Close(0) })
	return nil
}
