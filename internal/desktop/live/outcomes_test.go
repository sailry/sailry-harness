package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestOutcomeKeyProviderLoginPluginFaults(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "plugin unavailable",
			err:  protocol.NewConfigurationFault(protocol.ConfigurationPluginUnavailable, "model authentication package is not installed"),
			want: "provider_login_plugin_unavailable",
		},
		{
			name: "plugin disabled",
			err:  protocol.NewConfigurationFault(protocol.ConfigurationPluginDisabled, "model authentication package is disabled"),
			want: "provider_login_plugin_disabled",
		},
		{
			name: "generic failure",
			err:  &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "upstream unavailable"},
			want: "provider_login_failed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outcome, key := outcomeKey(tc.err, "provider_login_failed", "provider_revision_changed", "provider_login_unknown")
			if outcome != kit.Failed || key != tc.want {
				t.Fatalf("outcomeKey = (%v, %q), want (%v, %q)", outcome, key, kit.Failed, tc.want)
			}
		})
	}
}
