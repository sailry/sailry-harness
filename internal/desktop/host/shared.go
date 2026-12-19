package host

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/kit/crychic"
)

// Actions are the host page's controls. Revoke removes the
// host's pairing, nil for a host that has none to remove (this computer, the
// preview's). StopProcess asks the host's Node to end a process, by force
// when force is set, after the page's confirmation; nil where no Node is
// asked (the preview), which leaves the menu's two items disabled.
type Actions struct {
	HideDeviceMetrics bool
	MonitorDenied     bool
	Revoke            func()
	StopProcess       func(process Process, force bool)
	Update            func(Update)
	OpenPort          func(Port)
	ClosePort         func(Port)
	CreatePort        func(remote, local string, completed func(bool))
	ReplacePort       func(previous Port, remote, local string, completed func(bool))
	Dialogs           func(*ui.Context)
}

// Width is the page's widest: the reference's host page and its statistics
// page are 1040.
const Width = 1040

// label is a name of the host's as it shows. The preview's host names itself
// and its processes by i18n keys, and a live host is local_host_name until its
// Node names it. Any other name of a live host (its own and its processes')
// is the device's: it shows as it is, not as the catalog's text for a key it
// happens to spell.
func (h *Host) label(c *ui.Context, text string) string {
	if !h.Live || text == "local_host_name" {
		if name := demoProcesses[text]; name != "" && kit.Demo(c) {
			return name
		}
		return i18n.T(c, text)
	}
	return text
}

// demoProcesses are the programs the preview's example processes run as
// while the demo shows: their catalog names say that they are a preview's.
var demoProcesses = map[string]string{"metrics_worker": "sailry-node", "metrics_indexer": "gopls"}

// plain reports whether the page speaks of the host as a live one: a live
// host, or the preview's while the demo shows, which says nowhere that its
// data is a sample. What the page does is the preview's all the same.
func (h *Host) plain(c *ui.Context) bool { return h.Live || kit.Demo(c) }

// Connection is a live host's connection as its header shows it.
func (h *Host) Connection() crychic.Connection {
	if h.Offline || !h.Live && h.Runtime.Error != "" {
		return crychic.Offline
	}
	// A failed inspect_host does not disconnect the controller. Only the
	// protocol failures identified by live.hostLinkError override its status.
	switch h.Runtime.Error {
	case "host_version_older", "host_version_newer", "host_version_unknown", "controller_version_unknown":
		return crychic.Offline
	}
	if !h.Runtime.Known && h.Runtime.Version == "" {
		return crychic.Reconnecting
	}
	return crychic.Online
}

// detail is the header's facts as tags: the platform ("darwin 27.2 arm64"),
// the host version and the protocol version. A version not known is left
// out.
func (h *Host) detail(c *ui.Context) []string {
	platform := h.label(c, h.Detail)
	if h.Live && !h.Runtime.Known && h.Detail == "host_unknown" {
		platform = i18n.T(c, "host_unknown")
	}
	parts := []string{platform}
	if version := strings.TrimSpace(h.Runtime.Version); version != "" {
		parts = append(parts, i18n.T(c, "host_version")+" "+version)
	}
	if protocol := Protocol(h.Runtime.ProtocolMin, h.Runtime.ProtocolMax); protocol != "" {
		parts = append(parts, i18n.T(c, "host_protocol")+" "+protocol)
	}
	return parts
}

// uptime writes a duration in its two largest units, host_unknown for one
// not known.
func uptime(c *ui.Context, d time.Duration) string {
	var parts []string
	for _, u := range UptimeParts(d) {
		parts = append(parts, i18n.T(c, u[0].(string), "count", u[1]))
	}
	if len(parts) == 0 {
		return i18n.T(c, "host_unknown")
	}
	return strings.Join(parts, " ")
}

// report toasts the host's failures once each (Shell::observe_host_errors):
// the runtime's with its detail, which is a copy key for a protocol
// mismatch (feedback.rs fault_message) and the Node's own text otherwise.
func (s *State) report(c *ui.Context, h *Host) {
	if e := h.Runtime.Error; e != "" && e != s.runtimeFailed {
		key := "host_runtime_error"
		if h.plain(c) {
			key = "live_host_runtime_error"
		}
		kit.Error(c, i18n.T(c, key), i18n.T(c, e))
	}
	s.runtimeFailed = h.Runtime.Error
}

// sectionGap is the space between the page's cards (the reference's
// gap_3p5).
const sectionGap = 14

// panelPad is a card's padding at each side: Kit's Card's 16 and the
// content's 4.
const panelPad = 20

// dash stands for a value the sample does not have.
const dash = "—"

func orDash(v string) string {
	if v == "" {
		return dash
	}
	return v
}

// The cards' two blocks: the summary's width, the detail's least width
// beside it, and the space between them.
const (
	summaryBasis = 360
	detailBasis  = 440
	blockGap     = 28
)

// gpuHistory is an accelerator's load over the history, NaN where a sample
// had none.
func gpuHistory(m *Metrics, id string) []float64 {
	loads := make([]float64, len(m.History))
	for i, point := range m.History {
		v, sampled := point.GPUs[id]
		if !sampled {
			v = math.NaN()
		}
		loads[i] = v
	}
	return loads
}

// rate writes bytes a second, the dash for none.
func rate(c *ui.Context, v float64) string {
	if text := Bytes(v); text != "" {
		return i18n.T(c, "metrics_rate", "value", text)
	}
	return dash
}

// transfer writes a volume's read or written bytes: a rate for a live host,
// whose Node samples them each second, and the preview's example total as a
// size.
func transfer(c *ui.Context, h *Host, v uint64) string {
	if h.Live {
		return rate(c, float64(v))
	}
	return orDash(Bytes(float64(v)))
}

// processID names a process's row across samples and sorts: its PID and its
// start, and for the preview's examples, which have neither, its name.
type processID struct {
	pid     uint32
	started uint64
	name    string
}

func (x Process) id() processID {
	if x.PID == 0 {
		return processID{name: x.Name}
	}
	return processID{pid: x.PID, started: x.Started}
}

// Stoppable reports whether the process is one a Node may be asked to end:
// listed with its start, and neither the system's first process nor a
// preview's example (process_menu in live/host/process_actions.rs).
func (x Process) Stoppable() bool { return x.PID > 1 && x.Started != 0 }

// The processes' table is as tall as its rows up to processHeight, past
// which it scrolls them; a row is processRow high, the compact row of the
// application's tables (kit.TableCell).
const (
	processHeight = 360
	processRow    = 36
)

// summaryProcesses is how many of the busiest processes the summary lists.
const summaryProcesses = 5

// OpenPort opens a forward's local address, as the page's port buttons do:
// the host page's More menu lists the forwards too.
func OpenPort(c *ui.Context, port Port, act Actions) { openPort(c, port, act) }

func openPort(c *ui.Context, port Port, actions Actions) {
	if actions.OpenPort != nil {
		actions.OpenPort(port)
		return
	}
	kit.PreviewNotice(c)
}

// deletePort ends a forward: the host's, or the preview's in memory.
func deletePort(h *Host, x Port, actions Actions) {
	if actions.ClosePort != nil {
		actions.ClosePort(x)
		return
	}
	h.Ports = slices.DeleteFunc(h.Ports, func(p Port) bool { return p.Remote == x.Remote })
}
