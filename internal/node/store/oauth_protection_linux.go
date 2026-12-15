//go:build linux && !android

package store

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"os"
	"os/exec"
	"time"
)

// Use Secret Service through its system client. Pass key material only via
// standard streams. A headless host must not fall back to an unprotected file.
func platformGrantKey(ctx context.Context, profile string, create bool) (cipher.AEAD, error) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" && os.Getenv("XDG_RUNTIME_DIR") == "" {
		return nil, errGrantProtection
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	const tool = "/usr/bin/secret-tool"
	attrs := []string{"service", "sailry-provider-grants", "profile", profile}
	lookup := exec.CommandContext(ctx, tool, append([]string{"lookup"}, attrs...)...)
	var diagnostic bytes.Buffer
	lookup.Stderr = &diagnostic
	text, err := lookup.Output()
	defer clear(text)
	if err == nil {
		key, err := base64.RawStdEncoding.AppendDecode(nil, bytes.TrimSpace(text))
		if err != nil {
			return nil, errGrantProtection
		}
		return grantAEAD(key)
	}
	if !create || lookup.ProcessState == nil || lookup.ProcessState.ExitCode() != 1 || diagnostic.Len() != 0 {
		return nil, errGrantProtection
	}
	key := make([]byte, 32)
	defer clear(key)
	rand.Read(key)
	encoded := base64.RawStdEncoding.AppendEncode(nil, key)
	defer clear(encoded)
	save := exec.CommandContext(ctx, tool, append([]string{"store", "--label=Sailry provider grants"}, attrs...)...)
	save.Stdin = bytes.NewReader(encoded)
	if err := save.Run(); err != nil {
		return nil, errGrantProtection
	}
	return grantAEAD(key)
}
