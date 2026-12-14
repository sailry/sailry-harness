package computer

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestObservationWindow(t *testing.T) {
	for _, tc := range []struct{ name, args, want string }{
		{"snapshot", `{"window_id":"w-42","surface":"window","compact":true,"max_depth":10}`, "w-42"},
		{"find", `{"window_id":"w-7","text":"test","first":true,"limit":2}`, "w-7"},
		{"screenshot", `{"window_id":"w-4294967295"}`, "w-4294967295"},
		{"screenshot", `{"window_id":"w-1","screen":0}`, ""},
		{"screenshot", `{"window_id":"w-1","output_path":"out"}`, ""},
		{"find", `{"window_id":"w-1","app":"App"}`, ""},
		{"snapshot", `{"window_id":"w-1","surface":"focused"}`, ""},
		{"snapshot", `{"window_id":"w-1","root":"@s:e1"}`, ""},
		{"snapshot", `{"window_id":"w-1","new_flag":false}`, ""},
		{"snapshot", `{"window_id":"w-1","compact":"true"}`, ""},
		{"snapshot", `{"window_id":"w-1","limit":0}`, ""},
		{"find", `{"window_id":"w-1","timeout_ms":0.5}`, ""},
		{"wait", `{"window_id":"w-1","event":"focus-changed"}`, ""},
		{"press", `{"window_id":"w-1","combo":"return"}`, ""},
		{"click", `{"window_id":"w-1"}`, ""},
		{"set_value", `{"window_id":"w-1"}`, ""},
		{"type", `{"window_id":"w-1"}`, ""},
		{"get", `{"ref_id":"@s:e1"}`, ""},
	} {
		var args map[string]any
		if err := json.Unmarshal([]byte(tc.args), &args); err != nil {
			t.Fatal(err)
		}
		if got := observationWindow("desktop_"+tc.name, args); got != tc.want {
			t.Errorf("%s %s: %q", tc.name, tc.args, got)
		}
	}
	for _, id := range []string{"", "3", "w-0", "w--1", "w-01", "w-1 ", "w-+1", "w-4294967296"} {
		if validWindowID(id) {
			t.Error(id)
		}
	}
}

func TestScreenWindowQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Screen
		task := func(label string) *ScreenTask {
			x := s.Task(label)
			x.RecordWindows([]byte(`[{"id":"w-1"},{"id":"w-2"}]`))
			return x
		}
		one, two := screenAccess{window: "w-1", read: true}, screenAccess{window: "w-2", read: true}
		start := func(x *ScreenTask, a screenAccess) chan func() {
			ch := make(chan func(), 1)
			go func() {
				release, err := x.acquire(t.Context(), a, nil)
				if err != nil {
					t.Error(err)
					return
				}
				ch <- release
			}()
			synctest.Wait()
			return ch
		}
		a := task("a")
		done := <-start(a, one)
		writer := start(task("writer"), screenAccess{window: "w-1"})
		other := <-start(task("other"), two)
		second := start(task("same"), one)
		input := start(task("input"), screenAccess{})
		late := start(task("late"), two)
		a.Finish()
		synctest.Wait()
		if len(writer)+len(second)+len(input)+len(late) != 0 {
			t.Fatal("overtook a conflict or an unfinished transport")
		}
		done()
		done()
		(<-writer)()
		(<-second)()
		synctest.Wait()
		if len(input)+len(late) != 0 {
			t.Fatal("exclusive fence failed")
		}
		s.Pause()
		other()
		synctest.Wait()
		if len(input)+len(late) != 0 {
			t.Fatal("pause failed")
		}
		s.Resume()
		release := <-input
		synctest.Wait()
		if len(late) != 0 {
			t.Fatal("reader bypassed input")
		}
		release()
		(<-late)()
		if len(s.running)+len(s.queue) != 0 || s.owner != nil || s.idle != nil {
			t.Fatal("leaked operation")
		}
	})
}

func TestScreenInventoryAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Screen
		x, y := s.Task("x"), s.Task("y")
		read := screenAccess{window: "w-1", read: true}
		x.RecordWindows([]byte(`[{"id":"w-1"}]`))
		release, err := x.acquire(t.Context(), read, nil)
		if err != nil {
			t.Fatal(err)
		}
		blocked := func() {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if _, err := y.acquire(ctx, read, func(string) func() { cancel(); return nil }); !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		}
		blocked()
		y.RecordWindows([]byte(`[{"id":"w-1"},{"id":"w-1"}]`))
		blocked()
		y.RecordWindows([]byte(`[{"id":"w-1"}]`))
		time.Sleep(time.Minute)
		blocked()
		y.RecordWindows([]byte(`[{"id":"w-1"}]`))
		y.RecordWindows(nil)
		blocked()
		y.RecordWindows([]byte(`[{"id":"w-1"}]`))
		if _, err := y.AcquireOperation(t.Context(), "desktop_snapshot", map[string]any{"window_id": "w-1"}, false, nil); !errors.Is(err, ErrScreenTimeout) {
			t.Fatal(err)
		}
		release()
		x.Finish()
		y.Finish()
		if len(s.running)+len(s.queue) != 0 || x.windows.ids != nil || y.windows.ids != nil {
			t.Fatal("retained inventory or waiters")
		}
	})
}

func TestScreenOperationLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Screen
		start := func() func() {
			x := s.Task("reader")
			x.RecordWindows([]byte(`[{"id":"w-1"}]`))
			done, err := x.acquire(t.Context(), screenAccess{window: "w-1", read: true}, nil)
			if err != nil {
				t.Error(err)
				return func() {}
			}
			return func() { done(); x.Finish() }
		}
		var releases []func()
		for range maxScreenCalls {
			releases = append(releases, start())
		}
		extra := make(chan func(), 1)
		go func() { extra <- start() }()
		synctest.Wait()
		if len(extra) != 0 || len(s.running) != maxScreenCalls || len(s.queue) != 1 {
			t.Fatal("concurrency limit not enforced")
		}
		releases[0]()
		(<-extra)()
		for _, release := range releases[1:] {
			release()
		}
	})
}

func TestScreenOperationPressure(t *testing.T) {
	var s Screen
	var mu sync.Mutex
	var readers, writers, peak int
	var wg sync.WaitGroup
	for i := range 128 {
		wg.Go(func() {
			x := s.Task("worker")
			defer x.Finish()
			x.RecordWindows([]byte(`[{"id":"w-1"}]`))
			for j := range 64 {
				a := screenAccess{window: "w-1", read: true}
				if (i+j)%13 == 0 {
					a = screenAccess{}
				}
				done, err := x.acquire(t.Context(), a, nil)
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				if a.read {
					readers++
				} else {
					writers++
				}
				peak = max(peak, readers+writers)
				if writers > 1 || writers > 0 && readers > 0 || peak > maxScreenCalls {
					t.Errorf("readers %d writers %d peak %d", readers, writers, peak)
				}
				mu.Unlock()
				runtime.Gosched()
				mu.Lock()
				if a.read {
					readers--
				} else {
					writers--
				}
				mu.Unlock()
				done()
			}
		})
	}
	wg.Wait()
	if len(s.running)+len(s.queue) != 0 || s.owner != nil || s.idle != nil {
		t.Fatal("operations retained")
	}
	for _, queue := range [][]*screenWaiter{s.running, s.queue} {
		for _, w := range queue[:cap(queue)] {
			if w != nil {
				t.Fatal("stale waiter")
			}
		}
	}
}

func TestWindowClickRequiresFreshTarget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s Screen
		task := s.Task("click")
		defer task.Finish()
		click := func(args map[string]any) error {
			done, err := task.AcquireOperation(t.Context(), "desktop_mouse_click", args, false, nil)
			if done != nil {
				done()
			}
			return err
		}
		valid := map[string]any{"window_id": "w-1", "window_xy": "12,34"}
		for _, inventory := range []string{"", "null", `[{"id":"w-2"}]`, `[{"id":"w-1"},{"id":"w-1"}]`} {
			task.RecordWindows([]byte(inventory))
			if err := click(valid); !errors.Is(err, ErrWindowClick) {
				t.Fatalf("inventory %q: %v", inventory, err)
			}
		}
		task.RecordWindows([]byte(`[{"id":"w-1"}]`))
		for _, xy := range []string{"", "10", "10,20,30", "NaN,0", "0,-1", "0,+Inf", "1,2147483648"} {
			if err := click(map[string]any{"window_id": "w-1", "window_xy": xy}); !errors.Is(err, ErrWindowClick) {
				t.Fatalf("window_xy %q: %v", xy, err)
			}
		}
		if err := click(map[string]any{"window_id": "w-1", "window_xy": "1,2", "xy": "1,2"}); !errors.Is(err, ErrWindowClick) {
			t.Fatalf("mixed coordinates: %v", err)
		}
		if err := click(valid); err != nil {
			t.Fatal(err)
		}
		blocker := s.Task("blocker")
		defer blocker.Finish()
		release, err := blocker.acquire(t.Context(), screenAccess{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		result := make(chan error, 1)
		go func() { result <- click(valid) }()
		synctest.Wait()
		time.Sleep(31 * time.Second)
		release()
		if err := <-result; !errors.Is(err, ErrWindowClick) {
			t.Fatalf("target expired while queued: %v", err)
		}
		if len(s.running)+len(s.queue) != 0 {
			t.Fatal("expired click retained its screen lease")
		}
	})
}
