# 系统技术架构文档 (Technical Architecture)

第 1–10 节保留提交 `285a5ba` 的基线分析，便于对照学习。第 11 节记录后续修复及验证范围，涉及变更的内容以第 11 节为准。第 1–3 节介绍模块，第 4–8 节沿调用链分析实现，第 9–10 节列出改进建议与学习练习。完整构建和链上行为尚未验证。

> **恢复风险**：旧版本 SOL 私钥由随机钱包生成，无法仅凭助记词恢复。学习时请使用测试数据。具体原因见第 5 节。

## 1. 架构总览

DogWallet Native 采用纯 Go（`CGO_ENABLED=0`）分层模块化架构，无外部动态库依赖，通过 `egoist/mygo` 渲染原生桌面界面，结合 `modernc.org/sqlite`（WAL 模式）与加密 JSON 文件实现本地持久化，并通过 `internal/config` 驱动全链路配置化。

```mermaid
flowchart TD
    Entry["cmd/wallet/main.go (入口与依赖装配)"] --> Config["internal/config (config.json 加载与校验)"]
    Entry --> UI["internal/ui (WalletApp / Pages / Theme / i18n)"]
    Entry --> Vault["internal/vault (Argon2id + AES-256-GCM 密钥库)"]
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
- **[cmd/wallet/main.go](../cmd/wallet/main.go)**：解析 `-config` 命令行参数，调用 `config.Load()` 装配全局配置，按依赖注入方式初始化 `vault.Manager`、`infra.CacheDB`、`infra.RPCPool`、各链服务、`TxTracker`、`wc.Client` 与 `ui.WalletApp`。
- **[internal/config/config.go](../internal/config/config.go)**：
  - 定义 `AppConfig`（`app`、`ui`、`walletconnect`、`networks`、`services`）。
  - 实现多级配置文件查找（`-config` > `DOGWALLET_CONFIG` > `./config.json` > `<dataDir>/config.json`）、局部 JSON 覆盖默认配置、`~` 路径展开、环境变量覆盖（`WC_PROJECT_ID`）与参数归一化（`Normalize()`）。

### 2.2 表现层 (`internal/ui`)
- **[internal/ui/app.go](../internal/ui/app.go)**：`WalletApp` 作为状态机与渲染调度中心，管理解锁状态、当前账户、资产余额、行情循环（`marketDataLoop`）与空闲自动锁屏守护协程（`autoLockWatcher`）。
- **[internal/ui/pages/](../internal/ui/pages/)**：拆分欢迎/创建/导入、资产总览、发送/收款、交易历史、地址簿、WalletConnect、偏好设置等页面渲染逻辑。
- **[internal/ui/theme/theme.go](../internal/ui/theme/theme.go)** & **[internal/ui/i18n/i18n.go](../internal/ui/i18n/i18n.go)**：线程安全的主题管理器与多语言本地化器。

### 2.3 安全与密钥库层 (`internal/vault`)
- **[internal/vault/store.go](../internal/vault/store.go)** & **[internal/vault/store_ext.go](../internal/vault/store_ext.go)**：
  - v2 和 v3 使用 Argon2id 派生密钥，兼容 v1 的 PBKDF2 解锁，结合 `AES-256-GCM` 与独立随机盐值加密助记词和各链私钥。
  - 密钥文件（`wallet-store.json`）采用“写入临时文件 + `fsync` + 原子重命名”策略防止断电损坏。
  - 内置密码错误限流器（`.vault-ratelimit.json`），连续失败后限制应用内的解锁尝试。文件副本上的离线尝试不受该计数器约束。

### 2.4 多链协议层 (`internal/chains`)
- **EVM (`internal/chains/evm`)**：基于 `go-ethereum` 实现自定义链探测、ERC-20 转账构造与签名、EIP-1559 交易构建、OP Stack L1 数据费估算及同 Nonce 加速/取消交易（`replace_tx.go`）。
- **Bitcoin (`internal/chains/btc`)**：基于 `btcd` 构建 P2PKH、P2SH-P2WPKH、P2WPKH 和 P2TR 单签交易，支持、Branch and Bound（BnB）无找零选币算法、仅限 P2WPKH 的 BIP-125 RBF 替换及 Mempool/Blockstream REST 客户端。
- **Solana (`internal/chains/sol`)**：基于 `solana-go` 实现 SOL 与 SPL / Token-2022（含 TLV 扩展解析）交易构建与广播。
- **地址校验 (`internal/chains/address_validator.go`)**：统一对 ETH、BTC、SOL 地址进行格式校验与标准化。

### 2.5 基础设施层 (`internal/infra`)
- **[internal/infra/rpc_pool.go](../internal/infra/rpc_pool.go)**：`RPCPool` 维护多链节点健康状态（指数滑动平均延迟 `AvgLatencyMs` 与连续失败熔断器 `FailCount >= 3` 时降低优先级 `30s`），按健康度和延迟动态排序请求。
- **[internal/infra/sqlite_cache.go](../internal/infra/sqlite_cache.go)**：`CacheDB` 封装 `modernc.org/sqlite`（WAL 模式），存储 EVM 链配置（`evm_chains`）、交易记录、地址簿及带 TTL 的 `kv_cache`，并后台定期清理过期缓存。
- **[internal/infra/price_service.go](../internal/infra/price_service.go)**：基于可配置 Base URL、超时与缓存 TTL 拉取现货价格与 7 日历史曲线。
- **[internal/infra/tx_tracker.go](../internal/infra/tx_tracker.go)**：定时检查已注册的 ETH、BTC 交易，通过入口回调更新 SQLite 和 UI。新交易注册缺口见第 7 节。
- **[internal/infra/address_book.go](../internal/infra/address_book.go)**：提供联系人 CRUD 与发送前收款地址风控检查。

### 2.6 DApp 互联层 (`internal/wc`)
- **[internal/wc/client.go](../internal/wc/client.go)** & **[internal/wc/eip712.go](../internal/wc/eip712.go)**：实现 WalletConnect v2 Relay WebSocket 通信（Ed25519 JWT 鉴权、X25519 + HKDF + ChaCha20-Poly1305 加密通道）、内存会话管理及 EIP-712 结构化签名。

---

## 3. 数据流与并发模型

1. **配置启动流**：`main.go` 读取 `config.json` → 初始化 `DataDir` → 注入 `CacheDB.SeedChains`、`RPCPool`、`PriceService`、`TxTracker`、`wc.Client` 与 `WalletApp`。
2. **后台异步循环**：
   - `TxTracker`：按 `services.tx_tracker_interval_seconds`（默认 `6s`）轮询链上状态。
   - `marketDataLoop`：按 `ui.market_refresh_seconds`（默认 `60s`）刷新现货价格与走势图。
   - `autoLockWatcher`：每 `5s` 检查一次无操作时长，超过 `AutoLockMinutes` 自动调用 `WalletApp.Lock()` 清空内存敏感字段。
   - `CacheDB.backgroundCleanup`：每 `1h` 清理超过 7 天的过期 `kv_cache` 记录。
3. **UI 并发**：`WalletApp` 通过 `sync.Mutex` 保护部分共享状态，后台协程更新状态后通过 `RenderHook`（`mygoApp.RequestRender`）触发界面重绘。

## 4. 从启动入口追踪依赖

从 [main](../cmd/wallet/main.go) 开始，依次找到创建服务、注册回调、恢复持久化状态和启动渲染的位置。这个单进程应用采用手动依赖注入。`ui.AppDeps` 集中列出界面可以访问的服务，实际转账编排集中在 [WalletApp.executeSendAsync](../internal/ui/app.go)。

```mermaid
flowchart TD
    A[读取配置] --> B[初始化 Vault 与 SQLite]
    B --> C[写入默认链并加载本地链]
    C --> D[注册 RPC 节点并创建链服务]
    D --> E[恢复待确认交易并启动追踪]
    E --> F[创建 WalletConnect 客户端]
    F --> G[后台连接并等待重新配对]
    F --> H[注入 AppDeps 并运行渲染循环]
```

注意最后两个分支并发执行。追踪器也先于 UI 启动。回调中的 `walletApp != nil` 可以跳过尚未初始化的界面，但不能同步跨协程访问。阅读时可沿 `OnTxStatusUpdated → triggerRender → RequestRender` 追踪一次后台事件如何触发重绘。

## 5. 助记词、地址与本地密码

[多账户密钥库](../internal/vault/mnemonics.go)区分首次创建和追加导入。v2 的单个助记词密文保存在 `mnemonic`。追加第二套助记词时，v3 使用 `mnemonics[accountID]` 保存各套密文并移除单值字段。账户类型、账户 ID 和密文映射都参与完整性校验。读取 v2 不会自动改写文件。追加账户和改密先准备新数据，完成原子写入后才保留新状态。

[CreateFromMnemonic](../internal/vault/store.go) 校验 BIP-39 助记词后调用 `bip39.NewSeed(mnemonic, "")`。第二个参数为空，用户输入的解锁密码用于加密本地文件。理解这两个输入的区别，是判断钱包能否恢复的关键。

| 网络 | 派生路径 | 源码实际行为 |
|---|---|---|
| ETH | `m/44'/60'/0'/0/0` | 从 Seed 逐级派生 secp256k1 私钥，再由公钥计算地址 |
| BTC Native SegWit | `m/84'/0'/0'/0/0` | P2WPKH，未设置偏好时的默认地址，沿用原有密钥库 |
| BTC Taproot | `m/86'/0'/0'/0/0` | P2TR，BIP86 密钥路径 |
| BTC Nested SegWit | `m/49'/0'/0'/0/0` | P2SH-P2WPKH |
| BTC Legacy | `m/44'/0'/0'/0/0` | P2PKH |
| SOL |  `m/44'/501'/0'/0'` | 使用 SLIP-0010 派生 Ed25519 私钥 |

ETH 路径中的五个数字依次代表用途、币种、账户、外部或找零分支、地址索引。末尾索引固定为 0。验证确定性时，应在两个独立临时目录中导入同一组测试助记词、使用不同本地密码，再逐链比较地址。三链确定性恢复测试已通过。旧版随机 SOL 私钥必须独立备份。参阅[安全评估](SECURITY.md)。

**密钥使用范围**。先读 `EncryptData` 和 `DecryptData`，再读 `WithDecryptedSecret`。后者在锁内校验密码和选择密文，释放锁后解密，在回调返回时用 `defer clear(secret)` 清理字节切片。调用方又执行了 `string(secret)`，额外副本不受原切片清理控制。当前回调还包含网络请求，后续可把查询、签名和广播拆开，缩短明文密钥的使用时间。

## 6. 跟踪一次转账

在 [executeSendAsync](../internal/ui/app.go) 找到 25 秒超时和按链分支。以下时序展示 ETH 成功路径。

```mermaid
sequenceDiagram
    participant U as WalletApp
    participant V as Vault
    participant E as EVM Service
    participant R as RPC 节点
    U->>V: 校验密码并执行解密回调
    V->>E: 回调调用 SignAndSendETH
    E->>R: PendingNonceAt
    R-->>E: 返回待用 Nonce
    E->>E: 构建 DynamicFeeTx 并本地签名
    E->>U: 核对预检并预写哈希
    E->>R: SendTransaction
    R-->>E: 返回广播结果
    E-->>V: 返回交易哈希和广播结果
    V-->>U: 清理密钥切片并返回
    U->>U: 展示广播提示并切换历史页
```

### 6.1 ETH 与 EVM 网络

[SignAndSendETH](../internal/chains/evm/service.go) 根据 ChainID 选择节点组。执行 `EstimateGas` 并增加 15% 余量。UI 传入预检时的优先费和费率上限，广播前检查 Nonce 与 Gas 上限。

示例假设基础费为 10 Gwei，实际消耗 21,000 Gas。单位价格为 `min(25, 10 + 1.5) = 11.5 Gwei`，执行费为 `21,000 × 11.5 × 10⁻⁹ = 0.0002415 ETH`。这个例子不含 L2 数据费。可对照 [ERC-20 交易](../internal/chains/evm/erc20_tx.go) 和 [替换交易](../internal/chains/evm/replace_tx.go)，观察合约调用数据与同 Nonce 加速、取消的差别。

### 6.2 BTC 与 SOL

| 链 | 输入单位 | 调用路径 | 核心状态 |
|---|---|---|---|
| ETH | Wei | `PendingNonceAt → SignTx → SendTransaction` | 发送方 Nonce |
| BTC | satoshi | `GetAddressUTXOs → SelectCoinsForAddress → BuildAndSign → BroadcastTx` | 未花费输出 |
| SOL | lamport | [TransferNativeSOL](../internal/chains/sol/token2022.go) | 账户和近期区块哈希 |

BTC 示例中，假设选中 0.10 和 0.20 BTC 两个输入，支付 0.25 BTC，手续费为 0.0001 BTC，则找零为 0.0499 BTC。手续费是输入总额与输出总额之差。对照 [选币与 RBF](../internal/chains/btc/bnb_rbf.go) 和 [Mempool 客户端](../internal/chains/btc/mempool_client.go)，区分本地选币、构建交易与远程广播。

BTC、SOL 在签名前检查金额范围。BTC 重新核对选币输入。SOL 在预检和发送阶段检查主网创世哈希、模拟结果与费用。

## 7. RPC 重试与交易一致性

### 7.1 重试的边界

[RPCPool.Execute](../internal/infra/rpc_pool.go) 在锁内复制候选节点并排序，释放锁后逐个执行回调。成功时按 `旧延迟 × 0.7 + 本次延迟 × 0.3` 更新平均值。例如 100 ms 和 300 ms 得到 160 ms。连续失败三次的节点被排到健康节点之后，仍可能被尝试。

EVM 广播结果不明确时，故障转移只重发同一笔签名交易，不重新分配 Nonce。先按本地哈希对账，避免重复支付。

### 7.2 广播后谁负责确认

[SQLite](../internal/infra/sqlite_cache.go) 在广播前保存待确认记录。广播结果未知时也会注册追踪。重启后由 `ListAllPendingTransactions` 恢复。

```mermaid
flowchart TD
    A[签名和授权复核] --> B[(保存待确认记录)]
    B --> C[广播并注册追踪]
    B --> D[重启恢复追踪]
    C --> E[按链核对结果]
    D --> E
    E --> F[保存状态并通知界面]
    F --> G[移除已完成追踪]
```

[TxTracker.pollAll](../internal/infra/tx_tracker.go) 复制待检查集合后释放互斥锁，逐笔轮询，每笔超时 12 秒。没有明确结果或回写失败时继续追踪。

| 网络 | 结果依据 | 需留意 |
|---|---|---|
| ETH | 核对 Chain ID、回执交易哈希、区块和执行状态 | 仅凭 Nonce 变化无法证明交易已替换 |
| BTC | 核对交易 ID、确认状态和区块高度 | 404 不代表交易被替换 |
| SOL | 验证主网创世哈希，按签名查询 finalized 结果 | 未最终确认前继续追踪 |

## 8. WalletConnect 与数据边界

从 [客户端](../internal/wc/client.go) 的提案和签名请求回调进入 [renderRequest](../internal/ui/requests.go)。批准会话时 UI 传入 ETH 地址及已核对的网络 ID。签名时再次调用 Vault，按请求方法分发。

| 方法 | 阅读重点 |
|---|---|
| `personal_sign` | 消息字节与 EIP-191 签名 |
| `eth_signTypedData_v4` | [EIP-712](../internal/wc/eip712.go) 中的域、类型、结构化数据与摘要 |

本地文件的职责也不同。Vault 保存加密的账户密钥，配置文件提供网络及服务默认值。SQLite 的 `evm_chains` 和 `custom_tokens` 保存网络及代币配置，`transactions` 保存本地发送交易，`bitcoin_preferences` 按账户保存默认 BIP purpose，`bitcoin_activity` 按账户、所选地址、交易哈希保存 BTC 链上活动，`address_book` 保存联系人，`kv_cache` 保存缓存。新版本不再从 `wc_sessions` 恢复授权。历史数据库中可能仍有敏感会话材料。

## 9. 建议的演进顺序

以下是改进建议，尚未在当前版本实现。

1. **恢复能力**。修复 SOL 派生和未使用的局部变量 `err`，用固定测试向量验证三链恢复。对已有随机 SOL 账户保留旧密钥与地址的对应关系。
2. **交易幂等**。引入交易管理器，分别记录用户交易意图和签名交易哈希。签名后先持久化，再广播。超时进入待核对状态，重启后按哈希恢复。
3. **状态持久化**。广播成功后注册追踪，状态写入成功再结束追踪。替换交易通过数据库事务关联原记录和新记录。
4. **职责拆分**。UI 提交请求，链适配器负责估费、构建、广播与查询，签名模块独立使用密钥。保留各链特有的 Nonce、UTXO 和区块哈希规则。
5. **并发验证**。检查发送协程写入 `SendState`、切换账户或网络时的余额回写、启动回调访问 `walletApp` 的时序。依赖齐备后使用 Go 竞态检测器验证。

## 10. 源码学习路线与验证

| 顺序 | 阅读入口 | 验收练习 |
|---|---|---|
| 1 | [启动入口](../cmd/wallet/main.go)、[配置](../internal/config/config.go) | 画出 RPCPool 的创建位置和共享它的服务 |
| 2 | [Vault 测试](../internal/vault/vault_test.go) | 用测试助记词检查不同密码下的地址一致性 |
| 3 | [ETH 替换测试](../internal/chains/evm/replace_tx_test.go)、[BTC 选币测试](../internal/chains/btc/bnb_rbf_test.go) | 解释同 Nonce 替换与重复消费同一输入的差异 |
| 4 | [SOL 测试](../internal/chains/sol/token2022_test.go)、[签名测试](../internal/wc/eip712_test.go) | 区分代币数据解析、账户派生和消息签名的测试范围 |
| 5 | [交易追踪](../internal/infra/tx_tracker.go)、[历史页](../internal/ui/pages/history.go) | 用模拟节点分别复现广播超时、回执暂缺和重启恢复 |

在仓库根目录可先运行以下只读检查，定位调用点并验证配置模块。

```sh
git grep -nE 'WithDecryptedSecret|SignAndSendETH|UpsertTransaction|\.Track\(' -- '*.go'
go test -mod=readonly ./internal/config
```

基线提交未包含 `go.sum`。本次配置测试通过，全量只读测试因缺少依赖校验信息未完成。按 [README](../README.md) 准备依赖后，可分包运行 `go test ./internal/vault ./internal/chains/... ./internal/infra ./internal/wc`，再运行 `go test -race ./...`。上述练习无需使用真实资产。

## 11. 修复记录（2026-12-14）

本次优先处理原生币转账与密钥恢复。第 4–9 节存在基线描述，下面是修改后的行为。

| 原问题 | 当前处理 |
|---|---|
| SOL 地址随机生成 | 按 SLIP-0010 硬化路径 `m/44'/501'/0'/0'` 派生 Ed25519 私钥；旧钱包不迁移、不覆盖 |
| 导入助记词可能覆盖 Vault | 已有 Vault 时拒绝替换；读取失败不按空库继续；修改密码写盘失败回滚内存状态 |
| ETH、SOL RPC 重试重新签名 | 每次发送中缓存已签名交易，重试复用；ETH 校验节点 ChainID |
| 新原生币交易未入库 | 广播前写入 Pending 及交易哈希，写入失败不广播；广播后注册追踪 |
| 广播超时 | 已记录交易保留 Pending，界面提示按哈希核对，避免用户盲目重发 |
| ETH Gas 固定 | 查询优先费和 BaseFee，估算 Gas，并保留余量 |
| BTC 无效金额、选币搜索过长 | UI 检查正整数和范围；选币搜索限制为 100,000 节点 |
| SOL 状态、余额缺失 | 查询 SOL 余额及 finalized 签名状态 |
| 状态误判 | ETH 回执缺失及 BTC 404 不单独视为替换；数据库状态写入失败保留追踪 |
| SPL / Token-2022 | 修复 ATA 派生与创建指令，按 epoch 选择费率，检查签名和地址解析错误 |

新的普通转账流程如下。

```mermaid
flowchart TD
    A[校验金额与解锁] --> B[构建并本地签名]
    B --> C[计算交易哈希]
    C --> D[(预写 Pending)]
    D -->|成功| E[广播同一份签名交易]
    D -->|失败| F[结束且不广播]
    E --> G[注册追踪并更新历史]
    G --> H[链上查询]
    H --> I[(持久化确认状态)]
    I --> J[更新 UI 并结束追踪]
```

**剩余边界**

- 旧版随机 SOL 账户仍需从原 Vault 导出并备份私钥。新派生规则无法恢复旧随机私钥。
- Pending 目前同时涵盖广播成功、广播结果未知和写入后尚未广播的情形。ETH/SOL 尚未持久化完整签名交易供重启重播，未知结果、失效交易和替换交易仍需更精细的状态机及对账。历史页的 ETH 加速和取消也使用预写流程。
- 待完成 Bitcoin RBF UI、WalletConnect 协议互操作验收、链重组处理及独立审计。

**验证**

- `go test internal/vault/solana_derivation.go internal/vault/solana_derivation_test.go` 通过。测试向量由独立 HMAC 计算产生。
- `go test -mod=readonly ./internal/config` 通过。
- Vault 恢复、防覆盖和模拟 RPC 重试已通过本地测试。
- 未广播任何真实链上交易。

## 代币交易与资产分析

[转账、入账与持仓收益](TRANSFERS_AND_INSIGHTS.md)记录了新的签名前模拟流程、分链扫描策略、快照存储和收益计算。
