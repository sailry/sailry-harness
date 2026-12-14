package node

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/device"
	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDeviceManagement(t *testing.T) {
	for _, tc := range []struct {
		name    string
		a       moduleapi.Assembly
		enabled bool
	}{
		{"default", moduleapi.Assembly{}, device.Available},
		{"without connections", moduleapi.Assembly{DisableConnectionManagement: true}, device.Available},
		{"without devices", moduleapi.Assembly{DisableDeviceManagement: true}, false},
		{"without runtime", moduleapi.Assembly{DisableRuntimeManagement: true}, false},
		{"without management", moduleapi.Assembly{DisableManagementRoutes: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := serviceTestNode(t, tc.a)
			if n.modules.DeviceManagementEnabled() != tc.enabled || (n.hostSampler != nil) != tc.enabled {
				t.Fatalf("want device manager enabled=%v", tc.enabled)
			}
			for _, cmd := range []protocol.Command{
				{Kind: "inspect_host"},
				{Kind: "read_host_metrics", Data: protocol.CommandReadHostMetricsPayload{Detailed: true}},
				{Kind: "stop_host_process", Data: protocol.CommandStopHostProcessPayload{Pid: 1, StartedAtSecs: 1}},
			} {
				if tc.enabled {
					if err := n.checkCommandModule(cmd); err != nil {
						t.Errorf("%s unavailable: %v", cmd.Kind, err)
					}
					continue
				}
				req := protocol.NewRequest(n.ID(), cmd)
				requireValidModuleRequest(t, req)
				accepted, err := n.Dispatch(t.Context(), n.ID(), req)
				requireModuleUnavailable(t, err)
				if accepted.Completion != nil {
					t.Fatalf("%s admitted without a device manager", cmd.Kind)
				}
			}
		})
	}
}
