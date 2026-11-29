package node

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/process"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type testWakeModule struct {
	serviceTestModule
	namespace string
	mu        sync.Mutex
	host      moduleapi.Host
	onWake    func(ctx context.Context, host moduleapi.Host, event moduleapi.WakeEvent) error
}

func (m *testWakeModule) WakeNamespace() string { return m.namespace }

func (m *testWakeModule) OnWake(ctx context.Context, host moduleapi.Host, event moduleapi.WakeEvent) error {
	if m.onWake != nil {
		return m.onWake(ctx, host, event)
	}
	return nil
}

func (m *testWakeModule) OpenModuleService(ctx context.Context, _ string) (moduleapi.ModuleService, error) {
	host, _, ok := moduleapi.ModuleCallEnvironment(ctx)
	if !ok || host == nil {
		return nil, errors.New("missing call environment during OpenModuleService")
	}
	m.mu.Lock()
	m.host = host
	m.mu.Unlock()
	return &testWakeService{mod: m}, nil
}

func (m *testWakeModule) Host() moduleapi.Host {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.host
}

type testWakeService struct{ mod *testWakeModule }

func (s *testWakeService) AllowProfileScope() bool { return true }
func (s *testWakeService) Close() error            { return nil }
func (s *testWakeService) Call(ctx context.Context, _ protocol.NodeID, _ protocol.RequestID, _ protocol.NativeModuleCall) (json.RawMessage, error) {
	host, _, ok := moduleapi.ModuleCallEnvironment(ctx)
	if !ok || host == nil {
		return nil, errors.New("missing call environment")
	}
	schedules, err := host.ListWakeSchedules(ctx, "")
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(len(schedules))
	return raw, err
}

type testPlainServiceModule struct {
	serviceTestModule
	mu   sync.Mutex
	host moduleapi.Host
}

func (m *testPlainServiceModule) OpenModuleService(ctx context.Context, _ string) (moduleapi.ModuleService, error) {
	host, _, ok := moduleapi.ModuleCallEnvironment(ctx)
	if !ok || host == nil {
		return nil, errors.New("missing call environment")
	}
	m.mu.Lock()
	m.host = host
	m.mu.Unlock()
	return &testPlainService{}, nil
}

type testPlainService struct{}

func (s *testPlainService) AllowProfileScope() bool { return true }
func (s *testPlainService) Close() error            { return nil }
func (s *testPlainService) Call(ctx context.Context, _ protocol.NodeID, _ protocol.RequestID, _ protocol.NativeModuleCall) (json.RawMessage, error) {
	host, _, _ := moduleapi.ModuleCallEnvironment(ctx)
	_, err := host.PublishWake(ctx, "spoof", nil, "")
	if err != nil {
		return nil, err
	}
	return json.RawMessage(`{"ok":true}`), nil
}

func TestWakeProviderSchedulePublishRetryAndRemoval(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	profileDir := filepath.Join(t.TempDir(), "profile")
	clock := clockwork.NewFakeClockAt(time.Date(2026, 10, 16, 8, 0, 0, 0, time.UTC))

	eventsCh := make(chan moduleapi.WakeEvent, 16)
	var failAttempts atomic.Int32
	wakeMod := &testWakeModule{
		serviceTestModule: "test-wake-mod",
		namespace:         "test-wake-ns",
	}
	wakeMod.onWake = func(wakeCtx context.Context, host moduleapi.Host, event moduleapi.WakeEvent) error {
		// Verify OnWake receives a valid per-module Host with its own namespace.
		if _, err := host.ListWakeSchedules(wakeCtx, ""); err != nil {
			return fmt.Errorf("OnWake host failed ListWakeSchedules: %w", err)
		}
		eventsCh <- event
		if event.Topic == "flaky" && failAttempts.Add(1) < 3 {
			return fmt.Errorf("transient error %d", event.Attempt)
		}
		if event.Topic == "always_fail" {
			return errors.New("permanent wake error")
		}
		return nil
	}
	plainMod := &testPlainServiceModule{serviceTestModule: "plain-mod"}

	env := process.NewEnvironment([]string{"PATH=/usr/bin:/bin"})
	node, err := StartWithOptions(ctx, profileDir, Options{
		Headless:      true,
		Environment:   &env,
		MCP:           fixtureMCPOptions(),
		DispatchClock: clock,
		Assembly: moduleapi.Assembly{
			Modules: []moduleapi.Module{wakeMod, plainMod},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Non-WakeProvider module fails closed when calling wake methods (via OpenModuleService host and via CallNativeModule).
	plainMod.mu.Lock()
	plainHost := plainMod.host
	plainMod.mu.Unlock()
	if _, err := plainHost.PublishWake(ctx, "x", nil, ""); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("non-WakeProvider PublishWake succeeded: %v", err)
	}
	if _, err := plainHost.SetWakeSchedule(ctx, moduleapi.WakeSchedule{
		Key: "k", Topic: "t", Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: clock.Now().UnixMilli() + 1000}},
	}); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("non-WakeProvider SetWakeSchedule succeeded: %v", err)
	}
	if _, err := plainHost.ListWakeSchedules(ctx, ""); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("non-WakeProvider ListWakeSchedules succeeded: %v", err)
	}
	if err := plainHost.RemoveWakeSchedule(ctx, "k", 1); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("non-WakeProvider RemoveWakeSchedule succeeded: %v", err)
	}
	plainResp := dispatchFixture(t, node, node.ID(), protocol.NewRequest(node.ID(), protocol.Command{
		Kind: protocol.CallNativeModule,
		Data: protocol.NativeModuleCall{Module: plainMod.ID(), Action: "try", Scope: protocol.NativeModuleScopeProfile, Input: json.RawMessage(`{}`)},
	}))
	if plainResp.Fault == nil || plainResp.Fault.Code != protocol.ErrorCodePermissionDenied {
		t.Fatalf("non-WakeProvider CallNativeModule was allowed to PublishWake: %+v", plainResp)
	}

	// 1. Schedule fires via fake clock advance.
	host := wakeMod.Host()
	fireAt := clock.Now().Add(10 * time.Minute).UnixMilli()
	sched, err := host.SetWakeSchedule(ctx, moduleapi.WakeSchedule{
		Key:     "brief/proj-1",
		Enabled: true,
		Topic:   "brief",
		Payload: json.RawMessage(`{"project":"proj-1"}`),
		Timing:  protocol.DispatchTiming{Kind: "every", Data: protocol.DispatchTimingEveryPayload{AnchorMs: fireAt, IntervalMs: uint64(time.Hour.Milliseconds())}},
		Missed:  moduleapi.WakeMissedCoalesce,
	})
	if err != nil || sched.Revision != 1 || sched.NextMs == nil || *sched.NextMs != fireAt {
		t.Fatalf("SetWakeSchedule failed: sched=%+v err=%v", sched, err)
	}
	clock.Advance(10 * time.Minute)
	node.CheckSchedules()

	select {
	case ev := <-eventsCh:
		if ev.Topic != "brief" || ev.Schedule == nil || ev.ScheduledMs == nil || *ev.ScheduledMs != fireAt || ev.Attempt != 1 {
			t.Fatalf("unexpected scheduled WakeEvent: %+v", ev)
		}
		if string(ev.Payload) != `{"project":"proj-1"}` {
			t.Fatalf("unexpected scheduled payload: %s", ev.Payload)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for scheduled OnWake")
	}

	// 2. PublishWake delivers immediately and deduplicates pending events.
	pubID, err := host.PublishWake(ctx, "board", json.RawMessage(`{"changed":true}`), "burst-1")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-eventsCh:
		if ev.ID != pubID || ev.Topic != "board" || ev.Schedule != nil || ev.Attempt != 1 {
			t.Fatalf("unexpected published WakeEvent: %+v", ev)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for published OnWake")
	}

	// 3. Flaky topic retries with exponential backoff (1m, 5m) and SAME EventID across attempts 1, 2, 3.
	flakyID, err := host.PublishWake(ctx, "flaky", json.RawMessage(`{"try":true}`), "")
	if err != nil {
		t.Fatal(err)
	}
	waitEvent := func(wantTopic string, wantAttempt int, wantID protocol.EventID) {
		t.Helper()
		select {
		case ev := <-eventsCh:
			if ev.Topic != wantTopic || ev.Attempt != wantAttempt || ev.ID != wantID {
				t.Fatalf("got event {id=%s topic=%s attempt=%d}, want {id=%s topic=%s attempt=%d}", ev.ID, ev.Topic, ev.Attempt, wantID, wantTopic, wantAttempt)
			}
		case <-ctx.Done():
			t.Fatalf("timed out waiting for topic=%s attempt=%d", wantTopic, wantAttempt)
		}
	}
	waitEvent("flaky", 1, flakyID)
	// Wait until FinishDispatch commits the backoff requeue before advancing clock.
	waitWakeJobState(t, ctx, node, wakeMod.namespace, flakyID, protocol.DispatchStatusQueued)
	clock.Advance(1 * time.Minute)
	node.CheckSchedules()
	waitEvent("flaky", 2, flakyID)
	waitWakeJobState(t, ctx, node, wakeMod.namespace, flakyID, protocol.DispatchStatusQueued)
	clock.Advance(5 * time.Minute)
	node.CheckSchedules()
	waitEvent("flaky", 3, flakyID)
	waitWakeJobState(t, ctx, node, wakeMod.namespace, flakyID, protocol.DispatchStatusCompleted)

	// 4. Permanent failure after 3 attempts records final error on DispatchJob.
	failID, err := host.PublishWake(ctx, "always_fail", json.RawMessage(`{}`), "")
	if err != nil {
		t.Fatal(err)
	}
	waitEvent("always_fail", 1, failID)
	waitWakeJobState(t, ctx, node, wakeMod.namespace, failID, protocol.DispatchStatusQueued)
	clock.Advance(1 * time.Minute)
	node.CheckSchedules()
	waitEvent("always_fail", 2, failID)
	waitWakeJobState(t, ctx, node, wakeMod.namespace, failID, protocol.DispatchStatusQueued)
	clock.Advance(5 * time.Minute)
	node.CheckSchedules()
	waitEvent("always_fail", 3, failID)
	failedJob := waitWakeJobState(t, ctx, node, wakeMod.namespace, failID, protocol.DispatchStatusFailed)
	if failedJob.Error == nil || failedJob.Error.Message != "permanent wake error" {
		t.Fatalf("final failed job missing recorded error: %+v", failedJob)
	}

	// Stop Node and restart WITHOUT wakeMod -> schedule stays preserved in SQLite and does NOT fire!
	if err := node.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	restarted, err := StartWithOptions(ctx, profileDir, Options{
		Headless:      true,
		Environment:   &env,
		MCP:           fixtureMCPOptions(),
		DispatchClock: clock,
		Assembly:      moduleapi.Assembly{Modules: []moduleapi.Module{plainMod}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restarted.Stop(context.Background()) }()

	clock.Advance(2 * time.Hour)
	restarted.CheckSchedules()
	time.Sleep(50 * time.Millisecond)
	select {
	case unexpected := <-eventsCh:
		t.Fatalf("removed WakeProvider still received event: %+v", unexpected)
	default:
	}
	var preserved int
	if err := restarted.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		return db.QueryRowContext(ctx, "SELECT count(*) FROM dispatch_user_schedules WHERE package=?1 AND wake_key='brief/proj-1'", wakeMod.namespace).Scan(&preserved)
	}); err != nil || preserved != 1 {
		t.Fatalf("schedule was not preserved after module removal: count=%d err=%v", preserved, err)
	}
}

func TestWakeConcurrencyAndTimeout(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	var (
		sameTopicActive  atomic.Int32
		sameTopicOverlap atomic.Bool
		globalActive     atomic.Int32
		maxGlobalActive  atomic.Int32
		doneCount        atomic.Int32
		release          = make(chan struct{})
		enteredFour      = make(chan struct{}, 1)
		timeoutHit       = make(chan struct{}, 1)
	)

	wakeMod := &testWakeModule{
		serviceTestModule: "conc-wake-mod",
		namespace:         "conc-wake-ns",
	}
	wakeMod.onWake = func(wakeCtx context.Context, _ moduleapi.Host, event moduleapi.WakeEvent) error {
		if event.Topic == "slow_timeout" {
			<-wakeCtx.Done()
			select {
			case timeoutHit <- struct{}{}:
			default:
			}
			return wakeCtx.Err()
		}
		cur := globalActive.Add(1)
		for {
			prev := maxGlobalActive.Load()
			if cur <= prev || maxGlobalActive.CompareAndSwap(prev, cur) {
				break
			}
		}
		if cur == defaultWakeWorkers {
			select {
			case enteredFour <- struct{}{}:
			default:
			}
		}
		defer globalActive.Add(-1)

		if event.Topic == "serial" {
			if sameTopicActive.Add(1) > 1 {
				sameTopicOverlap.Store(true)
			}
			defer sameTopicActive.Add(-1)
			time.Sleep(30 * time.Millisecond)
			doneCount.Add(1)
			return nil
		}
		<-release
		doneCount.Add(1)
		return nil
	}

	env := process.NewEnvironment([]string{"PATH=/usr/bin:/bin"})
	clock := clockwork.NewFakeClockAt(time.Date(2026, 10, 16, 9, 0, 0, 0, time.UTC))
	node, err := StartWithOptions(ctx, filepath.Join(t.TempDir(), "profile"), Options{
		Headless:      true,
		Environment:   &env,
		MCP:           fixtureMCPOptions(),
		DispatchClock: clock,
		Assembly:      moduleapi.Assembly{Modules: []moduleapi.Module{wakeMod}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = node.Stop(context.Background()) }()

	host := wakeMod.Host()

	// 1. 6 distinct topics should run concurrently bounded by defaultWakeWorkers (4).
	for i := range 6 {
		if _, err := host.PublishWake(ctx, fmt.Sprintf("par_%d", i), json.RawMessage(`{}`), ""); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-enteredFour:
	case <-ctx.Done():
		t.Fatal("timed out waiting for 4 concurrent wake workers")
	}
	time.Sleep(40 * time.Millisecond)
	if got := maxGlobalActive.Load(); got > defaultWakeWorkers {
		t.Fatalf("wake concurrency exceeded %d workers: max=%d", defaultWakeWorkers, got)
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for doneCount.Load() < 6 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if doneCount.Load() != 6 {
		t.Fatalf("expected 6 parallel jobs completed, got %d", doneCount.Load())
	}

	// 2. Same topic runs strictly one at a time (no overlap).
	for range 3 {
		if _, err := host.PublishWake(ctx, "serial", json.RawMessage(`{}`), ""); err != nil {
			t.Fatal(err)
		}
	}
	deadline = time.Now().Add(5 * time.Second)
	for doneCount.Load() < 9 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if doneCount.Load() != 9 {
		t.Fatalf("expected 3 serial jobs completed, got %d", doneCount.Load()-6)
	}
	if sameTopicOverlap.Load() {
		t.Fatal("two jobs on the same (namespace, topic) queue overlapped")
	}

	// 3. Per-invocation timeout cancels OnWake cleanly.
	node.dispatch.wakeTimeout = 50 * time.Millisecond
	if _, err := host.PublishWake(ctx, "slow_timeout", json.RawMessage(`{}`), ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-timeoutHit:
	case <-ctx.Done():
		t.Fatal("timed out waiting for OnWake timeout cancellation")
	}
}

func waitWakeJobState(t *testing.T, ctx context.Context, node *Node, namespace string, eventID protocol.EventID, want protocol.DispatchStatus) protocol.DispatchJob {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var found *protocol.DispatchJob
		err := node.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			page, err := store.ListDispatchJobs(ctx, db, namespace, nil, 50)
			if err != nil {
				return err
			}
			for i := range page.Jobs {
				if page.Jobs[i].Event.ID == eventID {
					job := page.Jobs[i]
					found = &job
					break
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if found != nil && found.Status == want {
			return *found
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for wake event %s to reach status %s", eventID, want)
	return protocol.DispatchJob{}
}

func isFaultCode(err error, code protocol.ErrorCode) bool {
	f, ok := errors.AsType[*protocol.Fault](err)
	return ok && f.Code == code
}
