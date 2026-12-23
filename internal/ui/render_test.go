package ui

import (
	"image/png"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"dogwallet/internal/infra"
	"dogwallet/internal/model"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/pages"
	"dogwallet/internal/ui/theme"
	"dogwallet/internal/vault"

	native "github.com/egoist/mygo/ui"
)

func TestTransferUnits(t *testing.T) {
	for _, tc := range []struct{ chain, input, want string }{
		{"ETH", "0.04", "40000000000000000"}, {"BTC", "0.001", "100000"}, {"SOL", "0.000000001", "1"}, {"BTC", "0.000000001", ""}, {"ETH", "1e3", ""}, {"SOL", "-1", ""}, {"BTC", "0", ""}, {"SOL", "18446744074", ""},
	} {
		got, err := parseTransfer(tc.input, tc.chain)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%+v got %s %v", tc, got, err)
		}
	}
}
func testWallet() *WalletApp {
	acc := model.AccountMeta{ID: "demo", Name: "主钱包", Type: model.AccountMnemonic, Addresses: model.AccountAddresses{ETH: "0x0000000000000000000000000000000000000001", BTC: "demo", SOL: "demo"}}
	a := &WalletApp{Page: "dashboard", Unlocked: true, themeMgr: theme.NewManager(theme.ThemeDarkSlate), loc: i18n.NewLocalizer(i18n.LangZhCN), Accounts: []model.AccountMeta{acc}, ActiveAccount: acc, ActiveChainID: 1, Chains: []model.ChainConfig{{ChainID: 1, Name: "Ethereum", NativeSymbol: "ETH", IsEnabled: true, Decimals: 18}}, HistoryView: &pages.HistoryView{}, NativeBal: map[string]float64{"evm_1": 2, "BTC": 0.05, "SOL": 8}, Prices: map[string]infra.CoinPrice{"ETH": {USD: 3200}, "BTC": {USD: 96000}, "SOL": {USD: 160}}, ReceiveChain: "ETH", SendState: SendFormState{Chain: "ETH"}}
	a.HistoryView.AddTransaction(pages.HistoryTxItem{Hash: "0x1234", Chain: "ETH", Status: "pending", AmountDisplay: "0.04 ETH", Timestamp: 1797228000})
	return a
}
func TestWalletViews(t *testing.T) {
	a := testWallet()
	var err error
	a.vaultMgr, err = vault.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.HistoryView.SetTransactions([]pages.HistoryTxItem{{Hash: "0x" + strings.Repeat("ab", 32), Chain: "ETH", ChainID: 8453, Direction: "in", Status: "confirmed", AmountDisplay: "0.04 ETH", Timestamp: 1797228000}})
	a.ContactsState.Items = []infra.ContactRecord{{ID: "demo", Label: "日常收款", Chain: "ETH", ChainID: 1, Address: a.ActiveAccount.Addresses.ETH, Memo: "仅用于演示地址簿"}}
	a.balanceTime = time.Unix(1797228000, 0)
	for k, v := range a.Prices {
		v.HasChange = true
		v.Change24hPct = map[string]float64{"BTC": 1.68, "SOL": -2.31, "ETH": 3.14}[k]
		a.Prices[k] = v
	}
	a.accountName = a.ActiveAccount.Name
	a.Prefs.AutoLockMinutes = 5
	a.Prefs.Language = i18n.LangZhCN
	a.Chains = append(a.Chains, model.ChainConfig{ChainID: 8453, Name: "Base", NativeSymbol: "ETH", Decimals: 18, IsEnabled: true}, model.ChainConfig{ChainID: 42161, Name: "Arbitrum One", NativeSymbol: "ETH", Decimals: 18, IsEnabled: true})
	a.NativeBal["evm_8453"] = 0.25
	a.NativeBal["evm_42161"] = 0.1
	a.ImportState.Mode = "mnemonic"
	a.CreateState.Step = 1
	a.CreateState.Mnemonic = "one two three four five six seven eight nine ten eleven twelve"
	for _, name := range []string{"dashboard", "assets", "receive", "send", "welcome", "create", "import", "unlock", "settings", "history", "security", "password", "private-key", "mnemonic", "contacts", "networks", "network", "wc", "performance", "tokenreview", "accounts", "add-account", "add-mnemonic"} {
		a.Page = name
		a.Unlocked = name != "welcome" && name != "unlock" && name != "create" && name != "import"
		switch name {
		case "accounts":
			a.ReceiveChain = "ETH"
			a.Accounts = append(a.Accounts,
				model.AccountMeta{ID: "key", Name: "日常支付", Type: model.AccountPrivateKey, Addresses: model.AccountAddresses{SOL: "So11111111111111111111111111111111111111112"}},
				model.AccountMeta{ID: "watch", Name: "长期持有", Type: model.AccountWatchOnly, Addresses: model.AccountAddresses{BTC: bitcoinDemo().ActiveAccount.Addresses.BTC}},
				model.AccountMeta{ID: "eth", Name: "链上交互", Type: model.AccountPrivateKey, Addresses: model.AccountAddresses{ETH: "0x1111111111111111111111111111111111112345"}},
			)
		case "add-mnemonic":
			a.Page = "add-account"
			a.ImportState = pages.ImportWalletState{Mode: "mnemonic", Chain: "ETH"}
		case "add-account":
			a.ImportState = pages.ImportWalletState{Mode: "private_key", Chain: "ETH"}
		case "security", "password", "private-key", "mnemonic":
			a.Page = "security"
			a.SecurityState = pages.SecurityPageState{Chain: "ETH"}
			if name != "security" {
				a.SecurityState.Open(pages.SecuritySection(name))
			}
		}
		if name == "history" {
			for i, item := range []pages.HistoryTxItem{
				{Chain: "BTC", Direction: "out", Status: "pending", AmountDisplay: "0.002 BTC"},
				{Chain: "SOL", Direction: "in", Status: "confirmed", AmountDisplay: "2.4 SOL"},
				{Chain: "ETH", ChainID: 1, Direction: "out", Status: "failed", AmountDisplay: "0.2 ETH"},
				{Chain: "ETH", ChainID: 42161, Direction: "out", Status: "confirmed", AmountDisplay: "25 USDC"},
			} {
				item.ToAddress = "0x1111111111111111111111111111111111112345"
				if item.Chain != "ETH" {
					item.ToAddress = ""
				}
				item.Hash = strings.Repeat(string(rune('a'+i)), 64)
				item.Timestamp = 1797231600 - int64(i)*36000
				a.HistoryView.AddTransaction(item)
			}
		}

		if name == "network" {
			a.selectNetwork("BTC")
		} else {
			a.networkKey = ""
		}
		if name == "performance" {
			a.stats.days = 7
			for i, g := range []float64{0, 15, 13, 32, 54, 35, 42, 88, 96, 63, 74, 83, 110, 132, 109, 117, 153, 166, 151, 172, 189, 176, 210, 202, 217, 245, 232, 254, 268, 285, 262, 280} {
				value := 12820 + g
				if i >= 16 {
					value += 500
				}
				a.stats.points = append(a.stats.points, infra.Point{Time: 1797228000 - int64(31-i)*18000, Value: value, Gain: g})
			}
		}
		if name == "tokenreview" {
			a.Page = "send"
			a.SendState = SendFormState{Chain: "ETH", AssetSymbol: "DEMO", TokenContract: "0x" + strings.Repeat("11", 20), TokenDecimals: 6, review: &review{nativeSymbol: "ETH", chain: "ETH", network: "Base · ID 8453", display: "12.5 DEMO", raw: "12500000", contract: "0x" + strings.Repeat("11", 20), address: "0x" + strings.Repeat("22", 20), decimals: 6}, quote: &simulation{gas: 58000, cap: big.NewInt(10000000), summary: "EVM 调用模拟通过", fee: "Gas 上限 58000 · 580000000000 wei（不含额外 L1 费用）", expires: time.Now().Add(45 * time.Second)}}
		}
		for _, pal := range a.themeMgr.AllThemes() {
			a.themeMgr.SetTheme(pal.ID)
			tt := native.NewTester(a.Render, 460, 760)
			tt.Frame()
			if dir := os.Getenv("WALLET_PREVIEWS"); dir != "" {
				f, err := os.Create(filepath.Join(dir, name+"-"+string(pal.ID)+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
			tt.SetSize(360, 640)
			tt.Frame()
			if dir := os.Getenv("WALLET_PREVIEWS"); dir != "" && pal.ID == theme.ThemeDarkSlate {
				f, err := os.Create(filepath.Join(dir, name+"-narrow-"+string(pal.ID)+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
		}
	}
}

func TestNavigationAndReview(t *testing.T) {
	a := testWallet()
	var err error
	a.cacheDB, err = infra.NewCacheDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tt := native.NewTester(a.Render, 460, 760)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v %v", label, err, tt.Texts())
		}
		tt.Frame()
	}
	a.ContactsState.Items = []infra.ContactRecord{{Chain: "ETH", ChainID: 1, Label: "常用地址", Address: a.ActiveAccount.Addresses.ETH}, {Chain: "ETH", ChainID: 8453, Label: "其他链"}}
	click("发送")
	click("从地址簿选择")
	if strings.Contains(strings.Join(tt.Texts(), ""), "其他链") {
		t.Fatal("wrong network")
	}
	click("常用地址")
	if a.SendState.RecipientInput != a.ActiveAccount.Addresses.ETH || a.SendState.picker {
		t.Fatal("contact selection failed")
	}
	a.SendState.AmountInput = "0.04"
	tt.Frame()
	click("复核转账")
	if a.SendState.review == nil || a.SendState.review.raw != "40000000000000000" {
		t.Fatalf("review missing %v", tt.Texts())
	}
	click("←")
	if a.SendState.review != nil || a.SendState.AmountInput != "0.04" {
		t.Fatal("back should preserve draft only")
	}
	click("BTC")
	if a.SendState.AmountInput != "" || a.SendState.RecipientInput != "" {
		t.Fatal("stale cross-network draft")
	}
	click("←")
	click("收款")
	click("SOL")
	if a.ReceiveChain != "SOL" {
		t.Fatal("wrong chain")
	}
	click("←")
	click("偏好设置")
	if !slices.Contains(tt.Texts(), "✓  极客暗灰（默认）") || len(a.themeMgr.AllThemes()) != 2 {
		t.Fatal("unexpected default theme or number of choices")
	}
	click("清爽亮色")
	if a.themeMgr.Current().ID != theme.ThemeLightClean {
		t.Fatal("theme did not change")
	}
	click("←")
	a.Prefs.HideBalance = true
	tt.Frame()
	for _, value := range []string{"0.04 ETH", "2 ETH", "$12,480.00"} {
		if slices.Contains(tt.Texts(), value) {
			t.Fatal("visible when hidden", value)
		}
	}
}

func TestPortfolioSwitching(t *testing.T) {
	a := testWallet()
	a.Chains = append(a.Chains, model.ChainConfig{ChainID: 8453, Name: "Base", NativeSymbol: "ETH", Decimals: 18, IsEnabled: true}, model.ChainConfig{ChainID: 9, Name: "Disabled", NativeSymbol: "ETH"})
	a.NativeBal["evm_8453"] = 0.25
	a.HistoryView.AddTransaction(pages.HistoryTxItem{Chain: "BTC", Hash: "receipt", ToAddress: a.ActiveAccount.Addresses.BTC, Direction: "in", Status: "confirmed", AmountDisplay: "0.01 BTC"})
	a.HistoryView.AddTransaction(pages.HistoryTxItem{Chain: "SOL", Hash: "failed", Direction: "in", Status: "failed"})
	tt := native.NewTester(a.Render, 460, 760)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v %v", label, err, tt.Texts())
		}
		tt.Frame()
	}
	if !slices.Contains(tt.Texts(), "$13,280.00") || a.portfolioLocked().Received != 1 {
		t.Fatal(tt.Texts())
	}
	click("已收款")
	if !slices.Contains(tt.Texts(), "0.01 BTC") || slices.Contains(tt.Texts(), "0.04 ETH") {
		t.Fatal(tt.Texts())
	}
	for _, tc := range []struct{ label, key, family string }{{"Bitcoin", "BTC", "BTC"}, {"Solana", "SOL", "SOL"}, {"Base · 8453", "evm_8453", "ETH"}} {
		click("切换网络")
		if slices.Contains(tt.Texts(), "Disabled · 9") {
			t.Fatal("disabled network")
		}
		click(tc.label)
		if a.networkKey != tc.key || a.Page != "network" || len(a.portfolioLocked().Assets) != 1 {
			t.Fatal(tt.Texts())
		}
		click("发送")
		if a.SendState.Chain != tc.family {
			t.Fatal("incorrect send chain")
		}
		click("←")
		click("收款")
		if a.ReceiveChain != tc.family {
			t.Fatal("incorrect receive chain")
		}
		click("←")
		if a.Page != "network" {
			t.Fatal("missing network return")
		}
		click("← 资产总览")
		if a.networkKey != "" || !slices.Contains(tt.Texts(), "$13,280.00") {
			t.Fatal(tt.Texts())
		}
	}
	if a.ActiveChainID != 8453 {
		t.Fatal("incorrect EVM chain")
	}
}

func TestSecurityNetworksAndHome(t *testing.T) {
	const password = "test-only-pass"
	a := testWallet()
	var err error
	a.vaultMgr, err = vault.NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	words, err := vault.GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	acc, err := a.vaultMgr.CreateFromMnemonic(words, password)
	if err != nil {
		t.Fatal(err)
	}
	a.ActiveAccount, a.Accounts = acc, []model.AccountMeta{acc}
	a.selectNetwork("BTC")
	tt := native.NewTester(a.Render, 460, 760)
	tt.Frame()
	click := func(s string) {
		t.Helper()
		if tt.Click(s) != nil {
			t.Fatalf("missing control %s", s)
		}
		tt.Frame()
	}
	click("安全中心")
	st := &a.SecurityState
	if st.Chain != "BTC" {
		t.Fatal("wrong initial network")
	}
	click("导出私钥")
	st.VerifyPwd = "bad-password"
	click("导出 BTC 私钥")
	if st.RevealedSecret != "" || st.VerifyPwd != "" || st.StatusMsg == "" {
		t.Fatal("failed authentication")
	}
	for _, chain := range []string{"BTC", "SOL", "ETH"} {
		click(chain)
		if st.RevealedSecret != "" {
			t.Fatal("retained previous secret")
		}
		st.VerifyPwd = password
		click("导出 " + chain + " 私钥")
		if st.RevealedSecret == "" || st.VerifyPwd != "" || st.StatusMsg != "" {
			t.Fatalf("failed export %s", chain)
		}
		dst, err := vault.NewManager(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		imported, err := dst.ImportPrivateKey("check", chain, st.RevealedSecret, password)
		if err != nil {
			t.Fatalf("invalid %s export", chain)
		}
		want := map[string]model.AccountAddresses{"ETH": {ETH: acc.Addresses.ETH}, "BTC": {BTC: acc.Addresses.BTC}, "SOL": {SOL: acc.Addresses.SOL}}
		if imported.Addresses != want[chain] {
			t.Fatalf("%s address mismatch", chain)
		}
		if chain == "SOL" {
			st.ExpireAtUnix = 1
			tt.Frame()
			if st.RevealedSecret != "" {
				t.Fatal("expired key still visible")
			}
		}
	}
	click("资产")
	if a.Page != "dashboard" || a.networkKey != "" || *st != (pages.SecurityPageState{}) {
		t.Fatal("home must reset network and security state")
	}
	a.ActiveAccount.Type = model.AccountWatchOnly
	click("安全中心")
	if slices.Contains(tt.Texts(), "备份助记词") || slices.Contains(tt.Texts(), "导出私钥") || slices.Contains(tt.Texts(), "BTC") {
		t.Fatal("watch only export controls")
	}
}

func TestAssetManagementAndActivity(t *testing.T) {
	a := testWallet()
	db, err := infra.NewCacheDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.cacheDB = db
	tt := native.NewTester(a.Render, 460, 760)
	tt.Frame()
	click := func(s string) {
		t.Helper()
		if err := tt.Click(s); err != nil {
			t.Fatal(s, err)
		}
		tt.Frame()
	}
	click("资产管理")
	a.assets.query = "bitcoin"
	tt.Frame()
	click("置顶")
	if a.portfolioLocked().Assets[0].Key != "BTC" {
		t.Fatal("pin")
	}
	click("隐藏")
	if !a.portfolioLocked().Assets[0].Muted {
		t.Fatal("hide")
	}
	click("资产")
	if !slices.Contains(tt.Texts(), "$12,480.00") || slices.Contains(tt.Texts(), "Bitcoin") {
		t.Fatal("visibility affected total")
	}
	a.ActiveAccount.ID = "other"
	a.loadAssetsLocked()
	if a.assets.prefs.Hidden["BTC"] {
		t.Fatal("preferences leaked across accounts")
	}
	a.ActiveAccount.ID = "demo"
	a.loadAssetsLocked()
	if !a.assets.prefs.Hidden["BTC"] {
		t.Fatal("preferences not saved")
	}
	click("资产管理")
	click("已隐藏")
	click("恢复")
	if a.assets.prefs.Hidden["BTC"] {
		t.Fatal("unhide")
	}
	click("资产")
	a.HistoryView.SetTransactions([]pages.HistoryTxItem{{Chain: "SOL", Direction: "out", Status: "failed", AmountDisplay: "1 SOL"}, {Chain: "BTC", ToAddress: a.ActiveAccount.Addresses.BTC, Direction: "in", Status: "confirmed", AmountDisplay: "1 BTC"}})
	click("交易记录")
	click("收款")
	if !slices.Contains(tt.Texts(), "1 BTC") || slices.Contains(tt.Texts(), "1 SOL") {
		t.Fatal("direction")
	}
	click("失败")
	if slices.Contains(tt.Texts(), "1 BTC") || slices.Contains(tt.Texts(), "1 SOL") {
		t.Fatal("direction and status")
	}
	click("发送")
	if !slices.Contains(tt.Texts(), "1 SOL") {
		t.Fatal("failed outgoing")
	}
}

func TestAccountSettings(t *testing.T) {
	a := testWallet()
	dir := t.TempDir()
	var err error
	a.vaultMgr, err = vault.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.cacheDB, err = infra.NewCacheDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	words, err := vault.GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	acc, err := a.vaultMgr.CreateFromMnemonic(words, "temporary-password")
	if err != nil {
		t.Fatal(err)
	}
	a.ActiveAccount = acc
	a.setPage("settings")
	tt := native.NewTester(a.Render, 460, 760)
	tt.Frame()
	if err := tt.Click("15"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if pages.LoadUserPreferences(a.cacheDB).AutoLockMinutes != 15 {
		t.Fatal("auto lock not saved")
	}
	a.accountName = "  日常钱包  "
	tt.Frame()
	if err := tt.Click("保存名称"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	reopened, err := vault.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := reopened.GetAccounts()[0]
	if got.ID != acc.ID || got.Addresses != acc.Addresses || got.Name != "日常钱包" || a.ActiveAccount.Name != got.Name {
		t.Fatal("rename failed")
	}
	if reopened.RenameAccount(acc.ID, "  ") == nil {
		t.Fatal("empty name")
	}
}

func TestContactMemoAndNetwork(t *testing.T) {
	a := testWallet()
	var err error
	a.cacheDB, err = infra.NewCacheDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.ContactsState.NewChain = "ETH"
	tt := native.NewTester(a.Render, 460, 760)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v %v", err, tt.Texts())
		}
		tt.Frame()
	}
	click("地址簿")
	click("新增联系人")
	a.ContactsState.NewLabel = "常用账户"
	a.ContactsState.NewAddress = a.ActiveAccount.Addresses.ETH
	tt.Frame()
	click("保存联系人")
	click("编辑备注")
	a.ContactsState.editMemo = "每月结算"
	tt.Frame()
	click("保存备注")
	items, err := a.cacheDB.ListContacts("ETH", "每月结算")
	if err != nil || len(items) != 1 || items[0].ChainID != 1 {
		t.Fatal("lost memo or network", items, err)
	}
	click("偏好设置")
	click("DApp 连接")
	click("←")
	if a.Page != "settings" {
		t.Fatal(a.Page)
	}
}
