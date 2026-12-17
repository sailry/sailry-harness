//go:build !windows

package tabbridge

// On macOS and Linux the manifest's location is its registration.
func register(browser, path string) error { return nil }
