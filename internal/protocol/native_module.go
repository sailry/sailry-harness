package protocol

import (
	"encoding/json"
	"fmt"
	"regexp"
)

const (
	CallNativeModule       = "call_native_module"
	NativeModuleResultKind = "native_module_result"
	// NativeModuleJSONLimit bounds each invocation's input and durable output.
	NativeModuleJSONLimit = 256 << 10
)

var moduleCallName = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]{0,63}$`)

// NativeModuleCall invokes a compiled service in an authenticated project's scope.
// Module identifiers are opaque keys. They are never interpreted as paths.
type NativeModuleCall struct {
	Module    string          `json:"module"`
	Action    string          `json:"action"`
	ProjectID ProjectID       `json:"project_id"`
	Input     json.RawMessage `json:"input"`
}

func (v NativeModuleCall) Validate() error {
	if !moduleCallName.MatchString(v.Module) || !moduleCallName.MatchString(v.Action) || v.ProjectID == (ProjectID{}) {
		return fmt.Errorf("native module call requires a module, action and project ID")
	}
	return validateModuleJSON(v.Input)
}

func validateModuleJSON(data json.RawMessage) error {
	if len(data) <= NativeModuleJSONLimit && len(data) > 0 {
		// Apply the limit to the encoded representation replayed by the ledger,
		// including JSON string escaping.
		wire, err := json.Marshal(data)
		if err == nil && len(wire) <= NativeModuleJSONLimit {
			return nil
		}
	}
	return fmt.Errorf("native module data must be valid JSON within %d bytes", NativeModuleJSONLimit)
}

func (v NativeModuleCall) MarshalJSON() ([]byte, error) {
	if err := v.Validate(); err != nil {
		return nil, err
	}
	type plain NativeModuleCall
	return json.Marshal(plain(v))
}

func (v *NativeModuleCall) UnmarshalJSON(b []byte) error {
	type plain NativeModuleCall
	var p plain
	if err := DecodeObject(b, &p, []string{"module", "action", "project_id", "input"}, true); err != nil {
		return err
	}
	*v = NativeModuleCall(p)
	return v.Validate()
}

type NativeModuleResult struct {
	Output json.RawMessage `json:"output"`
}

func (v NativeModuleResult) Validate() error { return validateModuleJSON(v.Output) }
func (v NativeModuleResult) MarshalJSON() ([]byte, error) {
	if err := v.Validate(); err != nil {
		return nil, err
	}
	type plain NativeModuleResult
	return json.Marshal(plain(v))
}
func (v *NativeModuleResult) UnmarshalJSON(b []byte) error {
	type plain NativeModuleResult
	var p plain
	if err := DecodeObject(b, &p, []string{"output"}, true); err != nil {
		return err
	}
	*v = NativeModuleResult(p)
	return v.Validate()
}

func init() {
	commandVariants["call_native_module"] = func() any { return new(NativeModuleCall) }
	outputVariants[NativeModuleResultKind] = func() any { return new(NativeModuleResult) }
}
