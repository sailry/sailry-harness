package contract

import (
	"slices"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// DatabaseOperation is everything an external database operation needs after
// the storage lease is released. It carries secrets: never log, encode or
// return it to a controller.
type DatabaseOperation struct {
	Profile  protocol.DatabaseProfile
	Password protocol.Secret
	// Ssh is set only for an SSH-tunnelled profile.
	Ssh   *DatabaseTunnel
	Query *DatabaseQuery
	// Browse is set only for browse_database.
	Browse *DatabaseBrowse
	// Storage is the Node profile directory external SQLite must not access.
	Storage string
}

type DatabaseTunnel struct {
	Profile    protocol.SshProfile
	Credential protocol.SshCredential
}

type DatabaseQuery struct {
	Sql       string
	RowLimit  int
	TimeoutMs uint64
}

type DatabaseBrowse struct {
	Database *string
}

// ConnectionCatalog is what one conversation may see of the saved database
// and SSH profiles. Credentials stay behind the Node workers.
type ConnectionCatalog struct {
	Bound     *protocol.ConnectionResource
	Databases []protocol.DatabaseProfile
	Ssh       []protocol.SshProfile
}

func (catalog ConnectionCatalog) Resources() []protocol.ConnectionResource {
	resources := make([]protocol.ConnectionResource, 0, len(catalog.Databases)+len(catalog.Ssh))
	for _, profile := range catalog.Databases {
		resources = append(resources, DatabaseResource(profile.ID))
	}
	for _, profile := range catalog.Ssh {
		resources = append(resources, SshResource(profile.ID))
	}
	return resources
}

func (catalog *ConnectionCatalog) Restrict(targets []protocol.ConnectionResource) {
	catalog.Databases = slices.DeleteFunc(catalog.Databases, func(profile protocol.DatabaseProfile) bool {
		return !ContainsConnection(targets, DatabaseResource(profile.ID))
	})
	catalog.Ssh = slices.DeleteFunc(catalog.Ssh, func(profile protocol.SshProfile) bool {
		return !ContainsConnection(targets, SshResource(profile.ID))
	})
}

// ConnectionIdentity returns a comparable kind and identifier. Resource data
// is a value in constructed commands and a pointer after decoding.
func ConnectionIdentity(resource protocol.ConnectionResource) (string, string, bool) {
	switch resource.Kind {
	case "database":
		if id, valid := protocol.DataAs[protocol.DatabaseID](resource.Data); valid {
			return resource.Kind, id.String(), true
		}
	case "ssh":
		if id, valid := protocol.DataAs[protocol.SshID](resource.Data); valid {
			return resource.Kind, id.String(), true
		}
	}
	return "", "", false
}

func SameConnection(left, right protocol.ConnectionResource) bool {
	leftKind, leftID, leftValid := ConnectionIdentity(left)
	rightKind, rightID, rightValid := ConnectionIdentity(right)
	return leftValid && rightValid && leftKind == rightKind && leftID == rightID
}

func ContainsConnection(resources []protocol.ConnectionResource, target protocol.ConnectionResource) bool {
	return slices.ContainsFunc(resources, func(candidate protocol.ConnectionResource) bool { return SameConnection(candidate, target) })
}

func DatabaseResource(id protocol.DatabaseID) protocol.ConnectionResource {
	return protocol.ConnectionResource{Kind: "database", Data: id}
}

func SshResource(id protocol.SshID) protocol.ConnectionResource {
	return protocol.ConnectionResource{Kind: "ssh", Data: id}
}
