package theme

import "testing"

func TestNormalizeDropsForestNeon(t *testing.T) {
	if Normalize("forest_neon") != ThemeDarkSlate {
		t.Fatal("forest_neon must map to dark_slate")
	}
	m := NewManager("forest_neon")
	if m.Current().ID != ThemeDarkSlate {
		t.Fatalf("got %s", m.Current().ID)
	}
	if len(m.AllThemes()) != 2 {
		t.Fatalf("expected two themes, got %d", len(m.AllThemes()))
	}
}
