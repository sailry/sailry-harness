package protocol

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestNativeModuleProtocol(t *testing.T) {
	call := NativeModuleCall{Module: "studio/assets", Action: "search_assets", ProjectID: NewProjectID(), Input: json.RawMessage(`{"filter":"mine"}`)}
	cmd := Command{Kind: CallNativeModule, Data: call}
	b, err := json.Marshal(cmd)
	if err != nil {
		t.Fatal(err)
	}
	var decoded Command
	if err = json.Unmarshal(b, &decoded); err != nil || !decoded.Durable() {
		t.Fatal(err)
	}
	wire := decoded.Data.(*NativeModuleCall)
	if wire.ProjectID != call.ProjectID || !bytes.Equal(wire.Input, call.Input) {
		t.Fatalf("round trip: %#v", wire)
	}
	for _, mutate := range []func(*NativeModuleCall){func(v *NativeModuleCall) { v.ProjectID = ProjectID{} }, func(v *NativeModuleCall) { v.Module = "" }, func(v *NativeModuleCall) { v.Action = "invalid name" }, func(v *NativeModuleCall) { v.Input = nil }, func(v *NativeModuleCall) { v.Input = bytes.Repeat([]byte("0"), NativeModuleJSONLimit+1) }} {
		v := call
		mutate(&v)
		if _, err := json.Marshal(v); err == nil {
			t.Fatal("invalid call accepted")
		}
	}
	if _, err = json.Marshal(NativeModuleResult{Output: []byte(`{`)}); err == nil {
		t.Fatal("accepted invalid result JSON")
	}
	if _, err = json.Marshal(NativeModuleResult{Output: append(append([]byte(`"`), bytes.Repeat([]byte("a"), NativeModuleJSONLimit)...), '"')}); err == nil {
		t.Fatal("accepted oversized result JSON")
	}

	ro := call
	ro.ReadOnly = true
	roRaw, err := json.Marshal(Command{Kind: CallNativeModule, Data: ro})
	if err != nil {
		t.Fatal(err)
	}
	var roDecoded Command
	if err := json.Unmarshal(roRaw, &roDecoded); err != nil {
		t.Fatal(err)
	}
	if roDecoded.Durable() {
		t.Fatal("read-only NativeModuleCall reported Durable() = true")
	}
	if roWire := roDecoded.Data.(*NativeModuleCall); !roWire.ReadOnly {
		t.Fatalf("read_only flag lost across round-trip: %#v", roWire)
	}
}
