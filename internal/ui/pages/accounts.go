package pages

import (
	"strings"

	"dogwallet/internal/model"
	"dogwallet/internal/ui/components"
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

func RenderAccountsPage(ctx *ui.Context, accounts []model.AccountMeta, active model.AccountMeta, query *string, onSelect func(model.AccountMeta), onAdd func(), onBack func()) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.SecondaryButton(ctx, "←", onBack)
			components.Title(ctx, "账户")
			components.Button(ctx, "添加账户", onAdd)
		})
		components.Input(ctx, "搜索名称或地址", query)
		q := strings.ToLower(strings.TrimSpace(*query))
		components.Card(ctx, func() {
			components.Text(ctx, "当前账户")
			components.Text(ctx, active.Name+" · "+string(active.Type))
		})
		for _, acc := range accounts {
			item := acc
			if item.ID == active.ID {
				continue
			}
			hay := strings.ToLower(item.Name + item.Addresses.ETH + item.ActiveBTCAddress() + item.Addresses.SOL)
			if q != "" && !strings.Contains(hay, q) {
				continue
			}
			components.Card(ctx, func() {
				components.Button(ctx, item.Name, func() { onSelect(item) })
				components.Text(ctx, string(item.Type))
			})
		}
		if len(accounts) == 1 {
			components.Text(ctx, "只有一个账户。可添加私钥、助记词或观察地址。")
		}
	})
}

func RenderAddAccountPage(ctx *ui.Context, st *AddAccountState, v *vault.Manager, onSuccess func(model.AccountMeta), onBack func()) {
	if st.Kind == "" {
		st.Kind = "private_key"
	}
	if st.Chain == "" {
		st.Chain = "ETH"
	}
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.SecondaryButton(ctx, "←", onBack)
			components.Title(ctx, "添加账户")
		})
		components.Row(ctx, func() {
			components.Button(ctx, "导入私钥", func() { st.Kind = "private_key"; st.SecretText = "" })
			components.Button(ctx, "导入助记词", func() { st.Kind = "mnemonic"; st.SecretText = "" })
			components.Button(ctx, "观察地址", func() { st.Kind = "watch"; st.SecretText = "" })
		})
		if st.Kind != "mnemonic" {
			components.Row(ctx, func() {
				for _, ch := range []string{"ETH", "BTC", "SOL"} {
					c := ch
					components.SecondaryButton(ctx, c, func() { st.Chain = c; st.SecretText = "" })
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
			hint = "12 个助记词（输入框遮盖，实时计词）"
		default:
			hint = st.Chain + " 观察地址"
		}
		components.PasswordInput(ctx, hint, &st.SecretText)
		if st.Kind == "mnemonic" {
			components.Text(ctx, fmtWordCount(st.SecretText))
			if v.Version() == 2 {
				components.Text(ctx, "导入第二套不同助记词将升级到 v3。请先离线备份。")
			}
		}
		components.Input(ctx, "账户名称（可选）", &st.Label)
		components.PasswordInput(ctx, "当前解锁密码", &st.Password)
		if st.ErrorMsg != "" {
			components.Alert(ctx, st.ErrorMsg)
		}
		label := "添加账户"
		if st.Kind == "mnemonic" && v.Version() == 2 {
			label = "升级并添加账户"
		}
		components.Button(ctx, label, func() {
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

func fmtWordCount(s string) string {
	n := 0
	for _, w := range strings.Fields(s) {
		if w != "" {
			n++
		}
	}
	return strings.TrimSpace("词数: ") + itoa(n)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
