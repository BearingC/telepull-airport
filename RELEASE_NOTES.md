# TG 视频下载器 · 机场订阅增强版（v3.1.0，x86_64）

基于 [Becat144/telepull](https://github.com/Becat144/telepull) v2.0.0（MIT）的群晖 DSM 7 SPK 增强版。`iyear/tdl` 仍为未经修改的官方二进制；`tg-fnos-dl` 主程序在本分支增加了多订阅管理、地区切换、内置代理面板、多 Telegram 账号池和群晖界面文案。内置 mihomo v1.19.35。

## 本版新增：Telegram 账号池

- 侧边栏新增 **「Telegram 账号池」** 页面，可添加多个备用 Telegram 账号并分别扫码/手机号登录（支持两步验证），每个备用账号使用独立 tdl 会话，不覆盖主账号。
- 主账号继续负责登录态、对话列表、资料刷新和扫描控制；备用账号加入轮询导出和下载轮换。主账号限流或进入冷却时，系统自动改用备用账号；备用账号掉线会被暂时跳过。
- 页面显示在线状态、Telegram 用户名/ID、最后检测时间和是否已加入轮换；支持启用/禁用、退出登录、删除，以及关闭多账号轮换开关。
- 账号池配置加密保存在套件私有数据库；不保存 Telegram 密码、验证码或 2FA 密码。
- **使用边界**：主账号仍需保持在线；备用账号必须已经加入目标频道/群组，否则轮换到该账号时该频道可能报错。多账号登录期间主账号现有任务继续运行，登录成功后短暂重载下载池。
- 详细步骤见安装指南 5.3 节或安装说明第五节。

## 继承 0005 修复：停用/卸载卡在“正在卸载…”

- 原因：`start-stop-status` 在 startup/stop 阶段用 FD 9 对 `state/app.lock` 做独占锁。内置 mihomo 以子进程启动时继承了 FD 9，进程长期存活时一直持有这把锁；停用或卸载时脚本再次 `flock` 同一文件，就会等待自身，表现为卡在“正在卸载…”。
- 0005 起已修复：mihomo 启动命令增加 `9>&-` 关闭继承的锁描述符；主程序启动原本已关闭。`preuninst` 和 `preupgrade` 也会先执行新增的 `force-stop` 入口，结束仍可能持锁的旧子进程，再走正常停用流程。
- **如果旧版（0002/0003/0004）现在正卡在“正在卸载…”或升级：** 旧 mihomo 仍持有锁，必须先结束本套件的旧进程，再继续卸载/安装。SSH 到 DSM 后执行：
  ```bash
  sudo sh -c 'for f in /var/packages/tg-syno-dl/var/state/app.pid /var/packages/tg-syno-dl/var/state/mihomo.pid; do p=$(cat "$f" 2>/dev/null); [ -n "$p" ] && kill "$p" 2>/dev/null; done'
  ```
  若仍未结束，可用 `sudo kill -9 <pid>`；确认 `ps w | grep -E 'tg-fnos-dl|mihomo'` 没有本套件进程后，重新卸载或安装 3.1.0。新版本不会再触发该锁问题。

## 其余功能（继承自 0004/0005）

- 管理台「系统设置 → 网络与代理」支持 **机场订阅与地区切换**：多订阅、流量/到期时间、手动更新节点、设为当前订阅。
- 侧边栏 **代理面板**：内嵌 `MetaCubeX/metacubexd v1.281.1`，可切换订阅、地区和具体节点，查看延迟、流量与连接；选择自动保存。
- 订阅服务每小时自动刷新；从旧版升级会迁移已有订阅，下载器仍为直连时自动切换本机代理。
- 应用界面、登录页和提示文字统一为群晖文案；旧版 `wormhole-proxy.txt` / `state/proxy_subscription` 仅在首次迁移时读取。

## 下载

- `tg-syno-dl-3.1.0-airport-x86_64.zip`：内含 SPK、README、安装与使用指南、安装说明和 SHA256SUMS。
- `tg-syno-dl-3.1.0-x86_64.spk`：可直接在群晖套件中心手动安装（版本 `3.1.0-0006`）。

## 注意

- 只提供 x86_64 安装包；源码支持构建 x86_64 / arm64。
- 订阅必须是 Clash 格式，base64 节点列表不会被解析。
- 订阅拉取失败时可在管理台点击“更新节点”重试；日志在 `/var/packages/tg-syno-dl/var/state/logs/app.log` 和 `mihomo.log`。
- 不要把订阅链接、`wormhole-proxy.txt`、Telegram 会话文件或任何机场/账号凭据提交到仓库。
- 多账号池的主账号是控制面，仍必须保持在线；备用账号不是主账号的完全替代登录。

## 校验

SPK：

```text
693408215056d574eec98b409bc27ef7731fda3e26888257552c307d0ab4a8c7  tg-syno-dl-3.1.0-x86_64.spk
```

Release zip：

```text
3a964dd76c33a6fe353dd59a1a7402d6f02451b0e3a5f5af83982de6d6ee8278  tg-syno-dl-3.1.0-airport-x86_64.zip
```

zip 内另含 `SHA256SUMS.txt`（SPK、README、指南、安装说明）。
