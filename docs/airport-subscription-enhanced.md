# 机场订阅增强版说明（群晖 DSM 7）

本增强基于上游 `telepull v2.0.0`，在群晖 `.spk` 中加入内置 [mihomo](https://github.com/MetaCubeX/mihomo) v1.19.35，用于直接使用 Clash 格式的机场订阅。管理台支持多个订阅、按地区分组、流量/到期时间和手动更新；侧边栏「代理面板」内嵌 [metacubexd](https://github.com/MetaCubeX/metacubexd) v1.281.1，可切换订阅、地区和具体节点。侧边栏「TG 账号切换」支持多个完全独立的 Telegram 账号工作区：每个账号有独立登录态、订阅源、任务队列、历史扫描和对话缓存，只运行当前切换到的账号。`tg-fnos-dl` 主程序在本分支中增加了上述功能；`tdl` 仍为未修改的官方二进制。上游其他平台的构建文件仍保留在仓库中，本文档只介绍群晖版本。

## 下载与适用系统

- 适用：群晖 DSM 7.0 / 7.1 / 7.2 及以上，`x86_64`（Intel / AMD）。
- Release 提供 `tg-syno-dl-3.2.0-airport-x86_64.zip` 和 `tg-syno-dl-3.2.0-x86_64.spk`；套件版本 `3.2.0-0007`。
- 源码支持构建 `x86_64` 与 `arm64`，但当前 Release 只提供 `x86_64`。

## 全新安装

1. 套件中心 → 手动安装 → 选择 `tg-syno-dl-3.2.0-x86_64.spk`。
2. 安装向导填写：
   - 管理员密码；
   - 默认共享文件夹；
   - **机场订阅链接**（Clash Verge / Clash Meta / mihomo 能导入的链接）；
   - 手动代理地址留空（订阅链接和手动代理只能填一个）。
3. 安装后内置 mihomo 会监听 `127.0.0.1:17890`，下载器新装会自动使用 `socks5://127.0.0.1:17890`。
4. 打开管理台「系统设置 → 网络与代理」，在“机场订阅与地区切换”中可继续添加多个订阅，点击“设为当前”切换；打开侧边栏“代理面板”可切换地区/节点。若管理台仍显示「直连」，点击订阅卡片下方的“启用内置代理”，或手动选择 SOCKS5、主机 `127.0.0.1`、端口 `17890`，勾选“我确认此代理位于本机或局域网”，保存并测试。

## 从原版升级

1. 套件中心 → 手动安装 → 选择新 SPK，按提示升级。原有数据、共享文件夹配置和 Telegram 会话会保留。
2. 升级向导填写“新的机场订阅链接”；留空则保持现有订阅配置。
3. 升级完成后，服务会读取升级向导或旧版文件中的订阅并迁移为“默认订阅”；如果下载器当前仍是直连，会自动切换到本机代理。若你之前手动设置过其他代理，升级不会覆盖，请到「系统设置 → 网络与代理」确认。

## 更换订阅

推荐在管理台操作：

1. 登录管理台，进入 **「系统设置 → 网络与代理 → 机场订阅与地区切换」**。
2. 添加或编辑订阅；点击“更新节点”立即拉取，点击“设为当前”切换订阅。
3. 在侧边栏 **「代理面板」** 中进入 `节点选择` 选择订阅/地区，再进入对应地区组选择具体节点。

旧版文件只在首次迁移时使用：

- `wormhole-proxy.txt`（默认共享文件夹）或 `state/proxy_subscription` 只有在管理台尚无订阅、首次迁移时才会被读取。
- 迁移完成后请在管理台维护；继续修改旧文件或重启套件不会覆盖管理台中的订阅。旧文件包含订阅令牌，请勿公开或提交到仓库。

## 独立 TG 账号工作区

1. 侧边栏进入 **「TG 账号切换」**，点击 **「添加账号」**，填写名称，然后扫码或手机号验证码登录。新账号会自动切换为当前工作区。
2. 每个账号使用独立的 tdl 会话和独立的工作区数据：登录态、订阅源、下载队列、历史扫描和对话缓存不会混用。
3. 只有当前工作区运行扫描和下载；切换账号会暂停旧账号并启动新账号。默认账号保留原有数据，旧版备用账号升级后成为独立工作区。
4. 每个账号需要自行加入目标频道/群组并在自己的订阅源中添加订阅。代理、路由规则和通知等公共设置共享；双通道仅在默认账号工作区可用。
5. 详细步骤与注意事项见安装指南 5.3 节。

## 日志与排查

```bash
ps w | grep '[m]ihomo'
tail -n 100 /var/packages/tg-syno-dl/var/state/logs/app.log
tail -n 100 /var/packages/tg-syno-dl/var/state/logs/mihomo.log
```

- 订阅必须是 Clash 格式；如果机场只给 base64 节点列表，请在机场后台改用“Clash 订阅 / Clash Meta”链接。
- 订阅域名可能较慢或被限流。管理台会显示拉取失败信息，可在订阅卡片点击“更新节点”重试；如果日志中出现 `TLS handshake timeout` 或 `context deadline exceeded`，等待后重试，或改用机场提供的备用/不同域名订阅地址。
- 管理台测试失败时，先确认代理设置为 SOCKS5 `127.0.0.1:17890`，并查看管理台订阅卡片与 `app.log`、`mihomo.log`。
- 面板控制密钥保存在 `state/mihomo/secret`（0600）；应用内嵌代理会通过自身登录会话反向代理访问控制接口，不直接暴露给局域网。
- 旧版停用/卸载卡在“正在卸载…”：2.0.0-0002/0003/0004 的 mihomo 可能继承了 `start-stop-status` 的 `app.lock` 描述符 9。2.0.0-0005 已修复（mihomo 启动关闭 FD 9，`preuninst`/`preupgrade` 先 `force-stop`）。如果旧版已经卡住，先 SSH 结束 `state/app.pid` 和 `state/mihomo.pid` 对应的本套件进程，再升级到 3.2.0；详见安装指南 8.5 节。

## 构建

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-spk.ps1 -Arch x86_64 -Version 3.2.0 -Build 0007
```

```bash
bash scripts/build-spk.sh --arch x86_64 --version 3.2.0 --build 0007
```

构建脚本会下载并校验 `mihomo-linux-amd64-compatible-v1.19.35.gz`（离线缓存目录为 `dist/mihomo-cache/v1.19.35/`），并检查 `bin/mihomo` 权限、第三方许可证（含 `metacubexd-LICENSE`）和 `upgrade_uifile`。

## 第三方许可

- 上游 `telepull`：MIT License，见仓库根目录 `LICENSE`；原项目 <https://github.com/Becat144/telepull>。
- `iyear/tdl v0.20.4`：GNU AGPL v3，见 `THIRD_PARTY_LICENSES/tdl-LICENSE` 与 `NOTICE.txt`。
- `MetaCubeX/mihomo v1.19.35`：GNU GPL v3，见 `THIRD_PARTY_LICENSES/mihomo-LICENSE` 与 `NOTICE.txt`。
- `MetaCubeX/metacubexd v1.281.1`：MIT License，见 `THIRD_PARTY_LICENSES/metacubexd-LICENSE` 与 `NOTICE.txt`。
