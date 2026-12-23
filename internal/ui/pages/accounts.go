package pages

import (
	"strings"

	"dogwallet/internal/model"
	c "dogwallet/internal/ui/components"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/vault"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

func RenderAccountsPage(ctx *ui.Context, l *i18n.Localizer, accounts []model.AccountMeta, active model.AccountMeta, chain string, query *string, back, add func(), selectID func(string)) {
	c.Line(ctx, func() {
		c.Button(ctx, "←", back)
		c.Title(ctx, l.T("accounts.switch"))
		c.Space(ctx)
		c.Action(ctx, lucide.Plus(), l.T("accounts.add"), true, false, add)
	})
	accountRow(ctx, l, active, chain, "", true, back)
	if len(accounts) == 1 {
		c.Note(ctx, l.T("accounts.single"))
		return
	}
	c.Line(ctx, func() {
		c.Heading(ctx, l.T("accounts.other"))
		c.Space(ctx)
		c.Caption(ctx, l.T("accounts.saved"))
	})
	c.Search(ctx, l.T("accounts.search"), query)
	filter := strings.ToLower(strings.TrimSpace(*query))
	shown := 0
	for _, acc := range accounts {
		if acc.ID == active.ID {
			continue
		}
		if accountRow(ctx, l, acc, chain, filter, false, func() { selectID(acc.ID) }) {
			shown++
		}
	}
	if shown == 0 {
		c.Caption(ctx, l.T("accounts.empty"))
	}
}

func accountRow(ctx *ui.Context, l *i18n.Localizer, acc model.AccountMeta, chain, filter string, current bool, choose func()) bool {
	t := theme.TokensOf(ctx)
	icon, kind, ink := lucide.Wallet(), l.T("security.hd"), t.Primary
	switch acc.Type {
	case model.AccountPrivateKey:
		icon, kind, ink = lucide.KeyRound(), l.T("security.imported"), t.Success
	case model.AccountWatchOnly:
		icon, kind, ink = lucide.Eye(), l.T("security.watch"), t.Warning
	}
	var networks []string
	var addr, family string
	matched := false
	for _, item := range []struct{ chain, address string }{{"ETH", acc.Addresses.ETH}, {"BTC", acc.Addresses.BTC}, {"SOL", acc.Addresses.SOL}} {
		if item.address == "" {
			continue
		}
		networks = append(networks, item.chain)
		hit := filter != "" && strings.Contains(strings.ToLower(item.address), filter)
		if addr == "" || (!matched && (hit || item.chain == chain)) {
			family, addr = item.chain, item.address
		}
		matched = matched || hit
	}
	if !matched && !strings.Contains(strings.ToLower(acc.Name), filter) {
		return false
	}
	if len(addr) > 16 {
		addr = addr[:7] + "…" + addr[len(addr)-5:]
	}
	if len(networks) > 1 {
		addr = family + "  " + addr
	}
	row := ui.ButtonBase(ctx.Key(acc.ID)).FillWidth().Padding(14).Radius(16).Gap(12).AlignItems(ui.Center).Cursor(ui.CursorPointer).Background(t.BgContainer)
	if current {
		row.Background(t.Primary.Alpha(.10)).Border(1, t.Primary.Alpha(.40))
	} else if row.Hovered() || row.Pressed() {
		row.Background(t.BgContainerSecondary).Border(1, t.Primary.Alpha(.55))
	}
	row.Children(func() {
		ui.Box(ctx).Size(42, 42).Radius(14).Center().Background(ink.Alpha(.13)).Children(func() {
			ui.Icon(ctx, icon).Size(21, 21).TextColor(ink)
		})
		ui.Column(ctx).Basis(0).Grow(1).MinWidth(0).Gap(5).Children(func() {
			c.Line(ctx, func() {
				ui.Text(ctx, acc.Name).Shrink(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(16).FontWeight(650).TextColor(t.Text)
				if current {
					c.Tag(ctx, l.T("accounts.current"), t.Primary)
				}
			})
			ui.Text(ctx, kind+"  ·  "+strings.Join(networks, " / ")).SingleLine().Ellipsis("…").FontSize(13).TextColor(ink)
			ui.Text(ctx, addr).SingleLine().FontSize(13).TextColor(t.TextSecondary)
		})
		if current {
			ui.Icon(ctx, lucide.CircleCheck()).Size(20, 20).TextColor(t.Primary)
		} else {
			ui.Icon(ctx, lucide.ChevronRight()).Size(18, 18).TextColor(t.TextSecondary)
		}
	})
	if row.Clicked() {
		choose()
		ctx.Invalidate()
	}
	return true
}

func RenderAddAccountPage(ctx *ui.Context, l *i18n.Localizer, st *ImportWalletState, v *vault.Manager, success func(model.AccountMeta), back, upgrade func()) {
	c.Header(ctx, l.T("accounts.add"), back)
	c.Line(ctx, func() {
		for _, mode := range []string{"private_key", "mnemonic", "watch"} {
			c.Segment(ctx, l.T("accounts."+mode), st.Mode == mode, func() {
				if st.Mode != mode {
					*st = ImportWalletState{Mode: mode, Chain: st.Chain, Label: st.Label}
				}
			})
		}
	})
	if v.NeedsUpgrade() {
		c.Note(ctx, l.T("accounts.upgrade"))
		c.Primary(ctx, l.T("security.change"), upgrade)
		return
	}

	phrase := st.Mode == "mnemonic"
	c.Card(ctx, func() {
		if phrase {
			c.Line(ctx, func() {
				c.Label(ctx, l.T("accounts.networks"))
				c.Space(ctx)
				for _, symbol := range []string{"ETH", "BTC", "SOL"} {
					c.Tag(ctx, symbol, theme.TokensOf(ctx).Primary)
				}
			})
		} else {
			c.Networks(ctx, st.Chain, func(chain string) {
				if st.Chain != chain {
					*st = ImportWalletState{Mode: st.Mode, Chain: chain, Label: st.Label}
				}
			})
		}
		c.Input(ctx, l.T("accounts.name"), &st.Label)
		switch st.Mode {
		case "watch":
			c.Input(ctx, l.Tf("accounts.address", st.Chain), &st.SecretText)
		case "mnemonic":
			c.PasswordInput(ctx, l.T("accounts.words"), &st.SecretText)
			c.Caption(ctx, l.Tf("accounts.count", len(strings.Fields(st.SecretText))))
		case "private_key":
			format := map[string]string{"ETH": "Hex", "BTC": "WIF", "SOL": "Base58"}
			c.PasswordInput(ctx, l.Tf("security.secret", st.Chain)+" · "+format[st.Chain], &st.SecretText)
		}
		c.PasswordInput(ctx, l.T("security.current"), &st.Password)
	})
	confirm := l.T("accounts.confirm")
	if phrase && v.RequiresPhraseUpgrade() {
		c.Note(ctx, l.T("accounts.migrate"))
		confirm = l.T("accounts.upgradeConfirm")
	} else {
		c.Note(ctx, l.T("accounts.info."+st.Mode))
	}
	if st.ErrorMsg != "" {
		c.Alert(ctx, st.ErrorMsg)
	}
	c.Primary(ctx, confirm, func() {
		if !v.HasWallet() {
			return
		}
		if st.Password == "" {
			st.ErrorMsg = l.T("security.enter")
			return
		}
		var acc model.AccountMeta
		var err error
		switch st.Mode {
		case "mnemonic":
			acc, err = v.ImportMnemonic(st.Label, st.SecretText, st.Password)
		case "private_key":
			acc, err = v.ImportPrivateKey(st.Label, st.Chain, st.SecretText, st.Password)
		case "watch":
			var addresses model.AccountAddresses
			addr := strings.TrimSpace(st.SecretText)
			switch st.Chain {
			case "BTC":
				addresses.BTC = addr
			case "SOL":
				addresses.SOL = addr
			case "ETH":
				addresses.ETH = addr
			}
			acc, err = v.ImportWatchWallet(st.Label, addresses, st.Password)
		default:
			return
		}
		st.SecretText, st.Password = "", ""
		if err != nil {
			st.ErrorMsg = err.Error()
			return
		}
		success(acc)
	})
}
