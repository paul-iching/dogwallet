package pages

import (
	"fmt"
	"math/rand"
	"strings"

	"dogwallet/internal/model"
	"dogwallet/internal/ui/components"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/vault"

	mygo "github.com/egoist/mygo/ui"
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
		components.Caption(ctx, fmt.Sprintf("创建钱包   ·   %d / 3", st.Step))
		components.Title(ctx, map[int]string{1: "备份助记词", 2: "验证备份", 3: "设置解锁密码"}[st.Step])
		if st.ErrorMsg != "" {
			components.Alert(ctx, st.ErrorMsg)
		}
		switch st.Step {
		case 1:
			components.Note(ctx, "按顺序离线抄写这 12 个单词。请勿截图或分享。")
			words := strings.Fields(st.Mnemonic)
			for i := 0; i < len(words); i += 2 {
				components.Line(ctx, func() {
					for j := i; j < min(i+2, len(words)); j++ {
						mygo.Column(ctx).Basis(0).Grow(1).Children(func() { components.CodeBlock(ctx, fmt.Sprintf("%02d  %s", j+1, words[j])) })
					}
				})
			}
			components.Row(ctx, func() {
				components.Button(ctx, "取消", onCancel)
				components.Option(ctx, "我已备份，下一步校验", true, func() { st.Step = 2 })
			})
		case 2:
			components.Button(ctx, "返回备份", func() { st.Step = 1; st.ErrorMsg = "" })
			words := strings.Fields(st.Mnemonic)
			for i, idx := range st.VerifyIndices {
				components.Input(ctx, fmt.Sprintf("请输入第 #%d 个单词", idx+1), &st.VerifyInputs[i])
			}
			components.Primary(ctx, "验证单词", func() {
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
			components.Button(ctx, "返回校验", func() { st.Step = 2; st.Password = ""; st.ConfirmPwd = "" })
			components.PasswordInput(ctx, "设置解锁密码（至少 12 个字符）", &st.Password)
			components.PasswordInput(ctx, "再次确认解锁密码", &st.ConfirmPwd)
			components.Primary(ctx, "完成创建", func() {
				if st.Password != st.ConfirmPwd {
					st.ErrorMsg = "两次输入的密码不一致"
					return
				}
				acc, err := v.CreateFromMnemonic(st.Mnemonic, st.Password)
				st.Password = ""
				st.ConfirmPwd = ""
				if err != nil {
					st.ErrorMsg = err.Error()
					return
				}
				*st = CreateWalletState{}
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
	ConfirmPwd string
	ErrorMsg   string
}

func RenderImportWalletPage(ctx *mygo.Context, st *ImportWalletState, v *vault.Manager, onSuccess func(model.AccountMeta), onCancel func()) {
	components.Container(ctx, func() {
		components.Title(ctx, "导入钱包")
		components.Line(ctx, func() {
			for _, opt := range []struct{ key, label string }{{"mnemonic", "助记词"}, {"private_key", "单链私钥"}} {
				components.Segment(ctx, opt.label, st.Mode == opt.key, func() {
					if st.Mode != opt.key {
						st.Mode = opt.key
						st.ConfirmPwd = ""
						st.SecretText = ""
						st.Password = ""
						st.ErrorMsg = ""
					}
				})
			}
		})
		if st.Mode != "mnemonic" {
			components.Networks(ctx, st.Chain, func(ch string) {
				if st.Chain != ch {
					st.Chain = ch
					st.Password, st.ConfirmPwd = "", ""
					st.SecretText = ""
					st.ErrorMsg = ""
				}
			})
		}
		if st.ErrorMsg != "" {
			components.Alert(ctx, st.ErrorMsg)
		}
		if st.Mode != "mnemonic" {
			components.Input(ctx, "账户备注名称", &st.Label)
		}
		switch st.Mode {
		case "private_key":
			components.PasswordInput(ctx, st.Chain+" 私钥", &st.SecretText)
		default:
			components.PasswordInput(ctx, "助记词（用空格分隔）", &st.SecretText)
		}
		creating := !v.HasWallet()
		if creating {
			components.PasswordInput(ctx, "设置解锁密码（至少 12 个字符）", &st.Password)
			components.PasswordInput(ctx, "再次确认解锁密码", &st.ConfirmPwd)
		} else {
			components.PasswordInput(ctx, "解锁密码", &st.Password)
		}
		components.Row(ctx, func() {
			components.Button(ctx, "取消", onCancel)
			components.Option(ctx, "确认导入", true, func() {
				if creating && st.Password != st.ConfirmPwd {
					st.Password, st.ConfirmPwd = "", ""
					st.ErrorMsg = "两次输入的密码不一致"
					return
				}
				st.ConfirmPwd = ""
				var (
					acc model.AccountMeta
					err error
				)
				switch st.Mode {
				case "mnemonic":
					acc, err = v.CreateFromMnemonic(strings.TrimSpace(st.SecretText), st.Password)
				case "private_key":
					acc, err = v.ImportPrivateKey(st.Label, st.Chain, st.SecretText, st.Password)
				default:
					return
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

func RenderReceivePage(ctx *mygo.Context, loc *i18n.Localizer, acc model.AccountMeta, selectedChain, network string, chooseNetwork func() bool, copyAddress func(string), onBack func()) {
	components.Header(ctx, loc.T("nav.receive"), onBack)
	if chooseNetwork() {
		return
	}
	addr := map[string]string{"ETH": acc.Addresses.ETH, "BTC": acc.Addresses.BTC, "SOL": acc.Addresses.SOL}[selectedChain]
	components.Card(ctx, func() {
		components.Section(ctx, network, acc.Name)
		if addr == "" {
			components.Alert(ctx, loc.T("receive.missing"))
			return
		}
		size := 190
		if _, h := ctx.Size(); h < 700 {
			size = 148
		}
		components.QRCode(ctx, addr, size)
		label := "收款地址"
		if selectedChain == "BTC" {
			if f, ok := acc.Bitcoin.Find(addr); ok {
				label += " · " + f.Name()
			}
		}
		components.Label(ctx, label)
		components.CodeBlock(ctx, addr)
		components.Primary(ctx, loc.T("receive.copy"), func() { copyAddress(addr) })
	})
	components.Note(ctx, loc.T("receive.note"))
}
