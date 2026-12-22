package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/localmodels/features"
	"github.com/sailry/sailry-harness/internal/shipped"
)

func TestAllGroups(t *testing.T) {
	for platform := range triples {
		goos, _, _ := strings.Cut(platform, "/")
		for _, host := range []bool{true, false} {
			want := onnx | llama | helper | python | turso
			if !host {
				want |= speech | capture
			}
			if goos == "windows" {
				want |= windowsCRT
			}
			got, err := selectGroups("all", host, goos)
			if err != nil || got != want {
				t.Errorf("%s, host=%t: got %b, %v, want %b", platform, host, got, err, want)
			}
		}
	}
}

func TestSelectGroups(t *testing.T) {
	for _, tc := range []struct {
		input, goos string
		host        bool
		want        assetGroups
	}{
		{"none", "windows", false, 0},
		{"speech", "linux", false, onnx | speech},
		{"onnx", "linux", false, onnx},
		{"python, helper", "windows", false, python | helper},
		{"llama,turso", "windows", false, llama | turso | windowsCRT},
	} {
		got, err := selectGroups(tc.input, tc.host, tc.goos)
		if err != nil || got != tc.want {
			t.Errorf("%+v: got %b, %v", tc, got, err)
		}
	}
	for _, value := range []string{"", "unknown", "onnx,", "none,helper", "speech", "onnx,capture"} {
		if _, err := selectGroups(value, true, "linux"); err == nil {
			t.Errorf("accepted invalid -host -groups %q", value)
		}
	}
}

func TestSelectiveStageAndSeal(t *testing.T) {
	// No locks or network are needed to package a local, Turso-only build.
	t.Chdir(t.TempDir())
	run := &stage{goos: "linux", triple: triples["linux/amd64"], output: t.TempDir()}
	name := tursoLibrary(run.goos)
	for _, existing := range []string{name, captureLibrary(run.goos)} {
		if err := os.WriteFile(filepath.Join(run.output, existing), []byte("local"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := run.stageGroups(turso, ""); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(run.shipped, []string{name}) || len(run.missing) > 0 {
		t.Fatalf("shipped %q, missing %q", run.shipped, run.missing)
	}
	if err := run.seal(run.output, "linux/amd64", turso, "", ""); err != nil {
		t.Fatal(err)
	}
	seal, err := shipped.Read(run.output, "linux/amd64")
	if err != nil {
		t.Fatal(err)
	}
	if len(seal.Files) != 1 || seal.Check(run.output, name) != nil {
		t.Fatalf("unexpected seal: %+v", seal)
	}
	if _, err := os.Stat(filepath.Join(run.output, captureLibrary(run.goos))); err != nil {
		t.Fatalf("unselected local file changed: %v", err)
	}
}

func TestStandaloneHostSealsOptionalTerminal(t *testing.T) {
	for goos, library := range map[string]string{"linux": "libghostty-vt.so", "darwin": "libghostty-vt.dylib"} {
		run := &stage{goos: goos, host: true, output: t.TempDir()}
		target := goos + "/amd64"
		for _, name := range []string{tursoLibrary(goos), library} {
			if err := os.WriteFile(filepath.Join(run.output, name), []byte("fixture"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := run.seal(run.output, target, turso, "", ""); err != nil {
				t.Fatal(err)
			}
			seal, err := shipped.Read(run.output, target)
			if err != nil {
				t.Fatal(err)
			}
			if _, listed := seal.File(library); listed != (name == library) || seal.Check(run.output, name) != nil {
				t.Fatalf("unexpected %s Host seal after staging %s: %+v", goos, name, seal)
			}
		}
	}
}

func TestSpeechSelectionMatchesSeal(t *testing.T) {
	t.Chdir("../..")
	run := &stage{goos: "linux", triple: triples["linux/amd64"], output: t.TempDir()}
	_, asset, err := run.load("native/onnxruntime.lock.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range asset.Files {
		if file.Role != "speech" {
			if err := os.WriteFile(filepath.Join(run.output, file.Name), []byte("onnx"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := run.seal(run.output, "linux/amd64", onnx, "", ""); err != nil {
		t.Fatal(err)
	}
	if err := run.seal(run.output, "linux/amd64", onnx|speech, "", ""); err == nil {
		t.Fatal("accepted a speech package without the speech library")
	}
}

func TestProfileGroups(t *testing.T) {
	for platform := range triples {
		goos, _, _ := strings.Cut(platform, "/")
		for _, host := range []bool{true, false} {
			want := helper | python | turso
			if !host && features.Capture {
				want |= capture
			}
			if features.ONNX {
				want |= onnx
			}
			if !host && features.Speech {
				want |= speech
			}
			if features.Decision {
				want |= llama
			}
			if goos == "windows" {
				want |= windowsCRT
			}
			got, err := profileGroups("default", "", host, goos)
			if err != nil || got != want {
				t.Fatalf("%s host=%t: got %b, %v, want %b", platform, host, got, err, want)
			}
			got, err = profileGroups("default", "onnx,decision", host, goos)
			if err != nil || got != want&^(onnx|speech|llama) {
				t.Fatalf("excluded inference assets: %b %v", got, err)
			}
		}
	}
	if _, err := profileGroups("all", "onnx", false, "linux"); err == nil {
		t.Fatal("accepted conflicting asset selections")
	}
}

func TestDesktopStagingRestoresPriorResources(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("desktop packaging requires bash")
	}
	root := t.TempDir()
	resources := filepath.Join(root, "Desktop Resources", "darwin-arm64")
	if err := os.MkdirAll(resources, 0700); err != nil {
		t.Fatal(err)
	}
	previous := filepath.Join(resources, "old.gguf")
	if err := os.WriteFile(previous, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"0", "4"} {
		cmd := exec.CommandContext(t.Context(), bash, "-euc", `
source ../desktop-resources.sh
package_root=$1
resources=$2
prepare_desktop_resources
trap restore_desktop_resources EXIT
test ! -e "$resources"
mkdir -p "$resources"
touch "$resources/new.dylib"
exit "$3"
`, "package", root, resources, status)
		output, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || (status == "0" && err != nil) || (status == "4" && cmd.ProcessState.ExitCode() != 4) {
			t.Fatalf("staging %s: %v %s", status, err, output)
		}
		if data, err := os.ReadFile(previous); err != nil || string(data) != "fixture" {
			t.Fatalf("original resource not restored: %v", err)
		}
		if _, err := os.Stat(filepath.Join(resources, "new.dylib")); !os.IsNotExist(err) {
			t.Fatal("temporary package leaked into existing resources")
		}
	}
}
