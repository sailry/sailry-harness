package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// ConnectorAccountID identifies a user-configured connector account stored on
// the execution Node. It aliases PluginConnectorID so existing connector
// connections are directly addressable without migration or duplication.
type ConnectorAccountID = PluginConnectorID

// NewConnectorAccountID allocates a fresh connector account identifier.
func NewConnectorAccountID() ConnectorAccountID { return NewRequestID() }

// ParseConnectorAccountID parses a canonical UUID connector account identifier.
func ParseConnectorAccountID(value string) (ConnectorAccountID, error) {
	return ParseRequestID(value)
}

// ConnectorKind identifies the external service family backed by a connector
// account (for example "github" or "sentry", or a plugin-declared connector ID).
type ConnectorKind string

const (
	ConnectorKindGitHub    ConnectorKind = "github"
	ConnectorKindGitLab    ConnectorKind = "gitlab"
	ConnectorKindGitee     ConnectorKind = "gitee"
	ConnectorKindGitea     ConnectorKind = "gitea"
	ConnectorKindBitbucket ConnectorKind = "bitbucket"
	ConnectorKindLinear    ConnectorKind = "linear"
	ConnectorKindJira      ConnectorKind = "jira"
	ConnectorKindSentry    ConnectorKind = "sentry"
)

func (k ConnectorKind) Valid() bool {
	if len(k) == 0 || len(k) > 128 {
		return false
	}
	s := string(k)
	return strings.TrimSpace(s) == s && !strings.ContainsFunc(s, unicode.IsControl)
}

func (k ConnectorKind) MarshalJSON() ([]byte, error) { return marshalEnum(k) }

func (k *ConnectorKind) UnmarshalJSON(data []byte) error { return DecodeValue(data, k) }

func (k *ConnectorKind) DecodeJSON(decoder *Decoder) error {
	decoded, err := decoder.String()
	if err != nil {
		return err
	}
	kind := ConnectorKind(decoded)
	if kind.Valid() {
		*k = kind
		return nil
	}
	if decoded != "" && decoder.tolerance == PeerData {
		return settleEnum(decoder.tolerance, k, decoded)
	}
	return fmt.Errorf("invalid connector kind %q", decoded)
}

func (k ConnectorKind) MarshalText() ([]byte, error) {
	if _, err := k.MarshalJSON(); err != nil {
		return nil, err
	}
	return []byte(k), nil
}

func (k *ConnectorKind) UnmarshalText(data []byte) error {
	encoded, err := json.Marshal(string(data))
	if err != nil {
		return err
	}
	return k.UnmarshalJSON(encoded)
}

// ConnectorAccountSummary is a secret-free summary of a user-configured
// connector account exposed to native modules via Host.ListConnectorAccounts.
// It never carries tokens, secrets, refresh material, or raw grant payloads.
type ConnectorAccountSummary struct {
	BaseURL      string               `json:"base_url,omitempty"`
	ID           ConnectorAccountID   `json:"id"`
	Kind         ConnectorKind        `json:"kind"`
	Package      string               `json:"package"`
	Connector    string               `json:"connector"`
	Label        string               `json:"label"`
	AccountName  string               `json:"account_name,omitempty"`
	AccountID    string               `json:"account_id,omitempty"`
	Method       PluginConnectorKind  `json:"method"`
	Enabled      bool                 `json:"enabled"`
	State        PluginConnectorState `json:"state"`
	AllowedHosts []string             `json:"allowed_hosts"`
	Revision     uint64               `json:"revision"`
}

// DefaultConnectorAccountSummary returns an initialized summary with non-nil
// slice fields.
func DefaultConnectorAccountSummary() ConnectorAccountSummary {
	return ConnectorAccountSummary{
		AllowedHosts: []string{},
	}
}

func (value *ConnectorAccountSummary) UnmarshalJSON(data []byte) error {
	return Decode(data, value)
}

func (value *ConnectorAccountSummary) DecodeJSON(decoder *Decoder) error {
	type plain ConnectorAccountSummary
	decoded := plain{AllowedHosts: []string{}}
	if err := decoder.Object(&decoded, []string{"id", "kind", "package", "connector", "label", "method", "enabled", "state", "allowed_hosts", "revision"}, true); err != nil {
		return err
	}
	decoded.AllowedHosts = normalizeCollections(decoded.AllowedHosts)
	*value = ConnectorAccountSummary(decoded)
	return nil
}

func (value ConnectorAccountSummary) MarshalJSON() ([]byte, error) {
	type plain ConnectorAccountSummary
	encoded := plain(value)
	encoded.AllowedHosts = normalizeCollections(encoded.AllowedHosts)
	return json.Marshal(encoded)
}
