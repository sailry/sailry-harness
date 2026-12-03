package node

import (
	"database/sql"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestModulePutRolePublishesCommittedChanges(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	host := nodeModuleHost{node: n, moduleID: "mod/roles"}
	role := protocol.ExploreRoleTemplate()
	role.ID = protocol.NewRoleID()
	saved, err := host.PutRole(ctx, role, 0)
	if err != nil || saved.ID != role.ID || saved.Revision != 1 {
		t.Fatalf("create Bot: %+v, %v", saved, err)
	}
	if _, err := host.PutRole(ctx, role, 0); !isFaultCode(err, protocol.ErrorCodeRevisionConflict) {
		t.Fatalf("repeated create: %v", err)
	}
	role.Name = "My explorer"
	updated, err := host.PutRole(ctx, role, saved.Revision)
	if err != nil || updated.Revision != 2 || updated.Name != role.Name {
		t.Fatalf("update Bot: %+v, %v", updated, err)
	}
	bots, err := host.ListRoles(ctx)
	if err != nil || len(bots) != 1 || bots[0].ID != role.ID || bots[0].Revision != updated.Revision {
		t.Fatalf("listed Bots after update: %+v, %v", bots, err)
	}
	var events int
	if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		return db.QueryRowContext(ctx, "SELECT count(*) FROM events WHERE json_extract(body,'$.kind')='role_changed' AND json_extract(body,'$.data.id')=?1", role.ID.String()).Scan(&events)
	}); err != nil || events != 2 {
		t.Fatalf("role_changed events: %d, %v", events, err)
	}
}

func TestModulePutTeamPublishesCommittedChanges(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	host := nodeModuleHost{node: n, moduleID: "mod/teams"}
	role := protocol.ExploreRoleTemplate()
	role.ID = protocol.NewRoleID()
	savedRole, err := host.PutRole(ctx, role, 0)
	if err != nil {
		t.Fatal(err)
	}
	team := protocol.DefaultTeamProfile()
	team.ID, team.Key, team.Name = protocol.NewTeamID(), "eng", "Engineering"
	team.Members = []protocol.RoleID{savedRole.ID}
	team.Lead = &savedRole.ID
	saved, err := host.PutTeam(ctx, team, 0)
	if err != nil || saved.ID != team.ID || saved.Revision != 1 || saved.Lead == nil || *saved.Lead != savedRole.ID {
		t.Fatalf("create team: %+v, %v", saved, err)
	}
	if _, err := host.PutTeam(ctx, team, 0); !isFaultCode(err, protocol.ErrorCodeRevisionConflict) {
		t.Fatalf("repeated create: %v", err)
	}
	team.Name = "Platform"
	updated, err := host.PutTeam(ctx, team, saved.Revision)
	if err != nil || updated.Revision != 2 || updated.Name != team.Name {
		t.Fatalf("update team: %+v, %v", updated, err)
	}
	teams, err := host.ListTeams(ctx)
	if err != nil || len(teams) != 1 || teams[0].ID != team.ID || teams[0].Revision != updated.Revision {
		t.Fatalf("listed teams after update: %+v, %v", teams, err)
	}
}

func TestReadSession(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	host := nodeModuleHost{node: n, moduleID: "mod/session-reader"}

	// Create a role and a session with Association and Roles.
	role := protocol.DefaultRoleProfile()
	role.ID, role.Key, role.Name = protocol.NewRoleID(), "charter-lead", "Charter Lead"
	role = commandFixture(t, n, protocol.Command{
		Kind: "put_role",
		Data: protocol.CommandPutRolePayload{Role: role},
	}).Data.(protocol.RoleProfile)

	cfg := sessionConfigFixture(t, n)
	assoc := protocol.ConversationAssociation{
		Namespace: "example-product",
		Kind:      protocol.ProjectLeadAssociationKind,
		ID:        "project:" + protocol.NewProjectID().String(),
	}
	start := protocol.DefaultConversationStart()
	start.Config = &cfg
	start.Execution = protocol.ConversationExecutionTeam
	start.Role = &protocol.RoleReference{ID: role.ID, Revision: role.Revision}
	start.Association = &assoc

	sessionID, err := host.StartModuleSession(ctx, moduleapi.ModuleSessionStart{Start: start})
	if err != nil {
		t.Fatalf("StartModuleSession: %v", err)
	}

	// Accessible session returns Association, Roles, CreationOrder, Archived=false.
	got, err := host.ReadSession(ctx, sessionID)
	if err != nil {
		t.Fatalf("ReadSession: %v", err)
	}
	if got.ID != sessionID {
		t.Fatalf("ID = %s, want %s", got.ID, sessionID)
	}
	if got.Association == nil || *got.Association != assoc {
		t.Fatalf("Association = %+v, want %+v", got.Association, assoc)
	}
	if len(got.Roles.Profiles) != 1 || got.Roles.Profiles[0].ID != role.ID || got.Roles.Profiles[0].Key != role.Key {
		t.Fatalf("Roles.Profiles = %+v, want role %s", got.Roles.Profiles, role.ID)
	}
	if got.CreationOrder == 0 {
		t.Fatalf("CreationOrder = 0, want > 0")
	}
	if got.Archived {
		t.Fatalf("Archived = true, want false")
	}

	// Archived session remains readable with Archived=true.
	commandFixture(t, n, protocol.Command{
		Kind: "set_session_archived",
		Data: protocol.CommandSetSessionArchivedPayload{
			Session:          sessionID,
			ExpectedRevision: got.Revision,
			Archived:         true,
		},
	})
	archived, err := host.ReadSession(ctx, sessionID)
	if err != nil {
		t.Fatalf("ReadSession archived: %v", err)
	}
	if !archived.Archived || archived.CreationOrder != got.CreationOrder || archived.Association == nil || *archived.Association != assoc {
		t.Fatalf("archived ReadSession = %+v", archived)
	}

	// Missing session returns ErrorCodeNotFound for local user.
	if _, err := host.ReadSession(ctx, protocol.NewSessionID()); !isFaultCode(err, protocol.ErrorCodeNotFound) {
		t.Fatalf("missing session error = %v, want not_found", err)
	}

	// Access control: another user cannot read local user's private session or probe missing sessions.
	var otherUser protocol.User
	if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		var err error
		otherUser, err = store.CreateUser(ctx, db, "Other user")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	otherCtx := store.WithUser(ctx, otherUser)
	if _, err := host.ReadSession(otherCtx, sessionID); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("cross-user ReadSession error = %v, want permission_denied", err)
	}
	if _, err := host.ReadSession(otherCtx, protocol.NewSessionID()); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("non-local missing ReadSession error = %v, want permission_denied", err)
	}

	// Access control in the reverse direction: local user cannot read another user's private session.
	foreign := commandFixture(t, n, protocol.Command{
		Kind: "create_session",
		Data: protocol.CommandCreateSessionPayload{Config: &cfg},
	}).Data.(protocol.Session)
	if err := n.profile.Store.Node.Write(ctx, func(db *sql.Conn) error {
		_, err := db.ExecContext(ctx, "UPDATE sessions SET owner=?1 WHERE id=?2", otherUser.ID.String(), foreign.ID.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := host.ReadSession(ctx, foreign.ID); !isFaultCode(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("local user reading foreign session error = %v, want permission_denied", err)
	}
	foreignGot, err := host.ReadSession(otherCtx, foreign.ID)
	if err != nil || foreignGot.ID != foreign.ID {
		t.Fatalf("owner reading own session = (%+v, %v), want %s", foreignGot, err, foreign.ID)
	}

	// Removed session returns ErrorCodeNotFound.
	commandFixture(t, n, protocol.Command{
		Kind: "remove_session",
		Data: protocol.CommandRemoveSessionPayload{
			Session:          sessionID,
			ExpectedRevision: archived.Revision,
		},
	})
	if _, err := host.ReadSession(ctx, sessionID); !isFaultCode(err, protocol.ErrorCodeNotFound) {
		t.Fatalf("removed session error = %v, want not_found", err)
	}

	// Nil-node guard returns ErrorCodeUnavailable instead of panicking.
	if _, err := (nodeModuleHost{}).ReadSession(ctx, sessionID); !isFaultCode(err, protocol.ErrorCodeUnavailable) {
		t.Fatalf("nil-node ReadSession error = %v, want unavailable", err)
	}
}

func TestSessionCreationWatermark(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	host := nodeModuleHost{node: n, moduleID: "mod/watermark"}
	cfg := sessionConfigFixture(t, n)

	// Empty sessions table starts at watermark 0.
	w0, err := host.SessionCreationWatermark(ctx)
	if err != nil {
		t.Fatalf("initial SessionCreationWatermark: %v", err)
	}
	if w0 != 0 {
		t.Fatalf("initial watermark = %d, want 0", w0)
	}

	// Session created after w0 has CreationOrder > w0.
	s1 := commandFixture(t, n, protocol.Command{
		Kind: "create_session",
		Data: protocol.CommandCreateSessionPayload{Config: &cfg},
	}).Data.(protocol.Session)
	r1, err := host.ReadSession(ctx, s1.ID)
	if err != nil {
		t.Fatalf("ReadSession s1: %v", err)
	}
	if r1.CreationOrder <= w0 {
		t.Fatalf("s1.CreationOrder = %d, want > w0 (%d)", r1.CreationOrder, w0)
	}

	// Watermark after s1 covers s1 (s1.CreationOrder <= w1).
	w1, err := host.SessionCreationWatermark(ctx)
	if err != nil {
		t.Fatalf("SessionCreationWatermark w1: %v", err)
	}
	if r1.CreationOrder > w1 {
		t.Fatalf("s1.CreationOrder (%d) > w1 (%d)", r1.CreationOrder, w1)
	}

	// Session created after w1 has CreationOrder > w1; earlier session remains <= w1.
	s2 := commandFixture(t, n, protocol.Command{
		Kind: "create_session",
		Data: protocol.CommandCreateSessionPayload{Config: &cfg},
	}).Data.(protocol.Session)
	r2, err := host.ReadSession(ctx, s2.ID)
	if err != nil {
		t.Fatalf("ReadSession s2: %v", err)
	}
	if r2.CreationOrder <= w1 {
		t.Fatalf("s2.CreationOrder = %d, want > w1 (%d)", r2.CreationOrder, w1)
	}

	w2, err := host.SessionCreationWatermark(ctx)
	if err != nil {
		t.Fatalf("SessionCreationWatermark w2: %v", err)
	}
	if w2 <= w1 || r1.CreationOrder > w2 || r2.CreationOrder > w2 {
		t.Fatalf("non-monotonic watermark: w1=%d w2=%d s1=%d s2=%d", w1, w2, r1.CreationOrder, r2.CreationOrder)
	}

	// Removing the latest session preserves monotonicity (soft-delete keeps rowid).
	commandFixture(t, n, protocol.Command{
		Kind: "remove_session",
		Data: protocol.CommandRemoveSessionPayload{Session: s2.ID, ExpectedRevision: r2.Revision},
	})
	w3, err := host.SessionCreationWatermark(ctx)
	if err != nil {
		t.Fatalf("SessionCreationWatermark w3: %v", err)
	}
	if w3 < w2 {
		t.Fatalf("watermark regressed after session removal: w2=%d w3=%d", w2, w3)
	}

	// Session created after removal still has CreationOrder > w3.
	s3 := commandFixture(t, n, protocol.Command{
		Kind: "create_session",
		Data: protocol.CommandCreateSessionPayload{Config: &cfg},
	}).Data.(protocol.Session)
	r3, err := host.ReadSession(ctx, s3.ID)
	if err != nil {
		t.Fatalf("ReadSession s3: %v", err)
	}
	if r3.CreationOrder <= w3 {
		t.Fatalf("s3.CreationOrder = %d, want > w3 (%d)", r3.CreationOrder, w3)
	}

	// Nil-node guard returns ErrorCodeUnavailable.
	if _, err := (nodeModuleHost{}).SessionCreationWatermark(ctx); !isFaultCode(err, protocol.ErrorCodeUnavailable) {
		t.Fatalf("nil-node SessionCreationWatermark error = %v, want unavailable", err)
	}
}

func TestModulePostTaskDeliveryIsSignedAndIdempotent(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	host := nodeModuleHost{node: n, moduleID: "mod/delivery"}

	cfg := sessionConfigFixture(t, n)
	session := commandFixture(t, n, protocol.Command{
		Kind: "create_session",
		Data: protocol.CommandCreateSessionPayload{Config: &cfg},
	}).Data.(protocol.Session)

	roleID := protocol.NewRoleID()
	post := moduleapi.TaskDeliveryPost{
		Session:     session.ID,
		DedupKey:    "item:42:delivery:w1:r1",
		Speaker:     "Alice",
		SpeakerRole: &roleID,
		Text:        "Implementation finished and verified.",
	}
	inserted, err := host.PostTaskDelivery(ctx, post)
	if err != nil || !inserted {
		t.Fatalf("first PostTaskDelivery = (%v, %v), want (true, nil)", inserted, err)
	}
	insertedAgain, err := host.PostTaskDelivery(ctx, post)
	if err != nil || insertedAgain {
		t.Fatalf("duplicate PostTaskDelivery = (%v, %v), want (false, nil)", insertedAgain, err)
	}

	var entries, runs int
	var speaker, speakerRole string
	if err := n.profile.Store.Node.Read(ctx, func(db *sql.Conn) error {
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM agent_events WHERE session=?1 AND json_extract(body,'$.kind')='message'", session.ID.String()).Scan(&entries); err != nil {
			return err
		}
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM turns WHERE session=?1", session.ID.String()).Scan(&runs); err != nil {
			return err
		}
		return db.QueryRowContext(ctx,
			"SELECT coalesce(json_extract(body,'$.metadata.presentation.speaker'),''),coalesce(json_extract(body,'$.metadata.presentation.speaker_role'),'') FROM agent_events WHERE session=?1 LIMIT 1",
			session.ID.String(),
		).Scan(&speaker, &speakerRole)
	}); err != nil {
		t.Fatal(err)
	}
	if entries != 1 || runs != 1 || speaker != "Alice" || speakerRole != roleID.String() {
		t.Fatalf("unexpected delivery state: entries=%d runs=%d speaker=%q speakerRole=%q", entries, runs, speaker, speakerRole)
	}
}
