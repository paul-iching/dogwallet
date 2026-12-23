package ui

import (
	"fmt"

	"dogwallet/internal/model"
	c "dogwallet/internal/ui/components"
	"dogwallet/internal/wc"

	native "github.com/egoist/mygo/ui"
)

func (a *WalletApp) proposalIDs(p *wc.ProposalEvent) []uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	var ids []uint64
	wanted := p.RequiredChains
	if len(wanted) == 0 {
		wanted = []string{fmt.Sprintf("eip155:%d", a.ActiveChainID)}
	}
	for _, chain := range wanted {
		found := false
		for _, n := range a.Chains {
			if n.IsEnabled && chain == fmt.Sprintf("eip155:%d", n.ChainID) {
				found = true
				ids = append(ids, n.ChainID)
				break
			}
		}
		if !found {
			return nil
		}
	}
	return ids
}

func (a *WalletApp) renderRequest(ctx *native.Context, acc model.AccountMeta, p *wc.ProposalEvent, r *wc.SignRequestEvent) {
	owner := acc.Addresses.ETH
	var ids []uint64
	var problem error
	var origin, body string
	if p != nil {
		c.Title(ctx, "DApp 连接请求")
		origin = wc.Origin(p.ProposerURL)
		ids = a.proposalIDs(p)
		if origin == "" || len(ids) == 0 {
			problem = fmt.Errorf("来源、请求的网络或权限不受支持")
		}
	} else {
		c.Title(ctx, "DApp 签名请求")
		origin, body, problem = a.wcClient.Review(*r, owner)
	}
	if owner == "" || acc.Type == model.AccountWatchOnly {
		problem = fmt.Errorf("该账户无法签名")
	}
	c.Card(ctx, func() {
		c.Label(ctx, "应用声明的来源 · 未验证")
		if origin != "" {
			c.CodeBlock(ctx, origin)
		}
		c.Label(ctx, acc.Name)
		if owner != "" {
			c.CodeBlock(ctx, owner)
		}
		if r != nil {
			c.Caption(ctx, fmt.Sprintf("网络 ID %d · %s", r.ChainID, r.Method))
		} else if problem == nil {
			c.Text(ctx, fmt.Sprintf("授权网络 ID %v", ids))
			c.Caption(ctx, "允许查看地址并请求消息及结构化数据签名。每次签名需要单独确认。")
		}
	})
	finish := func(approve bool) {
		a.mu.Lock()
		if !a.Unlocked || a.ActiveAccount.ID != acc.ID || a.WCState.PendingProposal != p || a.WCState.PendingSignReq != r {
			a.mu.Unlock()
			return
		}
		pwd := a.WCState.SignPassword
		a.WCState.SignPassword = ""
		a.WCState.PendingProposal = nil
		a.WCState.PendingSignReq = nil
		a.mu.Unlock()
		var err error
		result := "已拒绝请求"
		switch {
		case !approve:
			if p != nil {
				err = a.wcClient.RejectSessionRequest(p.PairingTopic, p.ID, "User rejected")
			} else {
				err = a.wcClient.RejectSessionRequest(r.SessionTopic, r.RequestID, "User rejected")
			}
		case p != nil:
			_, err = a.wcClient.ApproveSession(*p, owner, ids)
			result = "已批准连接"
		default:
			err = a.vaultMgr.WithDecryptedSecret(acc.ID, "ETH", pwd, func(secret []byte) error {
				if r.Method == "personal_sign" {
					_, e := a.wcClient.HandlePersonalSign(*r, string(secret))
					return e
				}
				_, e := a.wcClient.HandleSignTypedDataV4(*r, owner, string(secret))
				return e
			})
			result = "已发送签名"
		}
		if err != nil {
			result = "请求未完成，请核对密码和连接状态后重新发起。"
		}
		a.mu.Lock()
		if a.Unlocked {
			a.GlobalToast = result
		}
		a.mu.Unlock()
		ctx.Invalidate()
	}
	c.Button(ctx, "拒绝请求", func() { finish(false) })
	if problem != nil {
		c.Alert(ctx, problem.Error())
		return
	}
	if p != nil {
		c.Primary(ctx, "允许连接", func() { finish(true) })
		return
	}
	c.Note(ctx, "签名可能授予资产操作权限。请核对来源和完整内容，不理解时拒绝请求。")
	c.Label(ctx, "待签内容")
	c.CodeBlock(ctx, body)
	c.PasswordInput(ctx, "解锁密码", &a.WCState.SignPassword)
	c.Primary(ctx, "确认签名", func() { finish(true) })
}
