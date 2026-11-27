package protocol

import "github.com/sailry/sailry-harness/internal/protocol"

type NativeModuleCall = protocol.NativeModuleCall
type NativeModuleResult = protocol.NativeModuleResult

const (
	CallNativeModule       = protocol.CallNativeModule
	NativeModuleResultKind = protocol.NativeModuleResultKind
	NativeModuleJSONLimit  = protocol.NativeModuleJSONLimit
)

func ParseProjectID(s string) (ProjectID, error) { return protocol.ParseProjectID(s) }
