package pages

import (
	"testing"

	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/theme"
)

func TestClampAutoLockMinutes(t *testing.T) {
	if ClampAutoLockMinutes(0) != 5 || ClampAutoLockMinutes(90) != 5 || ClampAutoLockMinutes(15) != 15 {
		t.Fatal("clamp")
	}
}

func TestLoadUserPreferencesClampsAutoLock(t *testing.T) {
	prefs := LoadUserPreferencesWithDefaults(nil, UserPreferences{
		Theme:           "forest_neon",
		Language:        i18n.LangZhCN,
		AutoLockMinutes: 90,
	})
	if prefs.AutoLockMinutes != 5 {
		t.Fatalf("got %d", prefs.AutoLockMinutes)
	}
	if prefs.Theme != theme.ThemeDarkSlate {
		t.Fatalf("theme %s", prefs.Theme)
	}
}
