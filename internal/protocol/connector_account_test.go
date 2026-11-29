package protocol

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestConnectorAccountTypesRoundTrip(t *testing.T) {
	t.Parallel()

	id := NewConnectorAccountID()
	var pluginID PluginConnectorID = id
	if pluginID != id {
		t.Fatalf("ConnectorAccountID must alias PluginConnectorID")
	}
	parsed, err := ParseConnectorAccountID(id.String())
	if err != nil || parsed != id {
		t.Fatalf("ParseConnectorAccountID(%q) = %v, %v; want %v", id.String(), parsed, err, id)
	}
	if _, err := ParseConnectorAccountID("not-a-uuid"); err == nil {
		t.Fatal("expected ParseConnectorAccountID to reject invalid UUID")
	}

	for _, valid := range []ConnectorKind{ConnectorKindGitHub, ConnectorKindSentry, ConnectorKind("linear")} {
		if !valid.Valid() {
			t.Fatalf("expected valid ConnectorKind %q", valid)
		}
		raw, err := json.Marshal(valid)
		if err != nil {
			t.Fatal(err)
		}
		var decoded ConnectorKind
		if err := json.Unmarshal(raw, &decoded); err != nil || decoded != valid {
			t.Fatalf("ConnectorKind round-trip %q -> %q (%v)", valid, decoded, err)
		}
	}
	for _, bad := range []string{`""`, `" github"`, `"bad\nkind"`} {
		var kind ConnectorKind
		if err := json.Unmarshal([]byte(bad), &kind); err == nil {
			t.Fatalf("expected ConnectorKind to reject %s", bad)
		}
	}

	summary := ConnectorAccountSummary{
		ID:          id,
		Kind:        ConnectorKindGitHub,
		Package:     "github",
		Connector:   "github",
		Label:       "GitHub",
		AccountName: "octocat",
		AccountID:   "42",
		Method:      PluginConnectorKindSecret,
		Enabled:     true,
		State:       PluginConnectorStateConnected,
		Revision:    3,
	}
	raw, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(`"allowed_hosts":[]`)) {
		t.Fatalf("expected nil AllowedHosts to marshal as [], got %s", raw)
	}
	var decoded ConnectorAccountSummary
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	summary.AllowedHosts = []string{}
	if !reflect.DeepEqual(decoded, summary) {
		t.Fatalf("ConnectorAccountSummary round-trip = %+v, want %+v", decoded, summary)
	}
}
