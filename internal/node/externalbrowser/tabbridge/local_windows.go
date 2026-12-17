package tabbridge

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"sync"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func pipeName(code string) string {
	sum := sha256.Sum256([]byte(code))
	return `\\.\pipe\sailry-tab-` + hex.EncodeToString(sum[:16])
}

func listenLocal(code string) (net.Listener, func(), error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, nil, err
	}
	// go-winio rejects remote clients. Restrict the pipe to this user too.
	l, err := winio.ListenPipe(pipeName(code), &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + user.User.Sid.String() + ")",
	})
	if err != nil {
		return nil, nil, err
	}
	return l, sync.OnceFunc(func() { _ = l.Close() }), nil
}

func dialLocal(code string) (net.Conn, error) {
	timeout := 3 * time.Second
	return winio.DialPipe(pipeName(code), &timeout)
}
