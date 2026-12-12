package pages

import (
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/lobehub/lobe-mygo/components"
	"dogwallet/internal/model"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/vault"
)

type CreateWalletState struct {
	Step          int
	Mnemonic      string
	VerifyIndices [3]int
	VerifyInputs  [3]string
	Password      string
	ConfirmPwd    string
	ErrorMsg      string
}

func (s *CreateWalletState) InitNew() error {
	mnem, err := vault.GenerateMnemonic12()
	if err != nil {
		return err
	}
	s.Step = 1
	s.Mnemonic = mnem
	s.VerifyInputs = [3]string{}
	s.Password = ""
	s.ConfirmPwd = ""
	s.ErrorMsg = ""
	perm := rand.Perm(12)
	s.VerifyIndices = [3]int{perm[0], perm[1], perm[2]}
	return nil
}

func RenderCreateWalletPage(ctx *mygo.Context, st *CreateWalletState, v *vault.Manager, onSuccess func(model.AccountMeta), onCancel func()) {
	components.Container(ctx, func() {
		components.Title(ctx, fmt.Sprintf("创建 HD 钱包 (步骤 %d/3)", st.Step))
		if st.ErrorMsg != "" {
			components.Alert(ctx, st.ErrorMsg)
		}
		switch st.Step {
		case 1:
			components.CodeBlock(ctx, st.Mnemonic)
			components.Row(ctx, func() {
				components.Button(ctx, "取消", onCancel)
				components.Button(ctx, "我已备份，下一步校验", func() { st.Step = 2 })
			})
		case 2:
			words := strings.Fields(st.Mnemonic)
			for i, idx := range st.VerifyIndices {
				components.Input(ctx, fmt.Sprintf("请输入第 #%d 个单词", idx+1), &st.VerifyInputs[i])
			}
			components.Button(ctx, "验证单词", func() {
				for i, idx := range st.VerifyIndices {
					if strings.TrimSpace(strings.ToLower(st.VerifyInputs[i])) != words[idx] {
						st.ErrorMsg = fmt.Sprintf("第 #%d 个单词校验不匹配", idx+1)
						return
					}
				}
				st.ErrorMsg = ""
				st.Step = 3
			})
		case 3:
			components.PasswordInput(ctx, "设置解锁密码（至少 8 位）", &st.Password)
			components.PasswordInput(ctx, "再次确认解锁密码", &st.ConfirmPwd)
			components.Button(ctx, "完成创建", func() {
				if len(st.Password) < 8 || st.Password != st.ConfirmPwd {
					st.ErrorMsg = "密码长度不足 8 位或两次输入不一致"
					return
				}
				acc, err := v.CreateFromMnemonic(st.Mnemonic, st.Password)
				st.Mnemonic = ""
				st.Password = ""
				st.ConfirmPwd = ""
				if err != nil {
					st.ErrorMsg = err.Error()
					return
				}
				onSuccess(acc)
			})
		}
	})
}

type ImportWalletState struct {
	Mode       string
	Chain      string
	Label      string
	SecretText string
	Password   string
	ErrorMsg   string
}

func RenderImportWalletPage(ctx *mygo.Context, st *ImportWalletState, v *vault.Manager, onSuccess func(model.AccountMeta), onCancel func()) {
	components.Container(ctx, func() {
		components.Title(ctx, "导入钱包")
		components.Row(ctx, func() {
			components.Button(ctx, "助记词", func() { st.Mode = "mnemonic" })
			components.Button(ctx, "单链私钥", func() { st.Mode = "private_key" })
			components.Button(ctx, "观察钱包", func() { st.Mode = "watch" })
		})
		if st.ErrorMsg != "" {
			components.Alert(ctx, st.ErrorMsg)
		}
		components.Input(ctx, "账户备注名称", &st.Label)
		components.Input(ctx, "输入助记词 / 私钥 / 观察地址", &st.SecretText)
		if st.Mode != "watch" {
			components.PasswordInput(ctx, "解锁密码", &st.Password)
		}
		components.Row(ctx, func() {
			components.Button(ctx, "取消", onCancel)
			components.Button(ctx, "确认导入", func() {
				var (
					acc model.AccountMeta
					err error
				)
				switch st.Mode {
				case "mnemonic":
					acc, err = v.CreateFromMnemonic(strings.TrimSpace(st.SecretText), st.Password)
				case "private_key":
					acc, err = v.ImportPrivateKey(st.Label, st.Chain, st.SecretText, st.Password)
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
	})
}

func RenderReceivePage(ctx *mygo.Context, acc model.AccountMeta, selectedChain string, onSelectChain func(string), onBack func()) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.Button(ctx, "←", onBack)
			components.Title(ctx, "收款 (Receive)")
		})
		components.Row(ctx, func() {
			for _, ch := range []string{"ETH", "BTC", "SOL"} {
				c := ch
				components.Button(ctx, c, func() { onSelectChain(c) })
			}
		})
		addr := acc.Addresses.ETH
		if selectedChain == "BTC" {
			addr = acc.Addresses.BTC
		} else if selectedChain == "SOL" {
			addr = acc.Addresses.SOL
		}
		components.QRCode(ctx, addr, 220)
		components.CodeBlock(ctx, addr)
		components.Button(ctx, "复制收款地址", func() { ctx.SetClipboard(addr) })
	})
}

type SecurityPageState struct {
	VerifyPwd      string
	RevealedSecret string
	ExpireAtUnix   int64
	OldPwd         string
	NewPwd         string
	StatusMsg      string
}

func RenderSecurityPage(ctx *mygo.Context, st *SecurityPageState, v *vault.Manager, acc model.AccountMeta, onBack func()) {
	now := time.Now().Unix()
	if st.RevealedSecret != "" && now >= st.ExpireAtUnix {
		st.RevealedSecret = ""
	}
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.Button(ctx, "←", onBack)
			components.Title(ctx, "安全中心 (Security)")
		})
		if st.StatusMsg != "" {
			components.Alert(ctx, st.StatusMsg)
		}
		components.Card(ctx, func() {
			components.PasswordInput(ctx, "验证当前解锁密码", &st.VerifyPwd)
			components.Row(ctx, func() {
				components.Button(ctx, "导出助记词", func() {
					sec, err := v.ExportMnemonic(st.VerifyPwd)
					st.VerifyPwd = ""
					if err != nil {
						st.StatusMsg = err.Error()
						return
					}
					st.RevealedSecret = sec
					st.ExpireAtUnix = time.Now().Add(30 * time.Second).Unix()
				})
				components.Button(ctx, "导出 ETH 私钥", func() {
					sec, err := v.ExportPrivateKey(acc.ID, "ETH", st.VerifyPwd)
					st.VerifyPwd = ""
					if err != nil {
						st.StatusMsg = err.Error()
						return
					}
					st.RevealedSecret = sec
					st.ExpireAtUnix = time.Now().Add(30 * time.Second).Unix()
				})
			})
			if st.RevealedSecret != "" {
				components.Text(ctx, fmt.Sprintf("剩余可见时间: %d 秒", st.ExpireAtUnix-now))
				components.CodeBlock(ctx, st.RevealedSecret)
			}
		})
		components.Card(ctx, func() {
			components.PasswordInput(ctx, "输入旧密码", &st.OldPwd)
			components.PasswordInput(ctx, "输入新密码（至少 8 位）", &st.NewPwd)
			components.Button(ctx, "重新加密并保存", func() {
				err := v.ChangePassword(st.OldPwd, st.NewPwd)
				st.OldPwd = ""
				st.NewPwd = ""
				if err != nil {
					st.StatusMsg = err.Error()
					return
				}
				st.StatusMsg = "密码修改成功"
			})
		})
	})
}

func RenderDashboardPage(
	ctx *mygo.Context,
	loc *i18n.Localizer,
	accounts []model.AccountMeta,
	activeAcc model.AccountMeta,
	totalUSD float64,
	hideBalance bool,
	onToggleHide func(),
	onSwitchAccount func(model.AccountMeta),
	onNavigate func(string),
) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.Title(ctx, activeAcc.Name)
			for _, a := range accounts {
				item := a
				components.Button(ctx, item.Name, func() { onSwitchAccount(item) })
			}
		})
		balDisplay := fmt.Sprintf("$ %.2f USD", totalUSD)
		if hideBalance {
			balDisplay = "**** USD"
		}
		components.Row(ctx, func() {
			components.Title(ctx, balDisplay)
			components.Button(ctx, "👁 隐藏/显示", onToggleHide)
		})
		components.Row(ctx, func() {
			components.Button(ctx, loc.T("nav.send"), func() { onNavigate("send") })
			components.Button(ctx, loc.T("nav.receive"), func() { onNavigate("receive") })
			components.Button(ctx, loc.T("nav.history"), func() { onNavigate("history") })
			components.Button(ctx, loc.T("nav.contacts"), func() { onNavigate("contacts") })
			components.Button(ctx, loc.T("nav.settings"), func() { onNavigate("settings") })
		})
	})
}
