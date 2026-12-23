package pages

import (
	"encoding/json"
	"time"

	"dogwallet/internal/infra"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/theme"

	"dogwallet/internal/ui/components"

	mygo "github.com/egoist/mygo/ui"
)

const userPrefsCacheKey = "system:user_preferences"

type UserPreferences struct {
	Theme           theme.ThemeID `json:"theme"`
	Language        i18n.LangCode `json:"language"`
	AutoLockMinutes int           `json:"auto_lock_minutes"`
	HideBalance     bool          `json:"hide_balance"`
}

func LoadUserPreferences(cache *infra.CacheDB) UserPreferences {
	return LoadUserPreferencesWithDefaults(cache, UserPreferences{
		Theme:           theme.ThemeDarkSlate,
		Language:        i18n.LangZhCN,
		AutoLockMinutes: 5,
	})
}

// LoadUserPreferencesWithDefaults loads persisted preferences from cache, falling back to defaults for unset values.
func LoadUserPreferencesWithDefaults(cache *infra.CacheDB, defaults UserPreferences) UserPreferences {
	prefs := defaults
	if prefs.Language == "" {
		prefs.Language = i18n.LangZhCN
	}
	if prefs.AutoLockMinutes <= 0 || prefs.AutoLockMinutes > 60 {
		prefs.AutoLockMinutes = 5
	}
	if raw, ok := cache.Get(userPrefsCacheKey); ok {
		saved := prefs
		if json.Unmarshal([]byte(raw), &saved) == nil {
			if saved.AutoLockMinutes <= 0 || saved.AutoLockMinutes > 60 {
				saved.AutoLockMinutes = prefs.AutoLockMinutes
			}
			prefs = saved
		}
	}
	prefs.Theme = theme.Normalize(prefs.Theme)
	return prefs
}

func SaveUserPreferences(cache *infra.CacheDB, prefs UserPreferences) {
	if raw, err := json.Marshal(prefs); err == nil {
		cache.Set(userPrefsCacheKey, string(raw), 100*365*24*time.Hour)
	}
}

func RenderSettingsPage(ctx *mygo.Context, cache *infra.CacheDB, themeMgr *theme.Manager, loc *i18n.Localizer, prefs *UserPreferences, onBack func()) {
	components.Header(ctx, loc.T("nav.settings"), onBack)
	components.Card(ctx, func() {
		components.Heading(ctx, loc.T("settings.theme"))
		for _, pal := range themeMgr.AllThemes() {
			components.Line(ctx, func() {
				components.Swatch(ctx, pal.Background)
				components.Swatch(ctx, pal.Surface)
				components.Swatch(ctx, pal.Primary)
				label := loc.T(pal.NameKey)
				if pal.ID == themeMgr.Current().ID {
					label = "✓  " + label
				}
				components.Segment(ctx, label, pal.ID == themeMgr.Current().ID, func() {
					if themeMgr.SetTheme(pal.ID) {
						prefs.Theme = pal.ID
						SaveUserPreferences(cache, *prefs)
					}
				})
			})
		}
	})
	components.Card(ctx, func() {
		components.Heading(ctx, loc.T("settings.language"))
		components.Line(ctx, func() {
			for _, o := range i18n.SupportedLanguages {
				components.Segment(ctx, o.Label, prefs.Language == o.Code, func() {
					if loc.SetLang(o.Code) {
						prefs.Language = o.Code
						SaveUserPreferences(cache, *prefs)
					}
				})
			}
		})
	})
}
