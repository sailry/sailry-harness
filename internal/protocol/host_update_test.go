package protocol

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestHostUpdateWire(t *testing.T) {
	for _, supported := range []bool{false, true} {
		info := DefaultHostInfo()
		info.SelfUpdate = supported
		body, err := json.Marshal(info)
		if err != nil || bytes.Contains(body, []byte(`"self_update"`)) != supported {
			t.Fatalf("host capability: %s, %v", body, err)
		}
		var decoded HostInfo
		if err := DecodeAs(PeerData, body, &decoded); err != nil || decoded.SelfUpdate != supported {
			t.Fatalf("host capability decode: %v, %v", decoded.SelfUpdate, err)
		}
	}
	input := CommandUpdateHostPayload{ExpectedCurrent: "1.0.0", Target: "1.1.0"}
	body, err := json.Marshal(Command{Kind: "update_host", Data: input})
	if err != nil {
		t.Fatal(err)
	}
	var cmd Command
	if err := DecodeAs(PeerCommand, body, &cmd); err != nil || cmd.Kind != "update_host" || !cmd.Durable() || *cmd.Data.(*CommandUpdateHostPayload) != input {
		t.Fatalf("update command %s: %+v, %v", body, cmd, err)
	}
	for _, missing := range []string{`{"target":"1.1.0"}`, `{"expected_current":"1.0.0"}`} {
		if err := DecodeAs(PeerCommand, []byte(`{"kind":"update_host","data":`+missing+`}`), &cmd); err == nil {
			t.Fatalf("accepted incomplete update %s", missing)
		}
	}
	body, err = json.Marshal(Output{Kind: "host_update_started"})
	var ack Output
	if err != nil || DecodeAs(PeerData, body, &ack) != nil || ack.Kind != "host_update_started" || ack.Data != nil {
		t.Fatalf("update acknowledgement %s: %+v, %v", body, ack, err)
	}
}
