> 本仓库按 RC6 规格在 GitHub 上重写。尚未达到规格中的生产就绪标准。Go 1.27.3 + Argon2id v2/v3、WalletConnect 仅内存、SOL 仅 finalized、主题仅 dark_slate/light_clean。

# DogWallet Native 需求文档 (Requirements Specification)

## 1. 文档概述
本文档定义 **DogWallet Native**（基于 Go 开发的跨平台非托管多链桌面加密钱包）的功能性需求、非功能性需求与配置化需求，作为架构设计、开发实现与测试验收的基准。

### 1.1 目标用户
- 需要在桌面端（macOS / Windows / Linux）安全管理多链数字资产的个人用户。
- 需要连接 EVM DApp（通过 WalletConnect v2）进行消息签名或交易授权的开发者与 Web3 用户。
- 需要自定义私有/公共 RPC 节点、防篡改本地存储与可配置化运行参数的进阶用户。

---

## 2. 功能性需求 (Functional Requirements)

### FR-01 钱包与密钥管理（Vault）
- **FR-01.1 创建钱包**：支持生成 BIP-39 助记词并派生 ETH、BTC、SOL 多链地址。
- **FR-01.2 导入钱包**：支持通过助记词、单链私钥或只读观察地址（Watch-Only）导入账户。
- **FR-01.3 解锁与锁屏**：
  - 应用启动后若存在本地密钥库（`wallet-store.json`），默认进入解锁页；否则进入欢迎引导页。
  - 支持手动立即锁屏与基于无操作时长的空闲自动锁屏（默认 5 分钟，可配置）。
- **FR-01.4 防暴力破解限流**：连续输错密码达阈值（5 次）后触发临时锁定（60 秒），状态持久化于 `.vault-ratelimit.json`。

### FR-02 多链资产管理与交易
- **FR-02.1 Ethereum / EVM Layer 2**：
  - 预置 Ethereum Mainnet（ChainID `1`）、Base Mainnet（`8453`）、Arbitrum One（`42161`）。
  - 支持用户添加自定义 EVM 网络并自动探测 ChainID 与 RPC 连通性。
  - 支持原生代币与 ERC-20 代币余额查询及转账，支持 EIP-1559 费率档位与 OP Stack L1 Data Fee 估算。
  - 支持对 Pending 状态的 EVM 交易执行同 Nonce 加速或取消替换（Replace Tx）。
- **FR-02.2 Bitcoin**：
  - 支持 Legacy、Nested SegWit、Native SegWit、Taproot 地址的收款、付款、按当前所选地址独立展示余额和交易、按账户持久保存默认地址类型及私钥导出。支持查询地址 UTXO 及推荐手续费率（`fastestFee` / `halfHourFee` / `hourFee` 等）。
  - 支持 Branch and Bound（BnB）无找零选币策略与仅限原生 P2WPKH 的 BIP-125 RBF（Replace-By-Fee）手续费替换。
- **FR-02.3 Solana**：
  - 支持查询 SOL 余额及 SPL / Token-2022（含 TLV 扩展字段解析）转账。

### FR-03 交易追踪与历史记录
- **FR-03.1 历史记录持久化**：广播前保存交易哈希、账户、网络、收款地址、金额、费用及适用的 Nonce。新交易不在缓存中保存可再次广播的已签名原文。
- **FR-03.2 后台状态追踪**：`TxTracker` 按配置周期自动轮询 Pending 交易状态，状态变更（`confirmed` / `replaced` / `failed`）后更新数据库并触发 UI 全局提示。

### FR-04 地址簿与收款风控
- **FR-04.1 联系人管理**：支持按链新增、编辑、搜索与删除联系人地址及备注。
- **FR-04.2 发送前校验与防护**：在用户输入接收地址时自动校验地址格式合法性，匹配地址簿联系人标签，并对潜在跨链地址误填或格式异常发出警告。

### FR-05 WalletConnect v2 DApp 互联
- **FR-05.1 会话配对与隔离**：使用 WC URI 配对 DApp。会话密钥仅保存在内存中，重启后重新配对。
- **FR-05.2 签名审批**：支持接收 DApp 的会话提议（Proposal）与签名请求（EIP-191 / EIP-712 等），在 UI 展示摘要并要求用户输入钱包密码确认后签名返回。

### FR-06 行情数据与界面偏好
- **FR-06.1 现货价格与走势图**：定期拉取 ETH、BTC、SOL 等现货 USD 价格、24 小时涨跌幅及 7 日价格走势图，并按 TTL 缓存至 SQLite。
- **FR-06.2 个性化设置**：支持切换主题（`dark_slate` 默认 / `light_clean`）、语言（`zh-CN` / `zh-TW` / `en-US`）与余额隐藏模式，用户偏好持久化保存。

---

## 3. 配置化需求 (`config.json`)

为避免关键运行参数散落硬编码，系统需通过 `config.json` 提供集中化配置能力：
- **CR-01 多路径加载与局部覆盖**：支持 `-config`、`DOGWALLET_CONFIG`、`./config.json`、`~/.dogwallet-native/config.json` 四级查找；支持仅编写部分 JSON 字段，其余字段自动回退默认值；缺失可选配置文件时不阻塞启动。
- **CR-02 环境变量覆盖**：支持 `WC_PROJECT_ID` 覆盖 `walletconnect.project_id`。
- **CR-03 可配置范围**：
  - `app`：数据目录（支持 `~` 展开）、窗口标题、初始宽高。
  - `ui`：默认主题、默认语言、自动锁屏分钟数、默认隐藏余额开关、行情轮询间隔（秒）。
  - `walletconnect`：Project ID、Relay WebSocket URL。
  - `networks`：Solana RPC 列表、BTC Mempool API 列表、EVM 链预设列表。
  - `services`：CoinGecko API Base URL、行情请求超时、现货/走势图缓存 TTL、交易追踪轮询间隔。

---

## 4. 非功能性需求 (Non-Functional Requirements)

| 类别 | 要求说明 |
| :--- | :--- |
| **安全性** | 私钥与助记词永不以明文落盘；AES-256-GCM 加密与 Argon2id 密钥派生，v1 只兼容原 PBKDF2 参数；文件写入采用临时文件 + `fsync` + 原子重命名；锁屏时清理内存中的密码与敏感状态。 |
| **可用性与容错** | 多 RPC 节点支持延迟评估与失败熔断（连续失败 3 次熔断 30 秒），自动切换备用节点；行情与缓存数据支持过期清理。 |
| **跨平台与分发** | 纯 Go（`CGO_ENABLED=0`）无 CGO 依赖编译，单二进制分发，支持 macOS（arm64 / amd64 / Universal）、Windows（amd64 / arm64 无控制台 GUI）、Linux（amd64 / arm64）。 |
| **可维护性** | 分层清晰（`cmd` / `config` / `ui` / `chains` / `infra` / `vault` / `wc`），核心密码学、选币、配置与协议解析逻辑具备单元测试覆盖。 |
