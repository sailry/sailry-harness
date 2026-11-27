package client

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestProjectTaskWorkRefreshGeneration(t *testing.T) {
	t.Parallel()
	snapshot := projectionSnapshot(3)
	projection := NewProjection(snapshot.Node, 1)
	mustApply(t, projection, 1, protocol.Update{Kind: "snapshot", Data: snapshot}, Applied)
	check := func(cursor, work uint64) {
		t.Helper()
		got := projection.Snapshot()
		if got.Cursor != cursor || got.ProjectTaskWorkCursor != work {
			t.Fatalf("cursor = %d, work cursor = %d; want %d, %d", got.Cursor, got.ProjectTaskWorkCursor, cursor, work)
		}
	}
	check(3, 3)
	mustApply(t, projection, 1, projectionEvent(4, "cursor", nil), Applied)
	check(4, 3)
	mustApply(t, projection, 1, projectionEvent(5, "project_task_work_changed", protocol.EventProjectTaskWorkChangedPayload{Task: protocol.NewRequestID()}), Applied)
	mustApply(t, projection, 1, projectionEvent(6, "cursor", nil), Applied)
	check(6, 5)
	if err := projection.Reconnect(2); err != nil {
		t.Fatal(err)
	}
	snapshot.Cursor = 10
	mustApply(t, projection, 2, protocol.Update{Kind: "snapshot", Data: snapshot}, Applied)
	check(10, 10)
	data, err := json.Marshal(projection.Snapshot())
	if err != nil || strings.Contains(string(data), "project_task_work_cursor") || strings.Contains(string(data), "ProjectTaskWorkCursor") {
		t.Fatalf("work cursor escaped the Client: %v, %s", err, data)
	}
}
