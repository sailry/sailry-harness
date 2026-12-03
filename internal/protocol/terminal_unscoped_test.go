package protocol

import (
	"encoding/json"
	"testing"
)

func TestUnscopedTerminalCommandRoundTrip(t *testing.T) {
	t.Parallel()

	appearance := DefaultTerminalAppearance()
	appearance.ColorScheme = TerminalColorSchemeDark
	launchCmd := Command{
		Kind: "create_terminal",
		Data: TerminalLaunch{
			Worktree:   WorktreeID{},
			Access:     ProcessAccessUnrestricted,
			Viewport:   TerminalViewport{Columns: 80, Rows: 24, PixelWidth: 640, PixelHeight: 480},
			Appearance: appearance,
		},
	}
	encoded, err := json.Marshal(launchCmd)
	if err != nil {
		t.Fatalf("marshal create_terminal: %v", err)
	}
	var decodedLaunch Command
	if err := json.Unmarshal(encoded, &decodedLaunch); err != nil {
		t.Fatalf("unmarshal unscoped create_terminal: %v", err)
	}
	launch, ok := decodedLaunch.Data.(*TerminalLaunch)
	if !ok || launch.Worktree != (WorktreeID{}) || launch.Access != ProcessAccessUnrestricted {
		t.Fatalf("unexpected decoded create_terminal: %#v", decodedLaunch)
	}

	termID := NewTerminalID()
	closeCmd := Command{
		Kind: "close_terminal",
		Data: CommandCloseTerminalPayload{
			Worktree: WorktreeID{},
			Terminal: termID,
		},
	}
	encodedClose, err := json.Marshal(closeCmd)
	if err != nil {
		t.Fatalf("marshal close_terminal: %v", err)
	}
	var decodedClose Command
	if err := json.Unmarshal(encodedClose, &decodedClose); err != nil {
		t.Fatalf("unmarshal unscoped close_terminal: %v", err)
	}
	closed, ok := decodedClose.Data.(*CommandCloseTerminalPayload)
	if !ok || closed.Worktree != (WorktreeID{}) || closed.Terminal != termID {
		t.Fatalf("unexpected decoded close_terminal: %#v", decodedClose)
	}

	// Malformed worktree IDs are still rejected.
	var bad TerminalLaunch
	if err := json.Unmarshal([]byte(`{"worktree":"not-a-uuid","access":"unrestricted","viewport":{"columns":80,"rows":24,"pixel_width":640,"pixel_height":480},"appearance":{"foreground":{"red":0,"green":0,"blue":0},"background":{"red":0,"green":0,"blue":0},"palette":[{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0},{"red":0,"green":0,"blue":0}],"color_scheme":"dark"}}`), &bad); err == nil {
		t.Fatal("expected malformed worktree to fail decode")
	}
}
