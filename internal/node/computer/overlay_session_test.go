package computer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Adapt the in-process helper's fixed start name and serialize its command
// log, since Shutdown can end several cursors concurrently.
type sessionHelper struct {
	fakeHelper
	mu    sync.Mutex
	names []string
}

func (h *sessionHelper) run(ctx context.Context, launch Invocation, args []string) ([]byte, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(args) == 5 && strings.Join(args[:4], " ") == "session start --no-trace --name" {
		name := args[4]
		h.names = append(h.names, name)
		args = slices.Clone(args)
		args[4] = "sailry"
		if h.mode == "stalled" {
			h.list = fmt.Sprintf(`{"ok":true,"data":{"sessions":[
				{"session_id":"run-1","name":%q},
				{"session_id":"run-2","name":%q},
				{"session_id":"other","name":"sailry"},
				{"session_id":"previous","name":%q},
				{"session_id":"ended","name":%q,"ended_at":1},
				{"session_id":"../bad","name":%q}]}}`, name, name, h.names[0], name, name)
		}
		switch h.mode {
		case "duplicate":
			return []byte(`{"ok":true,"data":{"session_id":"run-1"}}`), true, nil
		case "missing":
			return []byte(`{"ok":true,"data":{"session_id":"absent"}}`), true, nil
		}
	}
	return h.fakeHelper.run(ctx, launch, args)
}

func newSessionOverlay(t *testing.T) (*Overlay, *sessionHelper, Invocation) {
	t.Helper()
	h := &sessionHelper{fakeHelper: fakeHelper{home: t.TempDir()}}
	return &Overlay{run: h.run}, h, Invocation{Command: "mock", Env: map[string]string{homeVariable: h.home}}
}

func TestOverlaySessionOverlap(t *testing.T) {
	o, h, launch := newSessionOverlay(t)
	const pack = "user\x00native"
	first, ok, release := o.AttachSession(pack, true, launch, "session-a")
	if !ok || first == "" || !o.Tracks(pack) {
		t.Fatal(first, h.calls)
	}
	again, ok, finish := o.AttachSession(pack, true, launch, "session-a")
	if !ok || again != first {
		t.Fatal(again, h.calls)
	}
	other, ok, done := o.AttachSession(pack, true, launch, "session-b")
	if !ok || other == first || len(h.calls) != 2 || h.names[0] == h.names[1] || strings.Contains(h.names[0], "session-a") {
		t.Fatal(other, h.names, h.calls)
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(release)
	}
	group.Wait()
	if len(h.calls) != 2 || !active(h.home, first) {
		t.Fatal(h.calls)
	}
	finish()
	finish()
	if active(h.home, first) || !active(h.home, other) || !o.Tracks(pack) || len(h.calls) != 3 {
		t.Fatal(h.calls)
	}
	next, ok, stop := o.AttachSession(pack, true, launch, "session-a")
	if !ok || next == first || next == other {
		t.Fatal(next, h.calls)
	}
	stop()
	done()
	if o.Tracks(pack) || len(o.homes) != 0 || len(h.calls) != 6 {
		t.Fatal(h.calls)
	}
}

func TestOverlaySessionReplacement(t *testing.T) {
	o, h, launch := newSessionOverlay(t)
	first, ok, release := o.AttachSession("pack", true, launch, "a")
	if !ok {
		t.Fatal(h.calls)
	}
	h.manifest(first, true)
	next, ok, finish := o.AttachSession("pack", true, launch, "a")
	release()
	if !ok || next == first || !active(h.home, next) {
		t.Fatal(h.calls)
	}
	finish()
	if o.Tracks("pack") || active(h.home, next) {
		t.Fatal(h.calls)
	}
}

func TestOverlaySessionRevocation(t *testing.T) {
	o, h, launch := newSessionOverlay(t)
	legacy, ok := o.Attach("plugin", true, launch)
	if !ok || h.names[0] != "sailry" || h.calls[0] != "session gc --ended" {
		t.Fatal(h.calls)
	}
	const pack = "user\x00native"
	first, _, old := o.AttachSession(pack, true, launch, "one")
	second, _, end := o.AttachSession(pack, true, launch, "two")
	third, _, release := o.AttachSession("other\x00native", true, launch, "one")
	if first == third || first == legacy || !active(h.home, second) || !active(h.home, third) {
		t.Fatal(h.calls)
	}
	o.Retain(pack, nil)
	if active(h.home, first) || active(h.home, second) || !active(h.home, third) || !active(h.home, legacy) {
		t.Fatal(h.calls)
	}
	next, ok, finish := o.AttachSession(pack, true, launch, "one")
	old()
	end()
	if !ok || !active(h.home, next) {
		t.Fatal(h.calls)
	}
	o.RetainSuffix("\x00native")
	finish()
	release()
	if active(h.home, next) || active(h.home, third) || !active(h.home, legacy) {
		t.Fatal(h.calls)
	}
	if id, ok := o.Attach("plugin", true, launch); !ok || id != legacy {
		t.Fatal(h.calls)
	}
	last, _, closeLast := o.AttachSession(pack, true, launch, "one")
	o.Shutdown()
	count := len(h.calls)
	closeLast()
	id, ok, noop := o.AttachSession(pack, true, launch, "one")
	noop()
	if ok || id != "" || last == "" || active(h.home, last) || active(h.home, legacy) || count != len(h.calls) {
		t.Fatal(h.calls)
	}
}

func TestOverlaySessionFailure(t *testing.T) {
	o, h, launch := newSessionOverlay(t)
	headless := func(inv Invocation, allowed bool, owner string) {
		t.Helper()
		id, attached, release := o.AttachSession("pack", allowed, inv, owner)
		if id != "" || attached || release == nil {
			t.Fatalf("unexpected attachment %q, %v: %v", id, attached, h.calls)
		}
		release()
		release()
	}
	headless(launch, true, "")
	headless(Invocation{}, true, "a")
	headless(Invocation{Env: map[string]string{homeVariable: h.home, SessionVariable: "manual"}}, true, "a")
	headless(launch, false, "a")
	if len(h.calls) != 0 {
		t.Fatal(h.calls)
	}
	first, _, finish := o.AttachSession("pack", true, launch, "a")
	for _, mode := range []string{"failed", "malformed", "duplicate", "missing", "stalled"} {
		h.mode = mode
		headless(launch, true, "b")
	}
	var ends []string
	for _, call := range h.calls {
		if strings.HasPrefix(call, "session end ") {
			ends = append(ends, call)
		}
	}
	if !slices.Equal(ends, []string{"session end absent", "session end run-2"}) || !active(h.home, first) || len(o.homes) != 1 {
		t.Fatal(h.calls)
	}
	h.mode = ""
	h.endFails = true
	finish()
	headless(launch, true, "a")
	if !o.Tracks("pack") || h.started != 2 {
		t.Fatal(h.calls)
	}
	h.endFails = false
	next, ok, release := o.AttachSession("pack", true, launch, "a")
	if !ok || next == first || active(h.home, first) {
		t.Fatal(h.calls)
	}
	headless(launch, false, "a")
	release()
	if o.Tracks("pack") || active(h.home, next) {
		t.Fatal(h.calls)
	}
}
