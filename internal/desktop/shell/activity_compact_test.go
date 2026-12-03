package shell

import (
	"testing"
	"time"
)

func TestCompactNoticeAge(t *testing.T) {
	now := time.Date(2026, 12, 2, 13, 0, 0, 0, time.UTC)
	cases := []struct {
		delta time.Duration
		want  string
	}{
		{0, "1s"},
		{400 * time.Millisecond, "1s"},
		{15 * time.Second, "15s"},
		{20 * time.Minute, "20m"},
		{2 * time.Hour, "2h"},
		{3 * 24 * time.Hour, "3d"},
		{65 * 24 * time.Hour, "2mo"},
		{400 * 24 * time.Hour, "1y"},
	}
	for _, tc := range cases {
		if got := compactNoticeAge(now.Add(-tc.delta), now); got != tc.want {
			t.Errorf("compactNoticeAge(-%v) = %q, want %q", tc.delta, got, tc.want)
		}
	}
}
