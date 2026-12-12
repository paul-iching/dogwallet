# 系统技术架构文档 (Technical Architecture)

## 1. 架构总览

DogWallet Native 采用纯 Go（`CGO_ENABLED=0`）分层模块化架构，无外部动态库依赖，通过 `egoist/mygo` 渲染原生桌面界面，结合 `modernc.org/sqlite`（WAL 模式）与加密 JSON 文件实现本地持久化，并通过 `internal/config` 驱动全链路配置化。

```mermaid
flowchart TD
    Entry["cmd/wallet/main.go (入口与依赖装配)"] --> Config["internal/config (config.json 加载与校验)"]
    Entry --> UI["internal/ui (WalletApp / Pages / Theme / i18n)"]
    Entry --> Vault["internal/vault (PBKDF2 + AES-256-GCM 密钥库)"]
    Entry --> Infra["internal/infra (CacheDB / RPCPool / PriceService / TxTracker)"]
    Entry --> WC["internal/wc (WalletConnect v2 + EIP-712)"]

    UI --> Vault
    UI --> Infra
    UI --> Chains["internal/chains (EVM / BTC / SOL)"]
    UI --> WC

    Chains --> Infra
    WC --> Infra
    Vault --> Model["internal/model (核心数据结构)"]
    Infra --> Model
    Config --> Model
```

---

## 2. 分层与核心模块职责

### 2.1 入口与配置层 (`cmd/wallet`, `internal/config`)
- **[cmd/wallet/main.go](file:///Users/yulei.hua/vwork/src/mywallet/cmd/wallet/main.go)**：解析 `-config` 命令行参数，调用 `config.Load()` 装配全局配置，按依赖注入方式初始化 `vault.Manager`、`infra.CacheDB`、`infra.RPCPool`、各链服务、`TxTracker`、`wc.Client` 与 `ui.WalletApp`。
- **[internal/config/config.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/config/config.go)**：
  - 定义 `AppConfig`（`app`、`ui`、`walletconnect`、`networks`、`services`）。
  - 实现多级配置文件查找（`-config` > `DOGWALLET_CONFIG` > `./config.json` > `<dataDir>/config.json`）、局部 JSON 覆盖默认配置、`~` 路径展开、环境变量覆盖（`WC_PROJECT_ID`）与参数归一化（`Normalize()`）。

### 2.2 表现层 (`internal/ui`)
- **[internal/ui/app.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/ui/app.go)**：`WalletApp` 作为状态机与渲染调度中心，管理解锁状态、当前账户、资产余额、行情循环（`marketDataLoop`）与空闲自动锁屏守护协程（`autoLockWatcher`）。
- **[internal/ui/pages/](file:///Users/yulei.hua/vwork/src/mywallet/internal/ui/pages/settings.go)**：拆分欢迎/创建/导入、资产总览、发送/收款、交易历史、地址簿、WalletConnect、偏好设置等页面渲染逻辑。
- **[internal/ui/theme/theme.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/ui/theme/theme.go)** & **[internal/ui/i18n/i18n.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/ui/i18n/i18n.go)**：线程安全的主题管理器与多语言本地化器。

### 2.3 安全与密钥库层 (`internal/vault`)
- **[internal/vault/store.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/vault/store.go)** & **[internal/vault/store_ext.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/vault/store_ext.go)**：
  - 使用 `PBKDF2-HMAC-SHA512`（`100,000` 次迭代）派生密钥，结合 `AES-256-GCM` 与独立随机盐值加密助记词和各链私钥。
  - 密钥文件（`wallet-store.json`）采用“写入临时文件 + `fsync` + 原子重命名”策略防止断电损坏。
  - 内置密码错误限流器（`.vault-ratelimit.json`），连续失败锁定防止离线/在线暴力尝试。

### 2.4 多链协议层 (`internal/chains`)
- **EVM (`internal/chains/evm`)**：基于 `go-ethereum` 实现自定义链探测、ERC-20 转账构造与签名、EIP-1559 费率计算、OP Stack L1 数据费估算及同 Nonce 加速/取消交易（`replace_tx.go`）。
- **Bitcoin (`internal/chains/btc`)**：基于 `btcd` 实现 P2WPKH 原生隔离见证交易构建、Branch and Bound（BnB）无找零选币算法、BIP-125 RBF 替换及 Mempool/Blockstream REST 客户端。
- **Solana (`internal/chains/sol`)**：基于 `solana-go` 实现 SOL 与 SPL / Token-2022（含 TLV 扩展解析）交易构建与广播。
- **地址校验 (`internal/chains/address_validator.go`)**：统一对 ETH、BTC、SOL 地址进行格式校验与标准化。

### 2.5 基础设施层 (`internal/infra`)
- **[internal/infra/rpc_pool.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/infra/rpc_pool.go)**：`RPCPool` 维护多链节点健康状态（指数滑动平均延迟 `AvgLatencyMs` 与连续失败熔断器 `FailCount >= 3` 时熔断 `30s`），按健康度和延迟动态排序请求。
- **[internal/infra/sqlite_cache.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/infra/sqlite_cache.go)**：`CacheDB` 封装 `modernc.org/sqlite`（WAL 模式），存储 EVM 链配置（`evm_chains`）、交易记录、地址簿、WalletConnect 会话及带 TTL 的 `kv_cache`，并后台定期清理过期缓存。
- **[internal/infra/price_service.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/infra/price_service.go)**：基于可配置 Base URL、超时与缓存 TTL 拉取现货价格与 7 日历史曲线。
- **[internal/infra/tx_tracker.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/infra/tx_tracker.go)**：后台定时轮询 Pending 交易状态，更新 SQLite 并回调 UI。
- **[internal/infra/address_book.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/infra/address_book.go)**：提供联系人 CRUD 与发送前收款地址风控检查。

### 2.6 DApp 互联层 (`internal/wc`)
- **[internal/wc/client.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/wc/client.go)** & **[internal/wc/eip712.go](file:///Users/yulei.hua/vwork/src/mywallet/internal/wc/eip712.go)**：实现 WalletConnect v2 Relay WebSocket 通信（Ed25519 JWT 鉴权、X25519 + HKDF + ChaCha20-Poly1305 加密通道）、会话持久化恢复及 EIP-712 结构化签名。

---

## 3. 数据流与并发模型

1. **配置启动流**：`main.go` 读取 `config.json` → 初始化 `DataDir` → 注入 `CacheDB.SeedChains`、`RPCPool`、`PriceService`、`TxTracker`、`wc.Client` 与 `WalletApp`。
2. **后台异步循环**：
   - `TxTracker`：按 `services.tx_tracker_interval_seconds`（默认 `6s`）轮询链上状态。
   - `marketDataLoop`：按 `ui.market_refresh_seconds`（默认 `60s`）刷新现货价格与走势图。
   - `autoLockWatcher`：每 `5s` 检查一次无操作时长，超过 `AutoLockMinutes` 自动调用 `WalletApp.Lock()` 清空内存敏感字段。
   - `CacheDB.backgroundCleanup`：每 `1h` 清理超过 7 天的过期 `kv_cache` 记录。
3. **UI 线程安全**：`WalletApp` 通过 `sync.Mutex` 保护共享状态，后台协程更新状态后通过 `RenderHook`（`mygoApp.RequestRender`）触发界面重绘。
