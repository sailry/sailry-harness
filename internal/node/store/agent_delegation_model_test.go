package store

import (
	"database/sql"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestChildReuseAcrossProviders(t *testing.T) {
	t.Parallel()
	for _, selection := range []string{"inherit", "role", "member"} {
		t.Run(selection, func(t *testing.T) {
			storage, node, session, parent, now := delegationPermissionFixture(t, protocol.PermissionAsk, true)
			ctx := t.Context()
			err := storage.Node.Write(ctx, func(db *sql.Conn) error {
				// A fixed model can coincide with the parent's initial choice.
				first := session.Config
				if selection != "inherit" {
					if _, _, err := FinishTurn(ctx, db, parent, protocol.ConversationStatusCompleted, nil, now); err != nil {
						return err
					}
					provider, err := readProviderConfiguration(ctx, db, first.Provider)
					if err != nil {
						return err
					}
					session.Roles.Providers = []protocol.ConversationProvider{*provider.Provider}
					model := protocol.RoleModel{Provider: first.Provider, Model: first.Model}
					role := &session.Roles.Profiles[0]
					if selection == "member" {
						session.Roles.Models = map[protocol.RoleID]protocol.RoleModel{role.ID: model}
					} else {
						role.Model = &model
					}
					out, _, err := reviseSession(ctx, db, session)
					if err != nil {
						return err
					}
					session = out.Data.(protocol.Session)
					parent, err = delegationFixtureParent(ctx, db, node, session, now)
					if err != nil {
						return err
					}
				}
				child, err := listFixtureChild(ctx, db, node, parent, now, map[string]any{"task": "Inspect", "role": "reviewer"})
				if err != nil {
					return err
				}
				if err = claimListFixtureChild(ctx, db, child, now); err != nil {
					return err
				}
				if _, _, err = FinishTurn(ctx, db, child.Run.Turn, protocol.ConversationStatusCompleted, nil, now); err != nil {
					return err
				}
				if _, err = ConsumeChildBackground(ctx, db, parent, child.Session.ID, &child.Run.Turn); err != nil {
					return err
				}
				if _, _, err = FinishTurn(ctx, db, parent, protocol.ConversationStatusCompleted, nil, now); err != nil {
					return err
				}
				session.Config.Provider, session.Config.Model, err = addFixtureProviderModel(ctx, db, first, "second")
				if err != nil {
					return err
				}
				session.Config.Permission = protocol.PermissionProject
				out, _, err := reviseSession(ctx, db, session)
				if err != nil {
					return err
				}
				parent, err = delegationFixtureParent(ctx, db, node, out.Data.(protocol.Session), now)
				if err != nil {
					return err
				}
				next, err := listFixtureChild(ctx, db, node, parent, now, map[string]any{"session": child.Session.ID, "task": "Verify"})
				if err != nil {
					return err
				}
				claimed, _, err := ClaimChild(ctx, db, next.Run.Turn, now)
				if err != nil || claimed == nil {
					return fmt.Errorf("claim reused child: %v", err)
				}
				want := first
				if selection == "inherit" {
					want = session.Config
				}
				for _, inv := range []*AgentInvocation{&next, claimed} {
					config := inv.Turn.Config
					if inv.Session.ID != child.Session.ID || inv.Turn.Revision != child.Turn.Revision+1 ||
						config.Mode != protocol.WorkModePlan || config.Permission != session.Config.Permission ||
						config.Model != want.Model || config.Provider != want.Provider || inv.Provider == nil || inv.Provider.ID != want.Provider ||
						inv.Session.Profile == nil || inv.Session.Profile.Provider.ID != want.Provider {
						return fmt.Errorf("reused child revision %d: %s/%s, want %s/%s in Plan mode", inv.Turn.Revision, config.Provider, config.Model, want.Provider, want.Model)
					}
				}
				original, err := readTurnCapture(ctx, db, child.Run.Turn)
				if err != nil {
					return err
				}
				if original.Config.Provider != first.Provider || original.Config.Model != first.Model || original.Config.Permission != first.Permission {
					return fmt.Errorf("previous child turn changed during reuse")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
