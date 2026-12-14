//go:build darwin && integration

// Run from the repository root with
// go run -tags=integration ./internal/desktop/live/documentprobe.
// The only input is a set of local fixtures. The window has its own temporary
// user data and every preview has an ephemeral WebKit session.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/egoist/mygo"
	"github.com/sailry/sailry-harness/internal/desktop/live"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	dir, err := os.MkdirTemp("", "sailry-document-probe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	mygo.App.SetName("Sailry document probe")
	mygo.App.SetPath(mygo.PathUserData, dir)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	result := make(chan error, 1)
	mygo.App.WhenReady(func() {
		live.DocumentProbe(ctx, func(err error) { result <- err; mygo.App.Quit() })
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	select {
	case err := <-result:
		return err
	default:
		return fmt.Errorf("document probe closed before completion")
	}
}
