# 部署与运维文档 (Deployment & Operations Guide)

## 1. 环境要求

### 1.1 编译环境
- **Go**：`1.27.3` 及以上（纯 Go 编译，要求 `CGO_ENABLED=0`）
- **构建工具**：`make`、`bash`、`zip`、`tar`
- **macOS Universal 打包（可选）**：仅在 macOS 宿主机存在 `lipo` 工具时生成 `universal` 安装包

### 1.2 运行环境
- **macOS**：12.0+（Apple Silicon `arm64` / Intel `amd64`）
- **Windows**：Windows 10 / 11（`amd64` / `arm64`）
- **Linux**：主流桌面发行版（`amd64` / `arm64`）

---

## 2. 配置说明 (`config.json`)

应用启动时按以下优先级自动加载配置：
1. 命令行参数：`-config /path/to/config.json`
2. 环境变量：`DOGWALLET_CONFIG=/path/to/config.json`
3. 当前工作目录：`./config.json`
4. 数据目录：`~/.dogwallet-native/config.json`（或配置的 `app.data_dir` 下）

> 说明：`config.json` 支持**局部配置**，仅需填写需要覆盖的字段，其余字段自动使用内置默认值。

### 2.1 完整配置字段参考（见根目录 [config.json](../config.json)）

| 配置段 | 字段 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `app` | `data_dir` | `~/.dogwallet-native` | 密钥库与 SQLite 数据库存储目录（支持 `~`） |
| `app` | `window_title` | `DogWallet` | 桌面窗口标题前缀 |
| `app` | `window_width` / `window_height` | `460` / `760` | 初始窗口尺寸（像素） |
| `ui` | `theme` | `dark_slate` | 极客暗灰。可选 `light_clean`。已停用的主题自动回退到默认值 |
| `ui` | `language` | `zh-CN` | 默认语言（`zh-CN` / `zh-TW` / `en-US`） |
| `ui` | `auto_lock_minutes` | `5` | 空闲自动锁屏时间（分钟，`0` 表示关闭） |
| `ui` | `hide_balance` | `false` | 默认是否隐藏资产余额 |
| `ui` | `market_refresh_seconds` | `60` | 行情刷新周期（秒） |
| `walletconnect` | `project_id` | `dogwallet-default-project-id` | WalletConnect Cloud Project ID（可被 `WC_PROJECT_ID` 覆盖） |
| `walletconnect` | `relay_url` | `wss://relay.walletconnect.com` | WalletConnect v2 Relay WebSocket 地址 |
| `networks` | `solana_rpcs` | 官方/公共节点列表 | Solana Mainnet RPC 故障转移池 |
| `networks` | `btc_mempool_apis` | `mempool.space` / `blockstream` | BTC UTXO 与广播接口列表 |
| `networks` | `evm_chains` | ETH / Base / Arbitrum | 首次初始化时写入 SQLite 的 EVM 链配置 |
| `services` | `coingecko_base_url` | `https://api.coingecko.com/api/v3` | 行情数据源 Base URL |
| `services` | `price_timeout_seconds` | `10` | 行情 HTTP 请求超时（秒） |
| `services` | `spot_price_cache_ttl_seconds` | `60` | 现货价格缓存有效期（秒） |
| `services` | `chart_cache_ttl_seconds` | `300` | 7 日走势图缓存有效期（秒） |
| `services` | `tx_tracker_interval_seconds` | `6` | 后台 Pending 交易状态轮询周期（秒） |

---

## 3. 本地开发与测试

```bash
# 1. 拉取依赖并生成 go.sum
go mod tidy

# 2. 运行全部单元测试（含竞态检测）
make test

# 3. 使用默认 config.json 启动开发模式
make dev

# 4. 指定自定义配置文件启动
go run ./cmd/wallet -config /path/to/custom-config.json
```

---

## 4. 跨平台构建与打包

项目通过 [Makefile](../Makefile) 与 [scripts/build_release.sh](../scripts/build_release.sh) 进行纯 Go 静态编译，产物统一输出到 `dist/` 目录。

### 4.1 一键全平台发布构建
```bash
make all
```
执行后将依次清理 `dist/`、编译各平台包并生成校验文件 `dist/SHA256SUMS.txt`。

### 4.2 按平台单独构建
```bash
# 仅构建 macOS（darwin/arm64, darwin/amd64, 以及 macOS 下的 universal）
make build-macos

# 仅构建 Windows（windows/amd64, windows/arm64，无控制台 GUI 模式）
make build-windows

# 仅构建 Linux（linux/amd64, linux/arm64，含 .desktop 入口）
make build-linux
```

### 4.3 产物清单
- macOS：`DogWallet-<VERSION>-macos-arm64.zip`、`DogWallet-<VERSION>-macos-amd64.zip`、`DogWallet-<VERSION>-macos-universal.zip`
- Windows：`DogWallet-<VERSION>-windows-amd64.zip`、`DogWallet-<VERSION>-windows-arm64.zip`
- Linux：`DogWallet-<VERSION>-linux-amd64.tar.gz`、`DogWallet-<VERSION>-linux-arm64.tar.gz`
- 校验和：`SHA256SUMS.txt`

---

## 5. 运行目录与数据备份

运行后在 `app.data_dir`（默认 `~/.dogwallet-native/`，Windows 为 `%USERPROFILE%\.dogwallet-native\`）下会生成以下文件：
- `wallet-store.json`：AES-256-GCM 加密的助记词与私钥库（**核心资产文件，务必妥善备份**）。
- `.vault-ratelimit.json`：密码错误限流状态文件。
- `DOGWALLET_cache.db`（及 `-wal`/`-shm`）：SQLite 本地缓存、交易历史、地址簿、EVM 链配置与用户偏好。
- `config.json`（可选）：用户放置于数据目录下的配置文件。

---

## 6. 常见问题排查

1. **`missing go.sum entry` 报错**：首次拉取仓库后未生成 `go.sum`，在联网环境下执行 `go mod tidy` 即可解决。
2. **WalletConnect 无法连接 Relay**：检查 `config.json` 中 `walletconnect.project_id` 是否有效，或通过环境变量 `WC_PROJECT_ID` 传入有效 Project ID。
3. **EVM 链配置修改未生效**：`config.json` 中的 `networks.evm_chains` 仅在 SQLite 中尚无对应 `chain_id` 时写入；若需重置已保存链的 RPC，可在应用网络设置页面更新，或在备份后调整本地缓存库。
4. **公网 RPC 或行情接口超时**：可在 `config.json` 的 `networks` 中配置私有/低延迟 RPC 节点列表，并适当调大 `services.price_timeout_seconds`。


## 候选版验收

请先阅读[安全评估与升级注意事项](SECURITY.md)。执行 `make release-check` 后按[发行验收表](RELEASE_READINESS.md)检查。面向测试人员的 macOS 包可通过 `MACOS_ADHOC=1 VERSION=v1.0.0-rc.6 make build-macos` 生成，本地临时签名仅用于完整性检查。
