package files

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestStorageExcludesCaseVariantAndSymlinkProfile(t *testing.T) {
	base := t.TempDir()
	profile := filepath.Join(base, ".sailry")
	if err := os.MkdirAll(filepath.Join(profile, "storage"), 0o700); err != nil {
		t.Fatal(err)
	}
	tr := &Transfers{profile: profile}

	if !tr.storage(base, ".sailry/storage/node.db") {
		t.Fatal("exact profile path must be detected as storage")
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		if !tr.storage(base, ".SAILRY/storage/node.db") {
			t.Fatal("case-variant profile path bypassed storage exclusion")
		}
	}
	linkDir := filepath.Join(base, "alias-profile")
	if err := os.Symlink(profile, linkDir); err == nil {
		if !tr.storage(base, "alias-profile/storage/node.db") {
			t.Fatal("symlinked profile path bypassed storage exclusion")
		}
	}
}

func TestIsHomeOrAncestorCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "alice")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if !isHomeOrAncestor(home, home) {
		t.Fatal("exact home path must be protected")
	}
	if !isHomeOrAncestor(dir, home) {
		t.Fatal("home ancestor must be protected")
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		upper := filepath.Join(dir, strings.ToUpper("alice"))
		if !isHomeOrAncestor(upper, home) {
			t.Fatal("case-variant home path bypassed protection")
		}
	}
	sibling := filepath.Join(dir, "bob")
	if isHomeOrAncestor(sibling, home) {
		t.Fatal("sibling path must not be treated as home or ancestor")
	}
}

func TestTransfersReserveCapsActiveEntries(t *testing.T) {
	tr := NewTransfers(t.TempDir())
	defer tr.Close()
	var caller protocol.NodeID
	for i := 0; i < maxActiveTransfers; i++ {
		if _, err := tr.reserve(caller, "", &transferEntry{}); err != nil {
			t.Fatalf("reserve %d failed unexpectedly: %v", i, err)
		}
	}
	_, err := tr.reserve(caller, "", &transferEntry{})
	if err == nil {
		t.Fatal("expected busy error once maxActiveTransfers is reached")
	}
	fault, ok := err.(*protocol.Fault)
	if !ok || fault.Code != protocol.ErrorCodeBusy {
		t.Fatalf("err = %v, want ErrorCodeBusy", err)
	}
}
