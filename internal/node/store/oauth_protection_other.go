//go:build (!darwin && !linux && !windows) || ios || android

package store

import (
	"context"
	"crypto/cipher"
)

func platformGrantKey(context.Context, string, bool) (cipher.AEAD, error) {
	return nil, errGrantProtection
}
