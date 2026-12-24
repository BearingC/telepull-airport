# TG 视频下载器 · 机场订阅增强版（v2.0.0-0005，x86_64）

基于 [Becat144/telepull](https://github.com/Becat144/telepull) v2.0.0（MIT）的群晖 DSM 7 SPK 增强版。`iyear/tdl` 仍为未经修改的官方二进制；`tg-fnos-dl` 主程序在本分支增加了多订阅管理、地区切换、内置代理面板和群晖界面文案。内置 mihomo v1.19.35。

## 本版修复：停用/卸载卡在“正在卸载…”

- 原因：`start-stop-status` 在 startup/stop 阶段用 FD 9 对 `state/app.lock` 做独占锁。内置 mihomo 以子进程启动时继承了 FD 9，进程长期存活时一直持有这把锁；停用或卸载时脚本再次 `flock` 同一文件，就会等待自身，表现为卡在“正在卸载…”。
- 本版修复：mihomo 启动命令增加 `9>&-` 关闭继承的锁描述符；主程序启动原本已关闭，本版补齐 mihomo。`preuninst` 和 `preupgrade` 也会先执行新增的 `force-stop` 入口，结束仍可能持锁的旧子进程，再走正常停用流程。
- 这不影响下载、订阅切换或代理功能，只修复停用/卸载流程。
- **如果旧版（0002/0003/0004）现在正卡在“正在卸载…”或升级：** 旧 mihomo 仍持有锁，必须先结束本套件的旧进程，再继续卸载/安装。SSH 到 DSM 后执行：
  ```bash
  sudo sh -c 'for f in /var/packages/tg-syno-dl/var/state/app.pid /var/packages/tg-syno-dl/var/state/mihomo.pid; do p=$(cat "$f" 2>/dev/null); [ -n "$p" ] && kill "$p" 2>/dev/null; done'
  ```
  若仍未结束，可用 `sudo kill -9 <pid>`；确认 `ps w | grep -E 'tg-fnos-dl|mihomo'` 没有本套件进程后，重新卸载或安装 0005。新版本不会再触发该锁问题。
- **说明：** 0003 的修复只覆盖了主程序启动的 FD 9；内置 mihomo 启动行此前遗漏，本版已补齐，并增加卸载/升级前的恢复入口。

## 其余功能（同 0004）

- 管理台「系统设置 → 网络与代理」新增 **机场订阅与地区切换**：多订阅、流量/到期时间、手动更新节点、设为当前订阅。
- 侧边栏新增 **代理面板**：内嵌 `MetaCubeX/metacubexd v1.281.1`，可切换订阅、地区和具体节点，查看延迟、流量与连接；选择自动保存。
- 订阅服务每小时自动刷新；从旧版升级会迁移已有订阅，下载器仍为直连时自动切换本机代理。
- 应用界面、登录页和提示文字统一为群晖文案。
- 旧版 `wormhole-proxy.txt` / `state/proxy_subscription` 仅在首次迁移时读取。

## 下载

- `tg-syno-dl-2.0.0-0005-airport-x86_64.zip`：内含 SPK、README、安装与使用指南、安装说明和 SHA256SUMS。
- `tg-syno-dl-2.0.0-x86_64.spk`：可直接在群晖套件中心手动安装（版本 `2.0.0-0005`）。

## 注意

- 只提供 x86_64 安装包；源码支持构建 x86_64 / arm64。
- 订阅必须是 Clash 格式，base64 节点列表不会被解析。
- 订阅拉取失败时可在管理台点击“更新节点”重试；日志在 `/var/packages/tg-syno-dl/var/state/logs/app.log` 和 `mihomo.log`。
- 不要把订阅链接、`wormhole-proxy.txt` 或任何机场凭据提交到仓库。

## 校验

SPK：

```text
f2de862c53ca145ac4717ef122fdb28beeef2af5d319231691909d18240d684d  tg-syno-dl-2.0.0-x86_64.spk
```

Release zip：

```text
440ccae0015547cfcd69673e3ecba1c089b7b155bb89077513bf67a043fb400e  tg-syno-dl-2.0.0-0005-airport-x86_64.zip
```

zip 内另含 `SHA256SUMS.txt`（SPK、README、指南、安装说明）。
