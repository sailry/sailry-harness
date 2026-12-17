package protocol

// ModelPreconnect is a best-effort hint. Only the execution node resolves the
// provider address. The hint carries no endpoint, credentials, or chat data.
type ModelPreconnect struct {
	Provider ProviderID `json:"provider"`
	Model    string     `json:"model"`
}

func init() {
	commandVariants["preconnect_model"] = func() any { return new(ModelPreconnect) }
	outputVariants["model_preconnect_ack"] = nil
}
