package pages

import (
	"testing"

	"dogwallet/internal/infra"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/theme"
)

func TestThemePreferences(t *testing.T) {
	cache, err := infra.NewCacheDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := LoadUserPreferences(cache).Theme; got != theme.ThemeDarkSlate {
		t.Fatalf("default theme %q", got)
	}
	old := UserPreferences{Theme: "forest_neon", Language: i18n.LangZhTW, AutoLockMinutes: 15, HideBalance: true}
	SaveUserPreferences(cache, old)
	want := old
	want.Theme = theme.ThemeDarkSlate
	if got := LoadUserPreferences(cache); got != want {
		t.Fatalf("unexpected fallback %+v", got)
	}
	mgr := theme.NewManager(old.Theme)
	choices := mgr.AllThemes()
	if mgr.Current().ID != want.Theme || mgr.SetTheme(old.Theme) || len(choices) != 2 || choices[0].ID != theme.ThemeDarkSlate || choices[1].ID != theme.ThemeLightClean {
		t.Fatal("unexpected theme choices")
	}
	want.Theme = theme.ThemeLightClean
	SaveUserPreferences(cache, want)
	if got := LoadUserPreferences(cache); got != want {
		t.Fatalf("light preference lost %+v", got)
	}
}
