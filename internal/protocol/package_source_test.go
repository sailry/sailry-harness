package protocol

import (
	"encoding/json"
	"testing"
)

func TestPackageChannelMessageOperation(t *testing.T) {
	var call PackageSourceCall
	if err := json.Unmarshal([]byte(`{"operation":"report_owner_message","input":{"event_id":"1"}}`), &call); err != nil || call.Operation != "report_owner_message" {
		t.Fatal(call, err)
	}
	if err := json.Unmarshal([]byte(`{"operation":"run_external_command","input":{}}`), &call); err == nil {
		t.Fatal("accepted unknown source operation")
	}
}
