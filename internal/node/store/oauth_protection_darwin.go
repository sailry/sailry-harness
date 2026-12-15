//go:build darwin && !ios

package store

import (
	"context"
	"crypto/cipher"
	"crypto/rand"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Keep the random profile key in the login Keychain. Tokens never enter
// command arguments or process environment, even with CGO disabled.
func platformGrantKey(_ context.Context, profile string, create bool) (cipher.AEAD, error) {
	const service = "Sailry provider grants"
	const notFound, duplicate = -25300, -25299
	lib, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, err
	}
	defer purego.Dlclose(lib)
	var find func(uintptr, uint32, string, uint32, string, *uint32, *unsafe.Pointer, uintptr) int32
	var add func(uintptr, uint32, string, uint32, string, uint32, *byte, uintptr) int32
	var free func(uintptr, unsafe.Pointer) int32
	purego.RegisterLibFunc(&find, lib, "SecKeychainFindGenericPassword")
	purego.RegisterLibFunc(&add, lib, "SecKeychainAddGenericPassword")
	purego.RegisterLibFunc(&free, lib, "SecKeychainItemFreeContent")
	for {
		var n uint32
		var ptr unsafe.Pointer
		status := find(0, uint32(len(service)), service, uint32(len(profile)), profile, &n, &ptr, 0)
		if status == 0 && ptr != nil {
			defer free(0, ptr)
			if n != 32 {
				return nil, errGrantProtection
			}
			return grantAEAD(append([]byte(nil), unsafe.Slice((*byte)(ptr), 32)...))
		}
		if status != notFound || !create {
			return nil, errGrantProtection
		}
		key := make([]byte, 32)
		rand.Read(key)
		status = add(0, uint32(len(service)), service, uint32(len(profile)), profile, 32, &key[0], 0)
		if status == 0 {
			return grantAEAD(key)
		}
		clear(key)
		if status != duplicate {
			return nil, errGrantProtection
		}
		create = false
	}
}
