package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestWakeScheduleCRUDAndValidation(t *testing.T) {
	t.Parallel()
	_, node, storage := schemaFixture(t)
	const ns = "example-assistant"
	baseCtx := WithNativeWakeNamespaces(t.Context(), []string{ns})

	if err := storage.Node.Write(baseCtx, func(db *sql.Conn) error {
		// Unregistered namespace fails closed.
		unregistered := t.Context()
		_, _, err := SetNativeWakeSchedule(unregistered, db, ns, WakeSchedule{
			Key: "brief/p1", Enabled: true, Topic: "brief",
			Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 5000}},
		}, 1000)
		if !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
			return fmt.Errorf("unregistered wake namespace succeeded: %v", err)
		}

		// Create with Revision == 0 defaults Missed to coalesce.
		created, events, err := SetNativeWakeSchedule(baseCtx, db, ns, WakeSchedule{
			Key: "brief/proj-1", Enabled: true, Topic: "brief",
			Payload: json.RawMessage(`{"project":"proj-1"}`),
			Timing:  protocol.DispatchTiming{Kind: "every", Data: protocol.DispatchTimingEveryPayload{AnchorMs: 10_000, IntervalMs: 60_000}},
		}, 1000)
		if err != nil {
			return err
		}
		if created.Revision != 1 || created.Missed != WakeMissedCoalesce || created.NextMs == nil || *created.NextMs != 10_000 || len(events) != 1 {
			return fmt.Errorf("unexpected created schedule: %+v events=%d", created, len(events))
		}

		// Creating same Key with Revision == 0 fails conflict.
		if _, _, err := SetNativeWakeSchedule(baseCtx, db, ns, WakeSchedule{
			Key: "brief/proj-1", Enabled: true, Topic: "brief",
			Timing: protocol.DispatchTiming{Kind: "every", Data: protocol.DispatchTimingEveryPayload{AnchorMs: 10_000, IntervalMs: 60_000}},
		}, 1000); !providerFixtureFault(err, protocol.ErrorCodeRevisionConflict) {
			return fmt.Errorf("duplicate create did not conflict: %v", err)
		}

		// Updating metadata with matching revision preserves NextMs and bumps revision.
		updated, _, err := SetNativeWakeSchedule(baseCtx, db, ns, WakeSchedule{
			Key: "brief/proj-1", Revision: 1, Enabled: true, Topic: "brief",
			Payload: json.RawMessage(`{"project":"proj-1","v":2}`),
			Timing:  protocol.DispatchTiming{Kind: "every", Data: protocol.DispatchTimingEveryPayload{AnchorMs: 10_000, IntervalMs: 60_000}},
			Missed:  WakeMissedSkip,
		}, 2000)
		if err != nil {
			return err
		}
		if updated.Revision != 2 || updated.Missed != WakeMissedSkip || updated.NextMs == nil || *updated.NextMs != 10_000 {
			return fmt.Errorf("unexpected updated schedule: %+v", updated)
		}

		// Changing timing recomputes NextMs.
		reanchored, _, err := SetNativeWakeSchedule(baseCtx, db, ns, WakeSchedule{
			Key: "brief/proj-1", Revision: 2, Enabled: true, Topic: "brief",
			Timing: protocol.DispatchTiming{Kind: "every", Data: protocol.DispatchTimingEveryPayload{AnchorMs: 25_000, IntervalMs: 60_000}},
			Missed: WakeMissedSkip,
		}, 2000)
		if err != nil {
			return err
		}
		if reanchored.Revision != 3 || reanchored.NextMs == nil || *reanchored.NextMs != 25_000 {
			return fmt.Errorf("timing change did not update NextMs: %+v", reanchored)
		}

		// Add sibling keys and verify prefix listing.
		for _, key := range []string{"brief/proj-2", "digest/proj-1"} {
			if _, _, err := SetNativeWakeSchedule(baseCtx, db, ns, WakeSchedule{
				Key: key, Enabled: true, Topic: "brief",
				Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 50_000}},
			}, 2000); err != nil {
				return err
			}
		}
		briefs, err := ListNativeWakeSchedules(baseCtx, db, ns, "brief/")
		if err != nil || len(briefs) != 2 || briefs[0].Key != "brief/proj-1" || briefs[1].Key != "brief/proj-2" {
			return fmt.Errorf("prefix list mismatch: %+v, %v", briefs, err)
		}
		all, err := ListNativeWakeSchedules(baseCtx, db, ns, "")
		if err != nil || len(all) != 3 {
			return fmt.Errorf("full list mismatch: %+v, %v", all, err)
		}

		// Remove checks expected revision and deletes cleanly.
		if _, err := RemoveNativeWakeSchedule(baseCtx, db, ns, "brief/proj-1", 2); !providerFixtureFault(err, protocol.ErrorCodeRevisionConflict) {
			return fmt.Errorf("wrong revision delete did not conflict: %v", err)
		}
		if _, err := RemoveNativeWakeSchedule(baseCtx, db, ns, "brief/proj-1", 3); err != nil {
			return err
		}
		if _, err := RemoveNativeWakeSchedule(baseCtx, db, ns, "brief/proj-1", 3); !providerFixtureFault(err, protocol.ErrorCodeNotFound) {
			return fmt.Errorf("second delete did not return not found: %v", err)
		}

		// Invalid inputs rejected.
		for _, bad := range []WakeSchedule{
			{Key: "", Topic: "brief", Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 5000}}},
			{Key: strings.Repeat("a", 257), Topic: "brief", Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 5000}}},
			{Key: "bad\nkey", Topic: "brief", Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 5000}}},
			{Key: "ok/1", Topic: "bad/topic", Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 5000}}},
			{Key: "ok/2", Topic: "brief", Missed: "bogus", Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 5000}}},
			{Key: "ok/3", Topic: "brief", Payload: json.RawMessage(`{invalid`), Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 5000}}},
			{Key: "ok/4", Topic: "brief", Payload: json.RawMessage(`"` + strings.Repeat("x", 65*1024) + `"`), Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 5000}}},
		} {
			if _, _, err := SetNativeWakeSchedule(baseCtx, db, ns, bad, 2000); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
				return fmt.Errorf("invalid schedule %+v accepted: %v", bad.Key, err)
			}
		}

		// Disabling a recurring weekly schedule and re-enabling after NextMs elapsed must recompute NextMs forward.
		dailyAnchor := dispatchAt(t, "2026-10-16T08:00:00Z")
		dailyDue := dispatchAt(t, "2026-10-16T09:00:00Z")
		reEnableAt := dispatchAt(t, "2026-10-16T12:00:00Z")
		recreated, _, err := SetNativeWakeSchedule(baseCtx, db, ns, WakeSchedule{
			Key:     "reenable/1",
			Enabled: true,
			Topic:   "brief",
			Timing: protocol.DispatchTiming{
				Kind: "weekly",
				Data: protocol.DispatchTimingWeeklyPayload{Timezone: "UTC", Weekdays: protocol.Bytes{1, 2, 3, 4, 5, 6, 7}, Hour: 9, Minute: 0},
			},
		}, dailyAnchor)
		if err != nil || recreated.NextMs == nil || *recreated.NextMs != dailyDue {
			return fmt.Errorf("initial weekly schedule = %+v, err=%v", recreated, err)
		}
		disabled, _, err := SetNativeWakeSchedule(baseCtx, db, ns, WakeSchedule{
			Key:      "reenable/1",
			Revision: recreated.Revision,
			Enabled:  false,
			Topic:    "brief",
			Timing:   recreated.Timing,
		}, dailyAnchor+60_000)
		if err != nil {
			return err
		}
		reenabled, _, err := SetNativeWakeSchedule(baseCtx, db, ns, WakeSchedule{
			Key:      "reenable/1",
			Revision: disabled.Revision,
			Enabled:  true,
			Topic:    "brief",
			Timing:   disabled.Timing,
		}, reEnableAt)
		if err != nil || reenabled.NextMs == nil || *reenabled.NextMs <= reEnableAt {
			return fmt.Errorf("re-enabled weekly schedule kept stale NextMs: %+v, err=%v", reenabled, err)
		}
		if _, err := RemoveNativeWakeSchedule(baseCtx, db, ns, "reenable/1", reenabled.Revision); err != nil {
			return err
		}

		// Capacity limit: 256 total schedules per namespace; 257th rejected with busy.
		// Currently 2 exist ("brief/proj-2", "digest/proj-1").
		for i := 2; i < dispatchMaxItems; i++ {
			if _, _, err := SetNativeWakeSchedule(baseCtx, db, ns, WakeSchedule{
				Key: fmt.Sprintf("cap/%03d", i), Enabled: false, Topic: "brief",
				Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 50_000}},
			}, 2000); err != nil {
				return fmt.Errorf("schedule %d failed unexpectedly: %w", i, err)
			}
		}
		if _, _, err := SetNativeWakeSchedule(baseCtx, db, ns, WakeSchedule{
			Key: "cap/overflow", Enabled: false, Topic: "brief",
			Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 50_000}},
		}, 2000); !providerFixtureFault(err, protocol.ErrorCodeBusy) {
			return fmt.Errorf("257th schedule was not rejected with busy: %v", err)
		}
		_ = node
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWakeScheduleFiresAndMissedPolicies(t *testing.T) {
	t.Parallel()
	_, node, storage := schemaFixture(t)
	const ns = "wake-missed"
	ctx := WithNativeWakeNamespaces(t.Context(), []string{ns})

	anchor := dispatchAt(t, "2026-10-16T09:00:00Z")
	hour := uint64(time.Hour.Milliseconds())
	start := dispatchAt(t, "2026-10-16T08:00:00Z")

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		// On-time firing works for BOTH skip and coalesce.
		for _, spec := range []struct {
			key    string
			topic  string
			missed WakeMissedPolicy
		}{
			{"on-time/coalesce", "t1", WakeMissedCoalesce},
			{"on-time/skip", "t2", WakeMissedSkip},
		} {
			if _, _, err := SetNativeWakeSchedule(ctx, db, ns, WakeSchedule{
				Key: spec.key, Enabled: true, Topic: spec.topic,
				Timing: protocol.DispatchTiming{Kind: "every", Data: protocol.DispatchTimingEveryPayload{AnchorMs: anchor, IntervalMs: hour}},
				Missed: spec.missed,
			}, start); err != nil {
				return err
			}
		}
		// Fire within 5s of 09:00 -> both deliver!
		batch, _, err := DispatchTick(ctx, db, node, anchor+5_000, false)
		if err != nil {
			return err
		}
		if len(batch.Work) != 2 {
			return fmt.Errorf("on-time tick work = %d, want 2", len(batch.Work))
		}
		for _, w := range batch.Work {
			if w.Wake == nil || w.Wake.Schedule == nil || w.Wake.ScheduledMs == nil || *w.Wake.ScheduledMs != anchor || w.Wake.Attempt != 1 {
				return fmt.Errorf("unexpected on-time wake work: %+v", w.Wake)
			}
			if _, err := FinishDispatch(ctx, db, w.Job, nil, anchor+6_000); err != nil {
				return err
			}
		}

		// Jump clock from 09:00 to 12:15 (missed 10:00, 11:00, 12:00 — 15m past 12:00 > 60s grace).
		late := dispatchAt(t, "2026-10-16T12:15:00Z")
		latestSlot := dispatchAt(t, "2026-10-16T12:00:00Z")
		nextSlot := dispatchAt(t, "2026-10-16T13:00:00Z")
		batch, _, err = DispatchTick(ctx, db, node, late, false)
		if err != nil {
			return err
		}
		// Only coalesce delivers 1 catch-up event for 12:00; skip drops it!
		if len(batch.Work) != 1 || batch.Work[0].Wake == nil || batch.Work[0].Wake.Topic != "t1" {
			return fmt.Errorf("expected single coalesce catch-up on t1, got %+v", batch.Work)
		}
		if batch.Work[0].Wake.ScheduledMs == nil || *batch.Work[0].Wake.ScheduledMs != latestSlot {
			return fmt.Errorf("coalesce ScheduledMs = %v, want %d", batch.Work[0].Wake.ScheduledMs, latestSlot)
		}
		if _, err := FinishDispatch(ctx, db, batch.Work[0].Job, nil, late+1_000); err != nil {
			return err
		}
		// Both schedules advanced NextMs to 13:00.
		listed, err := ListNativeWakeSchedules(ctx, db, ns, "on-time/")
		if err != nil || len(listed) != 2 {
			return fmt.Errorf("list after missed run: %+v, %v", listed, err)
		}
		for _, s := range listed {
			if s.NextMs == nil || *s.NextMs != nextSlot {
				return fmt.Errorf("schedule %s NextMs = %v, want %d", s.Key, s.NextMs, nextSlot)
			}
		}

		// Two distinct schedules sharing the same topic both enqueue and run sequentially.
		at := dispatchAt(t, "2026-10-16T12:30:00Z")
		for _, key := range []string{"shared/a", "shared/b"} {
			if _, _, err := SetNativeWakeSchedule(ctx, db, ns, WakeSchedule{
				Key: key, Enabled: true, Topic: "shared", Payload: json.RawMessage(fmt.Sprintf(`{"k":%q}`, key)),
				Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: at}},
			}, late); err != nil {
				return err
			}
		}
		first, _, err := DispatchTick(ctx, db, node, at, false)
		if err != nil {
			return err
		}
		if len(first.Work) != 1 || first.Pending {
			return fmt.Errorf("same-topic schedules did not serialize cleanly: work=%d pending=%v", len(first.Work), first.Pending)
		}
		if _, err := FinishDispatch(ctx, db, first.Work[0].Job, nil, at+100); err != nil {
			return err
		}
		second, _, err := DispatchTick(ctx, db, node, at+100, false)
		if err != nil {
			return err
		}
		if len(second.Work) != 1 || second.Work[0].Wake.EventID == first.Work[0].Wake.EventID {
			return fmt.Errorf("second same-topic schedule did not run after first completed: %+v", second.Work)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWakePublishDedupeRetryAndRecovery(t *testing.T) {
	t.Parallel()
	_, node, storage := schemaFixture(t)
	const ns = "wake-ops"
	ctx := WithNativeWakeNamespaces(t.Context(), []string{ns})

	if err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		// Dedupe collapses duplicate pending publishes.
		ev1, changes1, err := PublishNativeWake(ctx, db, ns, "board", json.RawMessage(`{"n":1}`), "proj-1", 1000)
		if err != nil || len(changes1) != 1 {
			return fmt.Errorf("first publish failed: %v", err)
		}
		ev2, changes2, err := PublishNativeWake(ctx, db, ns, "board", json.RawMessage(`{"n":2}`), "proj-1", 1100)
		if err != nil || ev2 != ev1 || len(changes2) != 0 {
			return fmt.Errorf("dedupe did not collapse pending publish: ev1=%s ev2=%s changes=%d err=%v", ev1, ev2, len(changes2), err)
		}
		// Distinct topic runs in parallel.
		evOther, _, err := PublishNativeWake(ctx, db, ns, "alerts", json.RawMessage(`{"a":1}`), "proj-1", 1100)
		if err != nil || evOther == ev1 {
			return fmt.Errorf("distinct topic collided with dedupe: %s vs %s, %v", evOther, ev1, err)
		}

		// Claim both distinct topics in parallel.
		batch, _, err := DispatchTick(ctx, db, node, 1200, false)
		if err != nil || len(batch.Work) != 2 || batch.Pending {
			return fmt.Errorf("parallel claim failed: work=%d pending=%v err=%v", len(batch.Work), batch.Pending, err)
		}
		var boardWork, alertWork = batch.Work[0], batch.Work[1]
		if boardWork.Wake.Topic != "board" {
			boardWork, alertWork = alertWork, boardWork
		}
		if boardWork.Wake.EventID != ev1 || boardWork.Wake.Attempt != 1 {
			return fmt.Errorf("unexpected attempt 1: %+v", boardWork.Wake)
		}

		// Publishing with the SAME dedupeKey while running enqueues a follow-up job (different EventID).
		ev3, _, err := PublishNativeWake(ctx, db, ns, "board", json.RawMessage(`{"n":3}`), "proj-1", 1300)
		if err != nil || ev3 == ev1 {
			return fmt.Errorf("publish while running did not enqueue follow-up: ev3=%s err=%v", ev3, err)
		}
		// Follow-up stays queued behind running job without setting Pending=true.
		idle, _, err := DispatchTick(ctx, db, node, 1400, false)
		if err != nil || len(idle.Work) != 0 || idle.Pending {
			return fmt.Errorf("queued same-topic job claimed early or spun Pending: work=%d pending=%v err=%v", len(idle.Work), idle.Pending, err)
		}

		// Finish alert job successfully.
		if _, err := FinishDispatch(ctx, db, alertWork.Job, nil, 1500); err != nil {
			return err
		}

		// Fail board job on attempt 1 -> backoff 1m (not_before_ms = 1600 + 60_000).
		if _, err := FinishDispatch(ctx, db, boardWork.Job, errors.New("temp error 1"), 1600); err != nil {
			return err
		}
		// Losing the commit acknowledgement replays settlement, never the work.
		if events, err := FinishDispatchAttempt(ctx, db, boardWork.Job, boardWork.Wake.Attempt, errors.New("temp error 1"), 1650); err != nil || len(events) != 0 {
			return fmt.Errorf("settling an already requeued attempt: events=%v err=%v", events, err)
		}
		// Because boardWork is now queued with not_before_ms = 61_600, ev3 (not_before_ms=NULL) can run!
		// Finish ev3 cleanly first so we isolate boardWork's retry behavior.
		nextBatch, _, err := DispatchTick(ctx, db, node, 1700, false)
		if err != nil || len(nextBatch.Work) != 1 || nextBatch.Work[0].Wake.EventID != ev3 {
			return fmt.Errorf("expected ev3 to claim while ev1 is in backoff: %+v err=%v", nextBatch.Work, err)
		}
		if _, err := FinishDispatch(ctx, db, nextBatch.Work[0].Job, nil, 1800); err != nil {
			return err
		}

		// Before 61_600: ev1 is NOT claimed, Pending is false, NextMs == 61_600.
		wait1, _, err := DispatchTick(ctx, db, node, 61_599, false)
		if err != nil || len(wait1.Work) != 0 || wait1.Pending || wait1.NextMs == nil || *wait1.NextMs != 61_600 {
			return fmt.Errorf("backoff tick before 1m mismatch: work=%d pending=%v next=%v err=%v", len(wait1.Work), wait1.Pending, wait1.NextMs, err)
		}

		// At 61_600: ev1 claims as attempt 2 with SAME EventID!
		retry2, _, err := DispatchTick(ctx, db, node, 61_600, false)
		if err != nil || len(retry2.Work) != 1 || retry2.Work[0].Wake.EventID != ev1 || retry2.Work[0].Wake.Attempt != 2 {
			return fmt.Errorf("attempt 2 mismatch: %+v err=%v", retry2.Work, err)
		}

		if events, err := FinishDispatchAttempt(ctx, db, boardWork.Job, boardWork.Wake.Attempt, nil, 61_650); err != nil || len(events) != 0 {
			return fmt.Errorf("stale settlement changed next attempt: events=%v err=%v", events, err)
		}
		// Fail attempt 2 -> backoff 5m (not_before_ms = 61_700 + 300_000 = 361_700).
		if _, err := FinishDispatch(ctx, db, retry2.Work[0].Job, errors.New("temp error 2"), 61_700); err != nil {
			return err
		}
		wait2, _, err := DispatchTick(ctx, db, node, 361_699, false)
		if err != nil || len(wait2.Work) != 0 || wait2.Pending || wait2.NextMs == nil || *wait2.NextMs != 361_700 {
			return fmt.Errorf("backoff tick before 5m mismatch: work=%d pending=%v next=%v err=%v", len(wait2.Work), wait2.Pending, wait2.NextMs, err)
		}

		// At 361_700: ev1 claims as attempt 3 with SAME EventID!
		retry3, _, err := DispatchTick(ctx, db, node, 361_700, false)
		if err != nil || len(retry3.Work) != 1 || retry3.Work[0].Wake.EventID != ev1 || retry3.Work[0].Wake.Attempt != 3 {
			return fmt.Errorf("attempt 3 mismatch: %+v err=%v", retry3.Work, err)
		}

		// Fail attempt 3 -> final failure with error recorded and visible in ListDispatchJobs/ReadDispatchJob.
		if _, err := FinishDispatch(ctx, db, retry3.Work[0].Job, errors.New("permanent upstream failure"), 361_800); err != nil {
			return err
		}
		readJob, err := ReadDispatchJob(ctx, db, ns, boardWork.Job)
		if err != nil {
			return err
		}
		if readJob.Status != protocol.DispatchStatusFailed || readJob.Error == nil || readJob.Error.Message != "permanent upstream failure" {
			return fmt.Errorf("final failed wake job mismatch: %+v", readJob)
		}
		page, err := ListDispatchJobs(ctx, db, ns, nil, 10)
		if err != nil || len(page.Jobs) != 3 {
			return fmt.Errorf("ListDispatchJobs expected 3 wake jobs, got %d (err=%v)", len(page.Jobs), err)
		}

		// Crash recovery: running wake job is requeued and redelivered with SAME EventID (not unknown).
		evCrash, _, err := PublishNativeWake(ctx, db, ns, "recovery", json.RawMessage(`{"r":1}`), "", 400_000)
		if err != nil {
			return err
		}
		claimed, _, err := DispatchTick(ctx, db, node, 400_100, false)
		if err != nil || len(claimed.Work) != 1 || claimed.Work[0].Wake.EventID != evCrash || claimed.Work[0].Wake.Attempt != 1 {
			return fmt.Errorf("initial crash-test claim mismatch: %+v err=%v", claimed.Work, err)
		}
		recovered, _, err := DispatchTick(ctx, db, node, 400_500, true)
		if err != nil || len(recovered.Work) != 1 || recovered.Work[0].Wake.EventID != evCrash || recovered.Work[0].Wake.Attempt != 2 {
			return fmt.Errorf("crash recovery did not redeliver same EventID: %+v err=%v", recovered.Work, err)
		}
		if _, err := FinishDispatch(ctx, db, recovered.Work[0].Job, nil, 400_600); err != nil {
			return err
		}
		doneJob, err := ReadDispatchJob(ctx, db, ns, recovered.Work[0].Job)
		if err != nil || doneJob.Status != protocol.DispatchStatusCompleted || doneJob.Event.ID != evCrash {
			return fmt.Errorf("recovered job did not complete cleanly: %+v err=%v", doneJob, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWakeModuleRemovalAndBackupCoexistence(t *testing.T) {
	t.Parallel()
	_, node, storage := schemaFixture(t)
	const ns = "removable-wake"
	activeCtx := WithNativeWakeNamespaces(t.Context(), []string{ns})
	removedCtx := t.Context()

	if err := storage.Node.Write(activeCtx, func(db *sql.Conn) error {
		if _, _, err := SetNativeWakeSchedule(activeCtx, db, ns, WakeSchedule{
			Key: "daily/1", Enabled: true, Topic: "daily",
			Timing: protocol.DispatchTiming{Kind: "once", Data: protocol.DispatchTimingOncePayload{AtMs: 5_000}},
		}, 1_000); err != nil {
			return err
		}
		if _, _, err := PublishNativeWake(activeCtx, db, ns, "ping", json.RawMessage(`{}`), "", 1_000); err != nil {
			return err
		}

		// Configure profile-backup alongside the native wake module.
		pass := protocol.NewSecret("passphrase-long-enough-for-backup")
		backupDir := t.TempDir()
		if _, _, err := SaveBackupSettings(activeCtx, db, protocol.BackupUpdate{
			Settings: protocol.BackupSettings{
				Local: &protocol.BackupLocal{Enabled: true, Directory: backupDir},
				Schedule: &protocol.BackupSchedule{
					Enabled: true, Timezone: "UTC", Hour: 3, Minute: 0,
				},
			},
			Passphrase: protocol.PluginSettingsSecretUpdate{Kind: "replace", Data: pass},
		}, 1_000); err != nil {
			return err
		}

		// With wake module removed from assembly: wake schedule & job stay dormant while stored records persist.
		dormant, _, err := DispatchTick(removedCtx, db, node, 10_000, false)
		if err != nil {
			return err
		}
		if len(dormant.Work) != 0 || dormant.Pending {
			return fmt.Errorf("removed wake module fired or spun: work=%d pending=%v", len(dormant.Work), dormant.Pending)
		}
		// Backup schedule's next fire time is still reported!
		if dormant.NextMs == nil {
			return fmt.Errorf("profile-backup next fire time disappeared")
		}
		// Wake schedule row is preserved in SQLite.
		var count int
		if err := db.QueryRowContext(removedCtx, "SELECT count(*) FROM dispatch_user_schedules WHERE package=?1 AND wake_key='daily/1'", ns).Scan(&count); err != nil || count != 1 {
			return fmt.Errorf("removed wake schedule was not preserved: count=%d err=%v", count, err)
		}

		// Re-assembling the wake module resumes firing and claiming.
		resumed, _, err := DispatchTick(activeCtx, db, node, 10_000, false)
		if err != nil {
			return err
		}
		if len(resumed.Work) != 2 {
			return fmt.Errorf("re-assembled wake module expected 2 jobs (schedule + ping), got %d", len(resumed.Work))
		}

		// Profile-backup still fires as a normal export_backup command when due.
		backupDue := *dormant.NextMs
		backupBatch, _, err := DispatchTick(removedCtx, db, node, backupDue, false)
		if err != nil {
			return err
		}
		if len(backupBatch.Work) != 1 || backupBatch.Work[0].Wake != nil || backupBatch.Work[0].Request.Command.Kind != "export_backup" {
			return fmt.Errorf("profile-backup did not produce export_backup work: %+v", backupBatch.Work)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
