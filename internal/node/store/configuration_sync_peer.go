package store

import (
	"context"
	"database/sql"
	"errors"

	link "github.com/sailry/sailry-harness/internal/link/contract"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// A previous execution relationship alone does not authorize a configuration
// download. The new role-bearing pairing records both direction and user.
func GrantConfigurationSync(ctx context.Context, db *sql.Conn, node, peer protocol.NodeID, direction link.PeerDirection) error {
	side := "executor"
	user, err := LocalUser(ctx, db)
	if direction == link.DirectionController {
		side = "source"
		user, err = CallerUser(ctx, db, node, peer)
	}
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "INSERT INTO configuration_sync_peers(peer,side,user) VALUES(?,?,?) ON CONFLICT(peer,side) DO UPDATE SET user=excluded.user,config='',packages='',status='pending',failure='',cached=0", peer[:], side, user.ID.String())
	return err
}

// HasConfigurationSource reports whether this user's settings belong to a desktop.
func HasConfigurationSource(ctx context.Context, db *sql.Conn, user protocol.User) (bool, error) {
	if user.Local || user.Controller == nil {
		return false, nil
	}
	var managed bool
	err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM configuration_sync_peers WHERE user=? AND side='source')", user.ID.String()).Scan(&managed)
	return managed, err
}

type ConfigurationSyncPeer struct {
	Peer                              protocol.NodeID
	Side                              string
	User                              protocol.User
	Config, Packages, Status, Failure string
	Cached                            int
}

func SyncPeer(ctx context.Context, db *sql.Conn, node, peer protocol.NodeID, side string) (ConfigurationSyncPeer, error) {
	p := ConfigurationSyncPeer{Peer: peer, Side: side}
	var user string
	err := db.QueryRowContext(ctx, `SELECT s.user,s.config,s.packages,s.cached,s.status,s.failure
FROM configuration_sync_peers s JOIN link_peers p ON p.identity=s.peer JOIN users u ON u.id=s.user
JOIN identity_peer_origins o ON o.peer=s.peer
WHERE s.peer=? AND s.side=? AND p.has_node=1 AND o.direct=1 AND o.removed=0 AND u.state='active'
AND ((s.side='executor' AND o.direct_direction IN ('host','both') AND p.direction IN ('host','both') AND u.local=1)
OR (s.side='source' AND o.direct_direction IN ('controller','both') AND p.direction IN ('controller','both') AND p.user=u.id AND u.controller=s.peer))`, peer[:], side).Scan(&user, &p.Config, &p.Packages, &p.Cached, &p.Status, &p.Failure)
	if errors.Is(err, sql.ErrNoRows) {
		return p, fault(protocol.ErrorCodePermissionDenied, "configuration sync pairing is required")
	}
	if err != nil {
		return p, err
	}
	if side == "executor" {
		p.User, err = LocalUser(ctx, db)
	} else {
		p.User, err = CallerUser(ctx, db, node, peer)
	}
	if err == nil && p.User.ID.String() != user {
		return p, fault(protocol.ErrorCodePermissionDenied, "configuration owner changed")
	}
	return p, err
}

func SaveConfigurationSyncState(ctx context.Context, db *sql.Conn, p ConfigurationSyncPeer) error {
	_, err := db.ExecContext(ctx, "UPDATE configuration_sync_peers SET config=?,packages=?,cached=?,status=?,failure=? WHERE peer=? AND side=? AND user=?", p.Config, p.Packages, p.Cached, p.Status, p.Failure, p.Peer[:], p.Side, p.User.ID.String())
	return err
}

// ReadSyncTargets returns reports belonging to the selected desktop user.
func ReadSyncTargets(ctx context.Context, db *sql.Conn, user protocol.UserID) ([]protocol.ConfigurationFollowTarget, error) {
	rows, err := db.QueryContext(ctx, `SELECT peer,config,packages,cached,status,failure FROM configuration_sync_peers
WHERE user=? AND side='executor' ORDER BY peer`, user.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	targets := []protocol.ConfigurationFollowTarget{}
	for rows.Next() {
		var target protocol.ConfigurationFollowTarget
		var id []byte
		var failure string
		if err := rows.Scan(&id, &target.ConfigurationFingerprint, &target.PluginFingerprint, &target.CachedPlugins, &target.Status, &failure); err != nil {
			return nil, err
		}
		if len(id) != len(target.Host) {
			return nil, errors.New("invalid synchronization peer")
		}
		copy(target.Host[:], id)
		if failure != "" {
			target.Error = &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: failure}
		}
		targets = append(targets, target)
	}
	return targets, rows.Err()
}
