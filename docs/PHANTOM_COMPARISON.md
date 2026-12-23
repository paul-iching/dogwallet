# DogWallet 与 Phantom 核心体验对照

2026-12-14 · DogWallet 桌面端。范围为账户、持仓、交易与设置。截图使用模拟数据，见 [UI 规格](UI_UX_SPEC.md)。

| Phantom 官方参考 | DogWallet 当前入口 | 仍有的差距 |
|---|---|---|
| [账户管理](https://help.phantom.com/articles/28355057809299) | 首页切换已有账户，偏好设置中重命名 | 同一助记词下新增多个派生账户、头像选择 |
| [自动锁屏](https://help.phantom.com/articles/turn-on-auto-lock-in-your-phantom-app-28951350406803) | 偏好设置选择空闲时长，底部立即锁屏 | 未覆盖全部时长 |
| [管理隐藏资产](https://help.phantom.com/articles/42969287602963) | 资产管理支持搜索、置顶、隐藏、恢复，支持 SPL、Token-2022 余额及手动添加 ERC-20 | 自动识别垃圾资产、NFT 展示、EVM 代币自动发现、代币美元估值 |
| [收款](https://help.phantom.com/articles/4406393831187) | 单网地址、二维码、复制地址 | [已接通 ERC-20、SPL 和 Token-2022 直接转账](TRANSFERS_AND_INSIGHTS.md)，尚无独立代币行情页 |
| [交易记录](https://help.phantom.com/articles/35862137120019) | 近期链上入账同步、本地分页、组合筛选、搜索、哈希复制 | 尚未自动索引全链入账和历史交易 |
| [浏览器核验](https://help.phantom.com/articles/45592795487123) | ETH、Base、Arbitrum、BTC、Solana 的交易卡片 | 自定义网络不自动打开外链 |
| [兑换](https://help.phantom.com/articles/5985106844435) | 未接入 | 需要报价、路由、滑点与最低到账量校验、签名前模拟和成交结果跟踪 |
| [SOL 质押](https://help.phantom.com/articles/4406374138771) | 未接入 | 需要验证节点、委托、解除委托、提取及奖励记录 |

## 实现与验证

- [持仓读取](../internal/holdings/read.go) 只读取公开地址。EVM 核对链 ID 后调用 decimals、balanceOf 和可选的 symbol。Solana 分别查询两个程序，检查归属和精度。数量用大整数转换。该模块不请求签名。
- [资产管理](../internal/ui/assets.go) 复用配置的 RPC 节点，最多并发 4 个任务，超时 18 秒。离开、换账户和锁屏时取消读取并丢弃过期结果。RPC 服务端可见被查询的公开地址。置顶、隐藏及跟踪合约写入以账户 ID 区分的本地缓存。
- [交易记录](../internal/ui/pages/history.go) 基于 SQLite 已保存的数据。点击外链会把交易哈希交给相应浏览器网站。未配置的网络或无效哈希不提供跳转。
- 回归命令为 `go test -count=1 -mod=readonly ./...`、`go vet -mod=readonly ./...` 和 `go build -mod=readonly ./cmd/wallet`。测试采用临时钱包、模拟链与进程内请求。仍需真实节点联调，尤其要检查 RPC 限流、Solana 大量持仓和非标准代币返回。
