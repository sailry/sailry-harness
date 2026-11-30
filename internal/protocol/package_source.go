package protocol

import "encoding/json"

const CallPackageSource = "call_package_source"

// PackageSourceCall exchanges external items with the product selected by
// the Node. The invoking package and its project come from the callback.
type PackageSourceCall struct {
	Operation string          `json:"operation"`
	Input     json.RawMessage `json:"input"`
}

func (c *PackageSourceCall) UnmarshalJSON(raw []byte) error {
	type plain PackageSourceCall
	var v plain
	if err := DecodeObject(raw, &v, []string{"operation", "input"}, true); err != nil {
		return err
	}
	switch v.Operation {
	case "bindings", "report", "report_owner_message", "claim", "ack":
	default:
		return &Fault{Code: ErrorCodeInvalidRequest, Message: "unknown source operation"}
	}
	if err := validateModuleJSON(v.Input); err != nil {
		return err
	}
	*c = PackageSourceCall(v)
	return nil
}

func init() {
	commandVariants[CallPackageSource] = func() any { return new(PackageSourceCall) }
}
