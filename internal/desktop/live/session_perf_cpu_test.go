//go:build darwin || linux

package live

import (
	"syscall"
	"time"
)

func init() {
	sessionPerfCPU = func() (time.Duration, bool) {
		var usage syscall.Rusage
		if syscall.Getrusage(syscall.RUSAGE_SELF, &usage) != nil {
			return 0, false
		}
		return time.Duration(usage.Utime.Nano() + usage.Stime.Nano()), true
	}
}
