# DogWallet 页面预览

下图由 [MyGo 渲染测试](../internal/ui/render_test.go) 生成。所有余额、地址、交易、备份单词及模拟结果均为测试数据，请勿向示例地址转账。截图展示首屏，页面可纵向滚动。

资产页可切换持有资产、最近交易和已收款。报价缺失或超过时限时，页面提示估值受限。底部导航依次为资产、交易记录、地址簿、安全中心和偏好设置。DApp 连接位于偏好设置。发送和复核期间隐藏底栏，返回可修改草稿。

默认使用极客暗灰。偏好设置中可以切换至清爽亮色，已保存的浅色偏好会保留。

## 多账户

点击首页的账户名或进入「偏好设置 → 切换账户」。列表顶部标记当前账户，其他账户可按名称或地址筛选。选中账户后回到资产页。点击「添加账户」后，在顶部选择「导入私钥」「导入助记词」或「观察地址」。私钥按链显示输入格式，助记词显示输入词数并同时恢复三条链。三个入口均需当前解锁密码。

| 切换账户 | 导入私钥 | 导入助记词 |
|---|---|---|
| ![切换账户](assets/accounts-dark_slate.png) | ![导入私钥](assets/add-account-dark_slate.png) | ![导入助记词](assets/add-mnemonic-dark_slate.png) |

## 资产与交易

| 资产总览 | 交易记录 |
|---|---|
| ![资产总览](assets/dashboard-dark_slate.png) | ![交易记录](assets/history-dark_slate.png) |

| 单网资产 | 资产管理 |
|---|---|
| ![单网资产](assets/network-dark_slate.png) | ![资产管理](assets/assets-dark_slate.png) |

| 资产收益 | 网络选择 |
|---|---|
| ![资产收益](assets/performance-dark_slate.png) | ![网络选择](assets/networks-dark_slate.png) |

## 转账与收款

| 发送 | 代币复核 |
|---|---|
| ![发送](assets/send-dark_slate.png) | ![代币复核](assets/tokenreview-dark_slate.png) |

| 收款 | 地址簿 |
|---|---|
| ![收款](assets/receive-dark_slate.png) | ![地址簿](assets/contacts-dark_slate.png) |

## 设置与安全

点击首页或单网络页左上角的头像，进入「安全中心 → 钱包保护 → 修改解锁密码」。更改适用于本机钱包中的全部账户。底部「安全中心」也可进入同一页面。

| 安全中心 | 修改解锁密码 |
|---|---|
| ![安全中心](assets/security-dark_slate.png) | ![修改解锁密码](assets/password-dark_slate.png) |

| 备份助记词 | 导出私钥 |
|---|---|
| ![备份助记词](assets/mnemonic-dark_slate.png) | ![导出私钥](assets/private-key-dark_slate.png) |

| 极客暗灰（默认） | 清爽亮色 |
|---|---|
| ![极客暗灰](assets/settings-dark_slate.png) | ![清爽亮色](assets/settings-light_clean.png) |

| DApp连接 | 解锁 |
|---|---|
| ![DApp连接](assets/wc-dark_slate.png) | ![解锁](assets/unlock-dark_slate.png) |

## 首次使用

| 欢迎 | 备份演示 |
|---|---|
| ![欢迎](assets/welcome-dark_slate.png) | ![备份演示](assets/create-dark_slate.png) |

| 导入钱包 |
|---|
| ![导入钱包](assets/import-dark_slate.png) |

## 窄窗口 · 360 × 640

| 切换账户 | 导入私钥 | 导入助记词 |
|---|---|---|
| ![切换账户](assets/accounts-narrow-dark_slate.png) | ![导入私钥](assets/add-account-narrow-dark_slate.png) | ![导入助记词](assets/add-mnemonic-narrow-dark_slate.png) |

| 资产总览 | 交易记录 |
|---|---|
| ![资产](assets/dashboard-narrow-dark_slate.png) | ![交易](assets/history-narrow-dark_slate.png) |

| 安全中心 | 修改解锁密码 |
|---|---|
| ![安全中心](assets/security-narrow-dark_slate.png) | ![修改解锁密码](assets/password-narrow-dark_slate.png) |

## 浅色 · 460 × 760

| 切换账户 | 导入私钥 | 导入助记词 |
|---|---|---|
| ![切换账户](assets/accounts-light_clean.png) | ![导入私钥](assets/add-account-light_clean.png) | ![导入助记词](assets/add-mnemonic-light_clean.png) |

| 资产总览 | 交易记录 |
|---|---|
| ![资产](assets/dashboard-light_clean.png) | ![交易](assets/history-light_clean.png) |

| 安全中心 | 修改解锁密码 |
|---|---|
| ![安全中心](assets/security-light_clean.png) | ![修改解锁密码](assets/password-light_clean.png) |
