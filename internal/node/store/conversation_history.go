package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const visibleCanonical = `CASE WHEN json_extract(e.body,'$.kind')='compaction' THEN 1 ELSE coalesce((SELECT json_extract(v.body,'$.user_visible') FROM agent_events v WHERE json_extract(v.body,'$.message')=json_extract(e.body,'$.id') AND json_extract(v.body,'$.kind')='operation' AND json_extract(v.body,'$.operation')='visibility' AND EXISTS(SELECT 1 FROM conversation_events visibility WHERE visibility.session=h.session AND visibility.sequence=v.sequence) ORDER BY v.sequence DESC LIMIT 1),json_extract(e.body,'$.metadata.runtime.user_visible'),1) END`

const historyStoredBytes = `length(CAST(e.body AS BLOB))`

// Configuration's captured prompt is for replay, not the conversation entry.
// Replace only known shapes before returning the row to Go. Keep the keys so
// the canonical decoder still rejects duplicate fields; unknown or malformed
// guide shapes need the original body for decoding.
const historyEntryBody = `CASE
 WHEN ` + historyStoredBytes + ` < 4096 THEN e.body
 WHEN json_extract(e.body,'$.kind') IS NOT 'configuration' THEN e.body
 WHEN NOT json_valid(e.body) THEN e.body
 WHEN json_type(e.body,'$.context') IS NOT 'object'
   OR coalesce(json_type(e.body,'$.context.policy'),'null') NOT IN ('text','null')
   OR coalesce(json_type(e.body,'$.context.environment'),'null') NOT IN ('text','null')
   OR coalesce(json_type(e.body,'$.context.personal'),'null') NOT IN ('text','null')
   OR coalesce(json_type(e.body,'$.context.guides'),'object') != 'object' THEN e.body
 WHEN EXISTS (
   SELECT 1 FROM json_each(e.body,'$.context.guides') g
   WHERE g.type != 'object' OR NOT (
     SELECT count(*)=3 AND count(DISTINCT CASE
       WHEN f.type='text' AND f.key IN ('path','revision','content') THEN f.key END)=3
     FROM json_each(CASE WHEN g.type='object' THEN g.value ELSE '{}' END) f
   )
 ) THEN e.body
 ELSE json_replace(e.body,'$.context.policy','','$.context.environment','','$.context.personal','','$.context.guides',json('{}'))
END`

const historyEntryColumns = "e.sequence," + historyStoredBytes + "," + historyEntryBody

const (
	historyEntryLimit     = 100
	historyEntryByteLimit = 3 * 1024 * 1024
	historyTurnRows       = " FROM agent_events e CROSS JOIN conversation_events h ON h.sequence=e.sequence AND h.session=?1 WHERE e.turn=?2 AND e.sequence<?3 AND " + visibleCanonical + " ORDER BY e.sequence DESC LIMIT ?4"
	// When the selected turns contain fewer entries than the limit, stop at
	// their earliest possible event instead of searching the session's past.
	historyHeadRows = ` FROM conversation_events h CROSS JOIN agent_events e ON e.sequence=h.sequence
	WHERE h.session=?1 AND h.sequence<?3 AND h.sequence>=(
		SELECT min((SELECT sequence FROM agent_events WHERE turn=CAST(j.value AS TEXT) ORDER BY sequence LIMIT 1)) FROM json_each(?2) j
	) AND e.turn IN (SELECT CAST(value AS TEXT) FROM json_each(?2)) AND ` + visibleCanonical + ` ORDER BY h.sequence DESC LIMIT ?4`
)

// ReadTurnReply returns the last visible assistant text from the originating
// turn, even when newer group messages have moved it off the live history page.
func ReadTurnReply(ctx context.Context, db *sql.Conn, session protocol.SessionID, turn protocol.TurnID) (string, error) {
	var before *uint64
	for {
		entries, more, err := historyEntries(ctx, db, session, []protocol.TurnID{turn}, before, 16, true)
		if err != nil {
			return "", err
		}
		for i := len(entries) - 1; i >= 0; i-- {
			entry := entries[i]
			if entry.Author != "assistant" {
				continue
			}
			var parts []string
			for _, part := range entry.Parts {
				if text, ok := part.Data.(string); ok && part.Kind == "text" && strings.TrimSpace(text) != "" {
					parts = append(parts, text)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "\n"), nil
			}
		}
		if !more || len(entries) == 0 {
			return "", nil
		}
		before = &entries[0].Sequence
	}
}

func historyRevision(ctx context.Context, db *sql.Conn, session protocol.SessionID) (uint64, error) {
	var revision uint64
	err := db.QueryRowContext(ctx, "SELECT history_revision FROM sessions WHERE id=?1 AND state!='removed'", session.String()).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fault(protocol.ErrorCodeNotFound, "session does not exist")
	}
	return revision, err
}

const historyPublicInputs = `SELECT a.turn,a.input,
		EXISTS(SELECT 1 FROM agent_events WHERE turn=a.turn AND json_extract(body,'$.kind')='message' AND json_extract(body,'$.provenance.author')='user'),
		json_extract(t.roles,'$.group_reply_to')
		FROM agent_runs a LEFT JOIN turns t ON t.id=a.turn
		WHERE a.turn IN (SELECT CAST(value AS TEXT) FROM json_each(?1))`

func hydratePublicRuns(ctx context.Context, db *sql.Conn, runs []protocol.ConversationRun, queue protocol.ConversationQueue) error {
	var candidates []int
	var turnTexts []string
	for i := range runs {
		runs[i].Input = nil
		run := runs[i]
		if run.Kind != protocol.ConversationRunKindTask || run.Continuation != nil || run.Notice || run.QueueInputOnly(queue) {
			continue
		}
		candidates = append(candidates, i)
		turnTexts = append(turnTexts, run.Turn.String())
	}
	if len(candidates) == 0 {
		return nil
	}
	turnsJSON, err := json.Marshal(turnTexts)
	if err != nil {
		return err
	}
	type runInfo struct {
		body           []byte
		canonicalInput bool
		groupReplyTo   sql.NullString
	}
	infos := make(map[string]runInfo, len(candidates))
	rows, err := db.QueryContext(ctx, historyPublicInputs, string(turnsJSON))
	if err != nil {
		return err
	}
	for rows.Next() {
		var turnText string
		var info runInfo
		if err = rows.Scan(&turnText, &info.body, &info.canonicalInput, &info.groupReplyTo); err != nil {
			_ = rows.Close()
			return err
		}
		infos[turnText] = info
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	type pendingHydrate struct {
		index int
		input protocol.ConversationInput
	}
	var needAttachments []pendingHydrate
	var attTurns []protocol.TurnID
	for _, idx := range candidates {
		run := runs[idx]
		turnKey := run.Turn.String()
		info, ok := infos[turnKey]
		if !ok {
			return sql.ErrNoRows
		}
		if info.canonicalInput || (info.groupReplyTo.Valid && info.groupReplyTo.String != "" && info.groupReplyTo.String != turnKey) {
			continue
		}
		body := info.body
		if len(body) == 0 && run.Status == protocol.ConversationStatusQueued {
			var guided bool
			if err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM agent_pending WHERE turn=?1 AND recipient IS NOT NULL)", turnKey).Scan(&guided); err != nil {
				return err
			}
			if guided {
				q, e := readQueuedMessage(ctx, db, run.Turn)
				if e != nil {
					return e
				}
				body, e = encode(q.Message)
				if e != nil {
					return e
				}
			}
		}
		if len(body) > 0 {
			var input protocol.ConversationInput
			if err = json.Unmarshal(body, &input); err != nil {
				return err
			}
			needAttachments = append(needAttachments, pendingHydrate{index: idx, input: input})
			attTurns = append(attTurns, run.Turn)
		}
	}
	if len(attTurns) == 0 {
		return nil
	}
	attMap, err := listTurnAttachmentsMap(ctx, db, attTurns)
	if err != nil {
		return err
	}
	for _, item := range needAttachments {
		attachments := attMap[runs[item.index].Turn]
		if attachments == nil {
			attachments = []protocol.Attachment{}
		}
		runs[item.index].Input = &protocol.ConversationSentInput{Message: item.input, Attachments: attachments}
	}
	return nil
}

type historyBudget struct {
	entries uint16
	bytes   int
}

func historyEntries(ctx context.Context, db *sql.Conn, session protocol.SessionID, turns []protocol.TurnID, before *uint64, limit uint16, byTurn bool) ([]protocol.ConversationEntry, bool, error) {
	return readHistoryEntries(ctx, db, session, turns, before, historyBudget{limit, historyEntryByteLimit}, byTurn)
}

func readHistoryEntries(ctx context.Context, db *sql.Conn, session protocol.SessionID, turns []protocol.TurnID, before *uint64, budget historyBudget, byTurn bool) ([]protocol.ConversationEntry, bool, error) {
	limit := budget.entries
	boundary := uint64(math.MaxInt64)
	if before != nil {
		boundary = *before
	}
	type rowValue struct {
		sequence uint64
		record   canonical.Record
	}
	requests := toolRequests{}
	records := []rowValue{}
	size := 0
	more := false
	read := func(query string, selector string) error {
		rows, err := db.QueryContext(ctx, query, session.String(), selector, boundary, int(limit)-len(records)+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var seq uint64
			var storedBytes int
			var body sql.RawBytes
			if err = rows.Scan(&seq, &storedBytes, &body); err != nil {
				return err
			}
			// The original row sizes keep the same page and turn boundaries.
			if len(records) >= int(limit) || len(records) > 0 && size+storedBytes > budget.bytes {
				more = true
				break
			}
			var record canonical.Record
			if err = protocol.Decode(body, &record); err != nil {
				return err
			}
			requests.include(record)
			records = append(records, rowValue{seq, record})
			size += storedBytes
		}
		return errors.Join(rows.Err(), rows.Close())
	}
	if byTurn || len(turns) == 1 {
		// Backward browsing uses a turn cursor. Fill the page in that same order
		// so a long earlier turn cannot strand newer, short turns behind individual reads.
		const query = "SELECT " + historyEntryColumns + historyTurnRows
		for i := len(turns) - 1; i >= 0 && !more; i-- {
			if err := read(query, turns[i].String()); err != nil {
				return nil, false, err
			}
		}
	} else {
		// The live head needs the newest events across all interleaved turns.
		ids := make([]string, len(turns))
		for i, id := range turns {
			ids[i] = id.String()
		}
		members, err := encode(ids)
		if err != nil {
			return nil, false, err
		}
		const query = "SELECT " + historyEntryColumns + historyHeadRows
		if err = read(query, string(members)); err != nil {
			return nil, false, err
		}
	}
	if byTurn && len(turns) > 1 {
		slices.SortFunc(records, func(a, b rowValue) int { return cmp.Compare(a.sequence, b.sequence) })
	} else {
		slices.Reverse(records)
	}
	out := make([]protocol.ConversationEntry, 0, len(records))
	for i := range records {
		entry, err := projectStoredEntry(ctx, db, records[i].record, records[i].sequence, requests)
		if err != nil {
			return nil, false, err
		}
		records[i] = rowValue{}
		out = append(out, entry)
	}
	return out, more, nil
}
func readConversationPage(ctx context.Context, db *sql.Conn, session protocol.SessionID, runs []protocol.ConversationRun, entries []protocol.ConversationEntry, next *protocol.TurnID) (protocol.ConversationPage, error) {
	page := protocol.DefaultConversationPage()
	page.Session = session
	page.Runs = runs
	page.Entries = entries
	page.NextBefore = next
	var err error
	if page.Revision, err = historyRevision(ctx, db, session); err != nil {
		return page, err
	}
	if page.Queue, err = ReadQueue(ctx, db, session); err != nil {
		return page, err
	}
	calls := make([][2]string, 0, len(entries))
	for _, entry := range entries {
		calls = append(calls, [2]string{entry.Turn.String(), entry.ID})
	}
	if page.Approvals, page.Questions, err = readConversationInteractions(ctx, db, session, calls); err != nil {
		return page, err
	}
	page.Children, err = conversationChildrenAt(ctx, db, calls)
	if err != nil {
		return page, err
	}
	page.Background, err = ReadBackgroundTasks(ctx, db, session)
	if err != nil {
		return page, err
	}
	retainConversationMetadata(&page)
	if err = hydratePublicRuns(ctx, db, page.Runs, page.Queue); err != nil {
		return page, err
	}
	return page, nil
}

const interactionPageFilter = `turn IN (SELECT CAST(value AS TEXT) FROM json_each(?2))
    AND json_extract(body,'$.entry') IN (SELECT CAST(value AS TEXT) FROM json_each(?3))`

const interactionMembership = `EXISTS (SELECT 1 FROM conversation_turns h WHERE h.session=?1 AND h.turn=i.turn)`

// Select pending interactions via their state indexes and settled ones via
// the page's turns. IN deduplicates pending rows also present on this page.
func readConversationInteractions(ctx context.Context, db *sql.Conn, session protocol.SessionID, calls [][2]string) ([]protocol.ConversationApproval, []protocol.ConversationQuestion, error) {
	ids := make([]string, len(calls))
	turns := make([]string, 0, 4)
	for i, call := range calls {
		ids[i] = call[1]
		if len(turns) == 0 || turns[len(turns)-1] != call[0] {
			turns = append(turns, call[0])
		}
	}
	selected, err := encode(turns)
	if err != nil {
		return nil, nil, err
	}
	body, err := encode(ids)
	if err != nil {
		return nil, nil, err
	}
	selectedJSON, idsJSON := string(selected), string(body)
	approvals, err := readBodies[protocol.ConversationApproval](ctx, db, `SELECT i.body FROM agent_approvals i
        WHERE i.rowid IN (
            SELECT rowid FROM agent_approvals WHERE json_extract(body,'$.state')='pending'
            UNION ALL
            SELECT rowid FROM agent_approvals WHERE `+interactionPageFilter+`
        ) AND `+interactionMembership+` ORDER BY i.rowid`, session.String(), selectedJSON, idsJSON)
	if err != nil {
		return nil, nil, err
	}
	for i := range approvals {
		approvals[i].Session = session
	}
	questions, err := readBodies[protocol.ConversationQuestion](ctx, db, `SELECT i.body FROM agent_questions i
        WHERE i.rowid IN (
            SELECT rowid FROM agent_questions WHERE json_extract(body,'$.state.kind')='pending'
            UNION ALL
            SELECT rowid FROM agent_questions WHERE `+interactionPageFilter+`
        ) AND `+interactionMembership+` ORDER BY i.rowid`, session.String(), selectedJSON, idsJSON)
	if err != nil {
		return approvals, nil, err
	}
	for i := range questions {
		questions[i].Session = session
	}
	return approvals, questions, nil
}

// historyOwners maps each run to the recipient whose history it belongs to.
// An orphan in older stored history can still be read on its own.
func historyOwners(runs []protocol.ConversationRun) map[protocol.TurnID]protocol.ConversationRun {
	owners := make(map[protocol.TurnID]protocol.ConversationRun, len(runs))
	for _, run := range runs {
		owners[run.Turn] = run
	}
	for _, run := range runs {
		if run.Joined != nil {
			if recipient, ok := owners[*run.Joined]; ok && recipient.Joined == nil {
				owners[run.Turn] = recipient
			}
		}
	}
	return owners
}

const historyEligible = `json_extract(a.body,'$.status')!='queued'
AND (json_extract(a.body,'$.status')!='cancelled' OR a.input IS NOT NULL OR EXISTS(SELECT 1 FROM agent_events e WHERE e.turn=a.turn))`

const historyUnjoined = `NOT EXISTS(SELECT 1 FROM conversation_turns recipient
WHERE recipient.session=h.session AND recipient.turn=json_extract(a.body,'$.joined')
AND EXISTS(SELECT 1 FROM agent_runs a WHERE a.turn=recipient.turn AND ` + historyEligible + `))`

// Walk the admission index backwards, checking membership before reading any
// run JSON. Bound this probe: a small, old session must not walk the entire
// node. For sparse membership, rank the remaining session rows as before.
const historyRecipientFilter = ` AND ` + historyEligible + ` AND ` + historyUnjoined + ` ORDER BY t.rowid DESC LIMIT ?3`

const historyRecipients = `SELECT a.body FROM turns t
CROSS JOIN conversation_turns h ON h.turn=t.id AND h.session=?1
CROSS JOIN agent_runs a ON a.turn=t.id
WHERE t.rowid<?2 AND t.rowid>=?4` + historyRecipientFilter

const historyEarlierRecipients = `SELECT a.body FROM conversation_turns h
CROSS JOIN turns t ON t.id=h.turn CROSS JOIN agent_runs a ON a.turn=t.id
WHERE h.session=?1 AND t.rowid<?2` + historyRecipientFilter

const historyActive = `WITH active AS (
    SELECT turn FROM agent_runs WHERE json_extract(body,'$.status')='running'
    UNION ALL SELECT turn FROM agent_runs WHERE json_extract(body,'$.status')='stopping'
    UNION ALL SELECT turn FROM agent_runs WHERE json_extract(body,'$.status')='queued'
    UNION ALL SELECT turn FROM agent_runs WHERE json_extract(body,'$.status')='cancelled' AND input IS NULL
        AND NOT EXISTS(SELECT 1 FROM agent_events e WHERE e.turn=agent_runs.turn))
SELECT a.body FROM active
CROSS JOIN conversation_turns h ON h.turn=active.turn AND h.session=?1
CROSS JOIN turns t ON t.id=h.turn
CROSS JOIN agent_runs a ON a.turn=t.id
WHERE ` + historyUnjoined + ` ORDER BY (json_extract(a.body,'$.status') IN ('running','stopping')) DESC,t.rowid DESC LIMIT 100`

const historyGuidance = `SELECT a.body FROM json_each(?2) j
CROSS JOIN agent_runs a ON json_extract(a.body,'$.joined')=CAST(j.value AS TEXT)
CROSS JOIN conversation_turns h ON h.turn=a.turn AND h.session=?1
WHERE json_extract(a.body,'$.joined') IS NOT NULL
AND h.turn!=?3`

// historyRuns selects the page's recipients before reading their guidance.
// A recipient's admission sequence is the exclusive page boundary for its
// entire group, including guidance admitted on either side of the boundary.
func historyRuns(ctx context.Context, db *sql.Conn, session protocol.SessionID, before *protocol.TurnID, limit uint16) ([]protocol.ConversationRun, *protocol.TurnID, error) {
	boundary := uint64(math.MaxInt64)
	var cursor string
	if before != nil {
		run, err := visibleAgentRun(ctx, db, session, *before)
		if err != nil {
			return nil, nil, err
		}
		boundary, cursor = run.Sequence, run.Turn.String()
	}
	var floor uint64
	if err := db.QueryRowContext(ctx, `SELECT coalesce((SELECT rowid FROM turns WHERE rowid<?1 ORDER BY rowid DESC LIMIT 1 OFFSET 255),0)`, boundary).Scan(&floor); err != nil {
		return nil, nil, err
	}
	want := int(limit) + 1
	runs, err := readBodies[protocol.ConversationRun](ctx, db, historyRecipients, session.String(), boundary, want, floor)
	if err != nil {
		return nil, nil, err
	}
	if len(runs) < want && floor != 0 {
		earlier, err := readBodies[protocol.ConversationRun](ctx, db, historyEarlierRecipients, session.String(), floor, want-len(runs))
		if err != nil {
			return nil, nil, err
		}
		runs = append(runs, earlier...)
	}
	var next *protocol.TurnID
	if len(runs) > int(limit) {
		runs = runs[:limit]
		next = new(runs[len(runs)-1].Turn)
	}
	ids := make([]protocol.TurnID, 0, len(runs))
	listed := make(map[protocol.TurnID]bool, len(runs))
	standalone := map[protocol.TurnID]bool{}
	for _, run := range runs {
		ids = append(ids, run.Turn)
		listed[run.Turn] = true
		if run.Joined != nil {
			standalone[*run.Joined] = true
		}
	}
	if before == nil {
		active, err := readBodies[protocol.ConversationRun](ctx, db, historyActive, session.String())
		if err != nil {
			return nil, nil, err
		}
		for _, run := range active {
			// Standalone guidance already has a row. An ineligible recipient
			// brought in only for the live head must leave that row alone.
			if listed[run.Turn] || standalone[run.Turn] {
				continue
			}
			runs = append(runs, run)
			if run.Status == protocol.ConversationStatusRunning || run.Status == protocol.ConversationStatusStopping {
				ids = append(ids, run.Turn)
			}
		}
	}
	if len(ids) > 0 {
		selected, err := encode(ids)
		if err != nil {
			return nil, nil, err
		}
		// A page from an older Node could already include a guidance run as
		// its cursor. Fill in that run's recipient without repeating the cursor.
		guidance, err := readBodies[protocol.ConversationRun](ctx, db, historyGuidance, session.String(), string(selected), cursor)
		if err != nil {
			return nil, nil, err
		}
		runs = append(runs, guidance...)
	}
	slices.SortFunc(runs, func(a, b protocol.ConversationRun) int { return cmp.Compare(a.Sequence, b.Sequence) })
	for i := range runs {
		if runs[i].Session != session {
			origin := runs[i].Session
			runs[i].Origin = &origin
			runs[i].Session = session
		}
	}
	return runs, next, nil
}

// readCheckpointHistory pages by the same visible recipients as historyRuns.
// Keep the boundary even on pages with no files so a cached overview can stop
// at its previous coverage without loading messages or probing every turn.
func readCheckpointHistory(ctx context.Context, db *sql.Conn, session protocol.SessionID, before *protocol.TurnID, limit uint16) (protocol.ConversationHistory, error) {
	value := protocol.DefaultConversationHistory()
	if limit == 0 {
		return value, invalid("history limit must be positive")
	}
	revision, err := historyRevision(ctx, db, session)
	if err != nil {
		return value, err
	}
	runs, next, err := historyRuns(ctx, db, session, before, min(limit, 100))
	if err != nil {
		return value, err
	}
	page := &value.Page
	page.Session, page.Revision, page.NextBefore = session, revision, next
	if len(runs) == 0 {
		return value, nil
	}
	turns := make([]protocol.TurnID, len(runs))
	for i, run := range runs {
		turns[i] = run.Turn
	}
	ids, err := encode(turns)
	if err != nil {
		return value, err
	}
	rows, err := db.QueryContext(ctx, `SELECT j.key FROM json_each(?1) j
        WHERE EXISTS (SELECT 1 FROM file_checkpoints f WHERE f.turn=CAST(j.value AS TEXT))`, string(ids))
	if err != nil {
		return value, err
	}
	defer rows.Close()
	withFiles := make([]bool, len(runs))
	for rows.Next() {
		var index int
		if err := rows.Scan(&index); err != nil {
			return value, err
		}
		withFiles[index] = true
	}
	if err := rows.Err(); err != nil {
		return value, err
	}
	for i, run := range runs {
		if !withFiles[i] && (next == nil || run.Turn != *next) {
			continue
		}
		page.Runs = append(page.Runs, protocol.ConversationRun{
			Session: session, Origin: run.Origin, Worktree: run.Worktree, Turn: run.Turn,
			Sequence: run.Sequence, Revision: run.Revision, Kind: run.Kind, Status: run.Status,
			Joined: run.Joined, StartedMs: run.StartedMs, FinishedMs: run.FinishedMs,
			Notices: []protocol.ConversationBackgroundNotice{},
		})
	}
	return value, nil
}

func ReadConversation(ctx context.Context, db *sql.Conn, session protocol.SessionID, before *protocol.TurnID, limit uint16) (protocol.ConversationHistory, error) {
	var fit conversationPageFit
	return readConversation(ctx, db, session, before, limit, historyBudget{historyEntryLimit, historyEntryByteLimit}, &fit)
}

// ReadConversationSnapshot fits the history and the enclosing subscription on
// the same snapshot. The second fit uses the sizes of the entries it kept.
func ReadConversationSnapshot(ctx context.Context, db *sql.Conn, session protocol.SessionID, limit uint16, drafts []protocol.ConversationDraft) (protocol.ConversationSnapshot, error) {
	return readConversationSnapshot(ctx, db, session, limit, historyBudget{historyEntryLimit, historyEntryByteLimit}, drafts)
}

// ReadOpeningConversationSnapshot bounds only the initial subscription. A
// single oversized entry still makes progress; normal history and turn reads
// keep their full budgets when following NextBefore and Missing.
func ReadOpeningConversationSnapshot(ctx context.Context, db *sql.Conn, session protocol.SessionID, drafts []protocol.ConversationDraft) (protocol.ConversationSnapshot, error) {
	return readConversationSnapshot(ctx, db, session, 5, historyBudget{32, 512 * 1024}, drafts)
}

func readConversationSnapshot(ctx context.Context, db *sql.Conn, session protocol.SessionID, limit uint16, budget historyBudget, drafts []protocol.ConversationDraft) (protocol.ConversationSnapshot, error) {
	snapshot := protocol.DefaultConversationSnapshot()
	var fit conversationPageFit
	history, err := readConversation(ctx, db, session, nil, limit, budget, &fit)
	if err != nil {
		return snapshot, err
	}
	snapshot.Missing, snapshot.Drafts = history.Missing, drafts
	if snapshot.Artifacts, err = ListArtifacts(ctx, db, session, nil, 64); err != nil {
		return snapshot, err
	}
	// Measure the enclosing fields before replacing the empty default page.
	body, err := encode(snapshot)
	if err != nil {
		return snapshot, err
	}
	snapshot.Page = history.Page
	missing, err := fit.apply(&snapshot.Page, len(body), true)
	if err != nil {
		return snapshot, err
	}
	snapshot.Missing = slices.DeleteFunc(snapshot.Missing, func(turn protocol.TurnID) bool {
		return !slices.ContainsFunc(snapshot.Page.Runs, func(run protocol.ConversationRun) bool { return run.Turn == turn })
	})
	for _, turn := range missing {
		if !slices.Contains(snapshot.Missing, turn) {
			snapshot.Missing = append(snapshot.Missing, turn)
		}
	}
	return snapshot, nil
}

const firstVisibleBatch = `SELECT requested.value, (
		SELECT e.sequence FROM agent_events e CROSS JOIN conversation_events h ON h.sequence=e.sequence AND h.session=?1
		WHERE e.turn=CAST(requested.value AS TEXT) AND ` + visibleCanonical + `
		ORDER BY e.sequence LIMIT 1
	) FROM json_each(?2) requested`

func readConversation(ctx context.Context, db *sql.Conn, session protocol.SessionID, before *protocol.TurnID, limit uint16, budget historyBudget, fit *conversationPageFit) (protocol.ConversationHistory, error) {
	value := protocol.DefaultConversationHistory()
	if limit == 0 {
		return value, invalid("history limit must be positive")
	}
	limit = min(limit, 100)
	if err := requireSession(ctx, db, session); err != nil {
		return value, err
	}
	runs, next, err := historyRuns(ctx, db, session, before, limit)
	if err != nil {
		return value, err
	}
	owners := historyOwners(runs)
	ids := make([]protocol.TurnID, len(runs))
	for i, run := range runs {
		ids[i] = run.Turn
	}
	if before != nil {
		// Pack entries from newer logical turns first even when an older
		// recipient's guidance was admitted after them.
		slices.SortStableFunc(ids, func(a, b protocol.TurnID) int { return cmp.Compare(owners[a].Sequence, owners[b].Sequence) })
	}
	entries, more, err := readHistoryEntries(ctx, db, session, ids, nil, budget, before != nil)
	if err != nil {
		return value, err
	}
	if len(entries) > 0 {
		oldest := uint64(math.MaxUint64)
		for _, entry := range entries {
			oldest = min(oldest, owners[entry.Turn].Sequence)
		}
		count := len(runs)
		runs = pruneHistoryRuns(runs, owners, oldest)
		if len(runs) < count {
			for _, run := range runs {
				if owners[run.Turn].Turn == run.Turn {
					next = new(run.Turn)
					break
				}
			}
		}
	}
	page, err := readConversationPage(ctx, db, session, runs, entries, next)
	if err != nil {
		return value, err
	}
	trimmed, err := fit.apply(&page, 0, true)
	if err != nil {
		return value, err
	}
	// An exhausted selection contains every visible entry of its turns. Only
	// transport trimming can leave a gap in that case.
	if !more {
		value.Page, value.Missing = page, trimmed
		return value, nil
	}
	missing := map[protocol.TurnID]bool{}
	for _, id := range trimmed {
		missing[id] = true
	}
	entrySeqs := make(map[uint64]struct{}, len(page.Entries))
	for _, entry := range page.Entries {
		entrySeqs[entry.Sequence] = struct{}{}
	}
	checkTurns := make([]string, 0, len(page.Runs))
	seenTurns := make(map[protocol.TurnID]struct{}, len(page.Runs))
	for _, r := range page.Runs {
		if missing[r.Turn] {
			continue
		}
		if _, dup := seenTurns[r.Turn]; dup {
			continue
		}
		seenTurns[r.Turn] = struct{}{}
		checkTurns = append(checkTurns, r.Turn.String())
	}
	// Give the JSON turn ID the same type as agent_events.turn so Turso
	// seeks the (turn, sequence) index for each run on the page.
	for start := 0; start < len(checkTurns); start += 200 {
		end := min(len(checkTurns), start+200)
		encoded, err := json.Marshal(checkTurns[start:end])
		if err != nil {
			return value, err
		}
		rows, err := db.QueryContext(ctx, firstVisibleBatch, session.String(), string(encoded))
		if err != nil {
			return value, err
		}
		for rows.Next() {
			var turnText string
			var first sql.NullInt64
			if err = rows.Scan(&turnText, &first); err != nil {
				_ = rows.Close()
				return value, err
			}
			if !first.Valid {
				continue
			}
			turnID, err := protocol.ParseTurnID(turnText)
			if err != nil {
				_ = rows.Close()
				return value, err
			}
			if _, ok := entrySeqs[uint64(first.Int64)]; !ok {
				missing[turnID] = true
			}
		}
		if err = errors.Join(rows.Err(), rows.Close()); err != nil {
			return value, err
		}
	}
	value.Page = page
	for _, r := range page.Runs {
		if missing[r.Turn] {
			value.Missing = append(value.Missing, r.Turn)
		}
	}
	return value, nil
}

// Closed groups entirely preceding the oldest retained group remain on older pages.
func pruneHistoryRuns(runs []protocol.ConversationRun, owners map[protocol.TurnID]protocol.ConversationRun, oldest uint64) []protocol.ConversationRun {
	newestRemoved := uint64(0)
	for _, run := range runs {
		if owners[run.Turn].Turn == run.Turn && run.Sequence < oldest && !activeRunStatus(run.Status) {
			newestRemoved = max(newestRemoved, run.Sequence)
		}
	}
	if newestRemoved == 0 {
		return runs
	}
	for _, run := range runs {
		if activeRunStatus(run.Status) && run.Sequence < newestRemoved {
			return runs
		}
	}
	return slices.DeleteFunc(runs, func(run protocol.ConversationRun) bool {
		owner := owners[run.Turn]
		return owner.Sequence < oldest && !activeRunStatus(owner.Status)
	})
}

func activeRunStatus(status protocol.ConversationStatus) bool {
	return status == protocol.ConversationStatusQueued || status == protocol.ConversationStatusRunning || status == protocol.ConversationStatusStopping
}
func ReadConversationTurn(ctx context.Context, db *sql.Conn, session protocol.SessionID, turn protocol.TurnID, revision uint64, before *uint64, limit uint16) (protocol.ConversationTurnHistory, error) {
	value := protocol.DefaultConversationTurnHistory()
	if limit == 0 {
		return value, invalid("history limit must be positive")
	}
	if before != nil && *before > math.MaxInt64 {
		return value, invalid("turn history cursor is invalid")
	}
	actual, err := historyRevision(ctx, db, session)
	if err != nil {
		return value, err
	}
	if err = checkRevision(actual, revision); err != nil {
		return value, err
	}
	run, err := visibleAgentRun(ctx, db, session, turn)
	if err != nil {
		return value, err
	}
	entries, more, err := historyEntries(ctx, db, session, []protocol.TurnID{turn}, before, min(limit, 1000), true)
	if err != nil {
		return value, err
	}
	count := len(entries)
	page, err := readConversationPage(ctx, db, session, []protocol.ConversationRun{run}, entries, nil)
	if err != nil {
		return value, err
	}
	var fit conversationPageFit
	if _, err = fit.apply(&page, 0, false); err != nil {
		return value, err
	}
	value.Revision = actual
	value.Run = page.Runs[0]
	value.Entries = page.Entries
	value.Approvals = page.Approvals
	value.Questions = page.Questions
	value.Children = page.Children
	if (more || len(page.Entries) != count) && len(page.Entries) > 0 {
		n := page.Entries[0].Sequence
		value.NextBefore = &n
	}
	return value, nil
}
func FitConversationPage(page *protocol.ConversationPage, extraBytes int) ([]protocol.TurnID, error) {
	var fit conversationPageFit
	return fit.apply(page, extraBytes, true)
}

type conversationPageFit struct {
	sizes []int // Parallel to the entries of the page being fitted.
	bytes int
}

func (fit *conversationPageFit) apply(page *protocol.ConversationPage, extraBytes int, prune bool) ([]protocol.TurnID, error) {
	budget := protocol.MAX_FRAME_BYTES - 64*1024 - extraBytes
	if budget < 0 {
		return nil, invalid("conversation resources exceed the transport limit")
	}
	// Each entry is encoded once. The page's size is its metadata, its entries
	// and the commas between them, so dropping an entry re-encodes only the
	// metadata.
	if fit.sizes == nil {
		sizes := make([]int, len(page.Entries))
		entryBytes := 0
		for i := range page.Entries {
			body, err := encode(page.Entries[i])
			if err != nil {
				return nil, err
			}
			sizes[i] = len(body)
			entryBytes += len(body)
		}
		fit.sizes, fit.bytes = sizes, entryBytes
	}
	trimmed := map[protocol.TurnID]bool{}
	owners := historyOwners(page.Runs)
	for {
		entries := page.Entries
		page.Entries = entries[:0]
		metadata, err := encode(page)
		page.Entries = entries
		if err != nil {
			return nil, err
		}
		if len(metadata)+fit.bytes+max(len(entries)-1, 0) <= budget {
			break
		}
		if len(page.Entries) > 1 {
			trimmed[page.Entries[0].Turn] = true
			page.Entries[0] = protocol.ConversationEntry{}
			page.Entries = page.Entries[1:]
			fit.bytes -= fit.sizes[0]
			fit.sizes = fit.sizes[1:]
			retainConversationMetadata(page)
			continue
		}
		var first, next *protocol.TurnID
		for _, run := range page.Runs {
			if owners[run.Turn].Turn != run.Turn || activeRunStatus(run.Status) {
				continue
			}
			if first == nil {
				first = new(run.Turn)
			} else {
				next = new(run.Turn)
				break
			}
		}
		if !prune || next == nil {
			return nil, invalid("conversation metadata exceeds the transport limit")
		}
		dropped := func(turn protocol.TurnID) bool { return owners[turn].Turn == *first }
		page.Runs = slices.DeleteFunc(page.Runs, func(r protocol.ConversationRun) bool { return dropped(r.Turn) })
		kept := 0
		for i, entry := range page.Entries {
			if dropped(entry.Turn) {
				fit.bytes -= fit.sizes[i]
				continue
			}
			page.Entries[kept], fit.sizes[kept] = entry, fit.sizes[i]
			kept++
		}
		clear(page.Entries[kept:])
		page.Entries, fit.sizes = page.Entries[:kept], fit.sizes[:kept]
		page.Approvals = slices.DeleteFunc(page.Approvals, func(a protocol.ConversationApproval) bool { return dropped(a.Turn) })
		page.Questions = slices.DeleteFunc(page.Questions, func(q protocol.ConversationQuestion) bool { return dropped(q.Turn) })
		page.Children = slices.DeleteFunc(page.Children, func(c protocol.ConversationChild) bool { return dropped(c.Origin.Turn) })
		page.NextBefore = next
	}
	ids := []protocol.TurnID{}
	for _, r := range page.Runs {
		if trimmed[r.Turn] {
			ids = append(ids, r.Turn)
		}
	}
	return ids, nil
}
func retainConversationMetadata(page *protocol.ConversationPage) {
	present := map[string]bool{}
	for _, e := range page.Entries {
		present[e.ID] = true
	}
	page.Approvals = slices.DeleteFunc(page.Approvals, func(a protocol.ConversationApproval) bool {
		return a.State != protocol.ConversationApprovalStatePending && !present[a.Entry]
	})
	page.Questions = slices.DeleteFunc(page.Questions, func(q protocol.ConversationQuestion) bool { return q.State.Kind != "pending" && !present[q.Entry] })
	page.Children = slices.DeleteFunc(page.Children, func(c protocol.ConversationChild) bool { return !present[c.Origin.Entry] })
}
