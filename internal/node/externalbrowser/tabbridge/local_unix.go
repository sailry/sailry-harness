//go:build !windows

package tabbridge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Use a short, fixed root instead of TMPDIR: the browser and Node can inherit
// different launch environments and Darwin limits Unix socket path length.
func directory(code string) string {
	sum := sha256.Sum256([]byte(code))
	return filepath.Join("/tmp", "sailry-tab-"+hex.EncodeToString(sum[:16]))
}

func listenLocal(code string) (net.Listener, func(), error) {
	dir := directory(code)
	if err := os.Mkdir(dir, 0700); err != nil {
		return nil, nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "port"), Net: "unix"})
	if err != nil {
		_ = os.Remove(dir)
		return nil, nil, err
	}
	cleanup := sync.OnceFunc(func() {
		_ = listener.Close()
		_ = os.Remove(dir)
	})
	return listener, cleanup, nil
}

func dialLocal(code string) (net.Conn, error) {
	dir := directory(code)
	if !privateDirectory(dir) {
		return nil, errors.New("missing private rendezvous")
	}
	return net.DialTimeout("unix", filepath.Join(dir, "port"), 3*time.Second)
}
