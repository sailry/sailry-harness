package node

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
)

func (n *Node) reportTeamFlowWork(ctx context.Context, reports store.TeamFlowWorkReports) {
	for _, report := range reports {
		if n.ctx.Err() != nil {
			return
		}
		owned := store.WithCapturedUser(store.WithUser(ctx, report.Owner), report.Origin)
		obsCtx, cancel := context.WithTimeout(owned, 10*time.Second)
		n.notifyProjectTaskWorkReported(obsCtx, report.Work)
		cancel()
	}
}

// Recovery replays the latest committed revision for every real project flow.
// A crash between the commit and the callback therefore does not leave the
// downstream board waiting for a Desktop client to open.
func (n *Node) recoverTeamFlowWork(ctx context.Context) error {
	if !slices.ContainsFunc(n.profileServices.order, func(entry profileModuleServiceEntry) bool {
		_, ok := entry.service.(moduleapi.ProjectTaskWorkObserver)
		return ok
	}) {
		return nil
	}
	var after int64
	for {
		var reports store.TeamFlowWorkReports
		var next int64
		if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
			var err error
			reports, next, err = store.RecoverTeamFlowWorkReports(ctx, db, after)
			return err
		}); err != nil {
			return err
		}
		if next == after {
			return nil
		}
		n.reportTeamFlowWork(ctx, reports)
		after = next
	}
}
