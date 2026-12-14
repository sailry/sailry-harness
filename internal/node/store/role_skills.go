package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const (
	maxRoleSkillsPerBot       = 32
	maxRoleSkillIDLength      = 64
	maxRoleSkillNameBytes     = 128
	maxRoleSkillDescBytes     = 512
	maxRoleSkillContentBytes  = 64 * 1024
	maxRoleSkillResources     = 16
	maxRoleSkillResourceBytes = 64 * 1024
	maxRoleSkillTotalBytes    = 256 * 1024
)

func validRoleSkillID(id string) bool {
	if id == "" || len(id) > maxRoleSkillIDLength {
		return false
	}
	alnum := func(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }
	if !alnum(id[0]) || !alnum(id[len(id)-1]) {
		return false
	}
	for _, c := range []byte(id) {
		if !alnum(c) && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

func validRoleSkillResourcePath(raw string) bool {
	if raw == "" || len(raw) > 256 || strings.ContainsAny(raw, "\\\x00") || strings.HasPrefix(raw, "/") {
		return false
	}
	if strings.ContainsFunc(raw, unicode.IsControl) {
		return false
	}
	cleaned := path.Clean(raw)
	if cleaned != raw || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return false
	}
	return true
}

// ComputeRoleSkillDigest returns a deterministic sha256 digest over a Bot-private skill.
func ComputeRoleSkillDigest(skill protocol.RoleSkill) string {
	h := sha256.New()
	write := func(label, value string) {
		fmt.Fprintf(h, "%s:%d:%s\n", label, len(value), value)
	}
	write("id", skill.ID)
	write("name", skill.Name)
	write("description", skill.Description)
	write("content", skill.Content)
	if len(skill.Resources) > 0 {
		keys := make([]string, 0, len(skill.Resources))
		for k := range skill.Resources {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			write("res:"+k, skill.Resources[k])
		}
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// ValidateRoleSkill enforces size, UTF-8, path hygiene, and identifier bounds
// on a Bot-private skill before storage.
func ValidateRoleSkill(skill protocol.RoleSkill) (protocol.RoleSkill, error) {
	skill.ID = strings.TrimSpace(skill.ID)
	skill.Name = strings.TrimSpace(skill.Name)
	skill.Description = strings.TrimSpace(skill.Description)
	if !validRoleSkillID(skill.ID) {
		return skill, invalid("bot skill id is invalid")
	}
	if skill.Origin != "" && skill.Origin != protocol.RoleSkillOriginPreinstalled && skill.Origin != protocol.RoleSkillOriginInstalled && skill.Origin != protocol.RoleSkillOriginCustom {
		return skill, invalid("bot skill origin is invalid")
	}
	if skill.Name == "" || len(skill.Name) > maxRoleSkillNameBytes || strings.ContainsFunc(skill.Name, unicode.IsControl) {
		return skill, invalid("bot skill name is invalid")
	}
	if skill.Description == "" || len(skill.Description) > maxRoleSkillDescBytes || strings.ContainsFunc(skill.Description, unicode.IsControl) {
		return skill, invalid("bot skill description is invalid")
	}
	if strings.TrimSpace(skill.Content) == "" || len(skill.Content) > maxRoleSkillContentBytes || !utf8.ValidString(skill.Content) {
		return skill, invalid("bot skill content is invalid or exceeds limit")
	}
	if len(skill.Locales) > 0 {
		cleanLocales := make(map[string]protocol.RoleSkillLocale, len(skill.Locales))
		for code, loc := range skill.Locales {
			code = strings.TrimSpace(code)
			loc.Name = strings.TrimSpace(loc.Name)
			loc.Description = strings.TrimSpace(loc.Description)
			if code == "" || loc.Name == "" || len(loc.Name) > maxRoleSkillNameBytes || strings.ContainsFunc(loc.Name, unicode.IsControl) {
				return skill, invalid("bot skill locale name is invalid")
			}
			if loc.Description == "" || len(loc.Description) > maxRoleSkillDescBytes || strings.ContainsFunc(loc.Description, unicode.IsControl) {
				return skill, invalid("bot skill locale description is invalid")
			}
			if strings.TrimSpace(loc.Content) == "" || len(loc.Content) > maxRoleSkillContentBytes || !utf8.ValidString(loc.Content) {
				return skill, invalid("bot skill locale content is invalid or exceeds limit")
			}
			cleanLocales[code] = loc
		}
		skill.Locales = cleanLocales
	} else {
		skill.Locales = nil
	}
	total := len(skill.Content)
	if len(skill.Resources) > maxRoleSkillResources {
		return skill, invalid("bot skill has too many resources")
	}
	if len(skill.Resources) > 0 {
		clean := make(map[string]string, len(skill.Resources))
		for k, v := range skill.Resources {
			if !validRoleSkillResourcePath(k) {
				return skill, invalid("bot skill resource path is invalid")
			}
			if len(v) > maxRoleSkillResourceBytes || !utf8.ValidString(v) {
				return skill, invalid("bot skill resource content is invalid or exceeds limit")
			}
			total += len(v)
			if total > maxRoleSkillTotalBytes {
				return skill, invalid("bot skill total payload exceeds limit")
			}
			clean[k] = v
		}
		skill.Resources = clean
	} else {
		skill.Resources = nil
	}
	skill.Digest = ComputeRoleSkillDigest(skill)
	return skill, nil
}

// ReadRoleSkills returns all private skills belonging to roleID in deterministic
// skill_id order.
func ReadRoleSkills(ctx context.Context, db *sql.Conn, roleID protocol.RoleID) ([]protocol.RoleSkill, error) {
	if roleID == (protocol.RoleID{}) {
		return nil, invalid("role id is required")
	}
	if _, ok := UserFromContext(ctx); ok {
		if err := checkConfigurationOwner(ctx, db, "roles", roleID.String()); err != nil {
			return nil, err
		}
	}
	rows, err := db.QueryContext(ctx, "SELECT skill_id,name,description,content,resources,digest,origin,enabled,source FROM role_skills WHERE role=?1 ORDER BY skill_id ASC", roleID.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []protocol.RoleSkill{}
	for rows.Next() {
		var s protocol.RoleSkill
		var rawRes, rawSrc []byte
		var origin string
		var enabled int
		if err := rows.Scan(&s.ID, &s.Name, &s.Description, &s.Content, &rawRes, &s.Digest, &origin, &enabled, &rawSrc); err != nil {
			return nil, err
		}
		if origin == "" {
			origin = string(protocol.RoleSkillOriginPreinstalled)
		}
		s.Origin = protocol.RoleSkillOrigin(origin)
		en := enabled != 0
		s.Enabled = &en
		if len(rawRes) > 0 {
			var res map[string]string
			if err := json.Unmarshal(rawRes, &res); err != nil {
				return nil, err
			}
			if len(res) > 0 {
				s.Resources = res
			}
		}
		if len(rawSrc) > 0 {
			var src protocol.RoleSkillSource
			if err := json.Unmarshal(rawSrc, &src); err != nil {
				return nil, err
			}
			s.Source = &src
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ReadRoleSkill returns a single private skill belonging strictly to roleID.
func ReadRoleSkill(ctx context.Context, db *sql.Conn, roleID protocol.RoleID, skillID string) (*protocol.RoleSkill, error) {
	if roleID == (protocol.RoleID{}) || !validRoleSkillID(strings.TrimSpace(skillID)) {
		return nil, nil
	}
	var s protocol.RoleSkill
	var rawRes, rawSrc []byte
	var origin string
	var enabled int
	err := db.QueryRowContext(ctx, "SELECT skill_id,name,description,content,resources,digest,origin,enabled,source FROM role_skills WHERE role=?1 AND skill_id=?2", roleID.String(), strings.TrimSpace(skillID)).
		Scan(&s.ID, &s.Name, &s.Description, &s.Content, &rawRes, &s.Digest, &origin, &enabled, &rawSrc)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if origin == "" {
		origin = string(protocol.RoleSkillOriginPreinstalled)
	}
	s.Origin = protocol.RoleSkillOrigin(origin)
	en := enabled != 0
	s.Enabled = &en
	if len(rawRes) > 0 {
		var res map[string]string
		if err := json.Unmarshal(rawRes, &res); err != nil {
			return nil, err
		}
		if len(res) > 0 {
			s.Resources = res
		}
	}
	if len(rawSrc) > 0 {
		var src protocol.RoleSkillSource
		if err := json.Unmarshal(rawSrc, &src); err != nil {
			return nil, err
		}
		s.Source = &src
	}
	return &s, nil
}

// ReadRoleSkillSummaries loads lightweight private skill summaries for a batch
// of roles in one SQL query, sorted deterministically by skill_id.
func ReadRoleSkillSummaries(ctx context.Context, db *sql.Conn, roleIDs []protocol.RoleID) (map[protocol.RoleID][]protocol.RoleSkillSummary, error) {
	if !plugins.SkillsEnabled {
		return nil, nil
	}
	result := make(map[protocol.RoleID][]protocol.RoleSkillSummary, len(roleIDs))
	if len(roleIDs) == 0 {
		return result, nil
	}
	placeholders := make([]string, len(roleIDs))
	args := make([]any, len(roleIDs))
	idByStr := make(map[string]protocol.RoleID, len(roleIDs))
	for i, id := range roleIDs {
		placeholders[i] = fmt.Sprintf("?%d", i+1)
		s := id.String()
		args[i] = s
		idByStr[s] = id
	}
	query := "SELECT role,skill_id,name,description,origin,enabled FROM role_skills WHERE role IN (" + strings.Join(placeholders, ",") + ") ORDER BY role ASC, skill_id ASC"
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var roleStr, origin string
		var enabled int
		var summary protocol.RoleSkillSummary
		if err := rows.Scan(&roleStr, &summary.ID, &summary.Name, &summary.Description, &origin, &enabled); err != nil {
			return nil, err
		}
		if origin == "" {
			origin = string(protocol.RoleSkillOriginPreinstalled)
		}
		summary.Origin = protocol.RoleSkillOrigin(origin)
		en := enabled != 0
		summary.Enabled = &en
		if rid, ok := idByStr[roleStr]; ok {
			result[rid] = append(result[rid], summary)
		}
	}
	return result, rows.Err()
}

func attachRoleSkillSummaries(ctx context.Context, db *sql.Conn, roles []protocol.RoleProfile) error {
	if len(roles) == 0 {
		return nil
	}
	ids := make([]protocol.RoleID, len(roles))
	for i, role := range roles {
		ids[i] = role.ID
	}
	summaries, err := ReadRoleSkillSummaries(ctx, db, ids)
	if err != nil {
		return err
	}
	for i := range roles {
		roles[i].BotSkills = summaries[roles[i].ID]
	}
	return nil
}

// ReplaceRoleSkills replaces every private skill of roleID atomically within the
// caller's active write transaction.
func ReplaceRoleSkills(ctx context.Context, db *sql.Conn, roleID protocol.RoleID, skills []protocol.RoleSkill, now time.Time) error {
	var preserved int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM role_skills WHERE role=?1 AND origin<>'preinstalled'", roleID.String()).Scan(&preserved); err != nil {
		return err
	}
	if preserved+len(skills) > maxRoleSkillsPerBot {
		return invalid("bot exceeds maximum private skills limit")
	}
	seen := make(map[string]bool, len(skills))
	validated := make([]protocol.RoleSkill, 0, len(skills))
	for _, raw := range skills {
		s, err := ValidateRoleSkill(raw)
		if err != nil {
			return err
		}
		if seen[s.ID] {
			return invalid("duplicate bot skill id")
		}
		seen[s.ID] = true
		validated = append(validated, s)
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM role_skills WHERE role=?1 AND origin='preinstalled'", roleID.String()); err != nil {
		return err
	}
	updatedAt := now.UnixMilli()
	for _, s := range validated {
		var rawRes, rawSrc []byte
		if len(s.Resources) > 0 {
			var err error
			rawRes, err = json.Marshal(s.Resources)
			if err != nil {
				return err
			}
		}
		if s.Source != nil {
			var err error
			rawSrc, err = json.Marshal(s.Source)
			if err != nil {
				return err
			}
		}
		origin := string(s.Origin)
		if origin == "" {
			origin = string(protocol.RoleSkillOriginPreinstalled)
		}
		enabled := 1
		if !s.IsEnabled() {
			enabled = 0
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO role_skills(role,skill_id,name,description,content,resources,digest,updated_at,origin,enabled,source)
			 VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11)
			 ON CONFLICT(role,skill_id) DO UPDATE SET name=excluded.name,description=excluded.description,content=excluded.content,resources=excluded.resources,digest=excluded.digest,updated_at=excluded.updated_at,origin=excluded.origin,enabled=excluded.enabled,source=excluded.source WHERE role_skills.origin='preinstalled'`,
			roleID.String(), s.ID, s.Name, s.Description, s.Content, rawRes, s.Digest, updatedAt, origin, enabled, rawSrc); err != nil {
			return err
		}
	}
	return nil
}

func putRoleSkill(ctx context.Context, db *sql.Conn, input *protocol.PutRoleSkill, now time.Time) (protocol.RoleProfile, error) {
	if input == nil || input.Role == (protocol.RoleID{}) {
		return protocol.RoleProfile{}, invalid("role id is required")
	}
	skill, err := ValidateRoleSkill(input.Skill)
	if err != nil {
		return protocol.RoleProfile{}, err
	}
	if err := checkConfigurationOwner(ctx, db, "roles", input.Role.String()); err != nil {
		return protocol.RoleProfile{}, err
	}
	current, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", input.Role.String())
	if err != nil {
		return protocol.RoleProfile{}, err
	}
	if current == nil {
		return protocol.RoleProfile{}, fault(protocol.ErrorCodeNotFound, "role does not exist")
	}
	if err := checkRevision(current.Revision, input.ExpectedRevision); err != nil {
		return protocol.RoleProfile{}, err
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM role_skills WHERE role=?1 AND skill_id<>?2", input.Role.String(), skill.ID).Scan(&count); err != nil {
		return protocol.RoleProfile{}, err
	}
	if count >= maxRoleSkillsPerBot {
		return protocol.RoleProfile{}, invalid("bot exceeds maximum private skills limit")
	}
	var rawRes, rawSrc []byte
	if len(skill.Resources) > 0 {
		rawRes, err = json.Marshal(skill.Resources)
		if err != nil {
			return protocol.RoleProfile{}, err
		}
	}
	if skill.Source != nil {
		rawSrc, err = json.Marshal(skill.Source)
		if err != nil {
			return protocol.RoleProfile{}, err
		}
	}
	explicitOrigin := string(skill.Origin)
	insertOrigin := explicitOrigin
	if insertOrigin == "" {
		insertOrigin = string(protocol.RoleSkillOriginInstalled)
	}
	enabled := 1
	if !skill.IsEnabled() {
		enabled = 0
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO role_skills(role,skill_id,name,description,content,resources,digest,updated_at,origin,enabled,source)
		 VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11)
		 ON CONFLICT(role,skill_id) DO UPDATE SET name=excluded.name,description=excluded.description,content=excluded.content,resources=excluded.resources,digest=excluded.digest,updated_at=excluded.updated_at,origin=CASE WHEN ?12<>'' THEN ?12 ELSE role_skills.origin END,enabled=excluded.enabled,source=excluded.source`,
		input.Role.String(), skill.ID, skill.Name, skill.Description, skill.Content, rawRes, skill.Digest, now.UnixMilli(), insertOrigin, enabled, rawSrc, explicitOrigin); err != nil {
		return protocol.RoleProfile{}, err
	}
	return bumpRoleRevision(ctx, db, *current)
}

func setRoleSkillEnabled(ctx context.Context, db *sql.Conn, input *protocol.SetRoleSkillEnabled) (protocol.RoleProfile, error) {
	if input == nil || input.Role == (protocol.RoleID{}) || !validRoleSkillID(strings.TrimSpace(input.SkillID)) {
		return protocol.RoleProfile{}, invalid("role id and skill id are required")
	}
	if err := checkConfigurationOwner(ctx, db, "roles", input.Role.String()); err != nil {
		return protocol.RoleProfile{}, err
	}
	current, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", input.Role.String())
	if err != nil {
		return protocol.RoleProfile{}, err
	}
	if current == nil {
		return protocol.RoleProfile{}, fault(protocol.ErrorCodeNotFound, "role does not exist")
	}
	if err := checkRevision(current.Revision, input.ExpectedRevision); err != nil {
		return protocol.RoleProfile{}, err
	}
	enabled := 0
	if input.Enabled {
		enabled = 1
	}
	res, err := db.ExecContext(ctx, "UPDATE role_skills SET enabled=?1 WHERE role=?2 AND skill_id=?3", enabled, input.Role.String(), strings.TrimSpace(input.SkillID))
	if err != nil {
		return protocol.RoleProfile{}, err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return protocol.RoleProfile{}, fault(protocol.ErrorCodeNotFound, "bot skill does not exist")
	}
	return bumpRoleRevision(ctx, db, *current)
}

func removeRoleSkill(ctx context.Context, db *sql.Conn, input *protocol.RemoveRoleSkill) (protocol.RoleProfile, error) {
	if input == nil || input.Role == (protocol.RoleID{}) || !validRoleSkillID(strings.TrimSpace(input.SkillID)) {
		return protocol.RoleProfile{}, invalid("role id and skill id are required")
	}
	if err := checkConfigurationOwner(ctx, db, "roles", input.Role.String()); err != nil {
		return protocol.RoleProfile{}, err
	}
	current, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", input.Role.String())
	if err != nil {
		return protocol.RoleProfile{}, err
	}
	if current == nil {
		return protocol.RoleProfile{}, fault(protocol.ErrorCodeNotFound, "role does not exist")
	}
	if err := checkRevision(current.Revision, input.ExpectedRevision); err != nil {
		return protocol.RoleProfile{}, err
	}
	res, err := db.ExecContext(ctx, "DELETE FROM role_skills WHERE role=?1 AND skill_id=?2", input.Role.String(), strings.TrimSpace(input.SkillID))
	if err != nil {
		return protocol.RoleProfile{}, err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return protocol.RoleProfile{}, fault(protocol.ErrorCodeNotFound, "bot skill does not exist")
	}
	return bumpRoleRevision(ctx, db, *current)
}

func bumpRoleRevision(ctx context.Context, db *sql.Conn, role protocol.RoleProfile) (protocol.RoleProfile, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return role, err
	}
	role.Revision, err = nextRevision(role.Revision)
	if err != nil {
		return role, err
	}
	role.BotSkills = nil
	body, err := encode(role)
	if err != nil {
		return role, err
	}
	if _, err = db.ExecContext(ctx, "UPDATE roles SET body=?1 WHERE id=?2", body, role.ID.String()); err != nil {
		return role, err
	}
	_ = user
	summaries, err := ReadRoleSkillSummaries(ctx, db, []protocol.RoleID{role.ID})
	if err != nil {
		return role, err
	}
	role.BotSkills = summaries[role.ID]
	return role, nil
}

// ResolveRoleSkillLocale selects the localized name, description, and SKILL.md
// content for a Bot-private skill, falling back cleanly to the canonical fields.
func ResolveRoleSkillLocale(skill protocol.RoleSkill, preferred string) protocol.RoleSkill {
	out := skill
	out.Locales = nil
	if len(skill.Locales) == 0 {
		return out
	}
	pick := func(loc protocol.RoleSkillLocale) protocol.RoleSkill {
		if strings.TrimSpace(loc.Name) != "" {
			out.Name = strings.TrimSpace(loc.Name)
		}
		if strings.TrimSpace(loc.Description) != "" {
			out.Description = strings.TrimSpace(loc.Description)
		}
		if strings.TrimSpace(loc.Content) != "" {
			out.Content = loc.Content
		}
		return out
	}
	preferred = strings.TrimSpace(preferred)
	if preferred != "" {
		if exact, ok := skill.Locales[preferred]; ok {
			return pick(exact)
		}
		for k, v := range skill.Locales {
			if strings.EqualFold(k, preferred) {
				return pick(v)
			}
		}
		lower := strings.ToLower(preferred)
		if strings.HasPrefix(lower, "zh") {
			if zh, ok := skill.Locales["zh-CN"]; ok {
				return pick(zh)
			}
		}
		if strings.HasPrefix(lower, "en") {
			if en, ok := skill.Locales["en"]; ok {
				return pick(en)
			}
		}
	}
	if en, ok := skill.Locales["en"]; ok {
		return pick(en)
	}
	return out
}

// ResolveBotCatalogLocale selects the best localized copy for a Bot catalog entry.
func ResolveBotCatalogLocale(locales map[string]protocol.BotCatalogLocale, preferred string) protocol.BotCatalogLocale {
	if len(locales) == 0 {
		return protocol.BotCatalogLocale{}
	}
	preferred = strings.TrimSpace(preferred)
	if preferred != "" {
		if exact, ok := locales[preferred]; ok {
			return exact
		}
		lower := strings.ToLower(preferred)
		for k, v := range locales {
			if strings.EqualFold(k, preferred) {
				return v
			}
		}
		if strings.HasPrefix(lower, "zh") {
			if zh, ok := locales["zh-CN"]; ok {
				return zh
			}
		}
		if strings.HasPrefix(lower, "en") {
			if en, ok := locales["en"]; ok {
				return en
			}
		}
	}
	if en, ok := locales["en"]; ok {
		return en
	}
	if zh, ok := locales["zh-CN"]; ok {
		return zh
	}
	keys := make([]string, 0, len(locales))
	for k := range locales {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return locales[keys[0]]
}

func uniqueRoleKey(ctx context.Context, db *sql.Conn, user protocol.User, base string, exclude protocol.RoleID) (string, error) {
	base = strings.ToLower(strings.TrimSpace(base))
	if !roleKey(base) {
		base = "bot"
	}
	candidate := base
	for i := 1; i <= 100; i++ {
		if i > 1 {
			candidate = fmt.Sprintf("%s-%d", base, i)
		}
		var used bool
		if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM roles WHERE key=?1 AND id<>?2)", configurationKey(user, candidate), exclude.String()).Scan(&used); err != nil {
			return "", err
		}
		if !used {
			return candidate, nil
		}
	}
	return "", fault(protocol.ErrorCodeConflict, "role key is already in use")
}

// InstallMarketBot atomically creates or updates a Bot profile and its private
// skills from a validated BotCatalogEntry.
func InstallMarketBot(
	ctx context.Context,
	db *sql.Conn,
	entry protocol.BotCatalogEntry,
	repository string,
	locale string,
	targetRole *protocol.RoleID,
	expectedRevision uint64,
	now time.Time,
) (protocol.RoleProfile, []protocol.Event, error) {
	user, err := CurrentUser(ctx, db)
	if err != nil {
		return protocol.RoleProfile{}, nil, err
	}
	loc := ResolveBotCatalogLocale(entry.Locales, locale)
	if strings.TrimSpace(loc.Name) == "" {
		return protocol.RoleProfile{}, nil, invalid("market bot locale is invalid")
	}
	origin := &protocol.RoleCatalogOrigin{
		ID:         entry.ID,
		Version:    entry.Version,
		Digest:     entry.Digest,
		Repository: repository,
	}
	var role protocol.RoleProfile
	if targetRole != nil && *targetRole != (protocol.RoleID{}) {
		if err := checkConfigurationOwner(ctx, db, "roles", targetRole.String()); err != nil {
			return protocol.RoleProfile{}, nil, err
		}
		current, err := readUserConfiguration[protocol.RoleProfile](ctx, db, "roles", targetRole.String())
		if err != nil {
			return protocol.RoleProfile{}, nil, err
		}
		if current == nil {
			return protocol.RoleProfile{}, nil, fault(protocol.ErrorCodeNotFound, "role does not exist")
		}
		role = *current
		role.Catalog = origin
		role.Description = loc.Description
		role.Instructions = loc.Instructions
		role.ReadOnly = entry.ReadOnly
		if entry.Avatar != "" {
			role.Appearance = &protocol.ProjectsAppearance{Icon: entry.Avatar, Color: "none"}
		}
	} else {
		id := protocol.NewRoleID()
		key, err := uniqueRoleKey(ctx, db, user, entry.ID, id)
		if err != nil {
			return protocol.RoleProfile{}, nil, err
		}
		role = protocol.DefaultRoleProfile()
		role.ID = id
		role.Key = key
		role.Name = loc.Name
		role.Description = loc.Description
		role.Instructions = loc.Instructions
		role.ReadOnly = entry.ReadOnly
		role.Catalog = origin
		if entry.Avatar != "" {
			role.Appearance = &protocol.ProjectsAppearance{Icon: entry.Avatar, Color: "none"}
		}
		expectedRevision = 0
	}
	saved, err := putRole(ctx, db, role, expectedRevision)
	if err != nil {
		return protocol.RoleProfile{}, nil, err
	}
	// Leave any saved private skills untouched when installing the Bot without skill support.
	if !plugins.SkillsEnabled {
		return saved, []protocol.Event{{Kind: "role_changed", Data: saved}}, nil
	}
	localizedSkills := make([]protocol.RoleSkill, 0, len(entry.Skills))
	for _, sk := range entry.Skills {
		resolved := ResolveRoleSkillLocale(sk, locale)
		resolved.Origin = protocol.RoleSkillOriginPreinstalled
		localizedSkills = append(localizedSkills, resolved)
	}
	if err := ReplaceRoleSkills(ctx, db, saved.ID, localizedSkills, now); err != nil {
		return protocol.RoleProfile{}, nil, err
	}
	summaries, err := ReadRoleSkillSummaries(ctx, db, []protocol.RoleID{saved.ID})
	if err != nil {
		return protocol.RoleProfile{}, nil, err
	}
	saved.BotSkills = summaries[saved.ID]
	return saved, []protocol.Event{{Kind: "role_changed", Data: saved}}, nil
}
