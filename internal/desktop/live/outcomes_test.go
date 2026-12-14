package live

import (
	"errors"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestSafeFaultDetail(t *testing.T) {
	fault := &link.FaultError{Fault: protocol.Fault{Message: "plugin manifest is incompatible with this session"}}
	if got := safeFaultDetail(fault); got != "plugin manifest is incompatible with this session" {
		t.Fatalf("safeFaultDetail = %q", got)
	}
	if got := safeFaultDetail(errors.New("/private/path: implementation detail")); got != "" {
		t.Fatalf("non-protocol error leaked into the toast: %q", got)
	}
	long := &link.FaultError{Fault: protocol.Fault{Message: strings.Repeat("界", 300)}}
	if got := safeFaultDetail(long); len([]rune(got)) != 240 || !strings.HasSuffix(got, "…") {
		t.Fatalf("long protocol detail was not bounded: rune count %d, suffix %q", len([]rune(got)), got[len(got)-3:])
	}
}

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
