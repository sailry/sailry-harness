package theme

import (
	"errors"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestInstallFailureOrigin(t *testing.T) {
	profile := NewProfile(t.TempDir())
	pkg := profileFixture(t, "coast", "0.1.0")
	changed := pkg
	changed.Digest = ""
	err := profile.Install(t.Context(), changed, nil)
	if InstallStage(err) != "verify_digest" {
		t.Fatalf("bad digest: %v", err)
	}
	var failure *installFailure
	if !errors.As(err, &failure) {
		t.Fatal("missing source trace")
	}
	frames := runtime.CallersFrames(failure.StackPCs())
	top, _ := frames.Next()
	if !strings.HasSuffix(top.Function, "(*Profile).Install") {
		t.Fatalf("unexpected source frame: %v", top)
	}
	if err = os.WriteFile(profile.Root, []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	err = profile.Install(t.Context(), pkg, nil)
	var cause *os.PathError
	if InstallStage(err) != "create_profile" || !errors.As(err, &cause) {
		t.Fatalf("profile creation lost cause: %v", err)
	}
}
