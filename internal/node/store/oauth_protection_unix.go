//go:build !windows

package store

// Direct user-bound data protection is only used on Windows.
func platformGrantData([]byte, []byte, bool) ([]byte, error) { return nil, errGrantProtection }
