# TG 视频下载器 · 机场订阅增强版（v2.0.0-0002，x86_64）

基于 [Becat144/telepull](https://github.com/Becat144/telepull) v2.0.0（MIT）的群晖 DSM 7 SPK 增强版。原 `tg-fnos-dl` 主程序与 `tdl` 未修改；内置 mihomo v1.19.35 用于读取 Clash 格式的机场订阅链接。

## 下载

- `tg-syno-dl-2.0.0-0002-airport-x86_64.zip`：内含 SPK、安装指南、安装说明和 SHA256SUMS。
- `tg-syno-dl-2.0.0-x86_64.spk`：可直接在群晖套件中心手动安装（版本 `2.0.0-0002`）。

## 主要改动

- 安装/升级向导新增「机场订阅链接」。
- 内置 mihomo 监听 `127.0.0.1:17890`，启动/停止由套件脚本管理。
- 新装自动将下载器代理设为 `socks5://127.0.0.1:17890`；从原版升级后需在管理台手动改一次。
- 默认共享文件夹的 `wormhole-proxy.txt`（一行订阅链接）可覆盖订阅；停用再启用套件生效。
- 支持 Clash Verge / Clash Meta / mihomo 能导入的 Clash 格式订阅。

## 注意

- 只提供 x86_64 安装包；源码支持构建 x86_64 / arm64。
- 订阅必须是 Clash 格式，base64 节点列表不会被解析。
- 首次拉取订阅可能较慢，内置 mihomo 会自动重试；日志在 `/var/packages/tg-syno-dl/var/state/logs/mihomo.log`。
- 不要把订阅链接、`wormhole-proxy.txt` 或任何机场凭据提交到仓库。

## 校验

```text
c3dba87cee025dca1587d9f2e86392e225f24066b63ea7b0f418dadc4f164cae  tg-syno-dl-2.0.0-x86_64.spk
37f032b71c35babc37a3f7f862d2f97f99fe75c2f878ac501267bc8ca67e8357  群晖DSM7安装与使用指南.md
dbe1294030de000552bdbb50c6af5f441abdfd4c9b220b52a0f18d832afe478e  安装说明-机场订阅增强版.txt
```

本次 Release zip 的 SHA-256：

```text
5adcd99d447b717cbc78bfd1e9d2ca8e0fe8cd6f6700705a0a69bcb1e11984dd  tg-syno-dl-2.0.0-0002-airport-x86_64.zip
```
