package node

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/moduleapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestBotMarketCatalogInstallAndPrivateSkillsLifecycle(t *testing.T) {
	t.Parallel()
	catalog := protocol.BotCatalogListing{
		SchemaVersion: 1,
		Repository:    "https://github.com/sailry/sailry-bots",
		Bots: []protocol.BotCatalogEntry{
			{
				ID:       "code-reviewer",
				Version:  "1.0.0",
				Category: "review",
				Avatar:   "ow-dog-husky",
				ReadOnly: true,
				Tags:     []string{"review", "security"},
				Digest:   strings.Repeat("a", 64),
				Locales: map[string]protocol.BotCatalogLocale{
					"zh-CN": {Name: "代码审查员", Description: "严谨的代码审查", Instructions: "按严重级别给出有证据的审查意见。"},
					"en":    {Name: "Code Reviewer", Description: "Rigorous code review", Instructions: "Provide evidence-based review findings."},
				},
				Skills: []protocol.RoleSkill{
					{
						ID:          "evidence-code-review",
						Name:        "Evidence Code Review",
						Description: "High-signal review checklist.",
						Content:     "# Evidence Code Review\nCheck invariants and security boundaries.",
						Locales: map[string]protocol.RoleSkillLocale{
							"zh-CN": {
								Name:        "证据驱动代码审查",
								Description: "高信噪比代码审查清单。",
								Content:     "# 证据驱动代码审查\n核查不变量与安全边界。",
							},
						},
						Resources: map[string]string{"references/owasp.md": "Check auth and path traversal."},
					},
				},
			},
		},
	}
	encoded, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(encoded)
	}))
	defer srv.Close()

	n := serviceTestNode(t, moduleapi.Assembly{DisableManagementRoutes: true})
	n.SetBotCatalogURL(srv.URL)

	// 1. Read catalog from remote and verify caching.
	out := commandFixture(t, n, protocol.Command{Kind: "read_bot_catalog", Data: protocol.ReadBotCatalog{}})
	if out.Kind != "bot_catalog" {
		t.Fatalf("expected bot_catalog output, got %s", out.Kind)
	}
	listing := out.Data.(protocol.BotCatalogListing)
	if len(listing.Bots) != 1 || listing.Bots[0].ID != "code-reviewer" {
		t.Fatalf("unexpected catalog listing: %+v", listing)
	}
	// Cached read should not hit HTTP again.
	_ = commandFixture(t, n, protocol.Command{Kind: "read_bot_catalog", Data: protocol.ReadBotCatalog{}})
	if hits != 1 {
		t.Fatalf("expected cached catalog read to avoid extra HTTP hit, got %d hits", hits)
	}

	// 2. Install market bot in zh-CN locale.
	installed := commandFixture(t, n, protocol.Command{
		Kind: "install_market_bot",
		Data: protocol.InstallMarketBot{BotID: "code-reviewer", Locale: "zh-CN"},
	}).Data.(protocol.RoleProfile)
	if installed.Name != "代码审查员" || installed.Key != "code-reviewer" || !installed.ReadOnly {
		t.Fatalf("unexpected installed bot: %+v", installed)
	}
	if installed.Catalog == nil || installed.Catalog.ID != "code-reviewer" || installed.Catalog.Version != "1.0.0" {
		t.Fatalf("missing catalog origin: %+v", installed.Catalog)
	}
	if len(installed.BotSkills) != 1 || installed.BotSkills[0].ID != "evidence-code-review" || installed.BotSkills[0].Name != "证据驱动代码审查" {
		t.Fatalf("missing localized bot_skills summary: %+v", installed.BotSkills)
	}

	// 3. Read full private skills for the installed bot.
	skills := commandFixture(t, n, protocol.Command{
		Kind: "read_role_skills",
		Data: protocol.ReadRoleSkills{Role: installed.ID},
	}).Data.([]protocol.RoleSkill)
	if len(skills) != 1 || skills[0].Name != "证据驱动代码审查" || !strings.Contains(skills[0].Content, "核查不变量与安全边界") || skills[0].Resources["references/owasp.md"] != "Check auth and path traversal." {
		t.Fatalf("unexpected localized role skills: %+v", skills)
	}

	// 4. Add a custom private skill and remove the original one.
	updated := commandFixture(t, n, protocol.Command{
		Kind: "put_role_skill",
		Data: protocol.PutRoleSkill{
			Role:             installed.ID,
			ExpectedRevision: installed.Revision,
			Skill: protocol.RoleSkill{
				ID:          "go-concurrency",
				Name:        "Go Concurrency",
				Description: "Race and lock audit.",
				Content:     "# Go Concurrency\nCheck lock ordering and goroutine leaks.",
			},
		},
	}).Data.(protocol.RoleProfile)
	if len(updated.BotSkills) != 2 || updated.Revision <= installed.Revision {
		t.Fatalf("expected 2 private skills and bumped revision, got %+v", updated)
	}

	afterRemove := commandFixture(t, n, protocol.Command{
		Kind: "remove_role_skill",
		Data: protocol.RemoveRoleSkill{
			Role:             updated.ID,
			SkillID:          "evidence-code-review",
			ExpectedRevision: updated.Revision,
		},
	}).Data.(protocol.RoleProfile)
	if len(afterRemove.BotSkills) != 1 || afterRemove.BotSkills[0].ID != "go-concurrency" {
		t.Fatalf("expected only go-concurrency remaining, got %+v", afterRemove.BotSkills)
	}

	// 5. Installing a duplicate generates a unique key.
	dup := commandFixture(t, n, protocol.Command{
		Kind: "install_market_bot",
		Data: protocol.InstallMarketBot{BotID: "code-reviewer", Locale: "en", Duplicate: true},
	}).Data.(protocol.RoleProfile)
	if dup.ID == installed.ID || dup.Key != "code-reviewer-2" || dup.Name != "Code Reviewer" {
		t.Fatalf("unexpected duplicate install: %+v", dup)
	}

	// 6. Offline fallback: stop server and ensure disk cache still serves catalog.
	srv.Close()
	m := n.marketBots()
	m.mu.Lock()
	m.cached = nil
	m.until = m.now().Add(-botCatalogCacheTTL)
	m.mu.Unlock()
	offline, err := m.ReadCatalog(context.Background(), true)
	if err != nil || len(offline.Bots) != 1 {
		t.Fatalf("expected offline disk cache fallback, got err=%v listing=%+v", err, offline)
	}
}

func TestBotMarketReadsFileCatalogFixture(t *testing.T) {
	t.Parallel()
	fixture := protocol.BotCatalogListing{
		SchemaVersion: 1,
		Repository:    "https://github.com/sailry/sailry-bots",
		Bots: []protocol.BotCatalogEntry{{
			ID:       "fullstack-engineer",
			Version:  "0.2.0",
			Category: "development",
			Avatar:   "ow-dog-husky",
			Digest:   strings.Repeat("b", 64),
			Locales: map[string]protocol.BotCatalogLocale{
				"zh-CN": {Name: "全栈工程师", Description: "实现功能与定向验证", Instructions: "直接定位根因并验证修改"},
				"en":    {Name: "Full-Stack Engineer", Description: "Build features with targeted verification", Instructions: "Locate root cause and verify changes"},
			},
		}},
	}
	raw, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	catalogFile := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(catalogFile, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	m := newBotMarket(t.TempDir())
	m.catalogURL = (&url.URL{Scheme: "file", Path: filepath.ToSlash(catalogFile)}).String()
	listing, err := m.ReadCatalog(context.Background(), true)
	if err != nil {
		t.Fatalf("failed to validate file catalog fixture: %v", err)
	}
	if len(listing.Bots) != 1 || listing.Bots[0].ID != "fullstack-engineer" {
		t.Fatalf("unexpected bots in file catalog fixture: %+v", listing.Bots)
	}
}

func TestValidateBotCatalogAllowsCustomCategoriesAndRejectsInvalid(t *testing.T) {
	t.Parallel()
	custom := []string{"writing", "office", "marketing", "design", "professional", "life"}
	bots := make([]protocol.BotCatalogEntry, 0, len(custom))
	for i, cat := range custom {
		bots = append(bots, protocol.BotCatalogEntry{
			ID:       "bot-" + cat,
			Version:  "1.0.0",
			Category: cat,
			Avatar:   "ow-fox-orange",
			Digest:   strings.Repeat(string(rune('a'+i)), 64),
			Locales: map[string]protocol.BotCatalogLocale{
				"zh-CN": {Name: "助手-" + cat, Description: "描述", Instructions: "指令"},
			},
		})
	}
	listing := protocol.BotCatalogListing{
		SchemaVersion: 1,
		Categories: map[string]map[string]string{
			"writing": {"zh-CN": "写作", "en": "Writing"},
		},
		Bots: bots,
	}
	if err := ValidateBotCatalog(listing); err != nil {
		t.Fatalf("expected custom categories to pass validation, got: %v", err)
	}

	for _, bad := range []string{"", "   ", " writing", "writing\n", strings.Repeat("a", 65)} {
		invalid := listing
		invalid.Bots = []protocol.BotCatalogEntry{bots[0]}
		invalid.Bots[0].Category = bad
		if err := ValidateBotCatalog(invalid); err == nil {
			t.Fatalf("expected invalid category %q to fail validation", bad)
		}
	}
}
