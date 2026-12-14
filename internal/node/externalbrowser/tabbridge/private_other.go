//go:build !darwin && !linux

package tabbridge

func privateDirectory(string) bool { return false }
