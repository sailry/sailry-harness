package protocol

// TeamTemplate describes the Bots to reuse (by key) or create, in member order.
type TeamTemplate struct {
	Key         string
	Name        string
	Description string
	Roles       []RoleProfile
	FlowKinds   []TeamFlowStepKind
}

func TeamTemplates() []TeamTemplate {
	return []TeamTemplate{
		{Key: "research-squad", Name: "Research squad", Description: "Explore a codebase and investigate supporting sources.", Roles: RoleTemplates()},
		{Key: "delivery-squad", Name: "Delivery squad", Description: "Implement a change, review it, and test the result.", Roles: []RoleProfile{
			{Key: "implement", Name: "Implementation", Description: "Implement scoped changes.", Instructions: "Implement the assigned change, then hand off the result and its verification evidence.", Skills: []string{}},
			{Key: "review", Name: "Code review", Description: "Review changes and report findings.", Instructions: "Review the implementation against the requested behavior. Report specific findings and the evidence for your decision.", ReadOnly: true, Skills: []string{}},
			{Key: "test", Name: "Verification", Description: "Run targeted checks and report results.", Instructions: "Verify the implementation with targeted checks. Report what passed and what failed with observed evidence.", Skills: []string{}},
		}, FlowKinds: []TeamFlowStepKind{TeamFlowImplement, TeamFlowReview, TeamFlowTest}},
	}
}

// Profile binds a template to the actual catalog identities in its member order.
func (t TeamTemplate) Profile(members []RoleID) TeamProfile {
	p := DefaultTeamProfile()
	p.ID, p.Key, p.Name, p.Description = NewTeamID(), t.Key, t.Name, t.Description
	p.Members = members
	if len(members) > 0 {
		p.Lead = members[0]
	}
	if len(t.FlowKinds) > 0 && len(members) == len(t.FlowKinds) {
		p.Flow = &TeamFlow{MaxRounds: 3}
		for i, kind := range t.FlowKinds {
			p.Flow.Steps = append(p.Flow.Steps, TeamFlowStep{Kind: kind, Role: members[i]})
		}
	}
	return p
}
