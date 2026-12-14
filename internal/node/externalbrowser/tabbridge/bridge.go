// Package tabbridge connects a single browser native messaging host to a pending
// conversation. There is no persistent endpoint, discovery or network listener.
package tabbridge

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

const (
	Origin       = "chrome-extension://dkhhgkhbbkaofdlpmiekalbcolkibadp/"
	PairTimeout  = 2 * time.Minute
	GrantTimeout = 10 * time.Minute
	maxBytes     = 512 << 10
)

var validCode = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Chromium prefixes JSON with a native-endian uint32 length. Apply the same
// bounds at both ends, before allocating, including on the local socket.
func Read(r io.Reader, v any) error {
	var n uint32
	if err := binary.Read(r, binary.NativeEndian, &n); err != nil {
		return err
	}
	if n == 0 || n > maxBytes {
		return errors.New("invalid tab message size")
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(r, data); err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func Write(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(data) > maxBytes {
		return errors.New("tab message too large")
	}
	if err := binary.Write(w, binary.NativeEndian, uint32(len(data))); err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// Use a short, fixed root instead of TMPDIR: the browser and Node can inherit
// different launch environments and Darwin limits Unix socket path length.
func directory(code string) string {
	sum := sha256.Sum256([]byte(code))
	return filepath.Join("/tmp", "sailry-tab-"+hex.EncodeToString(sum[:16]))
}

func Listen(code string) (*net.UnixListener, func(), error) {
	if !validCode.MatchString(code) {
		return nil, nil, errors.New("invalid tab code")
	}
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

// Host runs for exactly one connectNative port. Only the first browser frame
// can choose a rendezvous. EOF in either direction terminates the whole host.
func Host(origin string, input io.Reader, output io.Writer) error {
	if origin != Origin {
		return errors.New("unexpected extension")
	}
	var hello struct {
		Code    string `json:"code"`
		Control bool   `json:"control"`
	}
	if Read(input, &hello) != nil || !validCode.MatchString(hello.Code) {
		return errors.New("invalid tab code")
	}
	dir := directory(hello.Code)
	if !privateDirectory(dir) {
		return errors.New("missing private rendezvous")
	}
	conn, err := net.DialTimeout("unix", filepath.Join(dir, "port"), 3*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(GrantTimeout)); err != nil {
		return err
	}
	if err := Write(conn, hello); err != nil {
		return err
	}
	// Both endpoints enforce framing. Never write diagnostics to browser stdout.
	done := make(chan error, 2)
	go func() { _, err := io.Copy(conn, input); done <- err }()
	go func() { _, err := io.Copy(output, conn); done <- err }()
	return <-done
}
