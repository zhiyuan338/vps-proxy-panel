# 交接文档 / Handoff

> NJ 已从 s-ui 迁移至 v0.1.0-nj.2。升级时请保留以下兼容逻辑，避免使用 v0.1.0 覆盖线上程序。

> 给接手这个项目的开发者（或 AI 助手）。读完这一份就能继续开发、测试和发布。
> 最后更新：2026-12-14，版本 v0.1.0。

## 1. 项目是什么

`vps-proxy-panel`（命令名 `vpsp`）：一个 Go 单文件程序，在一台 VPS 上同时提供

- **代理服务**：进程内嵌 sing-box 1.14.9（作为 Go 库，不是外部进程），5 个固定节点：VLESS Reality Vision / Hysteria2 / TUIC v5 / AnyTLS / VMess-WS
- **订阅服务**：按客户端 User-Agent 输出 Clash(mihomo) YAML、sing-box JSON 或 base64 链接
- **管理面板**：React 前端打包后用 `go:embed` 嵌进二进制

用一行 `curl | bash` 在全新 Debian/Ubuntu 上部署（`scripts/install.sh`）。

### 使用者与范围（已和用户确认过，不要擅自扩大）

- 一个管理员，给家人朋友发「订阅 Key」。**没有**注册、支付、用户自助页、Telegram 通知、备份恢复、多服务器管理。
- 2026-12-14 用户要求加入**检查更新 / 自动更新**（见 3.6），安装命令改为与版本无关：`bash <(curl -fsSL https://github.com/zhiyuan338/vps-proxy-panel/releases/latest/download/install.sh)`（install.sh 作为 Release 附件发布）。
- 每台 VPS 独立安装一套。
- 证书只用 Let's Encrypt **IP 证书**（短期证书 profile `shortlived`，约 6 天有效），不支持域名。
- 管理员密码**必须在安装时由用户在命令行输入**（输两次，至少 10 位），不允许随机生成或打印到屏幕。忘记密码用 `vpsp passwd`。
- 面板入口：随机端口 + 随机路径；订阅走同端口的另一个随机路径；其他路径一律 404。
- 界面：简洁现代风格（参考 Vercel / Linear），深浅色跟随系统可切换，电脑和手机都要好用。中文界面。

## 2. 目录结构

```
cmd/vpsp/            命令行入口：run / init / info / passwd / ports / version / demo
internal/app/        业务编排：设置、Key 增删改、节点修改、流量结算、月度清零、在线设备
internal/core/       sing-box 配置生成（config.go）、进程内启动/热替换（core.go）、按用户计流量的 tracker（tracker.go）
internal/store/      SQLite（modernc.org/sqlite，纯 Go，可 CGO_ENABLED=0 交叉编译）
internal/traffic/    纯函数：上限/到期/总池判断、计费周期计算（便于单测）
internal/sub/        订阅生成（链接 / Clash / sing-box），Clash 模板在 templates/
internal/cert/       lego 申请 IP 证书（HTTP-01，占用 80 端口），失败回退自签
internal/sys/        CPU/内存/磁盘/网速采集（gopsutil）
internal/web/        HTTP 服务、登录会话、限速、REST API、订阅接口
internal/update/     检查 GitHub Release、下载校验替换程序、每天自动更新
web/                 前端：Vite + React 19 + TypeScript + Tailwind v4 + Radix + Recharts
web/embed.go         把 web/dist 嵌入二进制（package webui）
scripts/install.sh   一键安装 / 升级 / 卸载
scripts/dev.sh       本地预览（演示数据）
.github/workflows/   ci.yml（测试 + 交叉编译），release.yml（打 v* 标签自动发布）
```

## 3. 关键设计（改代码前必读）

### 3.1 代理核心
- `core.BuildConfig` 从数据库生成服务端 JSON → `json.UnmarshalExtendedContext[option.Options]` → `box.New` → `Start`。
- 配置变化时 `Core.Apply` 关闭旧实例再启动新实例（约 1 秒断流）；新配置启动失败会自动恢复上一份能用的配置。配置字节相同时 `Apply` 不做任何事。
- 每个 Key 在每个入站里是一个用户，用户名 `k<id>`。被停用/超额/到期的 Key 不写进配置。没有可用 Key 时不生成入站。
- 服务端路由：先 `resolve` 再拒绝私有 IP（防止客户端访问服务器内网/本机）。
- 节点顺序由 `nodes.sort` 固定（Reality→Hy2→TUIC→AnyTLS→VMess）。**用户明确要求订阅里的节点顺序永不变化**（旧方案 s-ui 会打乱顺序，这是重做的原因之一）。
- v0.1.3 起由 `internal/app/ipv6_linux.go` 识别同网卡公网 IPv6。三种订阅共用 `sub.Params.nodes`，先发原节点再追加同序的 `-v6`。只改客户端拨号地址，TLS 校验名、协议 ID 和凭据沿用原值。不要把 IPv6 副本写入数据库或重复创建服务端监听。
- Hy2/TUIC/AnyTLS 使用面板同一张证书；证书是自签时，订阅里自动加 insecure。sing-box 会监视证书文件，续期后无需重启。

### 3.2 流量统计
- `core.Tracker` 实现 sing-box 的 `adapter.ConnectionTracker`，用 `bufio.NewInt64CounterConn` 按用户计数，同时记录打开的连接（来源 IP、入站）用于「在线设备」。Tracker 跨 box 实例复用。
- `App.Tick` 每 30 秒：把内存计数写入 `keys.up/down` 和 `traffic_daily` → 检查月度清零 → `Evaluate`（上限/到期/总池）→ 状态有变化才重建配置。
- 删除 Key 后，普通流量归入 `key_id=0`，免计流量归入 `key_id=-1`。
- 每月 `reset_day`（1–28）00:00 按 Asia/Shanghai 清零。总池统计本周期 `traffic_daily`，排除 `pool_exempt` 中的 Key 和免计归档。免计 Key 仍受自身额度和到期时间限制。
- `blocked` 字段是自动状态（`limit`/`expired`/`pool`），`enabled` 是手动开关，两者独立。清零后超额状态自动恢复，手动停用不恢复。

### 3.3 Web / 安全
- 会话：随机 token 存 SQLite，Cookie `HttpOnly + Secure + SameSite=Strict`，7 天。
- 所有非 GET 的 API 必须带请求头 `X-VPSP: 1`（防 CSRF）。
- 登录失败：同 IP 10 分钟内 5 次即锁定。
- 面板路径、订阅路径在启动时读取，修改后需要重启服务（目前界面里不提供修改）。
- 订阅响应头带 `Subscription-Userinfo`（Key 没设上限时 total 用总池）。

### 3.4 数据
- 全部在 `/var/lib/vpsp/`：`vpsp.db`（settings / nodes / keys / traffic_daily / sessions / audit）和 `cert/`。
- settings 键名见 `internal/app/app.go` 顶部常量。

### 3.5 迁移兼容
- `node_credentials` 保存导入的分协议凭据。服务端和三种订阅格式均通过 `Key.ForNode` 读取。重置订阅会清除旧凭据，改名会保留。
- 配置 `legacy_sni` 的节点对旧 SNI 返回 `cert/legacy.pem` 和 `cert/legacy.key` 对应的证书，其他客户端使用面板当前证书。VMess-WS 保留原 WebSocket early data 设置。
- 申请 IP 证书时保留 `DisableCommonName = true`，IP 仅写入 SAN。

### 3.6 更新
- `internal/update`：每 6 小时查 GitHub `releases/latest`；自动更新开启时（设置项 `auto_update`，默认开）在北京时间 04:00–05:00 安装新版本，每天最多尝试一次。
- 安装流程：下载 `vpsp-linux-<arch>` + `SHA256SUMS` → 校验 → 运行 `新程序 version` 必须等于标签 → 原程序硬链接为 `vpsp.old` → rename 覆盖 → 给自己发 SIGTERM，正常退出后由 systemd（Restart=always）拉起新程序。
- 只在 systemd 下（有 `INVOCATION_ID`）、Linux、正式版本号时允许面板内更新；`dev` 不更新。版本号带后缀（如 `v0.1.0-nj.2`）视为自定义版本，**不会自动更新**，只能手动。
- systemd 单元有 `ProtectSystem=full`，所以单元里 `ReadWritePaths` 包含 `/usr/local/bin`，否则无法替换程序。v0.1.1 及以前的服务器需要手动重跑一次安装命令（更新单元文件）才能自动更新。
- 命令行：`vpsp update [--check]`。API：`GET /api/update`、`POST /api/update/check`、`POST /api/update/apply`。

## 4. 开发与测试

需要 Go 1.27+、Node 22+。构建标签固定为 `with_quic,with_utls,badlinkname,tfogo_checklinkname0`，链接参数 `-checklinkname=0`（sing-box 要求），都写在 `Makefile` 里。

```bash
make web            # 构建前端到 web/dist（必须先做，否则面板显示 "frontend not built"）
make test           # 全部单测（测试额外加了 with_clash_api 标签，用于校验 sing-box 客户端配置）
VPSP_NET_TEST=1 make test   # 加上真实流量端到端测试：本机起服务端 + 用订阅生成的客户端配置逐个节点访问 gstatic（需要联网）
make build          # 本机二进制 dist/vpsp
make linux          # dist/vpsp-linux-amd64、dist/vpsp-linux-arm64
scripts/dev.sh      # http://127.0.0.1:8765/panel/ ，密码 localtest-password，每次启动都是全新演示数据
```

前端改完必须重新构建并重启 Go 程序才能看到（界面是嵌进二进制的）。

已有测试覆盖：配置生成并在 sing-box 中真实启动、坏配置自动回滚、上限/到期/总池/月度清零、删除 Key 的流量归属、登录/限速/CSRF/路由 404、三种订阅格式（Clash YAML 解析、sing-box 客户端配置能被 sing-box 加载）、端到端真实流量。

### 安装脚本测试
在 Docker（Debian 13 / Ubuntu 24.04）里用假的 `systemctl` 跑过：全新安装、面板/订阅/登录、重复执行升级、卸载保留数据。环境变量：`VPSP_BINARY`（用本地二进制）、`VPSP_SKIP_CERT=yes`、`VPSP_ADMIN_PASSWORD`、`VPSP_HOST`、`VPSP_TUNE`、`VPSP_SSH_HARDEN`、`VPSP_VERSION`。

## 5. 发布

1. 改代码，`make web && make test` 通过。
2. 提交（仓库有 gitleaks pre-commit hook：`git config core.hooksPath .githooks`，需要 `brew install gitleaks`；**不得绕过或关闭密钥扫描**）。
3. `git tag vX.Y.Z && git push origin vX.Y.Z` → GitHub Actions 自动测试、编译 amd64/arm64、生成 `SHA256SUMS` 并创建 Release。
4. 已安装的服务器会在次日凌晨 4 点自动更新；也可在面板里立即更新、运行 `vpsp update` 或重跑安装命令。
5. 发布前确认 release.yml 仍把 `scripts/install.sh` 作为附件上传（安装命令依赖它）。

## 6. 还没做 / 没验证的

- NJ 已实测签发 Let's Encrypt IP 证书、systemd 运行、面板登录、订阅和新旧客户端五节点转发。尚未观察首次定时续期。安装脚本的 ufw/firewalld 放行、BBR/swap 和 SSH 加固仍待真机验证。
- 只支持 IPv4 公网地址（安装时检测 IPv4）。
- 面板端口/路径装好后不能在界面里改（改数据库 settings 后重启可以）。
- 日志页依赖 `journalctl -u vpsp`。

## 7. 协作约定（用户的偏好）

- Python 相关一律用 `uv run python`，不要直接用系统 `python3`/`pip`。
- 禁止把 API Key、Token、密码、私钥、真实凭据提交到 Git；提交前必须过 gitleaks，不得修改或绕过扫描 hook。
- 界面文案用简洁中文；用户不喜欢多余的说明文字（已按要求删掉节点页标题下的说明、弹窗底部分割线等）。
- NJ 已停用旧服务，保留原文件和备份用于回滚。

## 8. 许可证

GPL-3.0。sing-box 是 GPL-3.0-or-later，且其许可证附加条款要求衍生作品不得使用 sing-box 的名称或暗示与其有关联——项目名和界面里不要用 sing-box 当品牌，只能在说明里注明「代理核心使用 sing-box」。
