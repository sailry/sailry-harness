// Command sailry-tab-host is Chromium's stdio-only Native Messaging host.
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/sailry/sailry-harness/internal/node/externalbrowser/tabbridge"
)

func manifest(out io.Writer) error { return tabbridge.Manifest(out) }

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--install" {
		if err := tabbridge.Install(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--manifest" {
		if manifest(os.Stdout) != nil {
			os.Exit(1)
		}
		return
	}
	if !tabbridge.ValidInvocation(os.Args[1:], runtime.GOOS) || tabbridge.Host(os.Args[1], os.Stdin, os.Stdout) != nil {
		os.Exit(1)
	}
}
