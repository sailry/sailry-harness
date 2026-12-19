//go:build mygo1

package live

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/host"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type memoryPollRead struct {
	ctx        context.Context
	request    protocol.Request
	completion chan link.Response
}

type memoryPollTransport struct {
	conversationTestTransport
	reads []*memoryPollRead
	view  *ui.Context
}

func (source *memoryPollTransport) Dispatch(ctx context.Context, request protocol.Request) (link.Admission, error) {
	if request.Command.Kind != "read_plugin_memory" {
		return source.conversationTestTransport.Dispatch(ctx, request)
	}
	read := &memoryPollRead{ctx: ctx, request: request, completion: make(chan link.Response, 1)}
	source.mu.Lock()
	source.reads = append(source.reads, read)
	source.mu.Unlock()
	return link.Admission{Receipt: protocol.Receipt{ID: request.ID}, Completion: read.completion}, nil
}

func (source *memoryPollTransport) captured() []*memoryPollRead {
	source.mu.Lock()
	defer source.mu.Unlock()
	return append([]*memoryPollRead(nil), source.reads...)
}

func memoryPollResponse(at time.Time, bytes uint64) link.Response {
	return link.Response{Output: protocol.Output{Kind: "plugin_memory", Data: protocol.PluginMemorySnapshot{
		CapturedAtMs: uint64(at.UnixMilli()),
		Samples: []protocol.PluginMemorySample{{
			Package: protocol.PluginReference{Name: "memory-fixture", Digest: strings.Repeat("a", 64)}, Kind: "tool",
			Bytes: &bytes, SampledAtMs: uint64(at.UnixMilli()), Instances: 1,
		}},
	}}}
}

func memoryPollFixture(t *testing.T, observe ...func(*ui.Context)) (*Runtime, *memoryPollTransport, *ui.Tester, func()) {
	t.Helper()
	info := protocol.DefaultPluginInfo()
	info.Summary.Name, info.Summary.Revision, info.Summary.Enabled = "memory-fixture", 1, true
	info.Summary.Digest = strings.Repeat("a", 64)
	snapshot := protocol.DefaultSnapshot()
	snapshot.Node, snapshot.Plugins = protocol.NodeID{1}, []protocol.PluginSummary{info.Summary}
	source := &memoryPollTransport{conversationTestTransport: conversationTestTransport{snapshot: snapshot}}
	ctx, cancel := context.WithCancel(t.Context())
	controller := client.New(source)
	if err := controller.Start(ctx); err != nil {
		cancel()
		t.Fatal(err)
	}
	r := &Runtime{ctx: ctx, cancel: cancel, controller: controller,
		App: shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})}
	r.App.Page, r.App.Settings.Section = shell.SettingsPage, settings.Experimental
	// Exercise only the sampler and queued projections. A one-pixel frame
	// never starts the process-wide raster workers outside this test bubble.
	tester := uitest.New(func(c *ui.Context) {
		source.view = c
		for _, inspect := range observe {
			inspect(c)
		}
		ui.OnFrame(func(ui.Frame) bool {
			drainRuntimeQueue(r, c)
			r.memoryMapFrame(c)
			return true
		})
	}, 1, 1, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true, ReduceTransparency: true}})
	t.Cleanup(tester.Close)
	settle := func() {
		for range 3 {
			synctest.Wait()
			tester.Frame()
		}
		synctest.Wait()
	}
	t.Cleanup(func() {
		r.closePluginMemory()
		cancel()
		r.workers.Wait()
		_ = controller.Close()
	})
	return r, source, tester, settle
}

func assertMemoryPollValue(t *testing.T, r *Runtime, bytes uint64) {
	t.Helper()
	memory := r.App.Settings.Model.Memory
	if len(memory) == 0 {
		t.Fatal("the memory map is empty")
	}
	plugins := memory[len(memory)-1]
	if plugins.ID != "plugins" || len(plugins.Items) != 1 || plugins.Items[0].ID != "memory-fixture" ||
		plugins.Items[0].Value != float64(bytes) || plugins.Items[0].Detail != host.Bytes(float64(bytes)) {
		t.Fatalf("the memory map does not project the plugin's %d bytes: %+v", bytes, plugins)
	}
}

func TestPluginMemoryPolling(t *testing.T) {
	t.Run("five-second cadence and one in-flight read", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r, source, window, settle := memoryPollFixture(t)
			settle()
			reads := source.captured()
			if len(reads) != 1 || reads[0].request.Command.Kind != "read_plugin_memory" || reads[0].request.Command.Durable() {
				t.Fatalf("initial diagnostic command = %+v", reads)
			}
			if _, ok := reads[0].request.Command.Data.(protocol.CommandReadPluginMemoryPayload); !ok {
				t.Fatalf("diagnostic command payload = %T", reads[0].request.Command.Data)
			}
			// Advance ends with a 16 ms frame. Stop exactly one nanosecond
			// before the deadline, then sample on the timer at the deadline.
			beforePoll := func() {
				window.Advance(r.pluginMemory.next.Sub(source.view.Now()) - 16*time.Millisecond - time.Nanosecond)
				synctest.Wait()
				if left := r.pluginMemory.next.Sub(source.view.Now()); left != time.Nanosecond {
					t.Fatalf("time until next poll = %v", left)
				}
			}
			atPoll := func() {
				source.view.After(time.Nanosecond, func() { r.memoryMapFrame(source.view) })
				window.Advance(time.Nanosecond)
				settle()
			}
			reads[0].completion <- memoryPollResponse(source.view.Now(), 1024)

			settle()
			assertMemoryPollValue(t, r, 1024)
			beforePoll()
			if got := len(source.captured()); got != 1 {
				t.Fatalf("read repeated before five seconds: %d", got)
			}
			atPoll()
			if got := len(source.captured()); got != 2 {
				t.Fatalf("read count at five seconds = %d, want 2", got)
			}
			window.Advance(3 * pluginMemoryInterval)
			settle()
			reads = source.captured()
			if len(reads) != 2 || r.pluginMemory == nil || !r.pluginMemory.pending {
				t.Fatalf("a pending read overlapped: reads %d, state %+v", len(reads), r.pluginMemory)
			}
			reads[1].completion <- memoryPollResponse(source.view.Now(), 2048)
			settle()
			assertMemoryPollValue(t, r, 2048)
			beforePoll()
			if got := len(source.captured()); got != 2 {
				t.Fatalf("settling a held read caused an early refresh: %d", got)
			}
			atPoll()
			if got := len(source.captured()); got != 3 {
				t.Fatalf("sampling did not resume at its next interval: %d", got)
			}
		})
	})
	t.Run("hidden page cancels and drops diagnostic demand", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r, source, window, settle := memoryPollFixture(t)
			settle()
			source.captured()[0].completion <- memoryPollResponse(source.view.Now(), 1024)
			settle()
			assertMemoryPollValue(t, r, 1024)
			window.Advance(pluginMemoryInterval)
			settle()
			reads := source.captured()
			if len(reads) != 2 || !r.pluginMemory.pending {
				t.Fatalf("expected a held second request, got %d", len(reads))
			}
			r.App.Settings.Section = settings.General
			settle()
			if reads[1].ctx.Err() != context.Canceled || r.pluginMemory != nil || r.App.Settings.Model.Memory != nil {
				t.Fatal("leaving Experimental retained its request or diagnostic values")
			}
			reads[1].completion <- memoryPollResponse(source.view.Now(), 99*1024)
			window.Advance(6 * pluginMemoryInterval)
			settle()
			if len(source.captured()) != 2 || r.pluginMemory != nil || r.App.Settings.Model.Memory != nil {
				t.Fatal("a hidden page read again or accepted a late result")
			}
			r.App.Settings.Section = settings.Experimental
			settle()
			reads = source.captured()
			if len(reads) != 3 || r.pluginMemory == nil || r.pluginMemory.backend != nil {
				t.Fatal("reopening reused the retired page's snapshot")
			}
			reads[2].completion <- memoryPollResponse(source.view.Now(), 2048)
			settle()
			assertMemoryPollValue(t, r, 2048)
		})
	})
	t.Run("queued completion cannot affect a new page lifetime", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			r, source, _, settle := memoryPollFixture(t)
			settle()
			old := r.pluginMemory
			source.captured()[0].completion <- memoryPollResponse(source.view.Now(), 99*1024)
			// The transport has completed, but its UI callback has not run.
			synctest.Wait()
			r.mu.Lock()
			queued := len(r.queue)
			r.mu.Unlock()
			if queued == 0 || old.backend != nil {
				t.Fatal("the fixture did not retain the completed read's UI callback")
			}
			// Close at the owner boundary before the queued callback, then
			// reopen at the same clock time with a new diagnostic state.
			r.App.Page = shell.ConversationPage
			r.closePluginMemory()
			r.App.Page = shell.SettingsPage
			settle()
			reads := source.captured()
			if len(reads) != 2 || r.pluginMemory == nil || r.pluginMemory == old || r.pluginMemory.backend != nil || old.backend != nil {
				t.Fatal("a queued result revived or mutated its retired diagnostic state")
			}
			reads[1].completion <- memoryPollResponse(source.view.Now(), 4096)
			settle()
			assertMemoryPollValue(t, r, 4096)
			if old.backend != nil {
				t.Fatal("the retired snapshot contaminated the current page")
			}
		})
	})
	for _, target := range []string{"page", "section"} {
		t.Run("queued failure after leaving "+target+" shows no toast", func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				toasted := false
				r, source, _, settle := memoryPollFixture(t, func(c *ui.Context) {
					// Inspect the actual toast queue without drawing its items or
					// starting raster workers in this synctest bubble.
					ui.ToastViewportBase(func(ui.Element) {}, func(ui.ToastParts) { toasted = true })
				})
				settle()
				old := r.pluginMemory
				source.captured()[0].completion <- link.Response{Fault: &protocol.Fault{
					Code: protocol.ErrorCodeInternal, Message: "Memory diagnostic failed",
				}}
				synctest.Wait()
				r.mu.Lock()
				queued := len(r.queue)
				r.mu.Unlock()
				if queued == 0 || old.error != "" {
					t.Fatal("the failed result did not wait for the UI frame")
				}
				if target == "page" {
					r.App.Page = shell.ConversationPage
				} else {
					r.App.Settings.Section = settings.General
				}
				// The queued callback runs before memoryMapFrame clears this
				// state, so its identity still matches when navigation changes.
				if r.pluginMemory != old {
					t.Fatal("navigation cleared the state before its queued callback")
				}
				settle()
				if toasted || old.error != "" || r.pluginMemory != nil || len(source.captured()) != 1 {
					t.Fatal("a queued failure escaped its page lifetime")
				}
			})
		})
	}
}

var _ link.Transport = (*memoryPollTransport)(nil)
