package mobile

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestConcurrentCallsAndClose(t *testing.T) {
	r := New()
	defer r.Close()
	var group sync.WaitGroup
	for range 40 {
		group.Go(func() {
			var obj struct {
				ID uint64 `json:"handle,string"`
			}
			if err := r.Call(t.Context(), 0, "new", map[string]string{"kind": "digest"}, &obj); err != nil || obj.ID == 0 {
				t.Errorf("create = %d, %v", obj.ID, err)
				return
			}
			var rev string
			if err := r.Call(t.Context(), obj.ID, "revision", nil, &rev); err != nil || len(rev) != 64 {
				t.Errorf("revision = %q, %v", rev, err)
			}
			if err := r.Call(t.Context(), obj.ID, "close", nil, nil); err != nil {
				t.Error(err)
			}
			var fault *Fault
			if err := r.Call(t.Context(), obj.ID, "revision", nil, nil); !errors.As(err, &fault) || fault.Code != "unavailable" {
				t.Errorf("released handle = %v", err)
			}
		})
	}
	group.Wait()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := r.Call(ctx, 0, "initialize", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled operation = %v", err)
	}
	for range 20 {
		group.Go(func() { _ = r.Call(t.Context(), 0, "initialize", nil, nil) })
		group.Go(func() { _ = r.Close() })
	}
	group.Wait()
	if err := r.Call(t.Context(), 0, "initialize", nil, nil); err == nil {
		t.Fatal("call after shutdown succeeded")
	}
	r.pending.Range(func(key, value any) bool { t.Errorf("call %v retained", key); return true })
}

// A page may close an individual controller, or dispose its whole runtime
// with the controller still open. Both paths must relinquish the profile.
func TestRuntimeReleasesController(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	args := Object{"path": filepath.Join(t.TempDir(), "controller"), "internet": false, "bind": "127.0.0.1:0"}
	var first string
	for i := range 3 {
		r := New()
		t.Cleanup(func() { _ = r.Close() })
		var controller struct {
			ID uint64 `json:"handle,string"`
		}
		if err := r.Call(ctx, 0, "open", args, &controller); err != nil || controller.ID == 0 {
			t.Fatalf("open %d: %v", i, err)
		}
		var id string
		if err := r.Call(ctx, controller.ID, "id", nil, &id); err != nil || id == "" || i > 0 && id != first {
			t.Fatalf("profile %d: missing or changed identity (%v)", i, err)
		}
		first = id
		if i == 1 {
			if err := r.Call(ctx, controller.ID, "close", nil, nil); err != nil {
				t.Fatal(err)
			}
			var fault *Fault
			if err := r.Call(ctx, controller.ID, "id", nil, nil); !errors.As(err, &fault) || fault.Code != "unavailable" {
				t.Fatalf("closed controller was still usable: %v", err)
			}
		}
		if err := r.Close(); err != nil {
			t.Fatal(err)
		}
		r.pending.Range(func(key, value any) bool { t.Errorf("controller retained call %v", key); return true })
	}
}
