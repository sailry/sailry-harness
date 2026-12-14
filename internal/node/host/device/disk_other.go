//go:build !darwin

package device

import "github.com/shirou/gopsutil/v4/disk"

func physicalDisks(string, map[string]disk.IOCountersStat) []string { return nil }
