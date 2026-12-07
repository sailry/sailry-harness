package store

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/node/agent/canonical"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

// DemoToolCall describes one synthetic completed tool call/result pair inside
// a DemoTurn so product observers render real action cards in --demo mode.
type DemoToolCall struct {
	Name      string
	Arguments json.RawMessage
	Result    json.RawMessage
}

// DemoTurn describes one synthetic completed user/assistant turn inserted into
// an isolated demo workspace without making any model or network call.
type DemoTurn struct {
	User       string
	Assistant  string
	Speaker    string // Optional speaker label for team/role turns.
	References []protocol.ConversationReference
	ToolCalls  []DemoToolCall
	StartedAt  time.Time
	FinishedAt time.Time
}

// DemoSession describes a synthetic conversation seeded into an isolated --demo
// Node profile so products can showcase realistic transcripts and Kanban links.
// When Session is set, Turns are appended to that existing session instead of
// creating a new one.
type DemoSession struct {
	Session     *protocol.SessionID
	Project     *protocol.ProjectID
	Title       string
	Association *protocol.ConversationAssociation
	Execution   protocol.ConversationExecution
	Team        *protocol.TeamSelection
	Role        *protocol.RoleReference
	Turns       []DemoTurn
}

// DemoTaskWork binds a synthetic ProjectTaskWork record in SQLite to already
// seeded demo sessions so list_project_task_work and board cards stay canonical.
type DemoTaskWork struct {
	ID                  protocol.RequestID
	Project             protocol.ProjectID
	Worktree            protocol.WorktreeID
	Source              *protocol.SessionID
	SourceTurn          *protocol.TurnID
	Session             *protocol.SessionID
	Turn                *protocol.TurnID
	ReportTurn          *protocol.TurnID
	ReportTurnStartedAt int64
	Team                *protocol.TeamSelection
	Role                *protocol.RoleReference
	Title               string
	Message             string
	State               protocol.ProjectTaskWorkState
	Detail              string
	Revision            uint64
	CreatedAt           int64
	UpdatedAt           int64
}

// SeedDemoSession inserts a real persisted session and completed synthetic
// turns into db using canonical tables so Desktop renders them natively.
func SeedDemoSession(ctx context.Context, db *sql.Conn, nodeID protocol.NodeID, profile string, spec DemoSession) (protocol.Session, protocol.TurnID, error) {
	cfg := protocol.DefaultSessionConfig()
	cfg.Provider = protocol.NewProviderID()
	cfg.Model = "sailry-demo"
	cfg.Mode = protocol.WorkModeCode
	cfg.Permission = protocol.PermissionAsk

	execution := spec.Execution
	if execution == "" {
		if spec.Team != nil || spec.Role != nil {
			execution = protocol.ConversationExecutionTeam
		} else {
			execution = protocol.ConversationExecutionModel
		}
	}
	var (
		session protocol.Session
		roles   protocol.RoleSnapshot
		err     error
	)
	if spec.Session != nil && *spec.Session != (protocol.SessionID{}) {
		session = protocol.Session{ID: *spec.Session}
		var worktreeText string
		if err := db.QueryRowContext(ctx, "SELECT revision, COALESCE(worktree, '') FROM sessions WHERE id=?1 AND state!='removed'", session.ID.String()).Scan(&session.Revision, &worktreeText); err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
		if worktreeText != "" {
			if wt, err := protocol.ParseWorktreeID(worktreeText); err == nil {
				session.Worktree = wt
			}
		}
		roles, err = CaptureSessionRoles(ctx, db, nodeID, protocol.ConversationExecutionModel, nil, nil)
		if err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
	} else {
		switch {
		case execution == protocol.ConversationExecutionModel && (spec.Team != nil || spec.Role != nil):
			return protocol.Session{}, protocol.TurnID{}, invalid("model execution cannot select a team or role")
		case spec.Team != nil:
			roles, err = CaptureSessionRoles(ctx, db, nodeID, execution, spec.Team, nil)
		case spec.Role != nil:
			roles, err = SelectSessionRoles(ctx, db, nodeID, protocol.DefaultRoleSnapshot(), []protocol.RoleReference{*spec.Role})
		default:
			roles, err = CaptureSessionRoles(ctx, db, nodeID, execution, nil, nil)
		}
		if err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
		out, _, err := insertProfiledSession(ctx, db, nodeID, profile, protocol.CommandCreateSessionPayload{
			Project: spec.Project,
			Config:  &cfg,
		}, cfg, nil, &roles)
		if err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
		session = out.Data.(protocol.Session)
		if title := strings.TrimSpace(spec.Title); title != "" {
			renamed, _, err := renameSession(ctx, db, protocol.CommandRenameSessionPayload{
				Session:          session.ID,
				ExpectedRevision: session.Revision,
				Title:            title,
			})
			if err != nil {
				return protocol.Session{}, protocol.TurnID{}, err
			}
			session = renamed.Data.(protocol.Session)
		}
		if spec.Association != nil {
			if err := validateSessionAssociation(*spec.Association); err != nil {
				return protocol.Session{}, protocol.TurnID{}, err
			}
			if err := insertSessionAssociation(ctx, db, session.ID, *spec.Association); err != nil {
				return protocol.Session{}, protocol.TurnID{}, err
			}
			assoc := *spec.Association
			session.Association = &assoc
		}
	}

	user, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.Session{}, protocol.TurnID{}, err
	}
	rolesBody, err := encode(roles)
	if err != nil {
		return protocol.Session{}, protocol.TurnID{}, err
	}
	var lastTurn protocol.TurnID
	for i, t := range spec.Turns {
		started := t.StartedAt
		if started.IsZero() {
			started = time.Now().Add(-time.Duration(len(spec.Turns)-i) * 5 * time.Minute)
		}
		finished := t.FinishedAt
		if finished.IsZero() || finished.Before(started) {
			finished = started.Add(12 * time.Second)
		}
		turnID := protocol.NewTurnID()
		req := protocol.NewRequest(nodeID, protocol.Command{
			Kind: "submit_turn",
			Data: protocol.CommandSubmitTurnPayload{
				Session:          session.ID,
				ExpectedRevision: session.Revision,
				Message:          protocol.ConversationInput{Text: t.User, References: t.References},
			},
		})
		reqBody, err := encode(req)
		if err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
		if _, err := db.ExecContext(ctx,
			"INSERT INTO requests(caller,id,body,status) VALUES(?1,?2,?3,'completed')",
			nodeID[:], req.ID.String(), reqBody,
		); err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
		seq, err := NextCounter(ctx, db, CounterTurns)
		if err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
		if _, err := db.ExecContext(ctx,
			"INSERT INTO turns(id,session,revision,request,caller,kind,plugins,roles,rowid,user) VALUES(?1,?2,?3,?4,?5,'task',X'5B5D',?6,?7,?8)",
			turnID.String(), session.ID.String(), session.Revision, req.ID.String(), nodeID[:], rolesBody, seq, user.ID.String(),
		); err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
		if err := retainTurnOrigin(ctx, db, turnID); err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
		startMs := started.UnixMilli()
		endMs := finished.UnixMilli()
		run := protocol.DefaultConversationRun()
		run.Turn = turnID
		run.Session = session.ID
		run.Worktree = session.Worktree
		run.Kind = protocol.ConversationRunKindTask
		run.Sequence = seq
		run.Revision = session.Revision
		run.Status = protocol.ConversationStatusCompleted
		run.StartedMs = &startMs
		run.FinishedMs = &endMs
		runBody, err := encode(run)
		if err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
		if _, err := db.ExecContext(ctx,
			"INSERT INTO agent_runs(turn,ready,body,provider,hooks,compaction_percent,media,compaction_default) VALUES(?1,0,?2,X'6E756C6C',X'5B5D',85,X'7B7D',1)",
			turnID.String(), runBody,
		); err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO conversation_turns(session,turn) VALUES(?1,?2)", session.ID.String(), turnID.String()); err != nil {
			return protocol.Session{}, protocol.TurnID{}, err
		}

		if text := strings.TrimSpace(t.User); text != "" {
			src := canonical.InputUser
			textPart := uint64(0)
			userRec := canonical.Record{
				ID:         fmt.Sprintf("demo-u-%s-%d", turnID.String(), i),
				Created:    started,
				Turn:       turnID,
				Provenance: canonical.Provenance{Author: "user", Branch: "main"},
				Metadata:   canonical.Metadata{Input: &canonical.Input{Turn: &turnID, Source: &src, TextPart: &textPart, References: t.References}},
				Kind:       "message",
				Data: &canonical.Message{
					Role:      canonical.User,
					PartCount: 1,
					Content:   []canonical.Block{{Index: 0, Kind: "text", Data: &canonical.TextContent{Text: text}}},
				},
			}
			if _, _, err := AppendCanonicalWithProvider(ctx, db, session.ID, userRec, nil); err != nil {
				return protocol.Session{}, protocol.TurnID{}, err
			}
		}
		if len(t.ToolCalls) > 0 {
			reqBlocks := make([]canonical.Block, 0, len(t.ToolCalls))
			resBlocks := make([]canonical.Block, 0, len(t.ToolCalls))
			toolPres := &canonical.Presentation{
				Tools:    map[string]protocol.ToolPresentation{},
				Displays: map[string]protocol.ToolDisplay{},
			}
			for k, tc := range t.ToolCalls {
				if strings.TrimSpace(tc.Name) == "" {
					continue
				}
				callID := fmt.Sprintf("demo-call-%s-%d-%d", turnID.String(), i, k)
				args := tc.Arguments
				if len(args) == 0 || string(args) == "null" {
					args = json.RawMessage(`{}`)
				}
				if !json.Valid(args) {
					return protocol.Session{}, protocol.TurnID{}, invalid("demo tool arguments must be valid json")
				}
				res := tc.Result
				if len(res) == 0 {
					res = json.RawMessage(`{}`)
				}
				if !json.Valid(res) {
					return protocol.Session{}, protocol.TurnID{}, invalid("demo tool result must be valid json")
				}
				body, err := encode(agentJSON(res))
				if err != nil {
					return protocol.Session{}, protocol.TurnID{}, err
				}
				sum := blake3.Sum256(body)
				idx := uint64(len(reqBlocks))
				reqBlocks = append(reqBlocks, canonical.Block{
					Index: idx,
					Kind:  "tool_request",
					Data:  &canonical.ToolRequest{ID: callID, Name: tc.Name, Arguments: args},
				})
				resBlocks = append(resBlocks, canonical.Block{
					Index: idx,
					Kind:  "tool_response",
					Data: &canonical.ToolResponse{
						ID:       callID,
						Name:     tc.Name,
						Status:   canonical.ToolSuccess,
						Format:   canonical.JSON,
						Result:   canonical.Payload{Value: body},
						Revision: hex.EncodeToString(sum[:]),
					},
				})
				toolPres.Tools[tc.Name] = protocol.ToolPresentationDetails
				toolPres.Displays[tc.Name] = protocol.ToolDisplay{RawResult: true}
			}
			if len(reqBlocks) > 0 {
				tcTime := started.Add(4 * time.Second)
				trTime := started.Add(8 * time.Second)
				tcRec := canonical.Record{
					ID:         fmt.Sprintf("demo-tc-%s-%d", turnID.String(), i),
					Created:    tcTime,
					Turn:       turnID,
					Provenance: canonical.Provenance{Author: "assistant", Branch: "main"},
					Metadata:   canonical.Metadata{Presentation: toolPres},
					Kind:       "message",
					Data: &canonical.Message{
						Role:      canonical.Assistant,
						PartCount: uint64(len(reqBlocks)),
						Content:   reqBlocks,
					},
				}
				if _, _, err := AppendCanonicalWithProvider(ctx, db, session.ID, tcRec, nil); err != nil {
					return protocol.Session{}, protocol.TurnID{}, err
				}
				trRec := canonical.Record{
					ID:         fmt.Sprintf("demo-tr-%s-%d", turnID.String(), i),
					Created:    trTime,
					Turn:       turnID,
					Provenance: canonical.Provenance{Author: "user", Branch: "main"},
					Metadata:   canonical.Metadata{Presentation: toolPres},
					Kind:       "message",
					Data: &canonical.Message{
						Role:      canonical.User,
						PartCount: uint64(len(resBlocks)),
						Content:   resBlocks,
					},
				}
				if _, _, err := AppendCanonicalWithProvider(ctx, db, session.ID, trRec, nil); err != nil {
					return protocol.Session{}, protocol.TurnID{}, err
				}
			}
		}
		if text := strings.TrimSpace(t.Assistant); text != "" {
			fin := canonical.Completed
			var pres *canonical.Presentation
			if speaker := strings.TrimSpace(t.Speaker); speaker != "" {
				pres = &canonical.Presentation{Speaker: speaker}
			}
			asstRec := canonical.Record{
				ID:         fmt.Sprintf("demo-a-%s-%d", turnID.String(), i),
				Created:    finished,
				Turn:       turnID,
				Provenance: canonical.Provenance{Author: "assistant", Branch: "main"},
				Metadata:   canonical.Metadata{Presentation: pres},
				Kind:       "message",
				Data: &canonical.Message{
					Role:      canonical.Assistant,
					PartCount: 1,
					Content:   []canonical.Block{{Index: 0, Kind: "text", Data: &canonical.TextContent{Text: text}}},
					Finish:    &fin,
				},
			}
			if _, _, err := AppendCanonicalWithProvider(ctx, db, session.ID, asstRec, nil); err != nil {
				return protocol.Session{}, protocol.TurnID{}, err
			}
		}
		lastTurn = turnID
	}
	return session, lastTurn, nil
}

// SeedDemoProjectTaskWork persists a synthetic ProjectTaskWork record in SQLite
// for an isolated demo profile so Node work queries match seeded Kanban cards.
func SeedDemoProjectTaskWork(ctx context.Context, db *sql.Conn, spec DemoTaskWork) (protocol.ProjectTaskWork, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.ProjectTaskWork{}, err
	}
	id := spec.ID
	if id == (protocol.RequestID{}) {
		id = protocol.NewRequestID()
	}
	rev := spec.Revision
	if rev == 0 {
		rev = 1
	}
	now := time.Now().UnixMilli()
	created := spec.CreatedAt
	if created == 0 {
		created = now
	}
	updated := spec.UpdatedAt
	if updated == 0 {
		updated = created
	}
	worktree := spec.Worktree
	if worktree == (protocol.WorktreeID{}) && spec.Project != (protocol.ProjectID{}) {
		worktree, err = projectTaskTarget(ctx, db, spec.Project, nil)
		if err != nil {
			return protocol.ProjectTaskWork{}, err
		}
	}
	work := protocol.ProjectTaskWork{
		ID:                  id,
		Project:             spec.Project,
		Worktree:            worktree,
		Source:              spec.Source,
		SourceTurn:          spec.SourceTurn,
		Session:             spec.Session,
		Turn:                spec.Turn,
		Team:                spec.Team,
		Role:                spec.Role,
		Title:               spec.Title,
		Message:             spec.Message,
		State:               spec.State,
		Detail:              spec.Detail,
		ReportTurn:          spec.ReportTurn,
		ReportTurnStartedAt: spec.ReportTurnStartedAt,
		Revision:            rev,
		CreatedAt:           created,
		UpdatedAt:           updated,
	}
	input := protocol.StartProjectTaskInput{
		Project: spec.Project,
		Title:   spec.Title,
		Message: spec.Message,
		Team:    spec.Team,
		Role:    spec.Role,
		Task:    &id,
	}
	if err := saveProjectTaskWork(ctx, db, user.ID, input, work); err != nil {
		return protocol.ProjectTaskWork{}, err
	}
	return work, nil
}
