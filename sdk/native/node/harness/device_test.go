package harness_test

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/device"
	"github.com/sailry/sailry-harness/sdk/native/node"
	"github.com/sailry/sailry-harness/sdk/native/node/api"
)

func TestDeviceCompatibility(t *testing.T) {
	var preset api.Assembly = node.HarnessAssembly()
	if preset.DeviceManagementEnabled() != device.Available {
		t.Fatal("legacy preset changed the build default")
	}
	var custom node.Assembly = api.Assembly{DisableDeviceManagement: true}
	if custom.DeviceManagementEnabled() || custom.DisableConnectionManagement || custom.DisableRuntimeManagement {
		t.Fatal("device opt-out changed unrelated management groups")
	}
}
