package live

import (
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func faultConfigurationReason(err error) protocol.ConfigurationReason {
	var f *protocol.Fault
	if errors.As(err, &f) && f != nil {
		return f.ConfigurationReason()
	}
	return ""
}

func (r *Runtime) reportKeys(c *ui.Context, err error, failed, conflict, unknown string) {
	if err == nil {
		return
	}
	outcome, key := outcomeKey(err, failed, conflict, unknown)
	title := i18n.T(c, key)
	if outcome == kit.Failed && key == failed {
		if detail := safeFaultDetail(err); detail != "" {
			kit.Error(c, title, detail)
		} else {
			kit.Toast(c, outcome, title)
		}
	} else {
		kit.Toast(c, outcome, title)
	}
	// The failed key names the action whichever outcome was shown.
	kit.RecordFailure("desktop", failed, outcome, err)
}

// safeFaultDetail exposes a bounded protocol reason under a generic failure
// toast. Arbitrary local errors can contain paths or implementation details.
func safeFaultDetail(err error) string {
	message := strings.Join(strings.Fields(faultMessage(err)), " ")
	if message == "" {
		return ""
	}
	const maxRunes = 240
	if len([]rune(message)) > maxRunes {
		message = string([]rune(message)[:maxRunes-1]) + "…"
	}
	return message
}

// outcomeKey selects the toast for a failed action by its fault.
func outcomeKey(err error, failed, conflict, unknown string) (kit.Outcome, string) {
	outcome, key := kit.Failed, failed
	switch faultCode(err) {
	case protocol.ErrorCodeConflict, protocol.ErrorCodeRevisionConflict:
		outcome, key = kit.Conflict, conflict
	case protocol.ErrorCodeOutcomeUnknown:
		outcome, key = kit.Uncertain, unknown
	}
	if failed == "provider_login_failed" {
		switch faultConfigurationReason(err) {
		case protocol.ConfigurationPluginUnavailable:
			return kit.Failed, "provider_login_plugin_unavailable"
		case protocol.ConfigurationPluginDisabled:
			return kit.Failed, "provider_login_plugin_disabled"
		}
	}
	if faultMessage(err) == "resource host is offline" {
		key = "resource_offline_action"
	}
	return outcome, key
}

func (r *Runtime) providerCommand(command protocol.Command, done func(protocol.Output, bool)) {
	r.execute(command, func(c *ui.Context, out protocol.Output, err error) {
		r.reportKeys(c, err, "provider_save_failed", "provider_revision_changed", "provider_save_unknown")
		if done != nil {
			done(out, err == nil)
		}
	})
}
