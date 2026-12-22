package settings

import (
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// Method is how a host is added.
type Method int

const (
	ByPairing Method = iota
	ByPassword
	ByPrivateKey
	ByKeyFile
	ByAgent
	ByWSL
)

// SSH is whether the method logs in over SSH.
func (method Method) SSH() bool { return method != ByPairing && method != ByWSL }

// Sharing scopes of an SSH host's saved connection.
const (
	ScopePrivate = iota
	ScopeGlobal
	ScopeProjects
)

// ProjectChoice is a project a saved connection can be shared with.
type ProjectChoice struct{ ID, Name string }

// ConnectionStatus is what the backend reports of the page's operations
// beyond the dialog's own draft.
type ConnectionStatus struct {
	// Recovery is an installation whose outcome is uncertain: the dialog
	// locks its draft and offers Check status instead of Install.
	Recovery bool
	// Saved is the authentication of the connection this dialog already
	// saved, ByPairing for none: its secret left blank keeps the saved one.
	Saved Method
	// Projects are the local Node's projects, for the sharing scope.
	Projects []ProjectChoice
	// Distributions are the WSL distributions a Host can be installed in.
	Distributions                             []string
	DistributionsLoading, DistributionsLoaded bool
	// SSHUnavailable hides SSH Host installation when the local product
	// assembly does not ship an SSH module.
	SSHUnavailable bool
	// WSLUnavailable hides installation when the product has no Host feed.
	WSLUnavailable bool
	// Revoking are the devices whose pairing is being removed, by ID.
	Revoking map[string]bool
}

// SetConnectionStatus is the backend's report, each frame.
func (m *Model) SetConnectionStatus(status ConnectionStatus) { m.pairing.Status = status }

// ConnectionForm holds the editable pairing and sharing fields used by the
// Connections page and projected to the live adapter through ConnectionDraft.
type ConnectionForm struct {
	AddOpen, JoinOpen, PhoneOpen              bool
	Method, Authentication                    Method
	Relay                                     int
	Address, Code, Name, Host, Port, Username string
	Password, Key, Passphrase                 string
	Scope                                     int
	SharedProjects                            map[string]*bool
	DistributionChoice                        int
	Revoking                                  *viewmodel.Device
	Rename                                    HostRename
	Status                                    ConnectionStatus
}

// HostRename keeps a local draft keyed by node, independent of list ordering.
type HostRename struct {
	generation uint64
	open       bool
	id, name   string
}

func (d *HostRename) Open(id, name string) {
	*d = HostRename{generation: d.generation + 1, open: true, id: id, name: name}
}

// HostRenameDialog follows dialog ownership while allowing an active
// text field to keep its draft across device and latency updates.
func (m *Model) HostRenameDialog(c *ui.Context) {
	d := &m.pairing.Rename
	type owner struct {
		open       bool
		generation uint64
	}
	active := ObserveValue(m, func() owner { return owner{d.open, d.generation} })
	ui.Dynamic(func() {
		if active().open {
			d.Dialog(c, &ConnectionActions{RenameHost: func(id, name string) bool {
				a := m.ConnectionActions
				return a != nil && a.RenameHost != nil && a.RenameHost(id, name)
			}})
		}
	})
}

func (d *HostRename) Dialog(c *ui.Context, actions *ConnectionActions) {
	if !d.open {
		return
	}
	DraftDialog(c, "rename-host-"+d.id, &d.open, "workspace_rename", []DraftField{
		{Label: "settings_name", Hint: "host_alias_hint", Value: &d.name},
	}, func() string {
		name := strings.TrimSpace(d.name)
		if name == "local_host_name" || name == d.id || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return "directory_invalid_name"
		}
		if actions == nil || actions.RenameHost == nil || !actions.RenameHost(d.id, name) {
			return "directory_host_unavailable"
		}
		return ""
	})
}

type pairing = ConnectionForm

func (m *Model) ConnectionForm() *ConnectionForm { return &m.pairing }

func (m *Model) ConnectionGeneration() uint64 { return m.connectionGeneration }

// sharedProjects are the offered projects the draft shares with, joined by
// commas in the offered order.
func (pr *ConnectionForm) sharedProjects() string {
	if pr.Scope != ScopeProjects {
		return ""
	}
	var ids []string
	for _, project := range pr.Status.Projects {
		if on := pr.SharedProjects[project.ID]; on != nil && *on {
			ids = append(ids, project.ID)
		}
	}
	return strings.Join(ids, ",")
}

// distributionName is the chosen WSL distribution, "" for none.
func (pr *ConnectionForm) distributionName() string {
	if pr.DistributionChoice < 0 || pr.DistributionChoice >= len(pr.Status.Distributions) {
		return ""
	}
	return pr.Status.Distributions[pr.DistributionChoice]
}

// AddHost opens the Add host dialog over the Connections page.
func (s *State) AddHost() {
	s.connectionGeneration++
	s.pairing = ConnectionForm{Port: "22", AddOpen: true, Status: s.pairing.Status}
}

// JoinExecutor opens the claim form for this computer.
func (s *State) JoinExecutor() {
	s.connectionGeneration++
	s.pairing = ConnectionForm{JoinOpen: true, Status: s.pairing.Status}
}

func (s *State) ConnectPhone() {
	s.connectionGeneration++
	s.pairing = ConnectionForm{PhoneOpen: true, Status: s.pairing.Status}
}
