# vps-proxy-panel

[中文](#中文) · [English](#english)

一个文件搞定的 VPS 代理面板：面板、订阅、代理核心都在同一个 Go 程序（`vpsp`）里，一行命令部署。
A single-binary proxy panel for your VPS: web panel, subscriptions and the proxy core in one Go program (`vpsp`), deployed with one command.

---

## 中文

### 功能

- **5 个预置节点**：VLESS Reality（Vision）、Hysteria2、TUIC v5、AnyTLS、VMess-WS。可在面板里启停、改端口；订阅里的节点顺序固定不变
- **订阅 Key**：每个设备 / 每个人一条链接，可设每月流量上限和到期时间，可停用、重置链接、删除
- **流量统计**：按 Key 统计、每日流量图、每月流量总池，每月按设定日期自动清零，超额自动停用、清零后自动恢复
- **在线设备**：按 Key 和来源 IP 查看当前连接
- **订阅格式自动识别**：Clash / mihomo（YAML）、sing-box（JSON）、Shadowrocket / v2rayN 等（base64），带已用/剩余流量信息；面板里可扫码或一键导入
- **证书**：自动申请并续期 Let's Encrypt IP 证书（不需要域名），失败时自动回退自签证书
- **安全**：随机端口 + 随机路径，登录失败限速，防 CSRF
- **界面**：深色 / 浅色自动切换，电脑和手机都好用
- **自动更新**：每天凌晨 4 点（北京时间）自动安装新版本，也可以在面板里检查更新、一键更新
- **轻量**：空闲约 50MB 内存，512MB 内存的小机器也能跑

### 安装

用 root 登录一台全新的 Debian 12/13 或 Ubuntu 22.04/24.04（amd64 / arm64），执行：

```bash
bash <(curl -fsSL https://github.com/zhiyuan338/vps-proxy-panel/releases/latest/download/install.sh)
```

这条命令和版本无关，永远安装最新版本。

安装过程：

1. 检查系统，下载程序并校验 sha256
2. 询问是否做网络优化（BBR、缓冲调优；内存小于 1GB 时加 1GB swap），默认是
3. 如果服务器已配置 SSH 公钥，询问是否关闭 SSH 密码登录，默认否
4. **在命令行设置管理员密码**（输入两次，至少 10 位）
5. 申请证书（需要 80 端口能从外网访问），生成节点和一个默认 Key，启动服务
6. 打印**面板地址**、订阅地址和需要放行的端口

> 云服务商有安全组 / 防火墙的，记得放行安装结束时列出的端口和 80/tcp。

### 登录

- 打开安装结束时打印的「面板地址」（形如 `https://IP:端口/随机路径/`），输入安装时设置的密码
- 忘了地址：在服务器上运行 `vpsp info`
- 忘了密码：在服务器上运行 `vpsp passwd`
- 证书还没申请成功时浏览器会提示不安全，选择继续访问即可（每 6 小时自动重试）

### 手机刷新双栈订阅

从 v0.1.3 起，在手机上刷新现有订阅即可。Linux 会在服务器配置的 IPv4 所在网卡上查找公网 IPv6，优先选择永久地址。五种协议都启用时，前五个节点保持原名和顺序，后五个同序追加 `-v6`。同一协议两种入口共用端口、凭据和流量额度。面板仍管理五种协议，停用一种会同时移除两种入口。

Clash、sing-box 和 Base64 订阅均支持。原链接与 `?stack=dual` 等效。没有可用 IPv6 时保留原列表。仅需一组时追加 `?stack=ipv4` 或 `?stack=ipv6`，已有查询参数时用 `&stack=ipv4` 等。指定不可用的地址族会返回 HTTP 400。

### 订阅分流

刷新原订阅后，在 Clash 中选择规则模式。Anthropic 域名和[官方入口网段](https://platform.claude.com/docs/en/api/ip-addresses)优先匹配 `Anthropic` 组，默认跟随 `Proxy`，也可以手动选择 `REJECT`。sing-box 对同一组域名和网段优先使用代理，并通过代理解析对应域名。没有启用节点时，两种配置均拒绝这些目标。原有国内直连和其他流量的默认策略保持不变。

Clash DNS 监听 `127.0.0.1:1053`。Clash 地理数据库和 sing-box 规则集设置为每 24 小时更新，实际刷新时间取决于客户端。修改显式域名和网段时更新 `internal/sub/anthropic.go`，运行 `VPSP_NET_TEST=1 make test` 检查公开规则文件和本地代理。Base64 分享链接只包含节点。关闭客户端后，系统直连仍需主机侧防火墙保护。

请确保 IPv6 防火墙允许现有节点的 TCP / UDP 端口。地址检测不验证公网可达性。可在服务环境变量中设置 `VPSP_IPV6=off` 关闭自动追加，或指定本机的固定公网 IPv6 地址（不带方括号）。证书校验仍使用原主机身份。客户端所在网络也需要 IPv6 才能连接 `-v6` 节点。

### 更新 / 卸载

默认每天凌晨 4 点自动更新到最新版本（更新时代理中断几秒）。也可以在面板「设置 → 常规 → 版本更新」里检查更新、立即更新或关闭自动更新，或在服务器上运行 `vpsp update`。再执行一次安装命令同样会升级，数据全部保留。

> v0.1.1 及更早的版本没有自动更新：先手动执行一次安装命令，之后就会自动更新。版本号带后缀的自定义版本（如 `v0.1.0-nj.2`）不会自动更新。

卸载：

```bash
bash <(curl -fsSL https://github.com/zhiyuan338/vps-proxy-panel/releases/latest/download/install.sh) uninstall
```

卸载时会询问是否删除数据，默认保留。

### 无人值守安装

```bash
VPSP_ADMIN_PASSWORD='你的密码' VPSP_TUNE=yes VPSP_SSH_HARDEN=no \
  bash <(curl -fsSL https://github.com/zhiyuan338/vps-proxy-panel/releases/latest/download/install.sh)
```

其他变量：`VPSP_HOST`（公网 IP，默认自动检测）、`VPSP_VERSION`（安装指定版本，默认最新）、`VPSP_SKIP_CERT=yes`（只用自签证书）。

### 服务器上的命令

| 命令 | 作用 |
|---|---|
| `vpsp info` | 查看面板地址、订阅地址、节点端口 |
| `vpsp passwd` | 重设管理员密码（会退出所有已登录的会话） |
| `vpsp ports` | 列出需要放行的端口 |
| `vpsp update` | 更新到最新版本（`--check` 只检查） |
| `systemctl status vpsp` / `journalctl -u vpsp -f` | 服务状态 / 日志 |

数据都在 `/var/lib/vpsp`，备份这个目录即可。

### 开发

需要 Go 1.27+ 和 Node 22+。

```bash
make web         # 构建前端（嵌入到程序里）
make test        # 单元测试；VPSP_NET_TEST=1 make test 额外跑真实流量端到端测试
make linux       # 交叉编译 dist/vpsp-linux-{amd64,arm64}
scripts/dev.sh   # 本地预览 http://127.0.0.1:8765/panel/（密码 localtest-password）
```

提交前用 gitleaks 扫描密钥：`git config core.hooksPath .githooks`。推送 `v*` 标签后 GitHub Actions 自动发布。
接手开发请先读 [HANDOFF.md](HANDOFF.md)。

---

## English

### Features

- **5 preset nodes**: VLESS Reality (Vision), Hysteria2, TUIC v5, AnyTLS, VMess-WS. Toggle them or change ports in the panel; node order in subscriptions never changes
- **Subscription keys**: one link per device or person, with optional monthly traffic limit and expiry date; disable, rotate or delete at any time
- **Traffic accounting**: per-key usage, daily chart, monthly server-wide pool, automatic monthly reset on a chosen day; over-limit keys are paused and restored after the reset
- **Online devices**: open connections grouped by key and source IP
- **Auto-detected subscription format**: Clash / mihomo (YAML), sing-box (JSON), Shadowrocket / v2rayN etc. (base64), with usage headers; QR code and one-tap import in the panel
- **Certificates**: Let's Encrypt IP certificate issued and renewed automatically (no domain needed), falls back to self-signed
- **Security**: random port + random path, login rate limiting, CSRF protection
- **UI**: automatic dark / light theme, works on desktop and phone (Chinese interface)
- **Automatic updates**: installs new releases daily at 04:00 (Beijing time); check and update from the panel any time
- **Lightweight**: about 50 MB RAM when idle; runs on 512 MB VPSes

### Dual-stack subscriptions

From v0.1.3, refresh the same URL in Clash, sing-box or a Base64 client. On Linux the panel looks for a public IPv6 address on the configured IPv4 interface and prefers permanent addresses. It appends a `-v6` copy of each enabled node in the original order. Ports, credentials, TLS identities and quotas stay the same. With no suitable address the original list is unchanged.

### Subscription routing

Refresh the existing subscription and select Rule mode in Clash. The Anthropic group follows Proxy by default or can be set to REJECT. Clash and sing-box prioritize service domains and [published ingress ranges](https://platform.claude.com/docs/en/api/ip-addresses) ahead of regional rules. Both reject these destinations when no nodes are enabled. Clash DNS listens on `127.0.0.1:1053`. Clients are configured to refresh routing data daily. Base64 links carry nodes only. Protection while the client is off requires a separate host firewall.

The default is `stack=dual`. Use `?stack=ipv4` or `?stack=ipv6` for one family (use `&` after another parameter). An unavailable family returns HTTP 400. Set the service environment variable `VPSP_IPV6` to `off` or a fixed public IPv6 literal without brackets to override discovery. Check IPv6 firewall rules and client connectivity separately.

### Install

As root on a fresh Debian 12/13 or Ubuntu 22.04/24.04 server (amd64 / arm64):

```bash
bash <(curl -fsSL https://github.com/zhiyuan338/vps-proxy-panel/releases/latest/download/install.sh)
```

The command is version-independent: it always installs the latest release. The installer checks the OS, downloads the binary and verifies its sha256, optionally tunes the network (BBR, buffers, swap on small machines) and disables SSH password login (only if an SSH key is present), **asks you to set the admin password on the command line**, requests the certificate (port 80 must be reachable), and prints the panel URL, subscription URL and the ports to open.

> If your cloud provider has a security group / firewall, open the listed ports and 80/tcp.

### Log in

- Open the panel URL printed at the end of the install (`https://IP:port/random-path/`) and enter the password you set
- Lost the URL: run `vpsp info` on the server
- Forgot the password: run `vpsp passwd` on the server
- Until the certificate is issued the browser shows a warning; continue anyway (it retries every 6 hours)

### Update / uninstall

By default the server updates itself to the latest release every day at 04:00 Beijing time (the proxy drops for a few seconds). In the panel, *设置 → 常规 → 版本更新* lets you check for updates, update now or turn automatic updates off; on the server, run `vpsp update`. Running the install command again also upgrades; all data is kept.

> v0.1.1 and earlier have no automatic updates: run the install command once by hand, after that they update themselves. Builds with a version suffix (e.g. `v0.1.0-nj.2`) are never updated automatically.

To uninstall, append `uninstall` to the command. You will be asked whether to delete the data (default: keep).

### Unattended install

```bash
VPSP_ADMIN_PASSWORD='your-password' VPSP_TUNE=yes VPSP_SSH_HARDEN=no \
  bash <(curl -fsSL https://github.com/zhiyuan338/vps-proxy-panel/releases/latest/download/install.sh)
```

Other variables: `VPSP_HOST` (public IP, auto-detected by default), `VPSP_VERSION` (install a specific release; default latest), `VPSP_SKIP_CERT=yes` (self-signed only).

### Server commands

| Command | Purpose |
|---|---|
| `vpsp info` | Show panel URL, subscription URLs, node ports |
| `vpsp passwd` | Reset the admin password (logs out all sessions) |
| `vpsp ports` | List ports to open in the firewall |
| `vpsp update` | Update to the latest release (`--check` only checks) |
| `systemctl status vpsp` / `journalctl -u vpsp -f` | Service status / logs |

All data lives in `/var/lib/vpsp`; back up that directory.

### Development

Requires Go 1.27+ and Node 22+.

```bash
make web         # build the frontend (embedded into the binary)
make test        # unit tests; VPSP_NET_TEST=1 make test also runs a real-traffic end-to-end test
make linux       # cross-compile dist/vpsp-linux-{amd64,arm64}
scripts/dev.sh   # local preview at http://127.0.0.1:8765/panel/ (password localtest-password)
```

Secrets are scanned with gitleaks before each commit: `git config core.hooksPath .githooks`. Pushing a `v*` tag publishes a release via GitHub Actions.
New maintainers: start with [HANDOFF.md](HANDOFF.md).

---

## License

GPL-3.0. The proxy core is [sing-box](https://github.com/SagerNet/sing-box) (GPL-3.0-or-later); this project is not affiliated with it.
