package node

import (
	"slices"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestPutRolePreservesBotPortrait(t *testing.T) {
	t.Parallel()
	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	for _, icon := range []string{"", "bot-cat-teal", "avatar-fox"} {
		role := protocol.DefaultRoleProfile()
		role.ID = protocol.NewRoleID()
		role.Key, role.Name = "r"+role.ID.String(), "Reviewer"
		if icon != "" {
			role.Appearance = &protocol.ProjectsAppearance{Icon: icon, Color: "none"}
		}
		saved := commandFixture(t, n, protocol.Command{Kind: "put_role", Data: protocol.CommandPutRolePayload{Role: role}}).Data.(protocol.RoleProfile)
		want := icon
		if want == "" {
			want = protocol.BotAvatarFor(role.ID.String())
		}
		rows := commandFixture(t, n, protocol.Command{Kind: "list_roles"}).Data.([]protocol.RoleProfile)
		if saved.Appearance == nil || saved.Appearance.Icon != want || !slices.ContainsFunc(rows, func(r protocol.RoleProfile) bool {
			return r.ID == role.ID && r.Appearance != nil && *r.Appearance == *saved.Appearance
		}) {
			t.Fatalf("portrait %q did not round trip: %+v", icon, saved.Appearance)
		}
	}
}
