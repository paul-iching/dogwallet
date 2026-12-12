# DogWallet Native (`dogwallet`)

纯 Go（`CGO_ENABLED=0`）编写的跨平台原生多链非托管桌面加密钱包，基于 `egoist/mygo` 原生渲染器、`lobehub/lobe-mygo` 组件库与内嵌 `modernc.org/sqlite` WAL 持久化引擎构建，支持 **Ethereum / EVM Layer 2**、**Bitcoin** 与 **Solana** 生态。

---

## 核心特性

- **非托管密钥库（Vault）**：支持创建新 HD 助记词钱包（BIP-39）、导入助记词/私钥/只读观察账户，采用 `PBKDF2-HMAC-SHA512`（100,000 次迭代）+ `AES-256-GCM` 独立盐值加密存储，并内置防暴力破解限流与空闲自动锁屏。
- **多链资产与交易**：
  - **EVM / Layer 2**：内置 Ethereum Mainnet、Base Mainnet、Arbitrum One，支持自定义 EVM 链探测、EIP-1559 动态费用、OP Stack L1 Data Fee 估算、ERC-20 转账及同 Nonce 加速/取消（Replace Tx）。
  - **Bitcoin**：支持 Native SegWit（P2WPKH）UTXO 查询、Branch and Bound（BnB）无找零选币与 BIP-125 RBF 费用替换。
  - **Solana**：支持 SOL 及 SPL / Token-2022 TLV 扩展解析与转账。
- **DApp 互联（WalletConnect v2）**：内置 WalletConnect v2 客户端，支持会话配对与持久化恢复、EIP-191 个人消息签名与 EIP-712 结构化数据签名。
- **基础设施与体验优化**：
  - **RPC 故障转移池（`RPCPool`）**：按节点延迟与熔断状态自动排序调度。
  - **交易状态追踪（`TxTracker`）**：后台轮询待确认交易状态并实时推送 UI 通知。
  - **地址簿与收款风控**：支持联系人管理、地址格式校验及跨链地址防呆告警。
  - **实时行情与多语言主题**：集成 CoinGecko 现货价格与 7 日走势图缓存，支持 `zh-CN` / `zh-TW` / `en-US` 与三套内置主题（`forest_neon` / `dark_slate` / `light_clean`）。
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
- Go `1.24.0` 或更高版本

### 2. 配置 `config.json`
项目根目录已内置 [config.json](file:///Users/yulei.hua/vwork/src/mywallet/config.json)，可根据需要调整 RPC 节点、WalletConnect `project_id` 或窗口尺寸。配置加载优先级如下：
1. 启动参数 `-config /path/to/config.json`
2. 环境变量 `DOGWALLET_CONFIG`
3. 当前工作目录下的 `./config.json`
4. 数据目录下的 `~/.dogwallet-native/config.json`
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

- **需求文档**：[docs/REQUIREMENTS.md](file:///Users/yulei.hua/vwork/src/mywallet/docs/REQUIREMENTS.md)
- **技术架构文档**：[docs/ARCHITECTURE.md](file:///Users/yulei.hua/vwork/src/mywallet/docs/ARCHITECTURE.md)
- **部署文档**：[docs/DEPLOYMENT.md](file:///Users/yulei.hua/vwork/src/mywallet/docs/DEPLOYMENT.md)
- **多链协议说明**：[docs/PROTOCOLS.md](file:///Users/yulei.hua/vwork/src/mywallet/docs/PROTOCOLS.md)
- **安全与密码学规范**：[docs/SECURITY.md](file:///Users/yulei.hua/vwork/src/mywallet/docs/SECURITY.md)
- **用户使用手册**：[docs/USER_GUIDE.md](file:///Users/yulei.hua/vwork/src/mywallet/docs/USER_GUIDE.md)
