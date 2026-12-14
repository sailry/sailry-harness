package node

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/egoist/mygo/netproxy"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/node/store"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// OfficialBotsCatalogURL is the default published Sailry Bots Market index.
const OfficialBotsCatalogURL = "https://sailry.dev/bots/catalog.json"

// OfficialBotsRawCatalogURL is the direct GitHub fallback when the CDN mirror is unavailable.
const OfficialBotsRawCatalogURL = "https://raw.githubusercontent.com/sailry/sailry-bots/main/dist/catalog.json"

const (
	botCatalogEnvURL    = "SAILRY_BOTS_CATALOG_URL"
	botCatalogCacheTTL  = 15 * time.Minute
	maxBotCatalogBytes  = 4 << 20
	botCatalogCacheRel  = "cache/bots-catalog.json"
	botCatalogSchemaVer = 1
)

func validBotCatalogCategory(cat string) bool {
	trimmed := strings.TrimSpace(cat)
	if trimmed == "" || len(trimmed) > 64 || trimmed != cat {
		return false
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

type preparedMarketBot struct {
	Entry      protocol.BotCatalogEntry
	Repository string
}

// BotMarket fetches, validates, and caches the external Sailry Bots catalog.
type BotMarket struct {
	profilePath string
	catalogURL  string
	client      *http.Client
	now         func() time.Time

	mu     sync.Mutex
	cached *protocol.BotCatalogListing
	until  time.Time
}

func newBotMarket(profilePath string) *BotMarket {
	rawURL := strings.TrimSpace(os.Getenv(botCatalogEnvURL))
	if rawURL == "" {
		rawURL = OfficialBotsCatalogURL
	}
	return &BotMarket{
		profilePath: profilePath,
		catalogURL:  rawURL,
		client: &http.Client{
			Transport: netproxy.Transport(),
			Timeout:   15 * time.Second,
		},
		now: time.Now,
	}
}

// SetBotCatalogURL overrides the Bots Market catalog URL (primarily for tests
// and local catalog development).
func (node *Node) SetBotCatalogURL(rawURL string) {
	m := node.marketBots()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.catalogURL = strings.TrimSpace(rawURL)
	m.cached = nil
	m.until = time.Time{}
}

func (node *Node) marketBots() *BotMarket {
	node.botMarketOnce.Do(func() {
		profilePath := ""
		if node.profile != nil {
			profilePath = node.profile.Ownership.Path
		}
		node.botMarket = newBotMarket(profilePath)
	})
	return node.botMarket
}

func validBotCatalogID(id string) bool {
	if len(id) < 2 || len(id) > 63 {
		return false
	}
	alnum := func(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }
	if !alnum(id[0]) || !alnum(id[len(id)-1]) {
		return false
	}
	for _, c := range []byte(id) {
		if !alnum(c) && c != '-' {
			return false
		}
	}
	return true
}

func validBotCatalogDigest(value string) bool {
	raw := strings.TrimPrefix(value, "sha256:")
	if len(raw) != 64 || strings.ToLower(raw) != raw {
		return false
	}
	_, err := hex.DecodeString(raw)
	return err == nil
}

// ValidateBotCatalog verifies schema version, distinct bot IDs, categories,
// semver versions, digests, localized prompts, and Bot-private skill hygiene.
func ValidateBotCatalog(listing protocol.BotCatalogListing) error {
	if listing.SchemaVersion != botCatalogSchemaVer {
		return errors.New("unsupported bot catalog schema version")
	}
	seen := make(map[string]bool, len(listing.Bots))
	for _, entry := range listing.Bots {
		if !validBotCatalogID(entry.ID) {
			return fmt.Errorf("invalid bot catalog id %q", entry.ID)
		}
		if seen[entry.ID] {
			return fmt.Errorf("duplicate bot catalog id %q", entry.ID)
		}
		seen[entry.ID] = true
		if _, err := semver.StrictNewVersion(entry.Version); err != nil {
			return fmt.Errorf("invalid bot catalog version %q for %s", entry.Version, entry.ID)
		}
		if !validBotCatalogCategory(entry.Category) {
			return fmt.Errorf("invalid bot catalog category %q for %s", entry.Category, entry.ID)
		}
		if !validBotCatalogDigest(entry.Digest) {
			return fmt.Errorf("invalid bot catalog digest for %s", entry.ID)
		}
		if entry.Avatar != "" && !protocol.ValidBotAvatar(entry.Avatar) {
			if _, ok := protocol.RoleAvatarSeed(entry.Avatar); !ok {
				return fmt.Errorf("invalid bot catalog avatar %q for %s", entry.Avatar, entry.ID)
			}
		}
		if len(entry.Locales) == 0 {
			return fmt.Errorf("bot catalog entry %s has no locales", entry.ID)
		}
		for code, loc := range entry.Locales {
			if strings.TrimSpace(code) == "" || strings.TrimSpace(loc.Name) == "" || strings.TrimSpace(loc.Description) == "" || strings.TrimSpace(loc.Instructions) == "" {
				return fmt.Errorf("bot catalog entry %s locale %q is incomplete", entry.ID, code)
			}
		}
		if !plugins.SkillsEnabled {
			continue
		}
		seenSkill := make(map[string]bool, len(entry.Skills))
		for _, skill := range entry.Skills {
			validated, err := store.ValidateRoleSkill(skill)
			if err != nil {
				return fmt.Errorf("bot catalog entry %s skill %q: %w", entry.ID, skill.ID, err)
			}
			if seenSkill[validated.ID] {
				return fmt.Errorf("bot catalog entry %s has duplicate skill %q", entry.ID, validated.ID)
			}
			seenSkill[validated.ID] = true
		}
	}
	return nil
}

func (m *BotMarket) cachePath() string {
	if strings.TrimSpace(m.profilePath) == "" {
		return ""
	}
	return filepath.Join(m.profilePath, botCatalogCacheRel)
}

func (m *BotMarket) readDiskCache() (protocol.BotCatalogListing, time.Time, bool) {
	p := m.cachePath()
	if p == "" {
		return protocol.BotCatalogListing{}, time.Time{}, false
	}
	info, err := os.Stat(p)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxBotCatalogBytes {
		return protocol.BotCatalogListing{}, time.Time{}, false
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return protocol.BotCatalogListing{}, time.Time{}, false
	}
	var listing protocol.BotCatalogListing
	if err := json.Unmarshal(raw, &listing); err != nil {
		return protocol.BotCatalogListing{}, time.Time{}, false
	}
	if err := ValidateBotCatalog(listing); err != nil {
		return protocol.BotCatalogListing{}, time.Time{}, false
	}
	return listing, info.ModTime(), true
}

func (m *BotMarket) writeDiskCache(listing protocol.BotCatalogListing) {
	p := m.cachePath()
	if p == "" {
		return
	}
	raw, err := json.Marshal(listing)
	if err != nil {
		return
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".bots-catalog-*")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return
	}
	if err := os.Rename(tmpName, p); err != nil {
		_ = os.Remove(tmpName)
	}
}

func (m *BotMarket) fetch(ctx context.Context, rawURL string) (protocol.BotCatalogListing, error) {
	var body []byte
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return protocol.BotCatalogListing{}, fmt.Errorf("invalid bot catalog URL: %w", err)
	}
	switch parsed.Scheme {
	case "http", "https":
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return protocol.BotCatalogListing{}, err
		}
		req.Header.Set("Accept", "application/json")
		resp, err := m.client.Do(req)
		if err != nil {
			return protocol.BotCatalogListing{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return protocol.BotCatalogListing{}, fmt.Errorf("bot catalog HTTP %d", resp.StatusCode)
		}
		body, err = io.ReadAll(io.LimitReader(resp.Body, maxBotCatalogBytes+1))
		if err != nil {
			return protocol.BotCatalogListing{}, err
		}
		if len(body) > maxBotCatalogBytes {
			return protocol.BotCatalogListing{}, errors.New("bot catalog exceeds size limit")
		}
	case "file":
		localPath := parsed.Path
		if parsed.Host != "" && parsed.Host != "localhost" {
			return protocol.BotCatalogListing{}, errors.New("unsupported file catalog host")
		}
		if runtime.GOOS == "windows" && len(localPath) >= 3 && localPath[0] == '/' && localPath[2] == ':' {
			localPath = localPath[1:]
		}
		localPath = filepath.FromSlash(localPath)
		info, err := os.Stat(localPath)
		if err != nil {
			return protocol.BotCatalogListing{}, err
		}
		if info.Size() > maxBotCatalogBytes {
			return protocol.BotCatalogListing{}, errors.New("bot catalog exceeds size limit")
		}
		body, err = os.ReadFile(localPath)
		if err != nil {
			return protocol.BotCatalogListing{}, err
		}
	default:
		return protocol.BotCatalogListing{}, fmt.Errorf("unsupported bot catalog scheme %q", parsed.Scheme)
	}
	var listing protocol.BotCatalogListing
	if err := json.Unmarshal(body, &listing); err != nil {
		return protocol.BotCatalogListing{}, fmt.Errorf("decode bot catalog: %w", err)
	}
	if err := ValidateBotCatalog(listing); err != nil {
		return protocol.BotCatalogListing{}, err
	}
	return listing, nil
}

// ReadCatalog returns the validated Bots Market catalog, using memory/disk
// caches when fresh and falling back to cached data if the remote is offline.
func (m *BotMarket) ReadCatalog(ctx context.Context, force bool) (protocol.BotCatalogListing, error) {
	now := m.now()
	m.mu.Lock()
	targetURL := m.catalogURL
	var fallback *protocol.BotCatalogListing
	if m.cached != nil {
		cp := *m.cached
		fallback = &cp
		if !force && now.Before(m.until) {
			m.mu.Unlock()
			return cp, nil
		}
	}
	m.mu.Unlock()

	if fallback == nil {
		if disk, modTime, ok := m.readDiskCache(); ok {
			fallback = &disk
			if !force && now.Sub(modTime) < botCatalogCacheTTL {
				m.mu.Lock()
				m.cached = &disk
				m.until = modTime.Add(botCatalogCacheTTL)
				m.mu.Unlock()
				return disk, nil
			}
		}
	}

	listing, err := m.fetch(ctx, targetURL)
	if err != nil && targetURL == OfficialBotsCatalogURL {
		if rawListing, rawErr := m.fetch(ctx, OfficialBotsRawCatalogURL); rawErr == nil {
			listing, err = rawListing, nil
		}
	}
	if err != nil {
		if fallback != nil {
			return *fallback, nil
		}
		return protocol.BotCatalogListing{}, &protocol.Fault{
			Code:    protocol.ErrorCodeOutcomeUnknown,
			Message: "bot market catalog is unavailable: " + err.Error(),
		}
	}

	m.mu.Lock()
	cp := listing
	m.cached = &cp
	m.until = m.now().Add(botCatalogCacheTTL)
	m.mu.Unlock()
	m.writeDiskCache(listing)
	return listing, nil
}

func (node *Node) prepareMarketBot(ctx context.Context, input *protocol.InstallMarketBot) (*preparedMarketBot, error) {
	if input == nil || !validBotCatalogID(strings.TrimSpace(input.BotID)) {
		return nil, &protocol.Fault{Code: protocol.ErrorCodeInvalidRequest, Message: "bot_id is invalid"}
	}
	botID := strings.TrimSpace(input.BotID)
	listing, err := node.readBotCatalog(ctx, &protocol.ReadBotCatalog{SourceID: input.SourceID, Force: false})
	if err != nil {
		return nil, err
	}
	find := func(l protocol.BotCatalogListing) (*preparedMarketBot, bool) {
		for _, entry := range l.Bots {
			if entry.ID == botID {
				return &preparedMarketBot{Entry: entry, Repository: l.Repository}, true
			}
		}
		return nil, false
	}
	if found, ok := find(listing); ok {
		return found, nil
	}
	// Retry once with force refresh in case a newly published Bot isn't in cache yet.
	if fresh, err := node.readBotCatalog(ctx, &protocol.ReadBotCatalog{SourceID: input.SourceID, Force: true}); err == nil {
		if found, ok := find(fresh); ok {
			return found, nil
		}
	}
	return nil, &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "market bot not found: " + botID}
}
