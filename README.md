# DogWallet Native (`dogwallet`)

纯 Go（`CGO_ENABLED=0`）编写的跨平台原生多链非托管桌面加密钱包，基于 `egoist/mygo` 原生渲染器、`lobehub/lobe-mygo` 组件库与内嵌 `modernc.org/sqlite` WAL 持久化引擎构建，支持 **Ethereum / EVM Layer 2**、**Bitcoin** 与 **Solana** 生态。

---

> **学习提示**：旧版本随机生成的 SOL 地址仍无法仅凭助记词恢复，请保留原密钥库和对应私钥。本次已实现确定性派生、原生币转账预记录和状态追踪，已通过本地编译和自动化测试，真实节点联调仍待完成。请使用测试数据，详见[架构分析与源码学习路线](docs/ARCHITECTURE.md)。

**内部测试版 v1.0.0-rc.6** · 请先阅读[安全评估与密钥库升级](docs/SECURITY.md)。v1 改密后升级为 v2，旧版本无法打开新库。

## GG 数据目录

本版本默认使用 `~/.gg-rc6`，首次运行会创建独立的数据目录。旧版 GG 的 `~/.gg` 与原 DogWallet 的 `~/.dogwallet-native` 均保留。请勿将旧版 GG 的密钥库或 SQLite 文件直接复制到新目录。

## 多账户使用

点击资产首页或单网络页左上角的**账户名 ▾**，也可以从「偏好设置 → 切换账户」进入。点击头像仍可进入安全中心。

- 在列表中搜索账户名或地址，点击目标账户即可切换。下次解锁时会恢复上次选中的账户。
- 点击「添加账户」。默认显示「导入私钥」。选择 ETH（Hex）、BTC（主网压缩 WIF）或 SOL（Base58），输入对应私钥和当前解锁密码，点击「添加并切换」。
- 「导入助记词」接受 12、15、18、21 或 24 个英文 BIP-39 单词。每套助记词恢复 ETH、BTC、SOL 默认路径的首个账户，不支持额外的 BIP-39 口令。
- **导入第二套助记词会升级到 v3，旧版客户端无法打开。** 请先离线备份原密钥库，并分别备份各账户的助记词和单独导入的私钥。仅添加私钥或观察地址不会触发这次升级。
- 「观察地址」可查看资产和交易、展示收款地址，不能签名或转账。
- 目标账户支持当前网络时保留网络视图，否则返回资产总览。切换账户时按该账户的偏好恢复 BTC 默认地址。

[查看账户切换和添加页面](docs/UI_PAGES.md#多账户)

## 核心特性

- [代币发送、交易模拟、近期入账同步与收益曲线](docs/TRANSFERS_AND_INSIGHTS.md)

- **非托管密钥库（Vault）**：支持创建新 HD 助记词钱包（BIP-39）、导入助记词/私钥/只读观察账户，新密钥库采用 `Argon2id` 与 `AES-256-GCM` 独立盐值加密，校验地址和密钥绑定，兼容 v1 解锁，并内置防暴力破解限流与空闲自动锁屏。
- **多链资产与交易**：
  - **EVM / Layer 2**：内置 Ethereum Mainnet、Base Mainnet、Arbitrum One，支持自定义 EVM 链探测、EIP-1559 动态费用、OP Stack L1 Data Fee 估算、ERC-20 转账及同 Nonce 加速/取消（Replace Tx）。
  - **Bitcoin**：支持 Native SegWit（P2WPKH）UTXO 查询、Branch and Bound（BnB）无找零选币与 BIP-125 RBF 费用替换。
  - **Solana**：支持 SOL 及 SPL / Token-2022 TLV 扩展解析与转账。
- **DApp 互联（WalletConnect v2）**：内置 WalletConnect v2 客户端，会话只在本次运行期间有效，支持配对、EIP-191 个人消息签名与 EIP-712 结构化数据签名。
- **基础设施与体验优化**：
  - **RPC 故障转移池（`RPCPool`）**：按节点延迟与熔断状态自动排序调度。
  - **交易状态追踪（`TxTracker`）**：后台轮询待确认交易状态并实时推送 UI 通知。
  - **地址簿与收款风控**：支持联系人管理、地址格式校验及跨链地址防呆告警。
  - **实时行情与多语言主题**：集成 CoinGecko 现货价格与 7 日走势图缓存，支持 `zh-CN` / `zh-TW` / `en-US` 与两套内置主题，默认极客暗灰，可切换为清爽亮色。
- **统一配置中心（`config.json`）**：支持通过 `config.json`、`-config` 启动参数与环境变量集中配置数据目录、窗口尺寸、UI 默认偏好、WalletConnect、各链 RPC 节点及服务超时/轮询参数。

---

## 项目目录结构

```text
.
├── cmd/wallet/main.go               # 应用入口、配置加载与依赖装配
├── config.json                      # 默认应用配置文件
├── Makefile                         # 构建、测试与多平台打包入口
├── scripts/build_release.sh         # macOS / Windows / Linux 跨平台发布脚本
├── internal/
│   ├── config/                      # config.json 加载、合并、校验与单元测试
│   ├── model/                       # 核心数据模型（账户、加密结构、链配置）
│   ├── vault/                       # 助记词/私钥加密存储、派生与限流器
│   ├── infra/                       # SQLite 缓存、RPC 连接池、行情、交易追踪、地址簿
│   ├── chains/
│   │   ├── btc/                     # Bitcoin Mempool 客户端、BnB 选币与 RBF
│   │   ├── evm/                     # EVM 服务、ERC-20、同 Nonce 替换交易
│   │   └── sol/                     # Solana SPL / Token-2022 服务
│   ├── wc/                          # WalletConnect v2 客户端与 EIP-712 签名
│   └── ui/                          # MyGo 界面调度、页面、主题与国际化
└── docs/                            # 项目文档中心
```

---

## 快速开始

### 1. 环境准备
- Go `1.27.3` 或更高版本

### 2. 配置 `config.json`
项目根目录已内置 [config.json](config.json)，可根据需要调整 RPC 节点、WalletConnect `project_id` 或窗口尺寸。配置加载优先级如下：
1. 启动参数 `-config /path/to/config.json`
2. 环境变量 `DOGWALLET_CONFIG`
3. 当前工作目录下的 `./config.json`
4. 数据目录下的 `~/.gg-rc6/config.json`
5. 若以上均不存在，则使用内置默认配置

> 注：环境变量 `WC_PROJECT_ID` 可随时覆盖 `config.json` 中的 `walletconnect.project_id`。

### 3. 本地运行与测试
```bash
# 生成/同步依赖校验文件（首次拉取仓库后执行）
go mod tidy

# 运行全部测试
make test

# 启动桌面应用
make dev
```

---

## 相关文档

- [Rabby 与 Phantom 交互对照、发布检查与已知限制](docs/RELEASE_READINESS.md)

- **Phantom 功能对照**：[资产管理、交易查询、账户设置与剩余缺口](docs/PHANTOM_COMPARISON.md)
- [桌面钱包 22 个页面预览与窄窗口对照](docs/UI_PAGES.md)
- **UI/UX 设计规格书**：[主题色板、排版与页面组件](docs/UI_UX_SPEC.md)
- **需求文档**：[docs/REQUIREMENTS.md](docs/REQUIREMENTS.md)
- **技术架构文档**：[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md)
- **部署文档**：[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md)
- **多链协议说明**：[docs/PROTOCOLS.md](docs/PROTOCOLS.md)
- **安全与密码学规范**：[docs/SECURITY.md](docs/SECURITY.md)
- **用户使用手册**：[docs/USER_GUIDE.md](docs/USER_GUIDE.md)
