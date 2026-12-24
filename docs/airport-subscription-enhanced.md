# 机场订阅增强版说明（群晖 DSM 7）

本增强基于上游 `telepull v2.0.0`，在群晖 `.spk` 中加入内置 [mihomo](https://github.com/MetaCubeX/mihomo) v1.19.35，用于直接使用 Clash 格式的机场订阅。原 `tg-fnos-dl` 主程序与 `tdl` 二进制未修改；上游其他平台的构建文件仍保留在仓库中，本文档只介绍群晖版本。

## 下载与适用系统

- 适用：群晖 DSM 7.0 / 7.1 / 7.2 及以上，`x86_64`（Intel / AMD）。
- Release 提供 `tg-syno-dl-2.0.0-0002-airport-x86_64.zip` 和 `tg-syno-dl-2.0.0-x86_64.spk`；套件版本 `2.0.0-0002`。
- 源码支持构建 `x86_64` 与 `arm64`，但当前 Release 只提供 `x86_64`。

## 全新安装

1. 套件中心 → 手动安装 → 选择 `tg-syno-dl-2.0.0-x86_64.spk`。
2. 安装向导填写：
   - 管理员密码；
   - 默认共享文件夹；
   - **机场订阅链接**（Clash Verge / Clash Meta / mihomo 能导入的链接）；
   - 手动代理地址留空（订阅链接和手动代理只能填一个）。
3. 安装后内置 mihomo 会监听 `127.0.0.1:17890`，下载器新装会自动使用 `socks5://127.0.0.1:17890`。
4. 如果管理台仍显示「直连」，请进入「系统设置 → 网络与代理」手动选择 SOCKS5、主机 `127.0.0.1`、端口 `17890`，勾选“我确认此代理位于本机或局域网”，保存并测试。

## 从原版升级

1. 套件中心 → 手动安装 → 选择新 SPK，按提示升级。原有数据、共享文件夹配置和 Telegram 会话会保留。
2. 升级向导填写“新的机场订阅链接”；留空则保持现有订阅配置。
3. 升级完成后，既有数据库里的代理设置不会自动改变。请到「系统设置 → 网络与代理」选择 SOCKS5、`127.0.0.1`、`17890` 并保存，再点“测试连通性”。

## 更换订阅

方法 A（File Station）：

1. 在默认共享文件夹（例如 `/volume1/tg-downloads`）新建文本文件 `wormhole-proxy.txt`。
2. 文件内容只写一行新的订阅链接，不要加引号或说明。
3. 套件中心停用再启用「TG 视频下载器」。

方法 B（SSH）：

```bash
# 以套件用户写入（或使用 sudo 编辑后修正属主/权限）
printf '%s\n' 'https://你的订阅链接' > /var/packages/tg-syno-dl/var/state/proxy_subscription
chmod 600 /var/packages/tg-syno-dl/var/state/proxy_subscription
```

然后重启套件。共享文件夹里的 `wormhole-proxy.txt` 优先级更高。

## 日志与排查

```bash
ps w | grep '[m]ihomo'
tail -n 100 /var/packages/tg-syno-dl/var/state/logs/mihomo.log
```

- 订阅必须是 Clash 格式；如果机场只给 base64 节点列表，请在机场后台改用“Clash 订阅 / Clash Meta”链接。
- 订阅域名可能较慢或被限流。内置 mihomo 会自动重试；如果日志中出现 `TLS handshake timeout` 或 `context deadline exceeded`，等待后重试，或改用机场提供的备用/不同域名订阅地址。
- 管理台测试失败时，先确认代理设置为 SOCKS5 `127.0.0.1:17890`，再查看 mihomo 日志。
- 文件 `wormhole-proxy.txt` 中包含订阅令牌，请勿公开或提交到仓库。

## 构建

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-spk.ps1 -Arch x86_64 -Version 2.0.0 -Build 0002
```

```bash
bash scripts/build-spk.sh --arch x86_64 --version 2.0.0 --build 0002
```

构建脚本会下载并校验 `mihomo-linux-amd64-compatible-v1.19.35.gz`（离线缓存目录为 `dist/mihomo-cache/v1.19.35/`），并检查 `bin/mihomo` 权限、第三方许可证和 `upgrade_uifile`。

## 第三方许可

- 上游 `telepull`：MIT License，见仓库根目录 `LICENSE`；原项目 <https://github.com/Becat144/telepull>。
- `iyear/tdl v0.20.4`：GNU AGPL v3，见 `THIRD_PARTY_LICENSES/tdl-LICENSE` 与 `NOTICE.txt`。
- `MetaCubeX/mihomo v1.19.35`：GNU GPL v3，见 `THIRD_PARTY_LICENSES/mihomo-LICENSE` 与 `NOTICE.txt`。
