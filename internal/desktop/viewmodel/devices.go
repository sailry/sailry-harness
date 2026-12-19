package viewmodel

// HostNameCounts adds a short node ID only where a host label is ambiguous.
// The suffix is for display only and never becomes part of an editable name.
type HostNameCounts map[string]int

func (counts HostNameCounts) Label(name, id string) string {
	if counts[name] > 1 {
		return name + " (" + id[:min(8, len(id))] + ")"
	}
	return name
}

type Device struct {
	ID, Name, Platform string
	Execution, Online  bool
	Local              bool
	Controller         bool // An inbound desktop using this machine as its executor.
	Route              string
	RTT                int
	// OS is the operating system's version and Version the Sailry release
	// the device runs; each is empty until the device reports it.
	OS, Version           string
	SyncStatus, SyncError string
	CachedPlugins         int
}
