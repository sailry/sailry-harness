//go:build sailry_no_computer

package computerlaunch

import "github.com/sailry/sailry-harness/internal/protocol"

// Reserve the helper token even in builds without the helper. It must never
// fall through to ordinary executable lookup.
const Token = "${SAILRY_COMPUTER_USE}"

func Trampoline()                      {}
func Executable() (string, error)      { return "", unavailable() }
func Session(map[string]string)        {}
func PrepareHome(string, string) error { return unavailable() }
func unavailable() error {
	return &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "computer helper is unavailable in this build"}
}
