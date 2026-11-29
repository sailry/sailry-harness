package protocol

// BotMemory is the owner's notebook for one saved Bot. It has a separate
// revision from the role and is never included in a roster or catalog.
type BotMemory struct {
	Role     RoleID `json:"role"`
	Revision uint64 `json:"revision"`
	Text     string `json:"text"`
	CanUndo  bool   `json:"can_undo"`
}

type ReadBotMemory struct {
	Role RoleID `json:"role"`
}
type SaveBotMemory struct {
	Role             RoleID `json:"role"`
	ExpectedRevision uint64 `json:"expected_revision"`
	Text             string `json:"text"`
}
type UndoBotMemory struct {
	Role             RoleID `json:"role"`
	ExpectedRevision uint64 `json:"expected_revision"`
}
type InstallTeamTemplate struct {
	Key string `json:"key"`
}

func (v *ReadBotMemory) UnmarshalJSON(data []byte) error {
	type plain ReadBotMemory
	return DecodeObject(data, (*plain)(v), []string{"role"}, true)
}
func (v *SaveBotMemory) UnmarshalJSON(data []byte) error {
	type plain SaveBotMemory
	return DecodeObject(data, (*plain)(v), []string{"role", "expected_revision", "text"}, true)
}
func (v *UndoBotMemory) UnmarshalJSON(data []byte) error {
	type plain UndoBotMemory
	return DecodeObject(data, (*plain)(v), []string{"role", "expected_revision"}, true)
}
func (v *InstallTeamTemplate) UnmarshalJSON(data []byte) error {
	type plain InstallTeamTemplate
	return DecodeObject(data, (*plain)(v), []string{"key"}, true)
}
func init() {
	commandVariants["read_bot_memory"] = func() any { return new(ReadBotMemory) }
	commandVariants["save_bot_memory"] = func() any { return new(SaveBotMemory) }
	commandVariants["undo_bot_memory"] = func() any { return new(UndoBotMemory) }
	commandVariants["install_team_template"] = func() any { return new(InstallTeamTemplate) }
	outputVariants["bot_memory"] = func() any { return new(BotMemory) }
}
