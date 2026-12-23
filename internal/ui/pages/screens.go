package pages

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"

	"dogwallet/internal/model"
	"dogwallet/internal/ui/components"
	"dogwallet/internal/vault"
	"github.com/egoist/mygo/ui"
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
	idx, err := pickVerifyIndices(12, 3)
	if err != nil {
		return err
	}
	s.VerifyIndices = idx
	return nil
}

func pickVerifyIndices(n, k int) ([3]int, error) {
	var out [3]int
	if k != 3 || n < 3 {
		return out, fmt.Errorf("invalid verify index count")
	}
	perm := make([]int, n)
	for i := range perm {
		perm[i] = i
	}
	for i := n - 1; i > 0; i-- {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return out, err
		}
		j := int(jBig.Int64())
		perm[i], perm[j] = perm[j], perm[i]
	}
	copy(out[:], perm[:3])
	return out, nil
}

func (s *ImportWalletState) SwitchMode(mode string) {
	if s.Mode == mode {
		return
	}
	s.Mode = mode
	s.SecretText = ""
	s.Password = ""
	s.ErrorMsg = ""
}

func (s *ImportWalletState) SwitchChain(chain string) {
	if s.Chain == chain {
		return
	}
	s.Chain = chain
	s.SecretText = ""
	s.Password = ""
	s.ErrorMsg = ""
}

func PasswordChangeError(oldPwd, newPwd, confirm string) string {
	if newPwd != confirm {
		return "两次新密码不一致"
	}
	if oldPwd != "" && oldPwd == newPwd {
		return "新密码不能与当前密码相同"
	}
	return ""
}

func RenderCreateWalletPage(ctx *ui.Context, st *CreateWalletState, v *vault.Manager, onSuccess func(model.AccountMeta), onCancel func()) {
	components.Container(ctx, func() {
		components.Title(ctx, fmt.Sprintf("创建 HD 钱包 (步骤 %d/3)", st.Step))
		if st.ErrorMsg != "" {
			components.Alert(ctx, st.ErrorMsg)
		}
		switch st.Step {
		case 1:
			components.Text(ctx, "请离线备份助记词。旧版随机 SOL 地址无法由助记词重建。")
			components.CodeBlock(ctx, st.Mnemonic)
			components.Row(ctx, func() {
				components.SecondaryButton(ctx, "取消", onCancel)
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
			components.PasswordInput(ctx, "设置解锁密码（至少 12 位，首尾空白不计）", &st.Password)
			components.PasswordInput(ctx, "再次确认解锁密码", &st.ConfirmPwd)
			components.Button(ctx, "完成创建", func() {
				if st.Password != st.ConfirmPwd {
					st.ErrorMsg = "两次输入不一致"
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

func RenderImportWalletPage(ctx *ui.Context, st *ImportWalletState, v *vault.Manager, onSuccess func(model.AccountMeta), onCancel func()) {
	components.Container(ctx, func() {
		components.Title(ctx, "导入钱包")
		components.Text(ctx, "旧版随机 SOL 地址无法由助记词重建，请核对应派生地址。")
		components.Row(ctx, func() {
			components.SecondaryButton(ctx, "助记词", func() { st.SwitchMode("mnemonic") })
			components.SecondaryButton(ctx, "单链私钥", func() { st.SwitchMode("private_key") })
			components.SecondaryButton(ctx, "观察钱包", func() { st.SwitchMode("watch") })
		})
		if st.Mode != "mnemonic" {
			components.Row(ctx, func() {
				for _, ch := range []string{"ETH", "BTC", "SOL"} {
					c := ch
					components.SecondaryButton(ctx, c, func() { st.SwitchChain(c) })
				}
			})
		}
		if st.ErrorMsg != "" {
			components.Alert(ctx, st.ErrorMsg)
		}
		components.Input(ctx, "账户备注名称", &st.Label)
		components.Input(ctx, "输入助记词 / 私钥 / 观察地址", &st.SecretText)
		if st.Mode != "watch" {
			components.PasswordInput(ctx, "解锁密码（新建至少 12 位）", &st.Password)
		}
		components.Row(ctx, func() {
			components.SecondaryButton(ctx, "取消", onCancel)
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

func RenderReceivePage(ctx *ui.Context, acc model.AccountMeta, selectedChain string, onSelectChain func(string), onBack func()) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.SecondaryButton(ctx, "←", onBack)
			components.Title(ctx, "收款")
		})
		components.Row(ctx, func() {
			for _, ch := range []string{"ETH", "BTC", "SOL"} {
				c := ch
				components.SecondaryButton(ctx, c, func() { onSelectChain(c) })
			}
		})
		addr := acc.Addresses.ETH
		if selectedChain == "BTC" {
			addr = acc.ActiveBTCAddress()
		} else if selectedChain == "SOL" {
			addr = acc.Addresses.SOL
		}
		if strings.TrimSpace(addr) == "" {
			components.Alert(ctx, "当前账户没有此网络的地址")
			return
		}
		components.QRCode(ctx, addr, 180)
		components.CodeBlock(ctx, addr)
		components.Button(ctx, "复制收款地址", func() { components.SetClipboard(addr) })
	})
}

type SecurityPageState struct {
	VerifyPwd      string
	ExportChain    string
	RevealedSecret string
	ExpireAtUnix   int64
	OldPwd         string
	NewPwd         string
	ConfirmPwd     string
	StatusMsg      string
}

func RenderSecurityPage(ctx *ui.Context, st *SecurityPageState, v *vault.Manager, acc model.AccountMeta, onBack func()) {
	now := timeNow()
	if st.RevealedSecret != "" && now >= st.ExpireAtUnix {
		st.RevealedSecret = ""
	}
	if st.ExportChain == "" {
		st.ExportChain = "ETH"
	}
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.SecondaryButton(ctx, "←", onBack)
			components.Title(ctx, "安全中心")
		})
		if st.StatusMsg != "" {
			components.Alert(ctx, st.StatusMsg)
		}
		if v.NeedsPasswordUpgrade() {
			components.Alert(ctx, "当前为 v1 密钥库。请修改密码升级到 v2 后再添加账户。旧客户端将无法打开升级后的文件，请先离线备份。")
		}
		if acc.Type == model.AccountWatchOnly {
			components.Text(ctx, "观察账户不能导出助记词或私钥。")
		}
		components.Card(ctx, func() {
			components.Text(ctx, "钱包保护")
			components.PasswordInput(ctx, "验证当前解锁密码", &st.VerifyPwd)
			if acc.Type == model.AccountMnemonic {
				components.Button(ctx, "备份助记词", func() {
					sec, err := v.ExportMnemonicForAccount(acc.ID, st.VerifyPwd)
					st.VerifyPwd = ""
					if err != nil {
						st.StatusMsg = err.Error()
						return
					}
					st.RevealedSecret = sec
					st.ExpireAtUnix = now + 30
				})
			}
			if acc.Type != model.AccountWatchOnly {
				components.Row(ctx, func() {
					for _, ch := range []string{"ETH", "BTC", "SOL"} {
						c := ch
						components.SecondaryButton(ctx, "导出 "+c, func() {
							if st.ExportChain != c {
								st.RevealedSecret = ""
								st.VerifyPwd = ""
							}
							st.ExportChain = c
						})
					}
				})
				components.Button(ctx, "导出 "+st.ExportChain+" 私钥", func() {
					sec, err := v.ExportPrivateKey(acc.ID, st.ExportChain, st.VerifyPwd)
					st.VerifyPwd = ""
					if err != nil {
						st.StatusMsg = err.Error()
						return
					}
					st.RevealedSecret = sec
					st.ExpireAtUnix = now + 30
				})
			}
			if acc.Type == model.AccountMnemonic {
				components.Text(ctx, "旧版随机生成的 SOL 地址无法用助记词恢复，请单独备份对应私钥。")
			}
			if st.RevealedSecret != "" {
				components.Text(ctx, fmt.Sprintf("剩余可见时间: %d 秒", st.ExpireAtUnix-now))
				components.CodeBlock(ctx, st.RevealedSecret)
				components.Button(ctx, "立即隐藏", func() { st.RevealedSecret = ""; st.VerifyPwd = "" })
			}
		})
		components.Card(ctx, func() {
			components.Text(ctx, "修改解锁密码（新密码至少 12 位）")
			components.PasswordInput(ctx, "输入旧密码", &st.OldPwd)
			components.PasswordInput(ctx, "输入新密码", &st.NewPwd)
			components.PasswordInput(ctx, "确认新密码", &st.ConfirmPwd)
			components.Button(ctx, "重新加密并保存", func() {
				if msg := PasswordChangeError(st.OldPwd, st.NewPwd, st.ConfirmPwd); msg != "" {
					st.StatusMsg = msg
					return
				}
				err := v.ChangePassword(st.OldPwd, st.NewPwd)
				st.OldPwd = ""
				st.NewPwd = ""
				st.ConfirmPwd = ""
				if err != nil {
					st.StatusMsg = err.Error()
					return
				}
				st.StatusMsg = "密码修改成功。v1 用户已升级到 v2，请妥善保管新密码。"
			})
		})
	})
}

func RenderDashboardPage(
	ctx *ui.Context,
	loc interface{ T(string) string },
	accounts []model.AccountMeta,
	activeAcc model.AccountMeta,
	totalUSD float64,
	hideBalance bool,
	dashTab int,
	onToggleHide func(),
	onOpenAccounts func(),
	onOpenSecurity func(),
	onNavigate func(string),
	onTab func(int),
	recent []string,
) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.SecondaryButton(ctx, "头像", onOpenSecurity)
			components.Button(ctx, activeAcc.Name, onOpenAccounts)
			components.SecondaryButton(ctx, loc.T("wallet.lock_now"), func() { onNavigate("lock") })
		})
		if activeAcc.Type == model.AccountWatchOnly {
			components.Text(ctx, loc.T("home.watch"))
		}
		balDisplay := fmt.Sprintf("$ %.2f USD", totalUSD)
		if hideBalance {
			balDisplay = "**** USD"
		}
		components.Row(ctx, func() {
			components.Title(ctx, balDisplay)
			hideLabel := loc.T("home.hide")
			if hideBalance {
				hideLabel = loc.T("home.show")
			}
			components.SecondaryButton(ctx, hideLabel, onToggleHide)
		})
		components.Row(ctx, func() {
			components.Button(ctx, loc.T("nav.send"), func() { onNavigate("send") })
			components.Button(ctx, loc.T("nav.receive"), func() { onNavigate("receive") })
			components.SecondaryButton(ctx, "收益曲线", func() { onNavigate("performance") })
		})
		sel := dashTab
		components.Tabs(ctx, &sel, []string{"持有资产", "最近交易", "已收款"}, func(i int) {
			if i != dashTab {
				onTab(i)
			}
		})
		if dashTab > 0 {
			if len(recent) == 0 {
				components.Text(ctx, "暂无本地记录。入账同步不是全历史。")
			}
			for _, line := range recent {
				components.Text(ctx, line)
			}
		} else {
			components.Text(ctx, fmt.Sprintf("ETH %s", shortAddr(activeAcc.Addresses.ETH)))
			components.Text(ctx, fmt.Sprintf("BTC %s", shortAddr(activeAcc.ActiveBTCAddress())))
			components.Text(ctx, fmt.Sprintf("SOL %s", shortAddr(activeAcc.Addresses.SOL)))
		}
		components.BottomNav(ctx, "dashboard", onNavigate)
	})
}

func shortAddr(s string) string {
	if len(s) < 12 {
		return s
	}
	return s[:6] + "…" + s[len(s)-6:]
}

func timeNow() int64 {
	return nowUnix()
}
