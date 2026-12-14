//go:build !sailry_no_device

package node

import "github.com/sailry/sailry-harness/internal/node/host/device"

func newDeviceManager() deviceManager { return device.NewSampler() }
