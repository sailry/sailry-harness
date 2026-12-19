// Package tabbridge connects a single browser native messaging host to a pending
// conversation. There is no persistent endpoint or network listener.
package tabbridge

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"regexp"
	"sync"
	"time"
)

const (
	Origin            = "chrome-extension://dkhhgkhbbkaofdlpmiekalbcolkibadp/"
	ChromeStoreOrigin = "chrome-extension://eammlaihojbccpgdlapebjilbijfcfmj/"
	EdgeStoreID       = "dhfflhebjclegfiihfcndifgiblolpbl"
	EdgeStoreOrigin   = "chrome-extension://" + EdgeStoreID + "/"
	PairTimeout       = 2 * time.Minute
	GrantTimeout      = 10 * time.Minute
	BackgroundTimeout = 2 * time.Hour
	maxBytes          = 512 << 10
)

var validCode = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Chromium prefixes JSON with a native-endian uint32 length. Apply the same
// bounds at both ends, before allocating, including on the local socket.
func Read(r io.Reader, v any) error {
	return readFrame(r, v, maxBytes)
}

// Only a requested screenshot or PDF may exceed the normal frame size.
// Allow a 20 MiB base64-encoded artifact plus the JSON envelope.
func ReadCapture(r io.Reader, v any) error { return readFrame(r, v, 28<<20) }

func readFrame(r io.Reader, v any, limit uint32) error {
	var n uint32
	if err := binary.Read(r, binary.NativeEndian, &n); err != nil {
		return err
	}
	if n == 0 || n > limit {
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

// Listen accepts one connection. Both transports use the same one-shot timeout.
func Listen(code string, background bool) (net.Listener, func(), error) {
	if !validCode.MatchString(code) {
		return nil, nil, errors.New("invalid tab code")
	}
	listener, cleanup, err := listenLocal(code)
	if err != nil {
		return nil, nil, err
	}
	withdraw, err := announce(code, background)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	closeAll := sync.OnceFunc(func() { withdraw(); cleanup() })
	timer := time.AfterFunc(PairTimeout, closeAll)
	return listener, func() { timer.Stop(); closeAll() }, nil
}

// Host runs for exactly one connectNative port. Only the first browser frame
// can choose a rendezvous. EOF in either direction terminates the whole host.
func Host(origin string, input io.Reader, output io.Writer) error {
	if !allowedOrigin(origin) {
		return errors.New("unexpected extension")
	}
	var hello struct {
		Discover   bool   `json:"discover,omitempty"`
		Code       string `json:"code"`
		Control    bool   `json:"control"`
		Background bool   `json:"background,omitempty"`
	}
	if Read(input, &hello) != nil {
		return errors.New("invalid tab message")
	}
	if hello.Discover && hello.Code == "" && !hello.Control && !hello.Background {
		list, err := pending()
		if err != nil {
			return err
		}
		return Write(output, list)
	}
	if !validCode.MatchString(hello.Code) {
		return errors.New("invalid tab code")
	}
	conn, err := dialLocal(hello.Code)
	if err != nil {
		return err
	}
	defer conn.Close()
	duration := GrantTimeout
	if hello.Background {
		duration = BackgroundTimeout
	}
	if err := conn.SetDeadline(time.Now().Add(duration)); err != nil {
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
