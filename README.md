# TG 视频下载器 · 群晖 DSM 7 机场订阅增强版 (v3.2.0)

> **改编说明**：本教程是改编的，原作者是 [Becat144/telepull](https://github.com/Becat144/telepull)。原作者仓库：https://github.com/Becat144/telepull。感谢原作者的开源工作。

在群晖 Synology DSM 7 上同步 Telegram 频道、群组和收藏夹的视频，支持 **订阅级 `#标签` 白名单自动筛选与跨目录分流、收藏夹 `#标签` 遥控器、单链接随手下、消息通知与群晖媒体库联动**。使用自己的 Telegram 账号授权，无需申请 `api_id` 或 `api_hash`。请只下载有权访问和保存的内容。

**首次部署**建议先用少量测试视频走通 [安装与授权](#安装与授权)、[HTTPS 访问](#https-访问) 和 [实机验收](#phase-0-实机验收)，再开启大批量历史扫描。

> 本仓库当前发布群晖 DSM 7 `.spk`（Release 提供 x86_64；源码支持 x86_64 / arm64）。完整安装、共享文件夹授权、反向代理和运维说明见 **[《群晖 Synology DSM 7 安装与使用指南》](docs/synology-dsm7-guide.md)**。

## 机场订阅增强版（本仓库新增）

本仓库基于上游 [Becat144/telepull](https://github.com/Becat144/telepull) v2.0.0（MIT）制作，原程序版权归原作者所有。当前增强适用于 **群晖 DSM 7 的 `.spk`**；上游其他平台的构建文件仍保留在仓库中，但本文档只介绍群晖版本。

### 下载

请到本仓库的 **Releases** 下载：

- `tg-syno-dl-3.2.0-airport-x86_64.zip`：内含 SPK、安装与使用指南、安装说明和 SHA256。
- 或单独下载 `tg-syno-dl-3.2.0-x86_64.spk`（套件版本 `3.2.0-0007`）。

### 主要改动

- **本版重做（3.2.0）：独立 TG 账号工作区。** 侧边栏「TG 账号切换」可添加/登录多个 Telegram 账号；每个账号有独立登录态、订阅源、下载队列、历史扫描和对话缓存，切换账号即切换工作区。只有当前工作区运行扫描/下载；切换时会暂停旧账号的调度并启动新账号。支持扫码/手机号/2FA 登录、退出登录和删除；账号页显示当前工作区、在线状态、源和任务计数，支持默认账号与独立账号之间切换。
- **工作区迁移与边界**：3.1.0 的“主账号 + 备用下载池”跨账号轮换已由独立工作区取代；升级后默认账号保留原有数据，旧备用账号保留会话并转为独立工作区。代理、路由规则、通知等公共设置由所有工作区共享；每个账号需要自行加入目标频道/群组。当前工作区离线时不会自动切换到其他账号；请在「TG 账号切换」中切换并登录。
- **此前修复（2.0.0-0005）**：内置 mihomo 启动时不再继承 `start-stop-status` 持有的 `app.lock` 文件描述符 9；旧版的 mihomo 可能长期持有该锁，导致停用/卸载卡在“正在卸载…”。升级/卸载脚本也会先以 `force-stop` 结束旧子进程。**如果当前旧版已经卡住，请先按使用指南 SSH 手动结束旧的 `app.pid` / `mihomo.pid` 进程，再安装 3.2.0。**
- 群晖安装向导和升级向导新增「机场订阅链接」字段。
- 内置未修改的 `MetaCubeX/mihomo v1.19.35`（linux-amd64-compatible），由启动脚本在 `127.0.0.1:17890` 提供本机 SOCKS5/HTTP 代理。
- 管理台「系统设置 → 网络与代理」新增 **机场订阅与地区切换**：可保存多个 Clash 订阅、查看流量与到期时间、手动更新节点、设为当前订阅；节点由内置 mihomo 按地区分组。
- 侧边栏新增 **代理面板**：内嵌 `MetaCubeX/metacubexd v1.281.1`，可切换订阅/地区/节点，查看节点延迟、流量和连接信息；选择会自动保存。
- 订阅内容由套件服务每小时自动刷新，也可在订阅卡片点击“更新节点”；切换订阅、地区和节点后立即生效，无需重启套件。
- 新装时，下载器会自动使用 `socks5://127.0.0.1:17890`；从旧版升级时，服务会读取首次写入的订阅并在下载器仍为直连时自动切换。若你之前手动设置过其他代理，请在管理台确认。
- 如果安装时没有填写订阅，首次在管理台添加后若提示内置代理控制接口尚未启动，请在套件中心停用再启用一次；此后新增或切换订阅无需重启。
- 以后更换订阅：直接在管理台「系统设置 → 网络与代理」编辑或新增订阅。旧版的默认共享文件夹 `wormhole-proxy.txt`（一行订阅链接）仍可在首次升级迁移时读取；迁移后请在管理台维护。
- 应用界面、登录页、提示文字已统一为群晖文案。原 `tdl` 仍为未修改的官方二进制；`tg-fnos-dl` 主程序在本分支中增加了订阅管理、地区切换、内置面板、独立 TG 账号工作区和群晖界面文案。

### 注意

- 订阅必须是 **Clash 格式**（Clash Verge / Clash Meta / mihomo 能导入的链接）。base64 节点列表不会被解析，请在机场后台选择“Clash 订阅 / Clash Meta”。
- 订阅域名如果响应慢或被限流，首次拉取可能需要等待；管理台会显示失败原因，可在订阅卡片点击“更新节点”重试。日志在 `/var/packages/tg-syno-dl/var/state/logs/app.log` 和 `mihomo.log`。
- 不要把 `wormhole-proxy.txt` 或订阅链接提交到本仓库；它等同于你的机场账号凭证。管理台中的订阅链接会加密保存在套件私有数据库。
- 如果旧版卸载/升级卡在“正在卸载…”，通常是旧 mihomo 仍持有 `app.lock`。先执行指南“卸载/停用卡住”中的 SSH 命令结束旧的 `app.pid` 与 `mihomo.pid` 进程，再继续安装 3.2.0；之后不会再发生。
- 独立账号工作区只运行当前切换到的账号；切换账号会暂停旧账号的扫描和下载。每个工作区的源、任务、历史扫描和对话缓存分别保存；代理、路由规则和通知等公共设置共享。
- 源码构建时 `scripts/build_spk.py` 会额外下载并校验 mihomo；详见下文构建章节。详细操作见 [机场订阅增强版说明](docs/airport-subscription-enhanced.md)。

## 工作方式

- Vue 3 管理台通过 REST 和 WebSocket 访问 Go 服务。Vite 构建结果嵌入单个服务程序，无需在 NAS 上安装 Node.js、Python 或 Docker。
- Go 服务管理单管理员登录、订阅轮询、历史扫描、任务队列与断点恢复。SQLite 保存设置、消息水位和下载索引，下载完成后校验产物，遇到同名异内容文件会保留已有文件。
- 服务通过独立子进程调用固定版本的 `iyear/tdl v0.20.4`。每个独立账号使用自己的 tdl 命名空间；默认账号的控制与下载可共用一个会话，也能分别授权（双通道）。系统 FFmpeg 可选，用于截帧生成本地封面。
- 套件以群晖专用系统账号 `sc-tg-syno-dl` 运行。私有目录 `TRIM_PKGVAR` 存放 `db/app.db`、`secret.key`、`tdl_home/`、`tmp/` 和 `logs/app.log`。归档视频放在授权共享目录中。勿把私有目录加入媒体库或共享给其他用户。

## 安装与授权

1. 当前 Release 适用于群晖 DSM 7.0 / 7.1 / 7.2 及以上的 `x86_64` 机型。到本仓库 Releases 下载 `tg-syno-dl-3.2.0-x86_64.spk` 或完整 zip。
2. 打开 DSM「套件中心 → 手动安装」选择 `.spk`。本地未签名包会提示“不包含数字签名”，确认继续即可。
3. 安装向导填写：
   - 初始管理员密码（1~72 字节）；
   - 默认共享文件夹（默认 `tg-downloads`，不存在时由 DSM 创建）；
   - 机场订阅链接（可选，Clash 格式；填写后内置 mihomo 自动启用）；
   - 手动代理地址（与订阅链接二选一）。
4. 安装完成后打开 `http://群晖IP:18880/` 登录管理台。首次使用建议先在「系统设置 → 网络与代理」确认代理为 `socks5://127.0.0.1:17890`（内置订阅时）或你填写的手动代理，并点“测试连通性”；在下方“机场订阅与地区切换”中可添加多个订阅，点击“打开节点面板”可切换地区/节点。需要多个独立 Telegram 账号时，打开侧边栏「TG 账号切换」，添加账号并扫码/手机号登录；每个账号是独立工作区，只运行当前切换到的账号。
5. 如需下载或归档到已有共享文件夹（如 `video`），在 DSM「控制面板 → 共享文件夹 → 编辑 → 权限」左上角切换为“系统内部帐号”，给 `sc-tg-syno-dl` 授予“可读写”，然后在套件中心停用再启用本套件。之后在下载器的“浏览”中即可选择该目录。
6. 详细步骤、HTTPS 反向代理/WebSocket、FFmpeg、NFO 媒体库和故障排查见[群晖 DSM 7 安装与使用指南](docs/synology-dsm7-guide.md)。

在群晖上执行 `curl -fsS http://127.0.0.1:18880/api/health`，应返回版本、`engine_mode` 和 `engine_ready`。生产模式应为 `tdl` 且引擎就绪；HTTP 返回成功只代表服务可访问，仍需检查引擎状态及 Telegram 授权。

## HTTPS 访问

不要把 `18880` 端口直接暴露到公网。推荐使用群晖内置反向代理：

1. 打开「控制面板 → 登录门户 → 高级 → 反向代理服务器」新增规则；
2. 来源填 HTTPS 域名和端口，目的地填 `HTTP / 127.0.0.1 / 18880`；
3. 在「自定义标题」中添加 WebSocket；
4. 把可信证书关联到该反向代理，保存后刷新管理台。

完整步骤见[群晖 DSM 7 安装与使用指南第 4 节](docs/synology-dsm7-guide.md#4-第四步配置群晖内置-https-反向代理必看开启-websocket)。

- 如果漏配 WebSocket，扫码状态和下载实时网速推送可能无法建立连接。
- 防火墙只应允许局域网、VPN 或反向代理访问管理端口。
- 不要将私有数据目录 `/var/packages/tg-syno-dl/var/state` 暴露到共享目录或公网。

## 登录、账号画像与队列调度

1. 用安装向导设置的管理员密码登录。在「系统设置 → 网络与代理」管理机场订阅、测试连通性与代理测速并保存设置；需要切换地区或单个节点时打开「代理面板」。
2. **默认只需扫码登录 1 次**即可完整运行监听、扫描与下载：在 Telegram 手机端打开「设置 → 设备 → 连接桌面设备」扫描二维码（或使用手机号登录、导入未设锁屏密码的 Desktop `tdata`）。
3. 登录后在「系统设置 → Telegram 账号」可查看 **账号画像卡片**（昵称、`@username`、今日/累计入库统计、数据中心 DC 节点建议、限流冷却状态），并按是否开通 **Telegram Premium 会员** 一键应用推荐并发档位：
   - **稳健档（普通账号推荐）**：2 并发 × 4 线程
   - **均衡档**：2 并发 × 8 线程
   - **会员高速档（Premium 推荐）**：4 并发 × 12 线程
4. **进阶可选 · 并发加速通道（边下边扫）**：仅当长期下载数 GB 大视频且希望同时零阻塞检查新消息时，展开底部「并发加速通道」用**同一 Telegram 账号**额外授权一次专用下载通道即可开启双会话并行（请勿手动复制会话文件）。
5. **人性化下载队列**：
   - 队列拆分为 **「活跃队列」** 与 **「已完成与历史」** 双视图，支持文件名/`#标签`/消息号实时检索。
   - **全局暂停**：支持 **安全暂停**（等当前正在传输的文件完成后自动停下，不浪费已下载流量）、**立即停止**，以及 **暂停 1 小时 / 暂停至今晚 23:00 自动恢复**。
   - **单任务控制**：一态一主按钮 + `⋯` 更多菜单；大文件（默认 ≥ 300 MB）自动独立成批防波及，连续无进度（默认 90 秒）自动触发看门狗重连。
   - **覆盖重下与分级删除**：已完成任务重新下载可选 **「覆盖原文件（先校验新文件再原子替换，不留重复副本）」** 或 **「保留原文件另存」**；删除记录可选仅清记录或同时删除 NAS 本地视频与伴生封面/NFO。

## `#标签` 智能路由、单链接随手下与通知联动

1. **订阅级 `#标签` 自动下载与跨目录分流**：
   - 在「订阅源 → 编辑与标签」中，支持将接收策略切换为 **「白名单模式：仅下载命中 `#标签` 规则的视频」**，或配置黑名单排除 `#标签`（如 `#广告`、`#预告`）。
   - 每条分流规则支持 `OR / AND / NOT` 标签组合、关键词叠加、**跨已授权共享目录直投**、独立覆盖群晖媒体库布局（剧集/电影/平铺）、自动高优置顶，以及同存储卷硬链接多分类归档（零额外磁盘占用）。
   - 编辑订阅时可点击 **「嗅探频道 `#标签`」** 从最近消息高频标签气泡云中一键点选建规则，并用 **「试跑预览」** 核对真实落盘路径示例；已下载存量文件支持先预览移动清单再一键整理。
2. **收藏夹 `#标签` 遥控器**：
   - 订阅个人「收藏夹 Saved Messages」并启用遥控器后，手机转发他人视频无法附带文字时，只需先在收藏夹发一条纯文本（如 `#纪录片`），接下来指定时间窗（默认 10 分钟）内连续转发的无标签视频会自动继承该标签并分类入库（发送 `#结束` 立即重置）。
3. **单链接「随手下」与快捷指令 API**：
   - 顶部栏常驻 **「链接下载」** 按钮，粘贴单条或多条 `https://t.me/频道名/123` 或 `https://t.me/c/频道ID/78` 链接即可解析视频/合集并入队。
   - 在「系统设置 → 管理安全」可生成仅限入队权限的 **快捷下载 API 令牌**，供 iOS 快捷指令 / 手机端通过 `POST /api/quick-download/webhook`（携带 `Authorization: Bearer <令牌>`）一键推送链接到群晖。
4. **消息推送与媒体库刷新回调**：
   - 在「系统设置 → 通知与联动」支持配置 **Telegram Bot 推送**（可复用应用代理）、**飞书 / 企业微信 / Bark / 通用 JSON Webhook**（支持入库批次汇总防刷屏与空间不足/掉线/限流告警），以及入库后自动触发 Emby / Jellyfin / 自定义媒体库刷新 Webhook。

## 群晖媒体库（Video Station / Jellyfin / Emby / Plex）

建议按布局分开建库，媒体库根目录选频道文件夹的上一级。给群晖媒体服务器（Video Station / Jellyfin / Emby / Plex）读取权限后，在媒体库中优先使用本地 NFO 与图片，关闭可能覆盖自定义标题和封面的在线刮削，再重新扫描。

| 下载器布局 | 默认视频相对路径示例 | 建库方式与本地元数据 |
| --- | --- | --- |
| 频道剧集 `tvshow` | `旅行/Season 2026/旅行 S2026E0001 - 海边.mp4` | 电视剧库。频道为剧名，年份为季，读取 `tvshow.nfo`、`poster.jpg`、分集 NFO 和 `-thumb.jpg` |
| 独立影片 `movie` | `旅行/2026-01-02_海边_42/2026-01-02_海边_42.mp4` | 电影库。每片一个目录，读取同名 NFO、`poster.jpg` 和 `fanart.jpg` |
| 平铺视频 `flat` | `旅行/海边_42.mp4` | 按文件夹浏览或使用本地视频库，读取同名 NFO 和 `-poster.jpg`，适合短视频 |

多段视频会附加分段编号。模板仅控制文件名，可用 `{channel}`、`{category}`、`{tag}`、`{filename}`、`{year}`、`{month}`、`{date}`、`{title}`、`{msg_id}`、`{part}`、`{ext}`，扩展名放在末尾。命中的分类规则与原始 `#标签` 会自动写入 `.nfo` 的 `<genre>` 与 `<tag>`，方便在群晖媒体库中按类型筛选。保留默认剧集模板有助于识别季集号。FFmpeg 缺失时仍可写入 NFO。可在下载与归档设置中指定可信、可执行且非全局可写的 FFmpeg 绝对路径，再重建媒体资源。

## Phase 0 实机验收

在 x86_64 / arm64 的群晖上分别运行。通过 SSH 登录后，以套件用户 `sc-tg-syno-dl` 进入 Bash，确认路径与安装实例对应。以下示例使用群晖的套件目录，**将共享路径替换为本机已授权的实际目录**。报告保存在套件私有目录，避免泄露到共享盘。

```bash
umask 077
app=/var/packages/tg-syno-dl
export TRIM_PKGVAR="$(realpath -e "$app/var/state")"
export TRIM_DATA_SHARE_PATHS="/volume1/tg-downloads"
export TDL_BIN="$app/target/bin/tdl"
cli="$app/target/bin/tg-fnos-dl"
"$cli" version
"$cli" verify-tdl --target "${TRIM_DATA_SHARE_PATHS%%:*}" --format markdown > "$TRIM_PKGVAR/phase0.md"
```

以管理员 SSH 登录后，可先执行 `sudo -u sc-tg-syno-dl bash` 再运行以上命令；`TRIM_DATA_SHARE_PATHS` 请改为你实际授权给套件的共享目录。

基础命令会探测 tdl 版本与隔离环境、FFmpeg、进程组、目标目录防覆盖发布及日志脱敏，输出含 **18 项**检查的报告。不指定 `--target` 且没有共享路径时只会测试临时目录。可附加 `--ffmpeg /usr/bin/ffmpeg --sample /实际路径/样本.mp4`，或使用 `--raw /实际路径/export.json` 核验本地导出样本。全部参数见 `"$cli" verify-tdl --help`。

**在线样本需要先登录控制会话，再从套件中心停用本套件**，避免与服务争用会话锁。把示例数字替换为已授权频道的原始正整数 ID 和视频消息 ID。验收进程会使用 `control` 会话。需要代理时通过下面的隐藏输入设置，勿将凭据写入命令历史。

```bash
read -rsp '验收代理地址，直连请留空 ' VERIFY_TDL_PROXY
echo
export VERIFY_TDL_PROXY
"$cli" verify-tdl --peer channel:123 --download channel:123/42 \
  --download channel:456/42 --target "${TRIM_DATA_SHARE_PATHS%%:*}" \
  --format json > "$TRIM_PKGVAR/phase0-live.json"
result=$?
unset VERIFY_TDL_PROXY
echo "验收退出码 $result"
```

`--raw` 与 `--peer` 互斥。每个对话最多一条下载样本，总计最多 4 条、128 MiB，测试批次结束会清理样本。测试后从套件中心重新启用本套件。

- `NO-GO` 或 `failed` 表示探测失败。`PENDING`、`partial` 和 `manual` 表示仍有人工验证项，`degraded` 表示功能降级。默认退出码为零不能代替完整验收。`--strict` 会在仍需人工核验时返回非零。
- 按报告逐项补齐证据，尤其是安装向导与启停、重启保留登录、双会话并行、跨盘防覆盖、异常中断恢复、HTTPS 与 WebSocket、脱敏巡检，以及禁止直连后的真实代理导出与下载。记录系统版本、架构、命令、样本和结果，移除敏感信息。
- 逐任务完成状态、原子防覆盖、凭据保密或账号与消息身份有任何一项无法确认时，停止生产部署。更多运维与故障排查见[群晖 DSM 7 安装与使用指南](docs/synology-dsm7-guide.md)。

## 本地开发与 Mock 模式

准备 Go 1.22 或兼容版本、Node.js 20 与 npm。在仓库根目录按 `web/package-lock.json` 安装依赖并生成嵌入资源。

```bash
npm --prefix web ci
npm --prefix web run typecheck
npm --prefix web run build
go test -v -count=1 ./...
go vet ./...
```

在隔离的开发网络中运行，服务会监听所有接口。使用独立测试目录，勿指向 NAS 的生产数据。

```bash
mkdir -p .localdata/mock-share
export APP_ENV=development ENGINE_MODE=mock
export TRIM_PKGVAR="$PWD/.localdata/mock-var"
export TRIM_DATA_SHARE_PATHS="$PWD/.localdata/mock-share"
go run ./cmd/server serve
```

Windows PowerShell 可使用以下命令。

```powershell
New-Item -ItemType Directory -Force .localdata/mock-share | Out-Null
$env:APP_ENV = 'development'
$env:ENGINE_MODE = 'mock'
$env:TRIM_PKGVAR = Join-Path $PWD '.localdata/mock-var'
$env:TRIM_DATA_SHARE_PATHS = Join-Path $PWD '.localdata/mock-share'
go run ./cmd/server serve
```

打开 `http://127.0.0.1:18880/` 设置开发密码。Mock 内置演示频道、群组和收藏夹，无需连接 Telegram。默认生成模拟字节，验证真实截帧前可设置 `MOCK_VIDEO_PATH` 为本机 MP4 绝对路径，`MOCK_VIDEO_DURATION_SEC` 为实际秒数。另开终端执行 `npm --prefix web run dev` 可使用 Vite 热更新，`/api` 和 `/ws` 会转发到 18880。

## 构建群晖 DSM 7 安装包（`.spk`）

在构建机准备 Python 3.9+、curl、Go 1.22+、Node.js 20+ 与 npm。首次运行 `npm --prefix web ci` 和 `go mod download`。本仓库为群晖分支，以下只说明 SPK 构建；上游其他平台的构建文件仍保留在仓库中，但不在本 README 展开。

```powershell
powershell -ExecutionPolicy Bypass -File scripts/build-spk.ps1 -Arch all -Version 3.2.0 -Build 0007
```

```bash
bash scripts/build-spk.sh --arch all --version 3.2.0 --build 0007
```

- `-Arch all` 生成 x86_64 和 arm64 两个 SPK；当前 Release 只提供 x86_64。
- 构建脚本会执行前端类型检查/构建、交叉编译 Go 服务，校验 `iyear/tdl v0.20.4` 和 `MetaCubeX/mihomo v1.19.35` 的 SHA-256（缓存目录为 `dist/tdl-cache/v0.20.4/` 和 `dist/mihomo-cache/v1.19.35/`），并生成多分辨率图标。
- 结果位于 `dist/tg-syno-dl-3.2.0-x86_64.spk` 与 `dist/tg-syno-dl-3.2.0-arm64.spk`。
- 构建脚本同时检查 `bin/mihomo` 的 0755 权限、`THIRD_PARTY_LICENSES/mihomo-LICENSE`、`THIRD_PARTY_LICENSES/metacubexd-LICENSE` 以及 `WIZARD_UIFILES/upgrade_uifile`。
- 详细构建与安装说明见[群晖 DSM 7 安装与使用指南](docs/synology-dsm7-guide.md)。

## 运维与恢复

首次启动会消费并删除权限为 `0600` 的 `init.json`。管理员密码以 bcrypt 哈希保存，代理凭据通过主密钥加密。已有管理员不会被安装向导覆盖。生产环境缺失初始化信息时不会开放网页初始化入口。

私有数据目录为 `/var/packages/tg-syno-dl/var/state`，默认共享文件夹为 `tg-downloads`（或安装时指定的名称）。升级或卸载前，请在套件中心停用本套件，并完整备份 `var/state`，尤其是数据库、密钥和 Telegram 会话。

忘记 Web 管理员密码时，先在套件中心停用本套件，再按[群晖 DSM 7 安装与使用指南](docs/synology-dsm7-guide.md)的“忘记密码”章节执行 SSH 重置命令，或使用套件目录中的 `tg-fnos-dl reset-password --stdin`。旧登录会话会失效。

卸载套件不会主动删除共享文件夹内的视频、封面或 NFO；套件数据是否保留以 DSM 套件中心的提示为准。若启动失败，先检查端口 `18880`、`/var/packages/tg-syno-dl/var/state/logs/app.log`、目录挂载、共享文件夹权限和执行权限。

## 第三方开源许可

安装包附带未经修改的 [iyear/tdl v0.20.4](https://github.com/iyear/tdl/releases/tag/v0.20.4)，适用 GNU AGPL v3。见[完整许可文本](spk/THIRD_PARTY_LICENSES/tdl-LICENSE)、[版本、校验和及源码提供说明](spk/THIRD_PARTY_LICENSES/NOTICE.txt)和[对应版本源码](https://github.com/iyear/tdl/tree/v0.20.4)。安装后也可在 `/var/packages/tg-syno-dl/target/THIRD_PARTY_LICENSES/` 查阅。

对外分发前须按实际分发方式履行许可义务，保留声明，确保接收者可获取完整对应源码及所需构建脚本。网络分发时在安装包下载处提供清晰、持续有效且不另收费的源码获取方式。若修改 tdl 并提供网络交互，还需核对第 13 条的远程用户源码提供要求。

本增强分支的群晖 SPK 额外附带未经修改的 [MetaCubeX/mihomo v1.19.35](https://github.com/MetaCubeX/mihomo/releases/tag/v1.19.35)，适用 GNU GPL v3。见[完整许可文本](spk/THIRD_PARTY_LICENSES/mihomo-LICENSE)、[版本、校验和及源码提供说明](spk/THIRD_PARTY_LICENSES/NOTICE.txt)和[对应版本源码](https://github.com/MetaCubeX/mihomo/tree/v1.19.35)。

管理台的代理面板内嵌未经修改的 [MetaCubeX/metacubexd v1.281.1](https://github.com/MetaCubeX/metacubexd/releases/tag/v1.281.1) 静态资源，适用 MIT 协议。见[完整许可文本](spk/THIRD_PARTY_LICENSES/metacubexd-LICENSE)、[版本与来源说明](spk/THIRD_PARTY_LICENSES/NOTICE.txt)和[对应版本源码](https://github.com/MetaCubeX/metacubexd/tree/v1.281.1)。
