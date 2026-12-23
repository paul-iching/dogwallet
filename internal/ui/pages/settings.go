package pages

import (
	"encoding/json"
	"fmt"
	"time"

	"dogwallet/internal/infra"
	"dogwallet/internal/ui/components"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/theme"

	"github.com/egoist/mygo/ui"
)

const userPrefsCacheKey = "system:user_preferences"

type UserPreferences struct {
	Theme           theme.ThemeID `json:"theme"`
	Language        i18n.LangCode `json:"language"`
	AutoLockMinutes int           `json:"auto_lock_minutes"`
	HideBalance     bool          `json:"hide_balance"`
	LastAccountID   string        `json:"last_account_id,omitempty"`
}

func LoadUserPreferences(cache *infra.CacheDB) UserPreferences {
	return LoadUserPreferencesWithDefaults(cache, UserPreferences{
		Theme:           theme.ThemeDarkSlate,
		Language:        i18n.LangZhCN,
		AutoLockMinutes: 5,
	})
}

func LoadUserPreferencesWithDefaults(cache *infra.CacheDB, defaults UserPreferences) UserPreferences {
	prefs := defaults
	prefs.Theme = theme.Normalize(prefs.Theme)
	if prefs.Language == "" {
		prefs.Language = i18n.LangZhCN
	}
	prefs.AutoLockMinutes = ClampAutoLockMinutes(prefs.AutoLockMinutes)
	if cache == nil {
		return prefs
	}
	if raw, ok := cache.Get(userPrefsCacheKey); ok {
		saved := prefs
		if json.Unmarshal([]byte(raw), &saved) == nil {
			saved.AutoLockMinutes = ClampAutoLockMinutes(saved.AutoLockMinutes)
			prefs = saved
		}
		prefs.Theme = theme.Normalize(prefs.Theme)
	}
	return prefs
}

func ClampAutoLockMinutes(m int) int {
	if m <= 0 || m > 60 {
		return 5
	}
	return m
}

func SaveUserPreferences(cache *infra.CacheDB, prefs UserPreferences) {
	if cache == nil {
		return
	}
	prefs.Theme = theme.Normalize(prefs.Theme)
	prefs.AutoLockMinutes = ClampAutoLockMinutes(prefs.AutoLockMinutes)
	if raw, err := json.Marshal(prefs); err == nil {
		cache.Set(userPrefsCacheKey, string(raw), 100*365*24*time.Hour)
	}
}

func RenderSettingsPage(ctx *ui.Context, cache *infra.CacheDB, themeMgr *theme.Manager, loc *i18n.Localizer, prefs *UserPreferences, onNavigate func(string)) {
	components.Container(ctx, func() {
		components.Title(ctx, loc.T("nav.settings"))
		components.Card(ctx, func() {
			components.Text(ctx, loc.T("settings.theme"))
			components.Row(ctx, func() {
				for _, p := range themeMgr.AllThemes() {
					pal := p
					components.Button(ctx, loc.T(pal.NameKey), func() {
						if themeMgr.SetTheme(pal.ID) {
							prefs.Theme = pal.ID
							SaveUserPreferences(cache, *prefs)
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
						}
					})
				}
			})
		})
		components.Card(ctx, func() {
			components.Text(ctx, loc.T("settings.auto_lock"))
			for _, mins := range []int{1, 5, 15, 30, 60} {
				m := mins
				components.SecondaryButton(ctx, fmtMinutes(m), func() {
					prefs.AutoLockMinutes = m
					SaveUserPreferences(cache, *prefs)
				})
			}
		})
		components.Button(ctx, "切换账户", func() { onNavigate("accounts") })
		components.Button(ctx, "DApp 连接", func() { onNavigate("wc") })
		components.Button(ctx, "网络管理", func() { onNavigate("networks") })
		components.BottomNav(ctx, "settings", onNavigate)
	})
}

func fmtMinutes(m int) string {
	return fmt.Sprintf("%d 分钟", m)
}
