package theme

import "testing"

func TestDefaultLightSidebarHoverIsSubtleAndNeutral(t *testing.T) {
	p := Look("", false)
	if hover := p.SidebarItem(false, true); hover != p.Tokens.FillTertiary || hover.A == 0 || hover.A >= p.Tokens.FillSecondary.A {
		t.Fatalf("unexpected sidebar hover: %v", hover)
	}
	if p.SidebarItem(true, true) != p.SidebarItem(true, false) {
		t.Fatal("hover changed selected accent")
	}
}
