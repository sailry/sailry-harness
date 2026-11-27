package preferences

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWelcomeCardPreferenceRoundTrip(t *testing.T) {
	d := Default()
	defaults, err := json.Marshal(d)
	if err != nil || strings.Contains(string(defaults), "welcome_cards") {
		t.Fatalf("legacy preferences acquired defaults: %v", err)
	}
	card := WelcomeCard{Title: "Library", Navigate: "studio#library"}
	d.WelcomeCards = map[int]WelcomeCard{3: card}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var reopened Data
	if err = json.Unmarshal(b, &reopened); err != nil || reopened.WelcomeCards[3] != card {
		t.Fatalf("reopened %+v: %v", reopened.WelcomeCards, err)
	}
	for _, invalid := range []WelcomeCard{{Title: "A"}, {Title: "A", FillPrompt: "write", Navigate: "studio"}, {Title: "A", Navigate: "#tab"}, {Title: "A", Navigate: "page#"}, {Title: "A", FillPrompt: " "}} {
		d.WelcomeCards[3] = invalid
		if d.Validate() == nil {
			t.Fatalf("invalid card accepted: %+v", invalid)
		}
	}
	d.WelcomeCards = map[int]WelcomeCard{4: card}
	if d.Validate() == nil {
		t.Fatal("fifth card accepted")
	}
}
