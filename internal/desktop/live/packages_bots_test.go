package live

import (
	"testing"
	"testing/synctest"

	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestInstallMarketBotUpdateClearsUpdateStateImmediately(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		roleID := protocol.RoleID{7}
		snapshot := protocol.DefaultSnapshot()
		snapshot.Node = protocol.NodeID{1}
		snapshot.Roles = []protocol.RoleProfile{{
			ID:       roleID,
			Key:      "researcher-writer",
			Name:     "Researcher",
			Revision: 2,
			Catalog: &protocol.RoleCatalogOrigin{
				ID:      "researcher-writer",
				Version: "0.1.0",
				Digest:  "sha256:old",
			},
		}}
		r, source := snapshotFixture(t, snapshot)
		r.packages.botCatalog["researcher-writer"] = protocol.BotCatalogEntry{
			ID:       "researcher-writer",
			Version:  "0.2.0",
			Digest:   "sha256:new",
			Category: "research",
			Locales: map[string]protocol.BotCatalogLocale{
				"en": {Name: "Researcher", Description: "Systematic research"},
			},
		}
		r.App.Settings.MarketBots = []viewmodel.MarketBot{{ID: "researcher-writer"}}
		r.projectCatalogBots(r.App.Settings.MarketBots)
		if !r.App.Settings.MarketBots[0].Installed || !r.App.Settings.MarketBots[0].Update {
			t.Fatalf("expected initial Update=true: %+v", r.App.Settings.MarketBots[0])
		}

		source.respond = func(request protocol.Request) link.Response {
			input, ok := detail[protocol.InstallMarketBot](request.Command.Data)
			if !ok || input.Role == nil || *input.Role != roleID || input.ExpectedRevision != 2 {
				t.Fatalf("unexpected install_market_bot payload: %+v", request.Command.Data)
			}
			saved := snapshot.Roles[0]
			saved.Revision = 3
			saved.Catalog = &protocol.RoleCatalogOrigin{
				ID:      "researcher-writer",
				Version: "0.2.0",
				Digest:  "sha256:new",
			}
			return link.Response{Output: protocol.Output{Kind: "role", Data: saved}}
		}

		tester := pluginUpdateQueueTester(r)
		r.installMarketBot("researcher-writer", false)
		synctest.Wait()
		tester.Frame()

		got := r.App.Settings.MarketBots[0]
		if !got.Installed || got.Update || got.InstalledRoleID != roleID.String() {
			t.Fatalf("MarketBot still shows Update after successful update: %+v", got)
		}
		_ = i18nFixture(t)
	})
}

func i18nFixture(t *testing.T) bool {
	t.Helper()
	return true
}
