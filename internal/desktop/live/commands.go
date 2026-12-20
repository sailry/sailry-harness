package live

import (
	"github.com/egoist/mygo/ui"
	"strconv"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type liveCommands struct {
	busy        map[commandViewKey]bool
	releases    map[protocol.SessionID]func()
	outputs     map[commandViewKey]func()
	details     map[commandDetailKey]*commandDetailRead
	outputCache map[commandViewKey]commandOutputCache
}
type commandViewKey struct {
	session protocol.SessionID
	command protocol.RequestID
}
type commandOutputCache struct {
	stdout, stderr, formatted string
}

func (r *Runtime) initCommands() {
	r.commands = &liveCommands{
		busy:        map[commandViewKey]bool{},
		releases:    map[protocol.SessionID]func(){},
		outputs:     map[commandViewKey]func(){},
		outputCache: map[commandViewKey]commandOutputCache{},
	}
}
func (r *Runtime) closeCommands() {
	if r.commands == nil {
		return
	}
	for _, release := range r.commands.releases {
		release()
	}
	for _, release := range r.commands.outputs {
		release()
	}
	for _, read := range r.commands.details {
		read.cancel()
	}
	clear(r.commands.details)
	clear(r.commands.outputCache)
}
func (r *Runtime) projectCommands(cv string, comp *composer.State, activity *composer.Activity) {
	session, ok := r.session(cv)
	if !ok {
		return
	}
	if _, exists := r.commands.releases[session.ID]; !exists {
		release, err := r.controller.ObserveCommands(r.ctx, session.ID, r.changed)
		if err == nil {
			r.commands.releases[session.ID] = release
		}
	}
	if comp.ActivityCallbacks == nil {
		comp.ActivityCallbacks = &composer.ActivityCallbacks{}
	}
	comp.ActivityCallbacks.CommandState = func() (bool, bool) {
		state, known := r.controller.Commands(session.ID)
		return known && state.Connected, known && state.Err != nil
	}
	comp.ActivityCallbacks.CommandError = func(text string) bool {
		id, err := protocol.ParseRequestID(text)
		if err != nil {
			return false
		}
		state, ok := r.controller.CommandOutput(session.ID, id)
		return ok && state.Err != nil
	}
	comp.ActivityCallbacks.CommandBusy = func(text string) bool {
		id, err := protocol.ParseRequestID(text)
		return err == nil && r.commands.busy[commandViewKey{session.ID, id}]
	}
	if r.parent == nil {
		comp.ActivityCallbacks.ServiceLabel = nil
		comp.ActivityCallbacks.ServiceBusy = nil
	} else {
		comp.ActivityCallbacks.ServiceLabel = func(port int) string {
			if forward, _ := r.forward(r.controller.Target().String(), port); forward != nil && forward.State().Kind == "listening" {
				return strconv.Itoa(port) + " → " + strconv.Itoa(int(forward.LocalPort()))
			}
			return strconv.Itoa(port)
		}
		comp.ActivityCallbacks.ServiceBusy = func(port int) bool {
			_, busy := r.forward(r.controller.Target().String(), port)
			return busy
		}
	}
	if state, ok := r.controller.Commands(session.ID); ok {
		for _, value := range state.Items {
			if value.Status.Kind != "running" && value.Status.Kind != "stopping" {
				continue
			}
			command := composer.Command{ID: value.ID.String(), Command: value.Command, Started: time.UnixMilli(int64(value.StartedMs)), Status: composer.CommandRunning}
			if value.Status.Kind == "stopping" {
				command.Status = composer.CommandStopping
			}
			for _, service := range value.Services {
				command.Ports = append(command.Ports, int(service.Port))
			}
			if output, ok := r.controller.CommandOutput(session.ID, value.ID); ok && output.Known {
				stdout, stderr := output.Snapshot.Stdout.Text, output.Snapshot.Stderr.Text
				key := commandViewKey{session.ID, value.ID}
				if r.commands.outputCache == nil {
					r.commands.outputCache = map[commandViewKey]commandOutputCache{}
				}
				if cached, hit := r.commands.outputCache[key]; hit && cached.stdout == stdout && cached.stderr == stderr {
					command.Output = cached.formatted
				} else {
					formatted := tailCommandLines(stdout, stderr, 100)
					r.commands.outputCache[key] = commandOutputCache{stdout: stdout, stderr: stderr, formatted: formatted}
					command.Output = formatted
				}
			}
			activity.Commands = append(activity.Commands, command)
		}
	}
	if id, err := protocol.ParseRequestID(comp.ActiveCommand()); err == nil {
		key := commandViewKey{session.ID, id}
		if _, exists := r.commands.outputs[key]; !exists {
			release, err := r.controller.ObserveCommandOutput(r.ctx, session.ID, id, r.changed)
			if err == nil {
				r.commands.outputs[key] = release
			}
		}
	}
}
func (r *Runtime) pruneCommands() {
	if r.commands == nil {
		return
	}
	for session, release := range r.commands.releases {
		if !r.conversationSeen[session] {
			release()
			delete(r.commands.releases, session)
		}
	}
	active := map[commandViewKey]bool{}
	for session := range r.conversationSeen {
		if id, err := protocol.ParseRequestID(r.App.ComposerOn(r.controller.Target().String(), session.String()).ActiveCommand()); err == nil {
			active[commandViewKey{session, id}] = true
		}
	}
	for key, release := range r.commands.outputs {
		if !active[key] {
			release()
			delete(r.commands.outputs, key)
			delete(r.commands.outputCache, key)
		}
	}
	for key := range r.commands.outputCache {
		if !r.conversationSeen[key.session] {
			delete(r.commands.outputCache, key)
		}
	}
	r.pruneCommandDetails()
}

// tailCommandLines returns at most the last limit newline-separated lines of
// stdout and stderr joined by "\n" without splitting the full logs.
func tailCommandLines(stdout, stderr string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if stderr == "" {
		if cut := tailNewlineStart(stdout, limit); cut > 0 {
			return stdout[cut:]
		}
		return stdout
	}
	if stdout == "" {
		if cut := tailNewlineStart(stderr, limit); cut > 0 {
			return stderr[cut:]
		}
		return stderr
	}
	newlines := 0
	for i := len(stderr) - 1; i >= 0; i-- {
		if stderr[i] == '\n' {
			newlines++
			if newlines == limit {
				return stderr[i+1:]
			}
		}
	}
	// Count the separator newline inserted between stdout and stderr.
	newlines++
	if newlines == limit {
		return stderr
	}
	for i := len(stdout) - 1; i >= 0; i-- {
		if stdout[i] == '\n' {
			newlines++
			if newlines == limit {
				return stdout[i+1:] + "\n" + stderr
			}
		}
	}
	return stdout + "\n" + stderr
}

func tailNewlineStart(text string, limit int) int {
	newlines := 0
	for i := len(text) - 1; i >= 0; i-- {
		if text[i] == '\n' {
			newlines++
			if newlines == limit {
				return i + 1
			}
		}
	}
	return 0
}
func (x *conversationActions) stopWorkspaceCommand(text string) {
	session, ok := x.r.session(x.cv.ID)
	if !ok {
		return
	}
	id, err := protocol.ParseRequestID(text)
	if err != nil {
		return
	}
	key := commandViewKey{session.ID, id}
	if x.r.commands.busy[key] {
		return
	}
	x.r.commands.busy[key] = true
	x.r.execute(protocol.Command{Kind: "stop_command", Data: protocol.CommandStopCommandPayload{Session: session.ID, ID: id}}, func(c *ui.Context, out protocol.Output, err error) {
		delete(x.r.commands.busy, key)
		x.r.reportKeys(c, err, "background_stop_failed", "workspace_changed", "background_stop_unknown")
	})
}
