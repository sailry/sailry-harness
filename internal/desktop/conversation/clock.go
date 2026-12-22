package conversation

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Bind clocks to the virtual row's lifetime. Only a change of origin
// restarts a timer. Immutable captures and previews use supplied durations.
func (m *sessionMount) bindClock(cache *turnCache, i int, id string) {
	type origins struct{ start, phase time.Time }
	stream := cache.stream
	source := ui.NewMemo(func() origins {
		m.revision.Get()
		if i >= len(m.turns) || m.turns[i].ID != id {
			return origins{}
		}
		r := &m.turns[i].Reply
		if host, ok := m.actions.(interface {
			TranscriptClock(int) (time.Time, time.Time)
		}); ok && (r.Status == Running || r.Status == Stopping) {
			start, phase := host.TranscriptClock(i)
			if r.Phase != Compacting {
				phase = time.Time{}
			}
			return origins{start, phase}
		}
		return origins{}
	})
	now := ui.NewSignal(m.c.Now())
	ui.Watch(source.Get, func(o, _ origins) {
		if o == (origins{}) {
			return
		}
		var cancel func()
		var tick func()
		tick = func() {
			t := m.c.Now()
			now.Set(t)
			delay := time.Second
			for _, start := range [...]time.Time{o.start, o.phase} {
				if !start.IsZero() {
					delay = min(delay, time.Second-max(t.Sub(start), 0)%time.Second)
				}
			}
			cancel = m.c.After(delay, tick)
		}
		tick()
		ui.OnCleanup(func() { cancel() })
	})
	cache.elapsed = ui.NewMemo(func() string {
		if start := source.Get().start; !start.IsZero() {
			return displayElapsed(now.Get().Sub(start))
		}
		if stream != nil {
			return stream.elapsed.Get()
		}
		m.revision.Get()
		if i >= len(m.turns) || m.turns[i].ID != id {
			return ""
		}
		if k := m.turns[i].Compaction; k != nil {
			return displayElapsed(k.Elapsed)
		}
		return displayElapsed(m.turns[i].Reply.Elapsed)
	}).Get
	cache.phaseElapsed = ui.NewMemo(func() time.Duration {
		if start := source.Get().phase; !start.IsZero() {
			return max(0, now.Get().Sub(start)).Truncate(time.Second)
		}
		if stream != nil {
			return stream.phaseElapsed.Get()
		}
		m.revision.Get()
		if i >= len(m.turns) || m.turns[i].ID != id {
			return 0
		}
		return m.turns[i].Reply.PhaseElapsed.Truncate(time.Second)
	}).Get
}
