package store

import (
	"context"
	"database/sql"
	"slices"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// readOpeningPreview is a bounded, non-pageable text read for a slow initial
// subscription. No tool hydration, attachment lookup, queue or artifact scan.
func readOpeningPreview(ctx context.Context, db *sql.Conn, session protocol.SessionID, limit uint16) (protocol.ConversationHistory, error) {
	h := protocol.DefaultConversationHistory()
	p := &h.Page
	p.Session = session
	var err error
	if p.Revision, err = historyRevision(ctx, db, session); err != nil {
		return h, err
	}
	runs, _, err := historyRuns(ctx, db, session, nil, limit)
	if err != nil {
		return h, err
	}
	ids := make([]string, 0, len(runs))
	for i := range runs {
		runs[i].Input = nil
		ids = append(ids, runs[i].Turn.String())
	}
	p.Runs = runs
	if len(ids) == 0 {
		return h, nil
	}
	members, err := encode(ids)
	if err != nil {
		return h, err
	}
	// A tool-only assistant message must not spend one of the 24 text slots.
	// Include the latest user message per turn via the author index even if
	// the current turn has more than 128 events. Recheck membership and
	// visibility for both sources, including forked or rewound histories.
	const query = `WITH head AS MATERIALIZED (
		SELECT sequence FROM conversation_events WHERE session=?1 ORDER BY sequence DESC LIMIT 128
	), candidates AS MATERIALIZED (
		SELECT sequence FROM head UNION SELECT (
			SELECT sequence FROM agent_events WHERE turn=CAST(j.value AS TEXT)
			AND json_extract(body,'$.kind')='message' AND json_extract(body,'$.provenance.author')='user'
			ORDER BY sequence DESC LIMIT 1
		) FROM json_each(?2) j
	) SELECT e.sequence, e.body FROM candidates c CROSS JOIN agent_events e ON e.sequence=c.sequence
	CROSS JOIN conversation_events h ON h.session=?1 AND h.sequence=c.sequence
	WHERE e.turn IN (SELECT CAST(value AS TEXT) FROM json_each(?2))
	AND ` + historyStoredBytes + ` <= ?3 AND json_extract(e.body,'$.kind')='message'
	AND json_extract(e.body,'$.provenance.author') IN ('user','assistant') AND ` + visibleCanonical + `
	AND EXISTS (SELECT 1 FROM json_each(e.body,'$.content') part WHERE json_extract(part.value,'$.type')='text')
	ORDER BY e.sequence DESC LIMIT 24`
	const budget = 256 << 10
	rows, err := db.QueryContext(ctx, query, session.String(), string(members), budget)
	if err != nil {
		return h, err
	}
	defer rows.Close()
	remaining := budget
	for rows.Next() {
		var sequence uint64
		var body sql.RawBytes
		if err = rows.Scan(&sequence, &body); err != nil {
			return h, err
		}
		if len(body) > remaining {
			continue
		}
		var r canonical.Record
		if err = protocol.Decode(body, &r); err != nil {
			return h, err
		}
		e, err := openingTextEntry(r, sequence)
		if err != nil {
			return h, err
		}
		if len(e.Parts) > 0 {
			remaining -= len(body)
			p.Entries = append(p.Entries, e)
		}
	}
	slices.Reverse(p.Entries)
	return h, rows.Err()
}

// Project the same visible text as the full transcript. Keep block indices so
// context, capability and notice parts are still suppressed by canonicalEntry.
func openingTextEntry(r canonical.Record, sequence uint64) (protocol.ConversationEntry, error) {
	if r.Message() == nil || r.Provenance.Author != "user" && r.Provenance.Author != "assistant" {
		return protocol.ConversationEntry{}, nil
	}
	msg := *r.Message()
	msg.Content = slices.DeleteFunc(slices.Clone(msg.Content), func(b canonical.Block) bool { _, ok := b.Data.(*canonical.TextContent); return !ok })
	if len(msg.Content) == 0 {
		return protocol.ConversationEntry{}, nil
	}
	r.Data = &msg
	e, err := canonicalEntry(r, sequence, nil)
	e.Parts = slices.DeleteFunc(e.Parts, func(p protocol.ConversationPart) bool { return p.Kind != "text" })
	e.Usage, e.Citations, e.SearchSuggestions = nil, nil, nil
	return e, err
}
