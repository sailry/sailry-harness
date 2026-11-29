package protocol

// RoleTemplates returns fresh drafts. Saving a template as a personal Bot
// gives it its own identity and revisions.
func RoleTemplates() []RoleProfile {
	return []RoleProfile{ExploreRoleTemplate(), ResearchRoleTemplate()}
}

func DefaultBotTemplate() RoleProfile {
	return RoleProfile{
		Key:          "assistant",
		Name:         "Assistant",
		Skills:       []string{},
		Description:  "General-purpose assistant that helps plan, answer questions, and execute everyday tasks",
		Instructions: "Help the user clearly and directly within the session's permissions. Keep answers concise, verify facts before claiming completion, and ask when a key preference is unspecified.",
	}
}

func ExploreRoleTemplate() RoleProfile {
	limit := uint32(8)
	return RoleProfile{
		Key: "explore", Name: "Explore", ReadOnly: true, MaxTurns: &limit,
		Skills:       []string{},
		Description:  "Inspect a bounded codebase area quickly and return concise file:line findings",
		Instructions: "Answer only the assigned codebase question in the fewest read-only turns possible (usually 1-3 parallel batches). Search and read directly, stop as soon as the target files and facts are confirmed without expanding into unrelated areas, and return concise confirmed findings with exact file:line pointers.",
	}
}

func ResearchRoleTemplate() RoleProfile {
	limit := uint32(8)
	return RoleProfile{
		Key: "research", Name: "Research", ReadOnly: true, MaxTurns: &limit,
		Skills:       []string{"web-search:research"},
		Description:  "Investigate public sources and return cited conclusions",
		Instructions: "Investigate the assigned question using the web-search:research skill and available read-only tools. Lead with evidence-backed conclusions, inline source links, dates where relevant, and conflicting or missing evidence.",
	}
}
