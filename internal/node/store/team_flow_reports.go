package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// TeamFlowWorkReport retains the exact revision of the work committed by a
// flow transition, including the principal authorized to act for that flow.
type TeamFlowWorkReport struct {
	Owner  protocol.User
	Origin protocol.UserID
	Work   protocol.ProjectTaskWork
}

type TeamFlowWorkReports []TeamFlowWorkReport

type teamFlowReportKey struct{}

// Capture starts a fresh batch for this transaction attempt. Its caller
// delivers the batch only after a successful commit and after releasing locks.
func (reports *TeamFlowWorkReports) Capture(ctx context.Context) context.Context {
	*reports = nil
	return context.WithValue(ctx, teamFlowReportKey{}, reports)
}

func captureTeamFlowWork(ctx context.Context, work protocol.ProjectTaskWork) {
	if work.Flow == nil {
		return
	}
	reports, _ := ctx.Value(teamFlowReportKey{}).(*TeamFlowWorkReports)
	owner, ok := UserFromContext(ctx)
	if reports == nil || !ok {
		return
	}
	origin, ok := CapturedUserFromContext(ctx)
	if !ok {
		origin = owner.ID
	}
	*reports = append(*reports, TeamFlowWorkReport{Owner: owner, Origin: origin, Work: work})
}

// RecoverTeamFlowWorkReports reads only project work tied to the same durable
// flow root and live execution session. Old reports are replayable by Work ID
// and revision. Resolve the principal through the root's retained identity.
func RecoverTeamFlowWorkReports(ctx context.Context, db *sql.Conn, after int64) (TeamFlowWorkReports, int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT f.rowid, w.owner, w.body FROM team_flow_runs f
		JOIN project_task_work w ON w.session=f.session AND w.turn=f.root
		JOIN sessions s ON s.id=f.session AND s.owner=w.owner AND s.project=w.project AND s.state!='removed'
		JOIN projects p ON p.id=w.project AND (p.owner=w.owner OR p.visibility='shared')
		JOIN users u ON u.id=w.owner AND u.state='active'
		WHERE f.rowid>?1 AND NOT EXISTS(SELECT 1 FROM removed_projects WHERE project=p.id)
		ORDER BY f.rowid LIMIT 32`, after)
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()
	var reports TeamFlowWorkReports
	for rows.Next() {
		var owner string
		var body []byte
		var work protocol.ProjectTaskWork
		if err = rows.Scan(&after, &owner, &body); err != nil {
			return nil, after, err
		}
		if err = json.Unmarshal(body, &work); err != nil {
			return nil, after, err
		}
		if work.Flow == nil || work.Turn == nil {
			continue
		}
		origin, err := OriginalTurnUser(ctx, db, *work.Turn)
		if err != nil {
			return nil, after, err
		}
		user, err := ResolveUser(ctx, db, origin.ID)
		if err != nil {
			return nil, after, err
		}
		if user.ID.String() == owner {
			reports = append(reports, TeamFlowWorkReport{Owner: user, Origin: origin.ID, Work: work})
		}
	}
	return reports, after, rows.Err()
}
