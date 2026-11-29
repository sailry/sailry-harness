package store

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// ListProjectTaskProposals projects the original, still undecided tool requests.
// The source conversation and the destination project both belong to the audience.
func ListProjectTaskProposals(ctx context.Context, db *sql.Conn, module string, project protocol.ProjectID) ([]protocol.ProjectTaskProposal, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return nil, err
	}
	var target any
	if project != (protocol.ProjectID{}) {
		target = project.String()
	}
	rows, err := db.QueryContext(ctx, `
		SELECT a.id, s.id, dest.id,
			substr(coalesce(nullif(json_extract(a.prepared,'$.input.title'),''),json_extract(a.prepared,'$.input.message')),1,256),
			json_extract(e.body,'$.created')
		FROM agent_approvals a JOIN turns t ON t.id=a.turn JOIN sessions s ON s.id=t.session
		LEFT JOIN projects p ON p.id=s.project
		LEFT JOIN projects dest ON dest.id=json_extract(a.prepared,'$.input.project')
		JOIN agent_events e ON e.session=s.id AND e.id=json_extract(a.body,'$.entry')
		WHERE a.claimed=0 AND s.state='active' AND json_extract(a.body,'$.state')='pending'
			AND json_extract(a.binding,'$.module')=?1 AND json_extract(a.binding,'$.operation') IN (?5,?6)
			AND json_type(a.prepared,'$.input')='object' AND `+sessionAccessPredicate+`
			AND (?3 IS NULL OR dest.id=?3)
			AND ((json_extract(a.prepared,'$.input.project') IS NULL AND ?4) OR
				(dest.id IS NOT NULL AND (dest.visibility='shared' OR coalesce(dest.owner,(SELECT id FROM users WHERE local=1))=?2)
				AND NOT EXISTS(SELECT 1 FROM removed_projects WHERE project=dest.id)))
		ORDER BY a.rowid DESC`, module, user.ID.String(), target, user.Local, protocol.ToolOperationStartProjectTask, protocol.ToolOperationCreateProjectTodo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	proposals := []protocol.ProjectTaskProposal{}
	for rows.Next() {
		var id, session, title, created string
		var projectID sql.NullString
		if err := rows.Scan(&id, &session, &projectID, &title, &created); err != nil {
			return nil, err
		}
		var item protocol.ProjectTaskProposal
		if item.Approval, err = protocol.ParseApprovalID(id); err != nil {
			return nil, err
		}
		if item.Session, err = protocol.ParseSessionID(session); err != nil {
			return nil, err
		}
		if projectID.Valid {
			if item.Project, err = protocol.ParseProjectID(projectID.String); err != nil {
				return nil, err
			}
		}
		when, err := time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, err
		}
		item.Title, _, _ = strings.Cut(strings.TrimSpace(title), "\n")
		item.CreatedAt = when.UnixMilli()
		proposals = append(proposals, item)
	}
	return proposals, rows.Err()
}
