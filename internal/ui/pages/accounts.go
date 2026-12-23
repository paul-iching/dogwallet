package pages

import (
	"strings"

	"dogwallet/internal/model"
	"dogwallet/internal/ui/components"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/vault"
	"github.com/egoist/mygo/ui"
)

type AddAccountState struct {
	Kind       string
	Chain      string
	Label      string
	SecretText string
	Password   string
	ConfirmV3  bool
	ErrorMsg   string
}

func accountTypeLabel(acc model.AccountMeta, loc *i18n.Localizer) string {
	if loc == nil {
		switch acc.Type {
		case model.AccountWatchOnly:
			return "观察账户"
		case model.AccountPrivateKey:
			return "私钥账户"
		default:
			return "助记词账户"
		}
	}
	switch acc.Type {
	case model.AccountWatchOnly:
		return loc.T("security.watch")
	case model.AccountPrivateKey:
		return loc.T("security.imported")
	default:
		return loc.T("security.hd")
	}
}

func AccountMatchesQuery(acc model.AccountMeta, q string) bool {
	if q == "" {
		return true
	}
	hay := strings.ToLower(acc.Name + acc.Addresses.ETH + acc.ActiveBTCAddress() + acc.Addresses.SOL)
	return strings.Contains(hay, q)
}

func (st *AddAccountState) SwitchKind(kind string) {
	if st.Kind == kind {
		return
	}
	st.Kind = kind
	st.SecretText = ""
	st.Password = ""
	st.ErrorMsg = ""
}

func (st *AddAccountState) SwitchChain(chain string) {
	if st.Chain == chain {
		return
	}
	st.Chain = chain
	st.SecretText = ""
	st.Password = ""
	st.ErrorMsg = ""
}

func RenderAccountsPage(ctx *ui.Context, loc *i18n.Localizer, accounts []model.AccountMeta, active model.AccountMeta, query *string, onSelect func(model.AccountMeta), onAdd func(), onBack func()) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.SecondaryButton(ctx, "←", onBack)
			components.Title(ctx, loc.T("accounts.switch"))
			components.Button(ctx, loc.T("accounts.add"), onAdd)
		})
		components.Input(ctx, loc.T("accounts.search"), query)
		q := strings.ToLower(strings.TrimSpace(*query))
		components.Card(ctx, func() {
			components.Text(ctx, loc.T("accounts.current"))
			components.Text(ctx, active.Name+" · "+accountTypeLabel(active, loc))
		})
		shown := 0
		for _, acc := range accounts {
			item := acc
			if item.ID == active.ID {
				continue
			}
			if !AccountMatchesQuery(item, q) {
				continue
			}
			shown++
			components.Card(ctx, func() {
				components.Button(ctx, item.Name, func() { onSelect(item) })
				components.Text(ctx, accountTypeLabel(item, loc))
			})
		}
		if len(accounts) == 1 {
			components.Text(ctx, loc.T("accounts.single"))
		} else if shown == 0 {
			components.Text(ctx, loc.T("accounts.empty"))
		}
	})
}

func RenderAddAccountPage(ctx *ui.Context, loc *i18n.Localizer, st *AddAccountState, v *vault.Manager, onSuccess func(model.AccountMeta), onBack func()) {
	if st.Kind == "" {
		st.Kind = "private_key"
	}
	if st.Chain == "" {
		st.Chain = "ETH"
	}
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.SecondaryButton(ctx, "←", onBack)
			components.Title(ctx, loc.T("accounts.add"))
		})
		components.Row(ctx, func() {
			components.Button(ctx, loc.T("accounts.private_key"), func() { st.SwitchKind("private_key") })
			components.Button(ctx, loc.T("accounts.mnemonic"), func() { st.SwitchKind("mnemonic") })
			components.Button(ctx, loc.T("accounts.watch"), func() { st.SwitchKind("watch") })
		})
		if st.Kind != "mnemonic" {
			components.Row(ctx, func() {
				for _, ch := range []string{"ETH", "BTC", "SOL"} {
					c := ch
					components.SecondaryButton(ctx, c, func() { st.SwitchChain(c) })
				}
			})
		}
		hint := "凭据"
		switch st.Kind {
		case "private_key":
			switch st.Chain {
			case "ETH":
				hint = "ETH Hex 私钥"
			case "BTC":
				hint = "Bitcoin WIF"
			case "SOL":
				hint = "Solana Base58 私钥"
			}
		case "mnemonic":
			hint = loc.T("accounts.words")
		default:
			hint = loc.Tf("accounts.address", st.Chain)
		}
		components.PasswordInput(ctx, hint, &st.SecretText)
		if st.Kind == "mnemonic" {
			components.Text(ctx, loc.Tf("accounts.count", len(strings.Fields(st.SecretText))))
			if v.Version() == 2 {
				components.Text(ctx, loc.T("accounts.migrate"))
			}
		}
		components.Input(ctx, loc.T("accounts.name"), &st.Label)
		components.PasswordInput(ctx, loc.T("security.current"), &st.Password)
		if st.ErrorMsg != "" {
			components.Alert(ctx, st.ErrorMsg)
		}
		label := loc.T("accounts.confirm")
		if st.Kind == "mnemonic" && v.Version() == 2 {
			label = loc.T("accounts.upgradeConfirm")
		}
		components.Button(ctx, label, func() {
			if st.Kind != "watch" && st.Password == "" {
				st.ErrorMsg = loc.T("security.enter")
				return
			}
			var (
				acc model.AccountMeta
				err error
			)
			switch st.Kind {
			case "private_key":
				acc, err = v.ImportPrivateKey(st.Label, st.Chain, st.SecretText, st.Password)
			case "mnemonic":
				acc, err = v.AddMnemonicAccount(st.Label, st.SecretText, st.Password, true)
			case "watch":
				var addrs model.AccountAddresses
				switch st.Chain {
				case "ETH":
					addrs.ETH = strings.TrimSpace(st.SecretText)
				case "BTC":
					addrs.BTC = strings.TrimSpace(st.SecretText)
				case "SOL":
					addrs.SOL = strings.TrimSpace(st.SecretText)
				}
				acc, err = v.ImportWatchWallet(st.Label, addrs)
			}
			st.SecretText = ""
			st.Password = ""
			if err != nil {
				st.ErrorMsg = err.Error()
				return
			}
			onSuccess(acc)
		})
	})
}
