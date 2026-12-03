package live

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) connectionSyncFrame(c *ui.Context) {
	state := r.connections
	if state.syncReading || r.network == nil || r.controller == nil || !r.controller.Connected() {
		return
	}
	revision := r.controller.ConfigurationFollowRevision()
	if revision == state.syncRevision || c.Now().Before(state.syncRetry) {
		return
	}
	state.syncReading = true
	r.async(func() {
		status, err := r.controller.ReadConfigurationFollow(r.ctx)
		r.enqueue(func(c *ui.Context) {
			state.syncReading = false
			if err != nil {
				state.syncRetry = c.Now().Add(5 * time.Second)
				return
			}
			previous := state.syncTargets
			state.syncRevision = revision
			state.syncTargets = make(map[string]protocol.ConfigurationFollowTarget, len(status.Targets))
			for _, target := range status.Targets {
				state.syncTargets[target.Host.String()] = target
			}
			for _, device := range r.projectDevices() {
				if device.Local || !device.Execution || device.SyncStatus != "failed" {
					continue
				}
				old := previous[device.ID]
				if old.Status == "failed" && old.Error != nil && old.Error.Message == device.SyncError {
					continue
				}
				name := device.Name
				if name == "" {
					name = device.ID[:8]
				}
				kit.Toast(c, kit.Failed, i18n.T(c, "connections_sync_error", "name", name, "reason", device.SyncError))
			}
		})
	})
}
