#!/usr/bin/env bash
# vpsp one-line installer.
#
#   bash <(curl -fsSL https://github.com/zhiyuan338/vps-proxy-panel/releases/latest/download/install.sh)
#
# Run it again to upgrade (data is kept). `... install.sh uninstall` removes it.
#
# Unattended install: set any of these before running
#   VPSP_ADMIN_PASSWORD  admin password (required without a terminal, min 10 chars)
#   VPSP_HOST            public IP (default: detected)
#   VPSP_TUNE=yes|no     BBR / buffers / swap (default yes)
#   VPSP_SSH_HARDEN=yes|no  disable SSH password login (default no)
#   VPSP_VERSION         release tag, e.g. v0.1.0 (default: latest)
#   VPSP_BINARY          path to a local vpsp binary (skip download; for testing)
#   VPSP_SKIP_CERT=yes   self-signed certificate, never contact Let's Encrypt
set -euo pipefail

REPO="${VPSP_REPO:-zhiyuan338/vps-proxy-panel}"
BIN=/usr/local/bin/vpsp
DATA=/var/lib/vpsp
UNIT=/etc/systemd/system/vpsp.service
SYSCTL=/etc/sysctl.d/99-vpsp.conf
SSHD_DROPIN=/etc/ssh/sshd_config.d/00-vpsp-hardening.conf

c_ok=$'\033[32m'; c_warn=$'\033[33m'; c_err=$'\033[31m'; c_dim=$'\033[2m'; c_b=$'\033[1m'; c_0=$'\033[0m'
info() { printf '%s==>%s %s\n' "$c_b" "$c_0" "$*"; }
ok()   { printf '%s ✓%s %s\n' "$c_ok" "$c_0" "$*"; }
warn() { printf '%s !%s %s\n' "$c_warn" "$c_0" "$*" >&2; }
die()  { printf '%s ✗ %s%s\n' "$c_err" "$*" "$c_0" >&2; exit 1; }

HAVE_TTY=0
if [ -r /dev/tty ] && [ -w /dev/tty ] && { true </dev/tty; } 2>/dev/null; then HAVE_TTY=1; fi

# ask "question" default(y|n) [env value] -> returns 0 for yes
ask() {
  local q=$1 def=$2 env=${3:-} ans hint
  case "$env" in yes|y|1|true) return 0 ;; no|n|0|false) return 1 ;; esac
  if [ "$HAVE_TTY" != 1 ]; then [ "$def" = y ]; return; fi
  if [ "$def" = y ]; then hint="[Y/n]"; else hint="[y/N]"; fi
  printf '%s %s ' "$q" "$hint" >/dev/tty
  read -r ans </dev/tty || ans=""
  ans=${ans:-$def}
  case "$ans" in y|Y|yes|YES) return 0 ;; *) return 1 ;; esac
}

need_root() { [ "$(id -u)" = 0 ] || die "请用 root 运行（sudo -i 后再执行）"; }

check_os() {
  [ -r /etc/os-release ] || die "无法识别系统"
  . /etc/os-release
  case "${ID}:${VERSION_ID:-}" in
    debian:12|debian:13|ubuntu:22.04|ubuntu:24.04|ubuntu:26.04) ok "系统 ${PRETTY_NAME}" ;;
    *)
      warn "未测试过的系统：${PRETTY_NAME:-$ID}（支持 Debian 12/13、Ubuntu 22.04/24.04）"
      ask "仍然继续？" n "${VPSP_FORCE:-}" || exit 1
      ;;
  esac
  command -v systemctl >/dev/null || die "需要 systemd"
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) ARCH=amd64 ;;
    aarch64|arm64) ARCH=arm64 ;;
    *) die "不支持的 CPU 架构：$(uname -m)" ;;
  esac
}

ensure_deps() {
  local missing=()
  for c in curl sha256sum ss; do command -v "$c" >/dev/null || missing+=("$c"); done
  [ ${#missing[@]} -eq 0 ] && return
  info "安装依赖：curl ca-certificates iproute2"
  DEBIAN_FRONTEND=noninteractive apt-get update -qq
  DEBIAN_FRONTEND=noninteractive apt-get install -y -qq curl ca-certificates iproute2 coreutils >/dev/null
}

download() {
  local tmp
  tmp=$(mktemp -d)
  DL_TMP=$tmp
  trap 'rm -rf "${DL_TMP:-}"' EXIT
  if [ -n "${VPSP_BINARY:-}" ]; then
    install -m 0755 "$VPSP_BINARY" "$tmp/vpsp"
    ok "使用本地程序 $VPSP_BINARY"
  else
    [ "$REPO" != "OWNER/REPO" ] || die "安装脚本里还没有填 GitHub 仓库（REPO）"
    local base
    if [ -n "${VPSP_VERSION:-}" ]; then
      base="https://github.com/${REPO}/releases/download/${VPSP_VERSION}"
    else
      base="https://github.com/${REPO}/releases/latest/download"
    fi
    info "下载 vpsp-linux-${ARCH}"
    curl -fL --retry 3 --progress-bar -o "$tmp/vpsp-linux-${ARCH}" "$base/vpsp-linux-${ARCH}" || die "下载失败"
    curl -fsSL --retry 3 -o "$tmp/SHA256SUMS" "$base/SHA256SUMS" || die "下载校验文件失败"
    (cd "$tmp" && grep " vpsp-linux-${ARCH}\$" SHA256SUMS | sha256sum -c --quiet -) || die "sha256 校验失败，已中止"
    ok "sha256 校验通过"
    mv "$tmp/vpsp-linux-${ARCH}" "$tmp/vpsp"
    chmod 0755 "$tmp/vpsp"
  fi
  "$tmp/vpsp" version >/dev/null || die "程序无法在本机运行"
  install -m 0755 "$tmp/vpsp" "${BIN}.new"
  mv -f "${BIN}.new" "$BIN"
  ok "已安装 $BIN（$("$BIN" version)）"
}

detect_ip() {
  if [ -n "${VPSP_HOST:-}" ]; then HOST=$VPSP_HOST; return; fi
  HOST=""
  for u in https://api.ipify.org https://ifconfig.me/ip https://ipv4.icanhazip.com; do
    HOST=$(curl -4 -fsS --max-time 6 "$u" 2>/dev/null | tr -d '[:space:]') || true
    [[ "$HOST" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]] && break
    HOST=""
  done
  [ -n "$HOST" ] || die "无法获取公网 IPv4，请用 VPSP_HOST=你的IP 重新运行"
  if [ "$HAVE_TTY" = 1 ]; then
    local ans
    printf '服务器公网 IP：%s（回车确认，或输入正确的 IP）：' "$HOST" >/dev/tty
    read -r ans </dev/tty || ans=""
    [ -n "$ans" ] && HOST=$ans
  fi
  ok "公网 IP $HOST"
}

tune_system() {
  ask "做系统网络优化（BBR、缓冲调优，小内存机器自动加 swap）？" y "${VPSP_TUNE:-}" || { info "跳过系统优化"; return; }
  cat >"$SYSCTL" <<'EOF'
# Added by vpsp installer
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
net.core.rmem_max = 16777216
net.core.wmem_max = 16777216
net.core.rmem_default = 1048576
net.core.wmem_default = 1048576
net.ipv4.tcp_rmem = 4096 87380 16777216
net.ipv4.tcp_wmem = 4096 65536 16777216
net.ipv4.udp_rmem_min = 16384
net.ipv4.udp_wmem_min = 16384
net.ipv4.tcp_slow_start_after_idle = 0
net.ipv4.tcp_mtu_probing = 1
net.ipv4.tcp_fastopen = 3
net.core.somaxconn = 4096
net.ipv4.ip_local_port_range = 10240 65000
EOF
  modprobe tcp_bbr 2>/dev/null || true
  if sysctl -q -p "$SYSCTL" >/dev/null 2>&1; then ok "已启用 BBR 和网络调优（$SYSCTL）"; else warn "部分 sysctl 参数未生效（容器/OpenVZ 常见），不影响使用"; fi

  local mem_kb swap_kb
  mem_kb=$(awk '/MemTotal/ {print $2}' /proc/meminfo)
  swap_kb=$(awk '/SwapTotal/ {print $2}' /proc/meminfo)
  if [ "$mem_kb" -lt 1000000 ] && [ "$swap_kb" -eq 0 ] && [ ! -e /swapfile ]; then
    if { fallocate -l 1G /swapfile 2>/dev/null || dd if=/dev/zero of=/swapfile bs=1M count=1024 status=none; } &&
      chmod 600 /swapfile && mkswap -q /swapfile && swapon /swapfile; then
      grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >>/etc/fstab
      ok "内存小于 1GB，已添加 1GB swap"
    else
      rm -f /swapfile
      warn "添加 swap 失败（容器环境常见），跳过"
    fi
  fi
}

harden_ssh() {
  local has_key=0
  for f in /root/.ssh/authorized_keys /home/*/.ssh/authorized_keys; do
    [ -s "$f" ] && grep -qE '^(ssh-|ecdsa-|sk-)' "$f" && has_key=1
  done
  if [ "$has_key" != 1 ]; then
    info "没有发现 SSH 公钥，跳过「关闭 SSH 密码登录」（避免把自己锁在外面）"
    return
  fi
  [ -d /etc/ssh/sshd_config.d ] && grep -qiE '^\s*Include\s+/etc/ssh/sshd_config.d' /etc/ssh/sshd_config || {
    info "sshd 不支持 sshd_config.d，跳过 SSH 加固"; return; }
  ask "已发现 SSH 公钥。关闭 SSH 密码登录（只允许密钥）？" n "${VPSP_SSH_HARDEN:-}" || return
  cat >"$SSHD_DROPIN" <<'EOF'
# Added by vpsp installer: key-only SSH
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin prohibit-password
EOF
  if sshd -t 2>/dev/null; then
    systemctl reload ssh 2>/dev/null || systemctl reload sshd 2>/dev/null || true
    ok "已关闭 SSH 密码登录（$SSHD_DROPIN，删除该文件即可恢复）"
  else
    rm -f "$SSHD_DROPIN"
    warn "sshd 配置校验失败，已撤销 SSH 改动"
  fi
}

write_unit() {
  cat >"$UNIT" <<EOF
[Unit]
Description=vpsp panel and proxy
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=$BIN run --data $DATA
Restart=always
RestartSec=3
LimitNOFILE=1048576
NoNewPrivileges=yes
ProtectSystem=full
ProtectHome=read-only
PrivateTmp=yes
# The binary directory is writable so the panel can update itself.
ReadWritePaths=$DATA $(dirname "$BIN")

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
}

open_firewall() {
  local ports
  ports=$("$BIN" ports --data "$DATA")
  if command -v ufw >/dev/null && ufw status 2>/dev/null | grep -q "Status: active"; then
    ufw allow 80/tcp >/dev/null
    while read -r proto port; do ufw allow "${port}/${proto}" >/dev/null; done <<<"$ports"
    ok "已在 ufw 放行端口"
  elif command -v firewall-cmd >/dev/null && firewall-cmd --state >/dev/null 2>&1; then
    firewall-cmd -q --permanent --add-port=80/tcp
    while read -r proto port; do firewall-cmd -q --permanent --add-port="${port}/${proto}"; done <<<"$ports"
    firewall-cmd -q --reload
    ok "已在 firewalld 放行端口"
  fi
}

port80_check() {
  if ss -ltnH 'sport = :80' 2>/dev/null | grep -q .; then
    warn "80 端口已被占用，无法申请 Let's Encrypt 证书，将先用自签证书（面板会提示）"
    return 1
  fi
  return 0
}

do_install() {
  need_root
  check_os
  detect_arch
  ensure_deps

  if [ -x "$BIN" ] && [ -f "$DATA/vpsp.db" ] && "$BIN" info --data "$DATA" >/dev/null 2>&1; then
    info "检测到已安装，执行升级（保留所有数据）"
    download
    write_unit
    systemctl restart vpsp
    sleep 2
    systemctl is-active --quiet vpsp || die "升级后服务没有启动，查看：journalctl -u vpsp -n 50"
    ok "升级完成"
    "$BIN" info --data "$DATA"
    exit 0
  fi

  if [ -z "${VPSP_ADMIN_PASSWORD:-}" ] && [ "$HAVE_TTY" != 1 ]; then
    die "没有终端可以输入密码；无人值守安装请设置 VPSP_ADMIN_PASSWORD"
  fi

  detect_ip
  download
  tune_system
  harden_ssh

  mkdir -p "$DATA"
  chmod 700 "$DATA"
  local extra=()
  case "${VPSP_SKIP_CERT:-}" in yes|1|true) extra+=(--skip-cert) ;; *) port80_check || extra+=(--skip-cert) ;; esac
  echo
  info "初始化面板"
  if [ -z "${VPSP_ADMIN_PASSWORD:-}" ]; then
    printf '%s现在设置管理员密码（输入时不显示）%s\n' "$c_dim" "$c_0"
  fi
  # vpsp reads the password from /dev/tty itself (or VPSP_ADMIN_PASSWORD).
  "$BIN" init --data "$DATA" --host "$HOST" "${extra[@]}" || die "初始化失败"

  write_unit
  open_firewall
  systemctl enable --now vpsp >/dev/null 2>&1
  sleep 2
  systemctl is-active --quiet vpsp || die "服务没有启动，查看：journalctl -u vpsp -n 50"
  echo
  ok "${c_b}安装完成${c_0}"
  printf '%s提示：如果云服务商有安全组/防火墙，请放行以下端口：%s\n' "$c_warn" "$c_0"
  "$BIN" ports --data "$DATA" | awk '{printf "    %s/%s\n", $2, $1}'
  echo "    80/tcp（证书申请和续期）"
  echo
  echo "常用命令：vpsp info（查看地址）  vpsp passwd（重设密码）  vpsp update（更新）  journalctl -u vpsp -f（日志）"
}

do_uninstall() {
  need_root
  info "卸载 vpsp"
  systemctl disable --now vpsp 2>/dev/null || true
  rm -f "$UNIT" "$BIN" "$BIN.old"
  systemctl daemon-reload
  ok "已删除服务和程序"
  if [ -d "$DATA" ]; then
    if ask "同时删除数据（Key、流量记录、证书，$DATA）？此操作无法撤销" n "${VPSP_PURGE:-}"; then
      rm -rf "$DATA"
      ok "已删除数据"
    else
      info "数据保留在 $DATA，重新安装会继续使用"
    fi
  fi
  [ -f "$SYSCTL" ] && info "系统优化配置保留在 $SYSCTL（不影响其他程序）"
  [ -f "$SSHD_DROPIN" ] && info "SSH 加固保留在 $SSHD_DROPIN（删除后 systemctl reload ssh 可恢复密码登录）"
}

case "${1:-install}" in
  install) do_install ;;
  uninstall) do_uninstall ;;
  *) die "用法：install.sh [install|uninstall]" ;;
esac
