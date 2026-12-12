package i18n

import (
	"fmt"
	"sync"
)

type LangCode string

const (
	LangZhCN LangCode = "zh-CN"
	LangZhTW LangCode = "zh-TW"
	LangEnUS LangCode = "en-US"
)

type LangOption struct {
	Code  LangCode
	Label string
}

var SupportedLanguages = []LangOption{
	{Code: LangZhCN, Label: "简体中文"},
	{Code: LangZhTW, Label: "繁體中文"},
	{Code: LangEnUS, Label: "English"},
}

var dictionaries = map[LangCode]map[string]string{
	LangZhCN: {
		"app.title": "DogWallet 原生多链钱包", "nav.send": "发送", "nav.receive": "收款",
		"nav.history": "交易记录", "nav.contacts": "地址簿", "nav.wc": "DApp 连接",
		"nav.settings": "偏好设置", "wallet.create": "创建新 HD 钱包", "wallet.import": "导入已有钱包",
		"wallet.unlock": "解锁钱包", "wallet.lock_now": "立即锁屏", "wallet.pwd_placeholder": "请输入解锁密码",
		"settings.theme": "界面主题", "settings.language": "显示语言", "settings.auto_lock": "空闲自动锁屏（分钟）",
		"theme.forest_neon": "深林荧光（默认）", "theme.dark_slate": "极客暗灰", "theme.light_clean": "清爽亮色",
	},
	LangZhTW: {
		"app.title": "DogWallet 原生多鏈錢包", "nav.send": "發送", "nav.receive": "收款",
		"nav.history": "交易紀錄", "nav.contacts": "地址簿", "nav.wc": "DApp 連線",
		"nav.settings": "偏好設定", "wallet.create": "建立新 HD 錢包", "wallet.import": "匯入已有錢包",
		"wallet.unlock": "解鎖錢包", "wallet.lock_now": "立即鎖屏", "wallet.pwd_placeholder": "請輸入解鎖密碼",
		"settings.theme": "介面主題", "settings.language": "顯示語言", "settings.auto_lock": "閒置自動鎖屏（分鐘）",
		"theme.forest_neon": "深林螢光（預設）", "theme.dark_slate": "極客暗灰", "theme.light_clean": "清爽亮色",
	},
	LangEnUS: {
		"app.title": "DogWallet Native", "nav.send": "Send", "nav.receive": "Receive",
		"nav.history": "History", "nav.contacts": "Contacts", "nav.wc": "DApps",
		"nav.settings": "Settings", "wallet.create": "Create New HD Wallet", "wallet.import": "Import Existing Wallet",
		"wallet.unlock": "Unlock Wallet", "wallet.lock_now": "Lock Now", "wallet.pwd_placeholder": "Enter wallet password",
		"settings.theme": "Color Theme", "settings.language": "Language", "settings.auto_lock": "Auto-Lock Idle (min)",
		"theme.forest_neon": "Forest Neon (Default)", "theme.dark_slate": "Dark Slate", "theme.light_clean": "Light Clean",
	},
}

type Localizer struct {
	mu   sync.RWMutex
	lang LangCode
}

func NewLocalizer(initial LangCode) *Localizer {
	if _, ok := dictionaries[initial]; !ok {
		initial = LangZhCN
	}
	return &Localizer{lang: initial}
}

func (l *Localizer) SetLang(code LangCode) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := dictionaries[code]; !ok {
		return false
	}
	l.lang = code
	return true
}

func (l *Localizer) T(key string) string {
	l.mu.RLock()
	lang := l.lang
	l.mu.RUnlock()
	if d, ok := dictionaries[lang]; ok {
		if v, exists := d[key]; exists {
			return v
		}
	}
	if v, exists := dictionaries[LangEnUS][key]; exists {
		return v
	}
	return key
}

func (l *Localizer) Tf(key string, args ...any) string {
	return fmt.Sprintf(l.T(key), args...)
}
