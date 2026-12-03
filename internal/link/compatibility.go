package link

import (
	"sync/atomic"

	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// ProductVersion is retained for single-threaded startup callers; concurrent
// readers and writers use CurrentProductVersion and SetProductVersion.
var ProductVersion = identity.OfficialVersion

var productVersionState atomic.Pointer[string]

// SetProductVersion atomically sets the runtime product version used by Link,
// Host and Node components. Passing an empty string clears the override.
func SetProductVersion(version string) {
	if version == "" {
		productVersionState.Store(nil)
		return
	}
	stored := version
	productVersionState.Store(&stored)
}

// CurrentProductVersion returns the active runtime product version without
// racing concurrent Host and Node callers.
func CurrentProductVersion() string {
	if v := productVersionState.Load(); v != nil {
		return *v
	}
	return ProductVersion
}

func CheckHost(hostProtocol *uint16, hostVersion *string) error {
	local := uint16(protocol.VERSION)
	version := CurrentProductVersion()
	return checkCompatibility(&local, &version, hostProtocol, hostVersion)
}

func checkCompatibility(controllerProtocol *uint16, controllerVersion *string, hostProtocol *uint16, hostVersion *string) error {
	if controllerProtocol != nil && hostProtocol != nil && *controllerProtocol == *hostProtocol {
		return nil
	}
	updateHost := false
	message := "Controller protocol could not be verified; update the controller"
	switch {
	case controllerProtocol == nil:
	case hostProtocol == nil:
		updateHost = true
		message = "Host protocol could not be verified; update Host"
	case *controllerProtocol > *hostProtocol:
		updateHost = true
		message = "Host protocol is older; update Host"
	default:
		message = "Host protocol is newer; update the controller"
	}
	return &protocol.Fault{
		Code: protocol.ErrorCodeConflict, Message: message,
		Details: &protocol.FaultDetails{
			Kind: "version_mismatch",
			Data: protocol.FaultDetailsVersionMismatchPayload{
				Controller: controllerVersion, Host: hostVersion,
				ControllerProtocol: controllerProtocol, HostProtocol: hostProtocol,
				UpdateHost: updateHost, Unverified: controllerProtocol == nil || hostProtocol == nil,
			},
		},
	}
}
