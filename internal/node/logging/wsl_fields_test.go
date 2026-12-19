package logging

import "testing"

func TestRemoteWSLPreflightFields(t *testing.T) {
	t.Parallel()
	fields := Fields{"area": "command", "operation": "install_wsl_host", "phase": Failed, "code": "unavailable", "stage": "wsl_preflight", "reason": "wsl_systemd_starting"}
	if got := Remote(Remote(fields)); got["reason"] != fields["reason"] || got["stage"] != fields["stage"] {
		t.Fatalf("lost preflight classification on retry: %v", got)
	}
	for _, tc := range []struct {
		key   string
		value any
	}{
		{"area", "desktop"}, {"operation", "update_ssh_host"}, {"phase", Completed},
		{"code", "cancelled"}, {"code", "outcome_unknown"}, {"stage", "wsl_install"},
		{"reason", "wsl_private_token"}, {"reason", true}, {"reason", "ssh_dial_failed"},
	} {
		previous := fields[tc.key]
		fields[tc.key] = tc.value
		if got := Remote(fields); got["reason"] != nil {
			t.Errorf("unexpected reason for %s=%v: %v", tc.key, tc.value, got)
		}
		fields[tc.key] = previous
	}
}
