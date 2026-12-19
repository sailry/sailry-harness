package live

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/host"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/node/wsl"
	"github.com/sailry/sailry-harness/internal/protocol"
	"golang.org/x/mod/semver"
)

// The paired link already samples the running version. Resolve the product
// release once for the whole desktop, not once per peer or rendered row.
type hostReleaseCache struct {
	pending bool
	version string
	checked time.Time
	visible bool
}

func (s *liveHost) updateOnline() bool {
	return s.update.paired && !s.view.Revoking && s.owner != nil && s.owner.controller != nil && s.owner.controller.Target() == s.node && s.owner.controller.Connected()
}

// Only scan a peer's activity when its snapshot changes. The Host also
// checks for work at admission, including work outside this client's view.
func (s *liveHost) updateActivity() (bool, bool) {
	u := s.update
	if !s.updateOnline() {
		u.known = false
		return false, false
	}
	snapshot, rev := s.owner.snapshotAt()
	if u.known && u.activityOwner == s.owner && u.activityRev == rev {
		return u.busy, true
	}
	u.known = snapshot.Node == s.node
	u.activityOwner, u.activityRev = s.owner, rev
	u.busy = false
	for _, t := range snapshot.Terminals {
		if t.Status.Kind == "running" {
			u.busy = true
			break
		}
	}
	if !u.busy {
		for _, session := range snapshot.Sessions {
			if archiveBusy(session, client.LaneOf(session)) {
				u.busy = true
				break
			}
		}
	}
	return u.busy, u.known
}

func (r *Runtime) connectionUpdateRow(id string) settings.HostUpdateRow {
	s := r.hosts[id]
	if s == nil || s.view.Local || s.update == nil || s.view.Update == nil || !s.update.paired {
		return settings.HostUpdateRow{}
	}
	u, v := s.update, s.view.Update
	row := settings.HostUpdateRow{Current: strings.TrimPrefix(s.view.Runtime.Version, "v"), Target: v.Target, Phase: "idle", Offline: !s.updateOnline(), Error: u.failure}
	switch {
	case u.verifiedTarget != "":
		row.Phase = "reconnecting"
	case u.preparing:
		row.Phase = "applying"
	case u.waiting:
		row.Phase = "waiting"
	case row.Offline:
		if v.Phase == host.UpdateFailed {
			row.Phase = "failed"
		}
		return row
	case !u.verifiedUntil.IsZero():
		row.Phase = "success"
	case s.view.MonitorUnavailable || s.info != nil && !s.info.SelfUpdate:
		row.Phase = "unsupported"
	case s.info == nil:
		if s.infoPending {
			row.Phase = "checking"
		} else if s.infoError != "" {
			row.Phase = "failed"
			row.Error = "live_update_failed"
		}
	case v.Phase == host.Checking:
		row.Phase = "checking"
	case v.Phase == host.UpdateFailed:
		row.Phase = "failed"
	case v.Phase == host.Staged && u.failure != "":
		row.Phase = "retry"
	case hostUpdateAvailable(row.Current, row.Target):
		row.Phase = "available"
	case v.Phase == host.Current:
		row.Phase, row.Target = "current", ""
	}
	if row.Phase == "available" || row.Phase == "retry" {
		row.Busy, _ = s.updateActivity()
	}
	return row
}

func (r *Runtime) checkConnectedHosts() {
	for id := range r.hosts {
		row := r.connectionUpdateRow(id)
		if !row.Offline {
			switch row.Phase {
			case "idle", "current", "success", "available", "failed", "retry":
				r.refreshHostRelease(r.hosts[id], true)
			}
		}
	}
}

func (r *Runtime) refreshHostRelease(s *liveHost, force bool) {
	u, v := s.update, s.view.Update
	if !s.updateOnline() || u.preparing || u.waiting || u.verifiedTarget != "" || v.Phase == host.Checking || r.connections == nil {
		return
	}
	if s.info == nil {
		if !s.infoPending {
			r.readHostInfo(s)
		}
		return
	}
	if !s.info.SelfUpdate {
		return
	}
	cache := &r.connections.releases
	u.verifiedUntil = time.Time{}
	u.failure = ""
	u.checkPending = true
	v.Phase, v.Error, v.Note = host.Checking, "", ""
	if cache.pending {
		return
	}
	if !force && cache.version != "" && time.Since(cache.checked) < 15*time.Minute {
		s.applyHostRelease(cache.version, cache.checked)
		return
	}
	cache.pending = true
	release := r.hostRelease()
	r.async(func() {
		ctx, cancel := context.WithTimeout(r.ctx, 35*time.Second)
		defer cancel()
		version, err := wsl.ResolveRelease(ctx, release)
		if err != nil {
			version = ""
		}
		r.enqueue(func(c *ui.Context) {
			cache.pending, cache.checked, cache.version = false, time.Now(), version
			for _, candidate := range r.hosts {
				if candidate.update != nil && candidate.update.checkPending {
					candidate.applyHostRelease(version, cache.checked)
				}
			}
		})
	})
}

func (s *liveHost) applyHostRelease(target string, checked time.Time) {
	u, v := s.update, s.view.Update
	u.checkPending = false
	u.lastCheck = checked
	current := strings.TrimPrefix(s.view.Runtime.Version, "v")
	target = strings.TrimPrefix(target, "v")
	v.Current, v.Target = current, target
	switch {
	case !s.updateOnline():
		v.Phase = host.Idle
	case !semver.IsValid("v"+current) || !semver.IsValid("v"+target):
		s.failSelfUpdate("live_update_failed", false)
	case hostUpdateAvailable(current, target):
		v.Phase = host.Available
	default:
		v.Phase = host.Current
	}
}

func (r *Runtime) runConnectionUpdate(id string, expected settings.HostUpdateRow) {
	if expected.Phase == "" || expected != r.connectionUpdateRow(id) {
		return
	}
	s := r.hosts[id]
	if expected.Phase == "waiting" {
		s.update.waiting = false
		return
	}
	if expected.Offline {
		return
	}
	switch expected.Phase {
	case "idle", "failed", "current", "success":
		r.refreshHostRelease(s, true)
	case "available", "retry":
		if !hostUpdateAvailable(expected.Current, expected.Target) {
			return
		}
		s.update.failure = ""
		s.view.Update.Current = expected.Current
		s.view.Update.Phase = host.Available
		if expected.Busy {
			s.update.waiting = true
			return
		}
		r.requestSelfUpdate(s)
	}
}

func (s *liveHost) failSelfUpdate(key string, retry bool) {
	u, v := s.update, s.view.Update
	u.failure = key
	u.preparing, u.waiting, u.checkPending = false, false, false
	u.verifiedTarget = ""
	u.lastCheck = time.Now()
	v.Phase, v.Error, v.Retry = host.UpdateFailed, key, host.Check
	if retry {
		v.Phase, v.Retry = host.Staged, host.Apply
	}
}

func (r *Runtime) requestSelfUpdate(s *liveHost) {
	u, v := s.update, s.view.Update
	if u.preparing || u.verifiedTarget != "" || u.checkPending {
		return
	}
	if r.network == nil || !s.updateOnline() || s.info == nil || !s.info.SelfUpdate || s.info.Node != s.node || r.connections == nil || r.connections.revoking[s.view.ID] {
		s.failSelfUpdate("host_update_unsupported", false)
		return
	}
	if v.Current != strings.TrimPrefix(s.view.Runtime.Version, "v") || !hostUpdateAvailable(v.Current, v.Target) {
		s.failSelfUpdate("host_update_target_changed", false)
		return
	}
	busy, known := s.updateActivity()
	if !known {
		s.failSelfUpdate("host_update_activity_unknown", false)
		return
	}
	if busy {
		u.waiting = true
		return
	}
	u.waiting, u.preparing = false, true
	v.Phase, v.Error = host.Applying, ""
	owner, target := s.owner, v.Target
	command := protocol.Command{Kind: "update_host", Data: protocol.CommandUpdateHostPayload{ExpectedCurrent: v.Current, Target: target}}
	r.async(func() {
		ctx, cancel := context.WithTimeout(owner.ctx, 90*time.Second)
		defer cancel()
		result, err := owner.controller.Do(ctx, command)
		r.enqueue(func(c *ui.Context) {
			if r.hosts[s.view.ID] != s || !u.preparing || !u.paired || r.network == nil {
				return
			}
			u.preparing = false
			if err == nil && result.Kind != "host_update_started" {
				s.failSelfUpdate("host_update_verify_failed", false)
				return
			}
			if err != nil {
				switch faultCode(err) {
				case protocol.ErrorCodeBusy:
					s.failSelfUpdate("host_update_activity_unknown", true)
					return
				case protocol.ErrorCodeConflict, protocol.ErrorCodeInvalidRequest, protocol.ErrorCodeUnavailable:
					s.failSelfUpdate("host_update_target_changed", false)
					return
				case protocol.ErrorCodeNotConfigured, protocol.ErrorCodePermissionDenied:
					s.failSelfUpdate("host_update_unsupported", false)
					return
				case protocol.ErrorCodeOutcomeUnknown: // Inspect only; never replay an uncertain restart.
				default:
					s.failSelfUpdate("live_update_failed", true)
					return
				}
			}
			r.beginVerification(s, target, c.Now())
		})
	})
}

func (r *Runtime) beginVerification(s *liveHost, target string, now time.Time) {
	u := s.update
	u.verifiedUntil = time.Time{}
	u.verifiedTarget = target
	u.deadline, u.nextVerify = now.Add(3*time.Minute), now
	s.view.Update.Phase = host.RestartWait
	r.network.mu.Lock()
	if peer := r.network.peers[s.node]; peer != nil {
		u.inspection = peer.inspection
	}
	r.network.mu.Unlock()
}

func (r *Runtime) verifyHost(c *ui.Context, s *liveHost) {
	u, now := s.update, c.Now()
	if !now.Before(u.deadline) {
		s.failSelfUpdate("host_update_verify_failed", false)
		return
	}
	r.network.mu.Lock()
	peer := r.network.peers[s.node]
	fresh := peer != nil && peer.inspected > u.inspection && peer.err == nil && peer.info.Execution && peer.info.Compatibility() == nil && peer.online && peer.trust.Direction.AllowsOutbound() && peer.info.SoftwareVersion != nil && strings.TrimPrefix(*peer.info.SoftwareVersion, "v") == u.verifiedTarget
	r.network.mu.Unlock()
	if fresh && s.updateOnline() {
		s.view.Runtime.Version = u.verifiedTarget
		*s.view.Update = host.Update{Phase: host.Current, Current: u.verifiedTarget, Target: u.verifiedTarget, Progress: -1}
		u.verifiedTarget = ""
		u.verifiedUntil = now.Add(4 * time.Second)
		u.lastCheck = time.Now()
		s.infoNext = time.Time{}
		kit.Toast(c, kit.Done, i18n.T(c, "host_updated"))
		r.wakeAfter(c, 4*time.Second)
		return
	}
	if !now.Before(u.nextVerify) {
		u.nextVerify = now.Add(4 * time.Second)
		r.network.inspect(s.node)
	}
	r.wakeAfter(c, u.nextVerify.Sub(now))
}

func (r *Runtime) hostUpdatesFrame(c *ui.Context) {
	visible := r.connectionsOpen()
	entered := visible && !r.connections.releases.visible
	r.connections.releases.visible = visible
	for id, s := range r.hosts {
		u := s.update
		if u == nil || s.view.Local {
			continue
		}
		if !u.paired || s.view.Revoking || r.connections.revoking[id] {
			u.waiting, u.online = false, false
			if !u.paired && (u.preparing || u.verifiedTarget != "") {
				s.failSelfUpdate("host_update_verify_failed", false)
			}
			continue
		}
		online := s.updateOnline()
		connected := online && !u.online
		u.online = online
		if u.verifiedTarget != "" {
			r.verifyHost(c, s)
			continue
		}
		if u.preparing || u.checkPending {
			continue
		}
		if !online {
			u.waiting = false
			continue
		}
		if u.waiting {
			r.requestSelfUpdate(s)
			continue
		}
		if !u.verifiedUntil.IsZero() && !c.Now().Before(u.verifiedUntil) {
			u.verifiedUntil = time.Time{}
		}
		if s.info == nil && !s.infoPending && !s.view.MonitorUnavailable && !c.Now().Before(s.infoNext) {
			r.readHostInfo(s)
		}
		if s.info == nil || !s.info.SelfUpdate || s.view.MonitorUnavailable {
			continue
		}
		age := time.Since(u.lastCheck)
		if s.view.Update.Phase == host.Staged && !connected {
			continue
		}
		if connected || age >= time.Hour || entered && age >= 15*time.Minute {
			r.refreshHostRelease(s, false)
		}
	}
}
