package store

import (
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/providers"
)

func TestProviderRenewalDueBoundaries(t *testing.T) {
	t.Parallel()
	now := time.Unix(1_800_000_000, 0)
	ms := func(d time.Duration) uint64 { return uint64(now.Add(d).UnixMilli()) }
	issued, deferred := ms(-time.Hour), ms(time.Minute)
	for _, tc := range []struct {
		name  string
		grant providers.AccountGrant
		due   bool
	}{
		{"unknown lifetime", providers.AccountGrant{}, false},
		{"fresh legacy", providers.AccountGrant{ExpiresAtMs: ms(time.Minute + time.Millisecond)}, false},
		{"legacy safety margin", providers.AccountGrant{ExpiresAtMs: ms(time.Minute)}, true},
		{"quarter lifetime", providers.AccountGrant{IssuedAtMs: &issued, ExpiresAtMs: ms(3 * time.Hour)}, true},
		{"deferred", providers.AccountGrant{IssuedAtMs: &issued, ExpiresAtMs: ms(3 * time.Hour), EarliestRefreshAt: &deferred}, false},
		{"deferred within safety margin", providers.AccountGrant{ExpiresAtMs: ms(time.Minute), EarliestRefreshAt: &deferred}, true},
		{"expired", providers.AccountGrant{ExpiresAtMs: ms(-time.Second)}, true},
	} {
		if got := ProviderRenewalDue(tc.grant, now); got != tc.due {
			t.Errorf("%s: due = %v, want %v", tc.name, got, tc.due)
		}
	}
}
