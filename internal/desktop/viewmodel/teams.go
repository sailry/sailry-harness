package viewmodel

// RoleSkillSummary is a lightweight Bot-private skill entry shown on a Bot.
type RoleSkillSummary struct {
	ID, Name, Description string
	Origin                string
	Enabled               bool
}

// Role is a Bot profile projected for the settings editor.
type Role struct {
	ID, Key, Name, Description string
	Revision                   uint64
	Model, Effort              string
	// Features are the model's feature options the role sets (as speed:
	// fast): nil follows the lead, and a feature absent from a non-nil
	// map is off.
	Features              map[string]string
	ReadOnly              bool
	ConfigurationReadOnly bool
	Instructions          string
	// Creation templates also capture the runtime limits and skills.
	MaxTurns       *uint32
	Skills         []string
	BotSkills      []RoleSkillSummary
	CatalogID      string
	CatalogVersion string
	// Avatar is the identifier of the role's picture (icons.Avatar), as
	// "avatar-fox"; "" shows the default face on the color its ID picks.
	Avatar string
}

// TeamMemberModel holds a member's per-group model override; an empty Model
// inherits from the Bot's own profile.
type TeamMemberModel struct {
	Model, Effort string
	Features      map[string]string
}

// Team keeps its stored revision with the editable presentation fields.
type Team struct {
	ID, DraftID, Key, Name, Description string
	Revision                            uint64
	ConfigurationReadOnly               bool
	Members                             []string
	GroupLead                           string
	MemberModels                        map[string]TeamMemberModel
	Lead, Effort, Instructions          string
	// Features are the lead model's feature options, as Role.Features;
	// nil follows the conversation.
	Features map[string]string
	// Avatar is the identifier of the team's picture (icons.TeamAvatar);
	// "" shows the one its ID picks.
	Avatar string
}
