package i18n

import "testing"

func TestFallbackAndNewKeys(t *testing.T) {
	l := NewLocalizer(LangZhCN)
	if l.T("accounts.add") != "添加账户" {
		t.Fatal("zh add")
	}
	if l.Tf("accounts.count", 12) == "accounts.count" {
		t.Fatal("tf")
	}
	l.SetLang(LangEnUS)
	if l.T("home.watch") == "home.watch" {
		t.Fatal("en watch")
	}
	unknown := NewLocalizer("xx")
	if unknown.T("app.title") == "app.title" {
		t.Fatal("invalid lang should fall back")
	}
}
