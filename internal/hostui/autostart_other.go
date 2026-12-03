//go:build !windows

package hostui

func defaultWindowsRunStore() WindowsRunStore {
	return nil
}
