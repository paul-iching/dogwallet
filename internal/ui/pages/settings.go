package pages

import (
	"encoding/json"
	"time"

	"dogwallet/internal/infra"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/theme"

	"github.com/egoist/mygo"
	"github.com/lobehub/lobe-mygo/components"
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
		Theme:           theme.ThemeForestNeon,
		Language:        i18n.LangZhCN,
		AutoLockMinutes: 5,
	})
}

// LoadUserPreferencesWithDefaults loads persisted preferences from cache, falling back to defaults for unset values.
func LoadUserPreferencesWithDefaults(cache *infra.CacheDB, defaults UserPreferences) UserPreferences {
	prefs := defaults
	if prefs.Theme == "" {
		prefs.Theme = theme.ThemeForestNeon
	}
	if prefs.Language == "" {
		prefs.Language = i18n.LangZhCN
	}
	if prefs.AutoLockMinutes <= 0 {
		prefs.AutoLockMinutes = 5
	}
	if raw, ok := cache.Get(userPrefsCacheKey); ok {
		_ = json.Unmarshal([]byte(raw), &prefs)
	}
	return prefs
}

func SaveUserPreferences(cache *infra.CacheDB, prefs UserPreferences) {
	if raw, err := json.Marshal(prefs); err == nil {
		cache.Set(userPrefsCacheKey, string(raw), 100*365*24*time.Hour)
	}
}

func RenderSettingsPage(ctx *mygo.Context, cache *infra.CacheDB, themeMgr *theme.Manager, loc *i18n.Localizer, prefs *UserPreferences, onBack func()) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.Button(ctx, "←", onBack)
			components.Title(ctx, loc.T("nav.settings"))
		})
		components.Card(ctx, func() {
			components.Text(ctx, loc.T("settings.theme"))
			components.Row(ctx, func() {
				for _, p := range themeMgr.AllThemes() {
					pal := p
					components.Button(ctx, loc.T(pal.NameKey), func() {
						if themeMgr.SetTheme(pal.ID) {
							prefs.Theme = pal.ID
							SaveUserPreferences(cache, *prefs)
							ctx.RequestRender()
						}
					})
				}
			})
		})
		components.Card(ctx, func() {
			components.Text(ctx, loc.T("settings.language"))
			components.Row(ctx, func() {
				for _, opt := range i18n.SupportedLanguages {
					o := opt
					components.Button(ctx, o.Label, func() {
						if loc.SetLang(o.Code) {
							prefs.Language = o.Code
							SaveUserPreferences(cache, *prefs)
							ctx.RequestRender()
						}
					})
				}
			})
		})
	})
}
