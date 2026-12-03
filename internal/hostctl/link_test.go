package hostctl

import (
	"bufio"
	"bytes"
	"strings"
	"testing"
)

func TestExecutorPairingCLIRequiresADesktopCode(t *testing.T) {
	profile := t.TempDir()
	for _, args := range [][]string{{"--data-dir", profile, "123456"}, {"123456", "--data-dir", profile}} {
		err := RunLink(t.Context(), args, nil, false, &bytes.Buffer{}, &bytes.Buffer{})
		if err == nil || err.Error() != "executor is not running" {
			t.Fatalf("valid desktop code did not reach the executor: %v", err)
		}
	}
	var output bytes.Buffer
	err := RunLink(t.Context(), []string{"--data-dir", profile}, bufio.NewReader(strings.NewReader("1234x6\n")), true, &output, &output)
	if err == nil || !strings.Contains(err.Error(), "six-digit") || !strings.Contains(output.String(), "from your desktop") {
		t.Fatalf("invalid code: %v, %q", err, output.String())
	}
}
