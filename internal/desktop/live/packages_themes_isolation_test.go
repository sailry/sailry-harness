package live

import (
	"context"
	"net/http"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestThemeMarketSourceIsolationAndHeaderOriginCheck(t *testing.T) {
	reg := theme.DefaultSourceRegistry()
	reg.Replace(theme.SourceSpec{
		Descriptor: protocol.MarketSourceDescriptor{ID: "private", Label: "Private"},
		CatalogURL: "https://themes.example.test/catalog.json",
		Headers: func(context.Context) (http.Header, error) {
			return http.Header{"Authorization": {"Bearer secret"}}, nil
		},
	})

	rt := &Runtime{
		App:      &shell.App{ThemeSources: reg},
		packages: newPackageState(),
	}
	rt.packages.profile = theme.NewProfile(t.TempDir())
	rt.packages.market = theme.NewMarket(rt.packages.profile)

	if m := rt.themeMarketForSource("official"); m != nil {
		t.Fatalf("expected nil market for removed official source, got %+v", m)
	}
	if got := rt.defaultThemeSourceID(); got != "private" {
		t.Fatalf("defaultThemeSourceID = %q, want private", got)
	}
	m := rt.themeMarketForSource("")
	if m == nil || m.CatalogURL != "https://themes.example.test/catalog.json" || m.RawURL != "" {
		t.Fatalf("unexpected private market: %+v", m)
	}
	if url := m.PreviewURL("0123456789abcdef0123456789abcdef01234567", theme.CatalogEntry{
		Path:     "themes/a",
		Previews: map[string]string{"light": "light.png"},
	}, "light"); url != "" {
		t.Fatalf("expected empty preview URL for relative path without RawURL, got %q", url)
	}

	hdrs, err := rt.themeSourceHeaders("private", "https://themes.example.test:443/previews/a.png", t.Context())
	if err != nil || hdrs.Get("Authorization") != "Bearer secret" {
		t.Fatalf("same-origin default-port headers = (%v, %v), want Bearer secret", hdrs, err)
	}
	hdrs, err = rt.themeSourceHeaders("private", "https://other-cdn.example.net/previews/a.png", t.Context())
	if err != nil || len(hdrs) != 0 {
		t.Fatalf("cross-host headers = (%v, %v), want empty", hdrs, err)
	}

	// Mutating ThemeSources invalidates cached themeMarkets entries.
	reg.Register(theme.SourceSpec{
		Descriptor: protocol.MarketSourceDescriptor{ID: "private", Label: "Private V2"},
		CatalogURL: "https://themes-v2.example.test/catalog.json",
	})
	m2 := rt.themeMarketForSource("private")
	if m2 == nil || m2.CatalogURL != "https://themes-v2.example.test/catalog.json" {
		t.Fatalf("expected updated market after SourceRegistry mutation, got %+v", m2)
	}
}
