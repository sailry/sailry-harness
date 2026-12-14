package moduleapi

import "github.com/sailry/sailry-harness/internal/device"

// DeviceManagementEnabled reports whether the Node can register its device
// monitor. The legacy runtime and management switches still disable it.
func (a Assembly) DeviceManagementEnabled() bool {
	return device.Available && !a.DisableManagementRoutes && !a.DisableRuntimeManagement && !a.DisableDeviceManagement
}
