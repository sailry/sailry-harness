package protocol

import (
	"encoding/json"
	"testing"
)

func TestConfigurationSyncStrictDecode(t *testing.T) {
	t.Parallel()
	var req ConfigurationSyncRequest
	if err := json.Unmarshal([]byte(`{"action":"manifest","configuration":"abc"}`), &req); err != nil || req.Action != "manifest" || req.Configuration != "abc" {
		t.Fatalf("valid ConfigurationSyncRequest = %+v, %v", req, err)
	}
	for _, bad := range []string{`{}`, `{"action":"manifest","unknown":1}`} {
		var invalid ConfigurationSyncRequest
		if err := json.Unmarshal([]byte(bad), &invalid); err == nil {
			t.Fatalf("ConfigurationSyncRequest accepted %s", bad)
		}
	}

	var reply ConfigurationSyncReply
	if err := json.Unmarshal([]byte(`{"size":42,"configuration":"cfg"}`), &reply); err != nil || reply.Size != 42 || reply.Configuration != "cfg" {
		t.Fatalf("valid ConfigurationSyncReply = %+v, %v", reply, err)
	}
	if err := json.Unmarshal([]byte(`{}`), &reply); err != nil {
		t.Fatalf("empty ConfigurationSyncReply failed: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"unexpected":true}`), &reply); err == nil {
		t.Fatal("ConfigurationSyncReply accepted unknown field")
	}
}
