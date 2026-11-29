package protocol

// TeamTemplate describes the Bots to reuse (by key) or create, in member
// order. A squad coordinates itself from its members' descriptions, so a
// template carries no captain or workflow.
type TeamTemplate struct {
	Key         string
	Name        string
	Description string
	Roles       []RoleProfile
}

func TeamTemplates() []TeamTemplate {
	return []TeamTemplate{
		{Key: "research-squad", Name: "Research group", Description: "Explore a codebase and investigate supporting sources.", Roles: RoleTemplates()},
		{Key: "delivery-squad", Name: "Delivery group", Description: "Implement a change, review it, and test the result.", Roles: []RoleProfile{
			{Key: "implement", Name: "Implementation", Description: "Implements scoped code changes cleanly within the assigned files.", Instructions: "Complete the assigned change within its scope, reusing existing abstractions. Report what changed and how you checked it.", Skills: []string{}},
			{Key: "review", Name: "Code review", Description: "Reviews changes for correctness, edge cases and regressions, with evidence.", Instructions: "Review the change against the requested behavior. Report specific findings ordered by severity with file:line evidence, or state plainly that you found none.", ReadOnly: true, Skills: []string{}},
			{Key: "test", Name: "Verification", Description: "Runs targeted checks and reproduces regressions, reporting exact results.", Instructions: "Verify the change with the narrowest checks that cover it. Report exact commands, what passed and what failed, without changing implementation code.", Skills: []string{}},
		}},
		{Key: "bugfix-squad", Name: "Bug fix group", Description: "Find the cause of a bug, fix it, and prove the fix.", Roles: []RoleProfile{
			{Key: "debug", Name: "Debugging", Description: "Reproduces failures and traces them to a confirmed root cause.", Instructions: "Reproduce the reported failure, narrow it to a root cause with evidence, and propose the smallest fix. Do not edit code unless asked.", ReadOnly: true, Skills: []string{}},
			{Key: "implement", Name: "Implementation", Description: "Implements scoped code changes cleanly within the assigned files.", Instructions: "Complete the assigned change within its scope, reusing existing abstractions. Report what changed and how you checked it.", Skills: []string{}},
			{Key: "test", Name: "Verification", Description: "Runs targeted checks and reproduces regressions, reporting exact results.", Instructions: "Verify the change with the narrowest checks that cover it. Report exact commands, what passed and what failed, without changing implementation code.", Skills: []string{}},
		}},
	}
}

// DefaultGroupTemplate returns the starter group seeded once on a brand-new profile.
func DefaultGroupTemplate() TeamTemplate {
	return TeamTemplate{
		Key:         "general-group",
		Name:        "General",
		Description: "Default group with your starter assistant.",
		Roles:       []RoleProfile{DefaultBotTemplate()},
	}
}

// Profile binds a template to the actual catalog identities in its member order
// and assigns the first member as the default group lead.
func (t TeamTemplate) Profile(members []RoleID) TeamProfile {
	p := DefaultTeamProfile()
	p.ID, p.Key, p.Name, p.Description = NewTeamID(), t.Key, t.Name, t.Description
	p.Members = members
	if len(members) > 0 {
		lead := members[0]
		p.Lead = &lead
	}
	return p
}
