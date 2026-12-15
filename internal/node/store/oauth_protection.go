package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Each encrypted slot remains inside the original SQLite transaction. A
// rollback, rotation, or deletion never requires a second credential write.
const sealedGrantPrefix = "sailry:pkce:v1:"

var errGrantProtection = errors.New("provider sign-in needs an available operating system credential store")

type lockedGrant struct {
	revision uint64
	sealed   protocol.Secret
}

func usesPKCE(auth providerAuthorization) bool {
	if auth.Auth != nil && auth.Auth.Declaration.Flow.Kind == "pkce" {
		return true
	}
	if auth.Authentication != protocol.AuthenticationPlugin {
		return false
	}
	// Plugin accounts keep the immutable declaration in the grant itself.
	var envelope struct {
		Record struct {
			Target struct {
				Declaration struct {
					Flow struct{ Kind string }
				}
			}
		}
	}
	return json.Unmarshal([]byte(auth.Key.Expose()), &envelope) == nil && envelope.Record.Target.Declaration.Flow.Kind == "pkce"
}

func sealProviderGrant(ctx context.Context, db *sql.Conn, owner protocol.ProviderID, id protocol.CredentialID, revision uint64, grant protocol.Secret) (protocol.Secret, error) {
	raw := []byte(grant.Expose())
	defer clear(raw)
	data, err := protectProviderGrant(ctx, db, owner, id, revision, raw, true)
	if err != nil {
		return protocol.Secret{}, errGrantProtection
	}
	return protocol.NewSecret(sealedGrantPrefix + base64.RawStdEncoding.EncodeToString(data)), nil
}

func openProviderGrant(ctx context.Context, db *sql.Conn, owner protocol.ProviderID, id protocol.CredentialID, revision uint64, grant protocol.Secret) (protocol.Secret, error) {
	data, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(grant.Expose(), sealedGrantPrefix))
	if err != nil || len(data) == 0 {
		return protocol.Secret{}, errGrantProtection
	}
	raw, err := protectProviderGrant(ctx, db, owner, id, revision, data, false)
	if err != nil {
		return protocol.Secret{}, errGrantProtection
	}
	defer clear(raw)
	return protocol.NewSecret(string(raw)), nil
}

// The profile owner holds the advisory lock; cache only the key handle until Close.
var grantKeys = struct {
	sync.Mutex
	byProfile map[string]cipher.AEAD
}{byProfile: make(map[string]cipher.AEAD)}

func grantAEAD(key []byte) (cipher.AEAD, error) {
	defer clear(key)
	if len(key) != 32 {
		return nil, errGrantProtection
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func forgetProviderGrantKey(node protocol.NodeID) {
	grantKeys.Lock()
	defer grantKeys.Unlock()
	delete(grantKeys.byProfile, hex.EncodeToString(node[:]))
}

// UseEphemeralProviderGrantKey isolates a disposable test profile from the real
// OS credential store. Its encrypted rows are unusable once the fixture closes.
func UseEphemeralProviderGrantKey(node protocol.NodeID) func() {
	key := make([]byte, 32)
	rand.Read(key)
	handle, err := grantAEAD(key)
	if err != nil {
		panic(err)
	}
	grantKeys.Lock()
	grantKeys.byProfile[hex.EncodeToString(node[:])] = handle
	grantKeys.Unlock()
	return func() { forgetProviderGrantKey(node) }
}

func protectProviderGrant(ctx context.Context, db *sql.Conn, owner protocol.ProviderID, id protocol.CredentialID, revision uint64, data []byte, seal bool) ([]byte, error) {
	var profile string
	if err := db.QueryRowContext(ctx, "SELECT lower(hex(identity)) FROM node WHERE singleton=1").Scan(&profile); err != nil {
		return nil, err
	}
	binding := []byte(sealedGrantPrefix + profile + ":" + owner.String() + ":" + id.String() + ":" + strconv.FormatUint(max(1, revision), 10))
	grantKeys.Lock()
	handle := grantKeys.byProfile[profile]
	if handle == nil {
		var err error
		handle, err = platformGrantKey(ctx, profile, seal)
		if err != nil {
			grantKeys.Unlock()
			return nil, err
		}
		if handle != nil {
			grantKeys.byProfile[profile] = handle
		}
	}
	grantKeys.Unlock()
	if handle == nil {
		return platformGrantData(data, binding, seal)
	}
	if seal {
		return handle.Seal(nil, nil, data, binding), nil
	}
	return handle.Open(nil, nil, data, binding)
}
