package protocol

func init() {
	commandVariants["read_ai_settings"] = nil
	commandVariants["save_ai_settings"] = func() any { return new(AISettings) }
	commandVariants["run_ai"] = func() any { return new(AIRequest) }
	outputVariants["ai_settings"] = func() any { return new(AISettings) }
	outputVariants["ai_result"] = func() any { return new(AIResult) }
}
