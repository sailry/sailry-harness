package model

import (
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestACPInlineFailure(t *testing.T) {
	t.Parallel()

	t.Run("classifies agy account disabled banner as non-retryable Authentication", func(t *testing.T) {
		banner := "⚠ This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product. Submit Appeal: https://antigravity.google/appeal"
		failure := acpInlineFailure("agy", banner, "", []string{"Agent execution terminated due to error."}, true)
		if failure == nil {
			t.Fatal("expected Authentication failure, got nil")
		}
		if failure.Kind != Authentication {
			t.Fatalf("failure.Kind = %q, want %q", failure.Kind, Authentication)
		}
		if failure.UpstreamClass() != UpstreamErrorForbidden {
			t.Fatalf("failure.UpstreamClass() = %q, want %q", failure.UpstreamClass(), UpstreamErrorForbidden)
		}
		if failure.forbidden {
			t.Fatal("account-disabled banner must not set retryable forbidden flag")
		}
		if failure.Message != banner {
			t.Fatalf("failure.Message = %q, want full banner %q", failure.Message, banner)
		}
	})

	t.Run("classifies agy rate limit banner as RateLimited", func(t *testing.T) {
		banner := "⚠ Rate limit exceeded. Please try again later."
		failure := acpInlineFailure("agy", banner, "", nil, true)
		if failure == nil || failure.Kind != RateLimited || failure.UpstreamClass() != UpstreamErrorRateLimit {
			t.Fatalf("failure = %+v, want RateLimited", failure)
		}
	})

	t.Run("does not false-positive on normal prose discussing Terms of Service", func(t *testing.T) {
		prose := "Users sometimes see 'This service has been disabled in this account for violation of Terms of Service. Please submit an appeal to continue using this product.' when an account is restricted."
		if failure := acpInlineFailure("agy", prose, "", []string{"Agent execution terminated due to error."}, true); failure != nil {
			t.Fatalf("unexpected failure for normal prose: %+v", failure)
		}
	})

	t.Run("does not misclassify warning summary after reasoning", func(t *testing.T) {
		banner := "⚠ Rate limit exceeded in upstream test log."
		if failure := acpInlineFailure("agy", banner, "", nil, false); failure != nil {
			t.Fatalf("unexpected failure when allowBanner=false (reasoning turn): %+v", failure)
		}
	})

	t.Run("still matches declared failure markers when tool calls exist", func(t *testing.T) {
		failure := acpInlineFailure("agy", "Agent execution terminated due to error.", "exit 1", []string{"Agent execution terminated due to error."}, false)
		if failure == nil || failure.Kind != Unavailable || !strings.Contains(failure.Message, "exit 1") {
			t.Fatalf("failure = %+v, want Unavailable with diagnostic", failure)
		}
	})
}

func TestACPMalformedAndSlotEviction(t *testing.T) {
	t.Parallel()

	mal := &acpMalformed{index: 1, reason: "missing closing tag"}
	if !strings.Contains(mal.Error(), "missing closing tag") {
		t.Fatalf("acpMalformed.Error() = %q", mal.Error())
	}

	agent := &acpAgent{slots: map[protocol.SessionID]*acpSlot{}}
	var owners []protocol.SessionID
	for i := range acpSlotCapacity + 2 {
		owner := protocol.NewSessionID()
		owners = append(owners, owner)
		slot, evicted := agent.take(owner)
		slot.session = "sess-" + string(rune('a'+i))
		agent.give(slot)
		if i >= acpSlotCapacity && len(evicted) == 0 {
			t.Fatalf("expected LRU eviction once exceeding capacity %d (step %d)", acpSlotCapacity, i)
		}
	}
	if !agent.holds(owners[len(owners)-1]) {
		t.Fatal("expected most recently used session to remain held")
	}
	if agent.holds(owners[0]) {
		t.Fatal("expected oldest idle session to be evicted")
	}
}
