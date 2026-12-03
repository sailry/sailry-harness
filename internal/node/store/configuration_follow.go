package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func ReadConfigurationFollow(ctx context.Context, db *sql.Conn) (protocol.ConfigurationFollowStatus, error) {
	status := protocol.ConfigurationFollowStatus{Targets: []protocol.ConfigurationFollowTarget{}, Issues: []protocol.ConfigurationFollowIssue{}}
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return status, err
	}
	status.User = &user
	var source []byte
	err = db.QueryRowContext(ctx, "SELECT source,revision FROM configuration_follow_sources WHERE user=?1", user.ID.String()).Scan(&source, &status.Revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return status, err
	}
	if len(source) != 0 {
		if len(source) != 32 {
			return status, errors.New("invalid configuration source")
		}
		id := protocol.NodeID(source)
		status.Source = &id
	}
	if !user.Local && user.Controller != nil {
		status.Source = user.Controller
	}
	status.Targets, err = ReadSyncTargets(ctx, db, user.ID)
	if err != nil {
		return status, err
	}
	if !user.Local && user.Controller != nil {
		// Legacy mirror conflicts and local overrides describe superseded
		// copies. The controller cache uses its own revision and failure state.
		return status, nil
	}
	rows, err := db.QueryContext(ctx, "SELECT category,CASE WHEN local_id='' THEN id ELSE local_id END,state,message FROM configuration_follow_records WHERE user=?1 AND state!='applied' ORDER BY category,id", user.ID.String())
	if err != nil {
		return status, err
	}
	for rows.Next() {
		var issue protocol.ConfigurationFollowIssue
		if err := rows.Scan(&issue.Category, &issue.ID, &issue.State, &issue.Message); err != nil {
			rows.Close()
			return status, err
		}
		status.Issues = append(status.Issues, issue)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return status, err
	}
	rows, err = db.QueryContext(ctx, "SELECT plugin,server FROM configuration_follow_mcp_overrides WHERE user=?1 ORDER BY plugin,server", user.ID.String())
	if err != nil {
		return status, err
	}
	defer rows.Close()
	for rows.Next() {
		var value protocol.ConfigurationMCPLocal
		if err := rows.Scan(&value.Plugin, &value.Server); err != nil {
			return status, err
		}
		status.MCPLocal = append(status.MCPLocal, value)
	}
	return status, rows.Err()
}
