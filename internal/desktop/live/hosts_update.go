package live

import (
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/host"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/node/wsl"
	"github.com/sailry/sailry-harness/internal/protocol"
	"golang.org/x/mod/semver"
)

type hostUpdate struct {
	form                                             bool
	draft                                            settings.ConnectionDraft
	online, paired, waiting, preparing, checkPending bool
	lastCheck, verifiedUntil, nextVerify, deadline   time.Time
	inspection                                       uint64
	verifiedTarget, failure                          string
	activityOwner                                    *Runtime
	activityRev                                      uint64
	busy, known                                      bool
}

func hostUpdateAvailable(current, target string) bool {
	current = "v" + strings.TrimPrefix(current, "v")
	target = "v" + strings.TrimPrefix(target, "v")
	return semver.IsValid(current) && semver.IsValid(target) && semver.Compare(target, current) > 0
}

func (r *Runtime) hostRelease() identity.HostRelease {
	if updates := r.localRuntime().updates; updates != nil {
		return updates.hostRelease
	}
	return identity.HostRelease{}
}

func (r *Runtime) hostUpdateAvailable(state *liveHost) bool {
	if state.view.Update == nil {
		return false
	}
	target := state.view.Update.Target
	if target == "" && !r.hostRelease().Published() {
		target = link.CurrentProductVersion()
	}
	return hostUpdateAvailable(state.view.Runtime.Version, target)
}

func (r *Runtime) advanceHostUpdate(id string, expected host.Update) {
	state := r.hostState(id)
	if state == nil || state.view.Update == nil || *state.view.Update != expected {
		return
	}
	if u := state.update; u != nil && (u.waiting || u.preparing || u.verifiedTarget != "") {
		return
	}
	action, _, ok := expected.Primary()
	if !ok || state.install != nil && (state.install.active || state.install.running) {
		return
	}
	defer r.hostUpdateChanged()
	if !state.view.Local {
		switch action {
		case host.Check:
			r.refreshHostRelease(state, true)
		case host.Download:
			state.view.Update.Phase = host.Staged
		case host.Apply:
			row := r.connectionUpdateRow(id)
			if row.Phase == "available" || row.Phase == "retry" {
				r.runConnectionUpdate(id, row)
			}
		}
		return
	}
	if state.install != nil && (state.install.uncertain || state.install.partial || state.install.networkFix != nil) {
		state.install.active = true
		state.update.form = true
		state.view.Update.Error = ""
		r.recoverSSH(state.install)
		return
	}
	switch action {
	case host.Check:
		r.checkHostUpdate(state)
	case host.Download:
		state.view.Update.Phase = host.Staged
		state.view.Update.Progress = -1
	case host.Apply:
		if state.install != nil && state.install.profile != nil && state.install.retry.Kind != "" {
			state.install.active = true
			state.update.form = true
			state.view.Update.Error = ""
			r.executeSSH(state.install, state.install.retry)
			return
		}
		state.update.form = true
		if state.update.draft.Port == "" {
			state.update.draft = settings.ConnectionDraft{Method: settings.ByPassword, Port: "22", Name: state.view.Name}
		}
	}
}

func (r *Runtime) checkHostUpdate(state *liveHost) {
	view := state.view.Update
	view.Phase, view.Error, view.Note, view.Progress = host.Checking, "", "", -1
	if r.network == nil || r.network.endpoint == nil {
		r.enqueue(func(c *ui.Context) {
			r.failHostCheck(c, state, errors.New("Host network is unavailable"))
		})
		return
	}
	network := r.network
	var peer *networkPeer
	for _, candidate := range network.snapshot() {
		if candidate.address.ID.String() == state.view.ID {
			copy := candidate
			peer = &copy
			break
		}
	}
	if peer == nil {
		r.enqueue(func(c *ui.Context) {
			r.failHostCheck(c, state, errors.New("Host is no longer paired"))
		})
		return
	}
	release := r.hostRelease()
	r.async(func() {
		info, err := network.endpoint.Inspect(r.ctx, peer.address)
		var target string
		if err == nil {
			target, err = wsl.ResolveRelease(r.ctx, release)
		}
		r.enqueue(func(c *ui.Context) {
			if r.hostState(state.view.ID) != state || state.view.Update.Phase != host.Checking {
				return
			}
			if err != nil {
				r.failHostCheck(c, state, err)
				return
			}
			current := ""
			if info.SoftwareVersion != nil {
				current = strings.TrimPrefix(*info.SoftwareVersion, "v")
			}
			if !info.Execution || !semver.IsValid("v"+current) || !semver.IsValid("v"+target) {
				r.failHostCheck(c, state, errors.New("Host version could not be verified"))
				return
			}
			view.Current, view.Target, view.Phase = current, target, host.Current
			if !release.Published() {
				view.Note = "host_update_local_artifacts"
			}
			if hostUpdateAvailable(current, target) {
				view.Phase = host.Available
			}
			state.view.Runtime.Version = current
		})
	})
}

func (r *Runtime) failHostCheck(c *ui.Context, state *liveHost, err error) {
	state.view.Update.Phase, state.view.Update.Error, state.view.Update.Retry = host.UpdateFailed, err.Error(), host.Check
	r.reportSSH(c, err, true)
}

func (r *Runtime) closeHostUpdate(state *liveHost) {
	state.update.form = false
	if state.install != nil && state.install.active {
		r.cancelSSH(state.install)
		state.view.Update.Phase = host.Staged
	}
}

func (r *Runtime) submitHostUpdate(c *ui.Context, state *liveHost) {
	update := state.update
	if !update.form || state.install != nil && (state.install.active || state.install.running) {
		return
	}
	recovery := state.install != nil && (state.install.uncertain || state.install.partial || state.install.networkFix != nil)
	if recovery {
		state.install.active = true
		r.recoverSSH(state.install)
		return
	}
	if state.install != nil && state.install.draft == update.draft && state.install.retry.Kind != "" {
		state.install.active = true
		r.executeSSH(state.install, state.install.retry)
		return
	}
	// The connection this Host was updated through is saved
	// again at its revision, keeping a credential left blank.
	var saved *protocol.SshProfile
	if state.install != nil {
		saved = state.install.profile
	}
	command, err := sshSaveCommand(update.draft, saved)
	if err != nil {
		r.reportSSH(c, err, true)
		return
	}
	node := state.node
	operation := &sshInstallation{state: state, draft: update.draft, profile: saved, expected: &node, active: true, stage: "connecting", completed: func(ok bool) {
		if ok {
			update.form = false
			update.draft.Password, update.draft.Key, update.draft.Passphrase = "", "", ""
		}
	}}
	state.install = operation
	state.view.Update.Error = ""
	r.executeSSH(operation, command)
}
