package preferences

import "testing"

func TestWelcomeCardValid(t *testing.T) {
	for _, card := range []WelcomeCard{{Title: "Library", Navigate: "studio#library"}, {Title: "Draft", FillPrompt: "write"}} {
		if !card.Valid() {
			t.Fatalf("valid card rejected: %+v", card)
		}
	}
	for _, invalid := range []WelcomeCard{{Title: "A"}, {Title: "A", FillPrompt: "write", Navigate: "studio"}, {Title: "A", Navigate: "#tab"}, {Title: "A", Navigate: "page#"}, {Title: "A", FillPrompt: " "}} {
		if invalid.Valid() {
			t.Fatalf("invalid card accepted: %+v", invalid)
		}
	}
}
