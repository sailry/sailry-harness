package protocol

import "encoding/json"

// RoleCatalogOrigin tracks which external Bot Market package produced a Bot.
type RoleCatalogOrigin struct {
	ID         string `json:"id"`
	Version    string `json:"version"`
	Digest     string `json:"digest,omitempty"`
	Repository string `json:"repository,omitempty"`
}

func (value *RoleCatalogOrigin) UnmarshalJSON(data []byte) error {
	type plain RoleCatalogOrigin
	return DecodeObject(data, (*plain)(value), []string{"id", "version"}, true)
}

// RoleSkillSummary is the lightweight Bot-private skill metadata projected in
// RoleProfile and Snapshot without embedding full SKILL.md payloads.
type RoleSkillSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (value *RoleSkillSummary) UnmarshalJSON(data []byte) error {
	type plain RoleSkillSummary
	return DecodeObject(data, (*plain)(value), []string{"id", "name", "description"}, true)
}

// RoleSkillLocale holds localized title, description, and SKILL.md content
// for a Bot-private skill in the Bots Market catalog.
type RoleSkillLocale struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Content     string `json:"content"`
}

func (value *RoleSkillLocale) UnmarshalJSON(data []byte) error {
	type plain RoleSkillLocale
	return DecodeObject(data, (*plain)(value), []string{"name", "description", "content"}, true)
}

// RoleSkill is a Bot-private skill isolated to a single Bot (never shared with
// global software skills).
type RoleSkill struct {
	ID          string                     `json:"id"`
	Name        string                     `json:"name"`
	Description string                     `json:"description"`
	Content     string                     `json:"content"`
	Locales     map[string]RoleSkillLocale `json:"locales,omitempty"`
	Resources   map[string]string          `json:"resources,omitempty"`
	Digest      string                     `json:"digest,omitempty"`
}

func (value *RoleSkill) UnmarshalJSON(data []byte) error {
	type plain RoleSkill
	return DecodeObject(data, (*plain)(value), []string{"id", "name", "description", "content"}, true)
}

func (value RoleSkill) MarshalJSON() ([]byte, error) {
	type plain RoleSkill
	encoded := plain(value)
	if len(encoded.Locales) == 0 {
		encoded.Locales = nil
	}
	if len(encoded.Resources) == 0 {
		encoded.Resources = nil
	}
	return json.Marshal(encoded)
}

// BotCatalogLocale carries localized display metadata and prompt instructions
// for an official or community Bot catalog entry.
type BotCatalogLocale struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Instructions string `json:"instructions"`
}

func (value *BotCatalogLocale) UnmarshalJSON(data []byte) error {
	type plain BotCatalogLocale
	return DecodeObject(data, (*plain)(value), []string{"name", "description", "instructions"}, true)
}

// BotCatalogEntry describes one installable Bot in the external Bots Market.
type BotCatalogEntry struct {
	ID       string                      `json:"id"`
	Version  string                      `json:"version"`
	Category string                      `json:"category"`
	Avatar   string                      `json:"avatar"`
	ReadOnly bool                        `json:"read_only"`
	Tags     []string                    `json:"tags,omitempty"`
	Digest   string                      `json:"digest"`
	Locales  map[string]BotCatalogLocale `json:"locales"`
	Skills   []RoleSkill                 `json:"skills,omitempty"`
}

func (value *BotCatalogEntry) UnmarshalJSON(data []byte) error {
	type plain BotCatalogEntry
	return DecodeObject(data, (*plain)(value), []string{"id", "version", "category", "avatar", "read_only", "digest", "locales"}, true)
}

func (value BotCatalogEntry) MarshalJSON() ([]byte, error) {
	type plain BotCatalogEntry
	encoded := plain(value)
	encoded.Tags = normalizeCollections(encoded.Tags)
	encoded.Skills = normalizeCollections(encoded.Skills)
	return json.Marshal(encoded)
}

// BotCatalogListing is the parsed Bots Market catalog response.
type BotCatalogListing struct {
	SchemaVersion uint32            `json:"schema_version"`
	GeneratedAt   string            `json:"generated_at,omitempty"`
	Repository    string            `json:"repository,omitempty"`
	Bots          []BotCatalogEntry `json:"bots"`
}

func (value *BotCatalogListing) UnmarshalJSON(data []byte) error {
	type plain BotCatalogListing
	return DecodeObject(data, (*plain)(value), []string{"schema_version", "bots"}, true)
}

func (value BotCatalogListing) MarshalJSON() ([]byte, error) {
	type plain BotCatalogListing
	encoded := plain(value)
	encoded.Bots = normalizeCollections(encoded.Bots)
	return json.Marshal(encoded)
}

type ReadBotCatalog struct {
	Force bool `json:"force,omitempty"`
}

type InstallMarketBot struct {
	BotID            string  `json:"bot_id"`
	Locale           string  `json:"locale,omitempty"`
	Role             *RoleID `json:"role,omitempty"`
	ExpectedRevision uint64  `json:"expected_revision,omitempty"`
	Duplicate        bool    `json:"duplicate,omitempty"`
}

type ReadRoleSkills struct {
	Role RoleID `json:"role"`
}

type PutRoleSkill struct {
	Role             RoleID    `json:"role"`
	Skill            RoleSkill `json:"skill"`
	ExpectedRevision uint64    `json:"expected_revision"`
}

type RemoveRoleSkill struct {
	Role             RoleID `json:"role"`
	SkillID          string `json:"skill_id"`
	ExpectedRevision uint64 `json:"expected_revision"`
}

func (v *ReadBotCatalog) UnmarshalJSON(data []byte) error {
	type plain ReadBotCatalog
	return DecodeObject(data, (*plain)(v), nil, true)
}
func (v *InstallMarketBot) UnmarshalJSON(data []byte) error {
	type plain InstallMarketBot
	return DecodeObject(data, (*plain)(v), []string{"bot_id"}, true)
}
func (v *ReadRoleSkills) UnmarshalJSON(data []byte) error {
	type plain ReadRoleSkills
	return DecodeObject(data, (*plain)(v), []string{"role"}, true)
}
func (v *PutRoleSkill) UnmarshalJSON(data []byte) error {
	type plain PutRoleSkill
	return DecodeObject(data, (*plain)(v), []string{"role", "skill", "expected_revision"}, true)
}
func (v *RemoveRoleSkill) UnmarshalJSON(data []byte) error {
	type plain RemoveRoleSkill
	return DecodeObject(data, (*plain)(v), []string{"role", "skill_id", "expected_revision"}, true)
}

func init() {
	commandVariants["read_bot_catalog"] = func() any { return new(ReadBotCatalog) }
	commandVariants["install_market_bot"] = func() any { return new(InstallMarketBot) }
	commandVariants["read_role_skills"] = func() any { return new(ReadRoleSkills) }
	commandVariants["put_role_skill"] = func() any { return new(PutRoleSkill) }
	commandVariants["remove_role_skill"] = func() any { return new(RemoveRoleSkill) }
	outputVariants["bot_catalog"] = func() any { return new(BotCatalogListing) }
	outputVariants["role_skills"] = func() any { return new([]RoleSkill) }
}
