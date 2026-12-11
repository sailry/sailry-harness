package hooks

import (
	"context"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func BenchmarkHooksVerifyStopAndFeedback(b *testing.B) {
	settings := protocol.HooksSettings{
		Enabled:   true,
		AfterTool: &protocol.HooksScript{Enabled: true, Command: "lint", TimeoutMs: 1000},
		TurnEnd:   &protocol.HooksScript{Enabled: true, Command: "verify", TimeoutMs: 1000},
	}
	longErr := strings.Repeat("诊断错误/error-line\n", 200)
	ctx := context.Background()
	noopClaim := func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64) error { return nil }
	noopFinish := func(context.Context, protocol.TurnID, protocol.HooksPhase, uint64, protocol.ProcessOutcome, error) error {
		return nil
	}

	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		calls := 0
		binding := New(Capture{
			Settings: settings,
			Admitted: true,
			Claim:    noopClaim,
			Finish:   noopFinish,
			Launch: func(_ context.Context, command string, _ uint64, _ map[string]string, _ string) (protocol.ProcessCompletion, error) {
				if command == "lint" {
					return protocol.ProcessCompletion{
						Outcome: protocol.ProcessOutcome{Kind: "exited", Data: BlockingExitCode},
						Stderr:  protocol.ProcessCapture{Text: longErr},
					}, nil
				}
				calls++
				if calls == 1 {
					return protocol.ProcessCompletion{
						Outcome: protocol.ProcessOutcome{Kind: "exited", Data: BlockingExitCode},
						Stderr:  protocol.ProcessCapture{Text: "FAIL TestAuth"},
					}, nil
				}
				return protocol.ProcessCompletion{Outcome: protocol.ProcessOutcome{Kind: "exited", Data: int32(0)}}, nil
			},
		})
		_ = binding.AfterWithFeedback(ctx, "edit_file", "c1", true)
		_, _ = binding.VerifyStop(ctx)
		_, _ = binding.VerifyStop(ctx)
		_ = binding.Complete(ctx, "completed")
	}
}
