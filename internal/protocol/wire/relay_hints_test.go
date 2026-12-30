package wire

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestInspectionRelayHintsBoundedAndOptional(t *testing.T) {
	for _, hints := range []string{`[]`, `{"unexpected":true}`, `["a",4]`, `["a","b","c"]`, `["` + strings.Repeat("a", 4096) + `"]`} {
		var reply Reply
		input := `{"kind":"endpoint","data":{"execution":true,"platform":"linux","relay_hints":` + hints + `}}`
		if err := json.Unmarshal([]byte(input), &reply); err != nil || !reply.Endpoint.Execution || len(reply.Endpoint.RelayHints) != 0 {
			t.Fatalf("bad optional hints changed the inspection: %+v, %v", reply.Endpoint, err)
		}
	}
	var reply Reply
	if err := json.Unmarshal([]byte(`{"kind":"endpoint","data":{"execution":true,"platform":"linux","relay_hints":null}}`), &reply); err == nil {
		t.Fatal("optional, non-nullable fields must retain the strict wire contract")
	}
	input := `{"kind":"endpoint","data":{"execution":true,"platform":"linux","lan_listeners":["lan"],"relay_hints":["a","b"]}}`
	if err := json.Unmarshal([]byte(input), &reply); err != nil || !slices.Equal(reply.Endpoint.RelayHints, []string{"a", "b"}) || !slices.Equal(reply.Endpoint.LANListeners, []string{"lan"}) {
		t.Fatalf("valid hints were lost: %+v, %v", reply.Endpoint, err)
	}
	// Legacy Endpoint uses this decoder with denyUnknown=false.
	var old struct {
		Execution bool   `json:"execution"`
		Platform  string `json:"platform"`
	}
	encoded, err := json.Marshal(reply.Endpoint)
	if err != nil || protocol.DecodeObject(encoded, &old, []string{"execution", "platform"}, false) != nil || !old.Execution {
		t.Fatal("could not inspect an upgraded node from an older controller")
	}
	encoded, err = json.Marshal(Endpoint{Platform: "linux"})
	if err != nil || strings.Contains(string(encoded), "relay_hints") {
		t.Fatal("empty relay metadata must not change the legacy reply")
	}
}
