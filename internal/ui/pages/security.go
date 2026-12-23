package pages

import (
	"strconv"
	"time"

	"dogwallet/internal/model"
	c "dogwallet/internal/ui/components"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/vault"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

type SecuritySection string

const (
	SecurityHome       SecuritySection = ""
	SecurityPassword   SecuritySection = "password"
	SecurityPrivateKey SecuritySection = "private-key"
	SecurityMnemonic   SecuritySection = "mnemonic"
)

type SecurityPageState struct {
	BitcoinAddress                                string
	Section                                       SecuritySection
	Chain, SecretLabel, VerifyPwd, RevealedSecret string
	ExpireAtUnix                                  int64
	OldPwd, NewPwd, ConfirmNewPwd, StatusMsg      string
	showTimeout, changed                          bool
}

// Retain only the network when switching tasks, never the previous credentials.
func (st *SecurityPageState) Open(section SecuritySection) {
	*st = SecurityPageState{Section: section, Chain: st.Chain}
}

func (st *SecurityPageState) reveal(label string, export func(string) (string, error), l *i18n.Localizer) {
	password := st.VerifyPwd
	addr := st.BitcoinAddress
	st.Open(st.Section)
	st.BitcoinAddress = addr
	if password == "" {
		st.StatusMsg = l.T("security.enter")
		return
	}
	secret, err := export(password)
	if err != nil {
		st.StatusMsg = err.Error()
		return
	}
	st.RevealedSecret, st.SecretLabel = secret, label
	st.ExpireAtUnix = time.Now().Add(30 * time.Second).Unix()
}

func AutoLockOptions(ctx *ui.Context, minutes int, choose func(int)) {
	c.Line(ctx, func() {
		for _, m := range []int{1, 5, 15, 30, 60} {
			c.Option(ctx, strconv.Itoa(m), m == minutes, func() { choose(m) })
		}
	})
}

func RenderSecurityPage(ctx *ui.Context, st *SecurityPageState, v *vault.Manager, acc model.AccountMeta, l *i18n.Localizer, minutes int, choose func(int), back, lock func()) {
	addrs := map[string]string{"ETH": acc.Addresses.ETH, "BTC": acc.Addresses.BTC, "SOL": acc.Addresses.SOL}
	var chains []string
	if acc.Type != model.AccountWatchOnly {
		for _, ch := range []string{"ETH", "BTC", "SOL"} {
			if addrs[ch] != "" {
				chains = append(chains, ch)
			}
		}
	}
	if len(chains) > 0 && addrs[st.Chain] == "" {
		st.Chain = chains[0]
		st.Open(st.Section)
	}
	if (st.Section == SecurityMnemonic && acc.Type != model.AccountMnemonic) || (st.Section == SecurityPrivateKey && len(chains) == 0) {
		st.Open(SecurityHome)
	}
	home := func() { st.Open(SecurityHome) }
	switch st.Section {
	case SecurityPassword:
		c.Header(ctx, l.T("security.change"), home)
		st.passwordForm(ctx, v, l)
	case SecurityPrivateKey, SecurityMnemonic:
		title := l.T("security.key")
		if st.Section == SecurityMnemonic {
			title = l.T("security.seed")
		}
		c.Header(ctx, title, home)
		st.backupForm(ctx, v, l, acc, chains, addrs)
	default:
		c.Header(ctx, l.T("nav.security"), back)
		st.overview(ctx, l, acc, minutes, choose, lock, len(chains) > 0)
	}
}

func (st *SecurityPageState) overview(ctx *ui.Context, l *i18n.Localizer, acc model.AccountMeta, minutes int, choose func(int), lock func(), canExport bool) {
	t := theme.TokensOf(ctx)
	kind := "security.watch"
	switch acc.Type {
	case model.AccountMnemonic:
		kind = "security.hd"
	case model.AccountPrivateKey:
		kind = "security.imported"
	}
	ui.Row(ctx).FillWidth().AlignItems(ui.Center).Padding(14).Gap(11).Radius(18).LinearGradient(ui.LinearGradient{From: t.BgContainer.Mix(t.Primary, .115), To: t.BgContainer, Angle: 150}).Border(1, t.Primary.Alpha(.18)).Children(func() {
		c.Logomark(ctx)
		ui.Column(ctx).Basis(0).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(ctx, acc.Name).SingleLine().FontWeight(650).FontSize(17).TextColor(t.Text)
			c.Caption(ctx, l.T(kind))
		})
		c.Action(ctx, lucide.LockKeyhole(), l.T("wallet.lock_now"), false, false, lock)
	})
	if st.changed {
		ui.Row(ctx).AlignItems(ui.Center).Gap(6).Children(func() {
			ui.Icon(ctx, lucide.CircleCheck()).Size(18, 18).TextColor(t.Success)
			ui.Text(ctx, l.T("security.updated")).FontSize(14).TextColor(t.Success)
		})
	}
	c.Heading(ctx, l.T("security.access"))
	securityGroup(ctx, func() {
		securityRow(ctx, lucide.KeyRound(), l.T("security.change"), l.T("security.scope"), false, func() { st.Open(SecurityPassword) })
		c.Divider(ctx)
		securityRow(ctx, lucide.Clock(), l.T("security.idle"), l.Tf("security.minutes", minutes), st.showTimeout, func() { st.showTimeout = !st.showTimeout })
		if st.showTimeout {
			ui.Column(ctx).FillWidth().Padding(4, 8, 10, 8).Gap(7).Children(func() {
				c.Caption(ctx, l.T("settings.auto_lock"))
				AutoLockOptions(ctx, minutes, func(m int) { choose(m); st.showTimeout = false })
			})
		}
	})
	c.Heading(ctx, l.T("security.backup"))
	if !canExport {
		c.Note(ctx, l.T("security.watchInfo"))
		return
	}
	securityGroup(ctx, func() {
		if acc.Type == model.AccountMnemonic {
			securityRow(ctx, lucide.NotebookText(), l.T("security.seed"), l.T("security.seedInfo"), false, func() { st.Open(SecurityMnemonic) })
			c.Divider(ctx)
		}
		securityRow(ctx, lucide.FileKey(), l.T("security.key"), l.T("security.keyInfo"), false, func() { st.Open(SecurityPrivateKey) })
	})
	c.Caption(ctx, l.T("security.safety"))
}

func securityGroup(ctx *ui.Context, body func()) {
	t := theme.TokensOf(ctx)
	ui.Column(ctx).FillWidth().Padding(4, 8).Radius(18).Background(t.BgContainer).Border(1, t.TextSecondary.Alpha(.11)).Children(body)
}

func securityRow(ctx *ui.Context, icon *ui.SVG, label, detail string, expanded bool, click func()) {
	t := theme.TokensOf(ctx)
	row := ui.ButtonBase(ctx).FillWidth().MinHeight(66).AlignItems(ui.Center).Padding(10, 7).Radius(12).Gap(11).Cursor(ui.CursorPointer)
	if row.Hovered() || row.Pressed() {
		row.Background(t.Primary.Alpha(.07))
	}
	row.Children(func() {
		ui.Box(ctx).Size(36, 36).Radius(12).Center().Background(t.Primary.Alpha(.1)).Children(func() {
			ui.Icon(ctx, icon).Size(19, 19).TextColor(t.Primary)
		})
		ui.Column(ctx).Basis(0).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(ctx, label).FontSize(15).FontWeight(600).TextColor(t.Text)
			c.Caption(ctx, detail)
		})
		arrow := lucide.ChevronRight()
		if expanded {
			arrow = lucide.ChevronDown()
		}
		ui.Icon(ctx, arrow).Size(17, 17).TextColor(t.TextSecondary)
	})
	if row.Clicked() {
		click()
		ctx.Invalidate()
	}
}

func (st *SecurityPageState) passwordField(ctx *ui.Context, label string, value *string) {
	if c.PasswordInput(ctx, label, value) {
		st.StatusMsg = ""
	}
}

func (st *SecurityPageState) passwordForm(ctx *ui.Context, v *vault.Manager, l *i18n.Localizer) {
	c.Caption(ctx, l.T("security.scope"))
	if v.NeedsUpgrade() {
		c.Note(ctx, l.T("security.upgrade"))
		c.Caption(ctx, l.T("security.sol"))
	}
	c.Card(ctx, func() {
		st.passwordField(ctx, l.T("security.current"), &st.OldPwd)
		st.passwordField(ctx, l.T("security.new"), &st.NewPwd)
		c.Caption(ctx, l.T("security.min"))
		st.passwordField(ctx, l.T("security.confirm"), &st.ConfirmNewPwd)
		if st.StatusMsg != "" {
			c.Alert(ctx, st.StatusMsg)
		}
		c.Primary(ctx, l.T("security.save"), func() {
			switch {
			case st.OldPwd == "":
				st.StatusMsg = l.T("security.enter")
			case st.NewPwd != st.ConfirmNewPwd:
				st.StatusMsg = l.T("security.mismatch")
			case st.OldPwd == st.NewPwd:
				st.StatusMsg = l.T("security.same")
			default:
				err := v.ChangePassword(st.OldPwd, st.NewPwd)
				if err != nil {
					st.Open(SecurityPassword)
					st.StatusMsg = err.Error()
					return
				}
				st.Open(SecurityHome)
				st.changed = true
			}
		})
	})
}

func (st *SecurityPageState) backupForm(ctx *ui.Context, v *vault.Manager, l *i18n.Localizer, acc model.AccountMeta, chains []string, addrs map[string]string) {
	now := time.Now().Unix()
	if st.RevealedSecret != "" && now >= st.ExpireAtUnix {
		st.Open(st.Section)
	}
	phrase := st.Section == SecurityMnemonic
	c.Caption(ctx, acc.Name)
	t := theme.TokensOf(ctx)
	ui.Row(ctx).FillWidth().Padding(12).Radius(12).Gap(8).Background(t.Warning.Alpha(.09)).Children(func() {
		ui.Icon(ctx, lucide.ShieldAlert()).Size(18, 18).TextColor(t.Warning)
		ui.Column(ctx).Basis(0).Grow(1).Children(func() { ui.Text(ctx, l.T("security.warning")).FontSize(13).TextColor(t.Text) })
	})
	if phrase && addrs["SOL"] != "" {
		c.Caption(ctx, l.T("security.sol"))
	}
	c.Card(ctx, func() {
		if !phrase {
			if len(chains) > 1 {
				c.Line(ctx, func() {
					for _, ch := range chains {
						c.Segment(ctx, ch, st.Chain == ch, func() {
							if ch != st.Chain {
								st.Open(SecurityPrivateKey)
								st.Chain = ch
							}
						})
					}
				})
			}
			format := map[string]string{"BTC": "Bitcoin · WIF", "SOL": "Solana · Base58", "ETH": "Ethereum · Hex"}
			if st.Chain == "BTC" {
				if _, ok := acc.Bitcoin.Find(st.BitcoinAddress); ok {
					addrs["BTC"] = st.BitcoinAddress
				}
				c.BitcoinPicker(ctx, acc, addrs["BTC"], nil, func(addr string) { st.Open(SecurityPrivateKey); st.BitcoinAddress = addr })
				if f, ok := acc.Bitcoin.Find(addrs["BTC"]); ok {
					format["BTC"] += " · " + f.Name()
					if acc.Type == model.AccountMnemonic {
						c.Caption(ctx, "仅导出当前路径的私钥。备份全部地址请使用助记词。")
					}
				}
			}
			c.Label(ctx, format[st.Chain])
			c.CodeBlock(ctx, addrs[st.Chain])
		}
		if st.RevealedSecret != "" {
			ctx.After(time.Second)
			c.Line(ctx, func() {
				c.Heading(ctx, st.SecretLabel)
				c.Space(ctx)
				c.Tag(ctx, l.Tf("security.timer", st.ExpireAtUnix-now), theme.TokensOf(ctx).Warning)
			})
			c.CodeBlock(ctx, st.RevealedSecret)
			c.Primary(ctx, l.T("security.hide"), func() { st.Open(st.Section) })
			return
		}
		st.passwordField(ctx, l.T("security.current"), &st.VerifyPwd)
		if st.StatusMsg != "" {
			c.Alert(ctx, st.StatusMsg)
		}
		if phrase {
			c.Primary(ctx, l.T("security.reveal"), func() {
				st.reveal(l.T("security.phrase"), func(password string) (string, error) { return v.ExportMnemonic(acc.ID, password) }, l)
			})
		} else {
			ch := st.Chain
			c.Primary(ctx, l.Tf("security.export", ch), func() {
				st.reveal(l.Tf("security.secret", ch), func(password string) (string, error) {
					if ch != "BTC" {
						return v.ExportPrivateKey(acc.ID, ch, password)
					}
					var key string
					err := v.WithAddressSecret(acc.ID, ch, password, addrs[ch], func(secret []byte) error { key = string(secret); return nil })
					return key, err
				}, l)
			})
		}
	})
}
