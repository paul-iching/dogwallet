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
		"accounts.upgradeConfirm": "升级并添加账户", "accounts.migrate": "导入第二套不同助记词将升级到 v3。请先离线备份。",
		"accounts.count": "已输入 %d 词 · 支持 12、15、18、21、24 词", "accounts.words": "英文助记词 · 用空格分隔",
		"accounts.mnemonic": "导入助记词", "accounts.confirm": "添加并切换",
		"accounts.address": "%s 观察地址", "accounts.name": "账户名称（选填）",
		"accounts.watch": "观察地址", "accounts.private_key": "导入私钥",
		"accounts.empty": "未找到匹配的账户，试试其他名称或地址。", "accounts.search": "搜索账户名称或地址",
		"accounts.single":  "可导入私钥、助记词或添加观察地址，随后在这里切换账户。",
		"accounts.current": "当前", "accounts.add": "添加账户", "accounts.switch": "切换账户",
		"security.watch": "观察账户", "security.hd": "助记词账户", "security.imported": "私钥账户",
		"security.current": "当前解锁密码", "security.enter": "请输入当前解锁密码",
		"home.watch": "观察账户 · 仅可查看", "home.hide": "隐藏", "home.show": "显示",
		"app.title": "DogWallet 原生多链钱包", "nav.send": "发送", "nav.receive": "收款",
		"nav.history": "交易记录", "nav.contacts": "地址簿", "nav.wc": "DApp 连接",
		"nav.settings": "偏好设置", "wallet.create": "创建新 HD 钱包", "wallet.import": "导入已有钱包",
		"wallet.unlock": "解锁钱包", "wallet.lock_now": "立即锁屏", "wallet.pwd_placeholder": "请输入解锁密码",
		"settings.theme": "界面主题", "settings.language": "显示语言", "settings.auto_lock": "空闲自动锁屏（分钟）",
		"theme.dark_slate": "极客暗灰（默认）", "theme.light_clean": "清爽亮色",
	},
	LangZhTW: {
		"accounts.upgradeConfirm": "升級並新增帳戶", "accounts.migrate": "匯入第二套不同助記詞將升級到 v3。請先離線備份。",
		"accounts.count": "已輸入 %d 詞 · 支援 12、15、18、21、24 詞", "accounts.words": "英文助記詞 · 以空格分隔",
		"accounts.mnemonic": "匯入助記詞", "accounts.confirm": "新增並切換",
		"accounts.address": "%s 觀察地址", "accounts.name": "帳戶名稱（選填）",
		"accounts.watch": "觀察地址", "accounts.private_key": "匯入私鑰",
		"accounts.empty": "找不到相符的帳戶，請試試其他名稱或地址。", "accounts.search": "搜尋帳戶名稱或地址",
		"accounts.single":  "可匯入私鑰、助記詞或新增觀察地址，隨後在這裡切換帳戶。",
		"accounts.current": "目前", "accounts.add": "新增帳戶", "accounts.switch": "切換帳戶",
		"security.watch": "觀察帳戶", "security.hd": "助記詞帳戶", "security.imported": "私鑰帳戶",
		"security.current": "目前解鎖密碼", "security.enter": "請輸入目前解鎖密碼",
		"home.watch": "觀察帳戶 · 僅可查看", "home.hide": "隱藏", "home.show": "顯示",
		"app.title": "DogWallet 原生多鏈錢包", "nav.send": "發送", "nav.receive": "收款",
		"nav.history": "交易紀錄", "nav.contacts": "地址簿", "nav.wc": "DApp 連線",
		"nav.settings": "偏好設定", "wallet.create": "建立新 HD 錢包", "wallet.import": "匯入已有錢包",
		"wallet.unlock": "解鎖錢包", "wallet.lock_now": "立即鎖屏", "wallet.pwd_placeholder": "請輸入解鎖密碼",
		"settings.theme": "介面主題", "settings.language": "顯示語言", "settings.auto_lock": "閒置自動鎖屏（分鐘）",
		"theme.dark_slate": "極客暗灰（預設）", "theme.light_clean": "清爽亮色",
	},
	LangEnUS: {
		"accounts.upgradeConfirm": "Upgrade and add account", "accounts.migrate": "A second phrase upgrades the vault to v3. Back up offline first.",
		"accounts.count": "%d words · Use 12, 15, 18, 21 or 24", "accounts.words": "English words separated by spaces",
		"accounts.mnemonic": "Seed phrase", "accounts.confirm": "Add and switch",
		"accounts.address": "%s public address", "accounts.name": "Account name (optional)",
		"accounts.watch": "Watch-only", "accounts.private_key": "Private key",
		"accounts.empty": "No matching accounts. Try another name or address.", "accounts.search": "Search by name or address",
		"accounts.single":  "Import a private key, a recovery phrase or a watch-only address to switch accounts here.",
		"accounts.current": "Active", "accounts.add": "Add account", "accounts.switch": "Accounts",
		"security.watch": "Watch-only", "security.hd": "Recovery phrase", "security.imported": "Imported key",
		"security.current": "Current password", "security.enter": "Enter your current password",
		"home.watch": "Watch-only account", "home.hide": "Hide", "home.show": "Show",
		"app.title": "DogWallet Native", "nav.send": "Send", "nav.receive": "Receive",
		"nav.history": "History", "nav.contacts": "Contacts", "nav.wc": "DApps",
		"nav.settings": "Settings", "wallet.create": "Create New HD Wallet", "wallet.import": "Import Existing Wallet",
		"wallet.unlock": "Unlock Wallet", "wallet.lock_now": "Lock Now", "wallet.pwd_placeholder": "Enter wallet password",
		"settings.theme": "Color Theme", "settings.language": "Language", "settings.auto_lock": "Auto-Lock Idle (min)",
		"theme.dark_slate": "Dark Slate (Default)", "theme.light_clean": "Light Clean",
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
