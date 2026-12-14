//go:build integration && darwin

package computer

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// Opt in with SAILRY_TEST_MIRROR=1 and SAILRY_HELPERS_DIR pointing at the
// packaged helpers. Never enumerate windows or fall back to the display.
func TestMirrorStaticHelper(t *testing.T) {
	if os.Getenv("SAILRY_TEST_MIRROR") != "1" || os.Getenv("SAILRY_HELPERS_DIR") == "" {
		t.Skip("requires an explicitly selected helper and local window server")
	}
	path, err := Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	inv := Invocation{Command: path, Directory: dir, Environment: []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=/usr/bin:/bin"}}
	body, err := diagnose(t.Context(), inv, false)
	if err != nil {
		t.Fatal(err)
	}
	screen, access, err := parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if screen == nil || !*screen || access == nil || !*access {
		t.Skip("helper is not already authorized")
	}
	const source = `import AppKit
let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let window = NSWindow(contentRect: NSRect(x: 20, y: 20, width: 640, height: 360), styleMask: [.borderless], backing: .buffered, defer: false)
window.backgroundColor = .blue
window.hasShadow = false
window.orderBack(nil)
window.display()
print(window.windowNumber)
fflush(stdout)
DispatchQueue.global().async {
    guard readLine() == "change" else { exit(0) }
    DispatchQueue.main.async {
        window.backgroundColor = .red
        window.display()
        print("changed")
        fflush(stdout)
    }
}
Timer.scheduledTimer(withTimeInterval: 60, repeats: false) { _ in exit(0) }
app.run()`
	src, bin := filepath.Join(dir, "fixture.swift"), filepath.Join(dir, "MirrorFixture")
	if err := os.WriteFile(src, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.CommandContext(t.Context(), "/usr/bin/swiftc", src, "-o", bin).CombinedOutput(); err != nil {
		t.Fatalf("compile window: %v: %s", err, output)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Env = inv.Environment
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	lines := bufio.NewScanner(pipe)
	if !lines.Scan() {
		t.Fatal("missing fixture window")
	}
	id, err := strconv.Atoi(lines.Text())
	if err != nil || id <= 0 {
		t.Fatal("invalid fixture window")
	}
	time.Sleep(500 * time.Millisecond)
	var m Mirror
	var helperTime time.Duration
	m.run = func(ctx context.Context, inv Invocation, args []string, limit int64) ([]byte, bool, error) {
		start := time.Now()
		body, ok, err := executeBounded(ctx, inv, args, false, limit)
		helperTime = time.Since(start)
		return body, ok, err
	}
	var previous CaptureKey
	const change = 6
	var hits int
	for i := range change + 1 {
		if i == change {
			if _, err := input.Write([]byte("change\n")); err != nil || !lines.Scan() || lines.Text() != "changed" {
				t.Fatal("could not change fixture")
			}
			time.Sleep(200 * time.Millisecond)
		}
		start := time.Now()
		frame, err := m.CaptureWindowSince(ctx, inv, "w-"+strconv.Itoa(id), "", previous)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("helper=%s total=%s unchanged=%t", helperTime, time.Since(start), frame.Unchanged)
		if frame.Unchanged {
			if i == 0 || i == change || frame.Image != nil {
				t.Fatal("incorrect unchanged result")
			}
			hits++
		} else {
			bounds := frame.Image.Bounds()
			r, g, b, _ := frame.Image.At(bounds.Dx()/2, bounds.Dy()/2).RGBA()
			if i == change {
				r, b = b, r
			}
			// Allow color management (e.g. sRGB red rendered in Display P3).
			if b < 45000 || b < 2*max(r, g) {
				t.Fatal("unexpected fixture color")
			}
		}
		previous = frame.Key
	}
	t.Logf("static hits=%d/%d", hits, change-1)
}
