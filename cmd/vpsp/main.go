// Command vpsp is the panel, the subscription server and the proxy in one binary.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/term"

	"vpsp/internal/app"
	"vpsp/internal/cert"
	"vpsp/internal/core"
	"vpsp/internal/update"
	"vpsp/internal/web"
	webui "vpsp/web"
)

var version = "dev"

const defaultDataDir = "/var/lib/vpsp"

func usage() {
	fmt.Fprintf(os.Stderr, `vpsp %s

用法：
  vpsp init --host <公网IP> [--port N] [--label 名称] [--sni 域名] [--pool-gb N]
                        初始化（会要求在命令行设置管理员密码）
  vpsp run              运行面板和代理（systemd 调用）
  vpsp info             显示面板地址、订阅地址和端口
  vpsp passwd           重设管理员密码
  vpsp ports            列出需要放行的端口（给安装脚本用）
  vpsp update [--check] 更新到最新版本（--check 只检查）
  vpsp version          显示版本

通用参数：--data <目录>（默认 %s）
`, version, defaultDataDir)
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "run":
		err = cmdRun(args)
	case "init":
		err = cmdInit(args)
	case "info":
		err = cmdInfo(args)
	case "passwd":
		err = cmdPasswd(args)
	case "ports":
		err = cmdPorts(args)
	case "demo":
		err = cmdDemo(args)
	case "update":
		err = cmdUpdate(args)
	case "version", "-v", "--version":
		fmt.Println(version)
	case "help", "-h", "--help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(1)
	}
}

func openApp(fs *flag.FlagSet, args []string, dev *bool) (*app.App, error) {
	data := fs.String("data", defaultDataDir, "data directory")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(*data, 0o700); err != nil {
		return nil, err
	}
	d := false
	if dev != nil {
		d = *dev
	}
	return app.Open(*data, d)
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	dev := fs.Bool("dev", false, "development mode: plain HTTP on 127.0.0.1, self-signed proxy certificate")
	a, err := openApp(fs, args, dev)
	if err != nil {
		return err
	}
	defer a.Close()
	if !a.Initialized() {
		return errors.New("尚未初始化，请先运行 vpsp init")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := a.Run(ctx); err != nil {
		return err
	}
	addr := ":" + strconv.Itoa(a.PanelPort())
	if *dev {
		addr = "127.0.0.1" + addr
		log.Printf("dev panel: http://%s/%s/", addr, a.PanelPath())
	} else {
		log.Printf("panel listening on %s", addr)
	}
	srv := web.New(a, webui.FS(), version)
	srv.Updater = &update.Manager{
		Current: version,
		Loc:     a.Loc(),
		Auto:    a.AutoUpdate,
		Applied: func(from, to string) { a.Store.Audit("update", from+" → "+to, "") },
		Restart: func() {
			// A clean exit; systemd (Restart=always) starts the new binary.
			if p, err := os.FindProcess(os.Getpid()); err == nil {
				p.Signal(syscall.SIGTERM)
			}
		},
	}
	go srv.Updater.Loop(ctx)
	return srv.ListenAndServe(ctx, addr)
}

// readPassword asks twice on the terminal, or takes VPSP_ADMIN_PASSWORD.
func readPassword(prompt string) (string, error) {
	if pw := os.Getenv("VPSP_ADMIN_PASSWORD"); pw != "" {
		if len([]rune(pw)) < app.MinPasswordLen {
			return "", fmt.Errorf("VPSP_ADMIN_PASSWORD 至少 %d 位", app.MinPasswordLen)
		}
		return pw, nil
	}
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return "", errors.New("没有终端可以输入密码；无人值守安装请设置 VPSP_ADMIN_PASSWORD")
	}
	defer tty.Close()
	fd := int(tty.Fd())
	for {
		fmt.Fprintf(tty, "%s（至少 %d 位）：", prompt, app.MinPasswordLen)
		p1, err := term.ReadPassword(fd)
		fmt.Fprintln(tty)
		if err != nil {
			return "", err
		}
		if len([]rune(string(p1))) < app.MinPasswordLen {
			fmt.Fprintf(tty, "太短了，至少 %d 位，请重输。\n", app.MinPasswordLen)
			continue
		}
		fmt.Fprint(tty, "再输入一次：")
		p2, err := term.ReadPassword(fd)
		fmt.Fprintln(tty)
		if err != nil {
			return "", err
		}
		if string(p1) != string(p2) {
			fmt.Fprintln(tty, "两次输入不一致，请重输。")
			continue
		}
		return string(p1), nil
	}
}

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	host := fs.String("host", "", "server public IP")
	port := fs.Int("port", 0, "panel port (default random)")
	label := fs.String("label", "VPS", "node name prefix")
	sni := fs.String("sni", "www.apple.com", "Reality SNI")
	pool := fs.Int64("pool-gb", 0, "monthly traffic pool in GB (0 = none)")
	skipCert := fs.Bool("skip-cert", false, "use a self-signed certificate, don't contact Let's Encrypt")
	a, err := openApp(fs, args, nil)
	if err != nil {
		return err
	}
	defer a.Close()
	if a.Initialized() {
		fmt.Println("已经初始化过，保留现有配置。")
		return nil
	}
	if net.ParseIP(*host) == nil {
		return errors.New("--host 必须是服务器的公网 IP")
	}
	pw, err := readPassword("设置管理员密码")
	if err != nil {
		return err
	}
	if err := a.Initialize(app.InitOptions{Host: *host, Password: pw, PanelPort: *port, Label: *label, RealitySNI: *sni, PoolGB: *pool}); err != nil {
		return err
	}
	a.Cert.IP = *host
	if *skipCert {
		err = a.Cert.SelfSigned("skipped")
	} else {
		fmt.Println("正在向 Let's Encrypt 申请 IP 证书（需要 80 端口可访问）…")
		_, err = a.Cert.Ensure(time.Now())
		if err != nil {
			fmt.Println("证书申请失败，暂时使用自签证书，之后会每 6 小时自动重试：", err)
			err = nil
		}
	}
	if err != nil {
		return err
	}
	return printInfo(a)
}

func cmdInfo(args []string) error {
	fs := flag.NewFlagSet("info", flag.ExitOnError)
	a, err := openApp(fs, args, nil)
	if err != nil {
		return err
	}
	defer a.Close()
	if !a.Initialized() {
		return errors.New("尚未初始化")
	}
	return printInfo(a)
}

func printInfo(a *app.App) error {
	keys, err := a.Store.Keys()
	if err != nil {
		return err
	}
	nodes, err := a.Store.Nodes()
	if err != nil {
		return err
	}
	meta := a.Cert.Meta()
	fmt.Println()
	fmt.Println("面板地址：", a.PanelURL())
	switch meta.Mode {
	case cert.ModeACME:
		fmt.Printf("证书：    Let's Encrypt，到期 %s（自动续期）\n", meta.NotAfter.In(a.Loc()).Format("2006-01-02 15:04"))
	default:
		fmt.Println("证书：    自签（浏览器会提示不安全，可继续访问；会自动重试申请正式证书）")
	}
	fmt.Println()
	fmt.Println("订阅地址：")
	for _, k := range keys {
		fmt.Printf("  %-8s %s\n", k.Name, a.SubURL(k))
	}
	fmt.Println()
	fmt.Println("节点：")
	for _, n := range nodes {
		state := "启用"
		if !n.Enabled {
			state = "停用"
		}
		netw := "tcp"
		if core.UDPNode(n.ID) {
			netw = "udp"
		}
		fmt.Printf("  %-9s %s/%d  %s\n", n.Name, netw, n.Port, state)
	}
	fmt.Println()
	return nil
}

func cmdPorts(args []string) error {
	fs := flag.NewFlagSet("ports", flag.ExitOnError)
	a, err := openApp(fs, args, nil)
	if err != nil {
		return err
	}
	defer a.Close()
	nodes, err := a.Store.Nodes()
	if err != nil {
		return err
	}
	fmt.Printf("tcp %d\n", a.PanelPort())
	for _, n := range nodes {
		netw := "tcp"
		if core.UDPNode(n.ID) {
			netw = "udp"
		}
		fmt.Printf("%s %d\n", netw, n.Port)
	}
	return nil
}

func cmdPasswd(args []string) error {
	fs := flag.NewFlagSet("passwd", flag.ExitOnError)
	a, err := openApp(fs, args, nil)
	if err != nil {
		return err
	}
	defer a.Close()
	if !a.Initialized() {
		return errors.New("尚未初始化")
	}
	pw, err := readPassword("新的管理员密码")
	if err != nil {
		return err
	}
	if err := a.SetPassword(pw); err != nil {
		return err
	}
	a.Store.Audit("password_reset_cli", "", "")
	fmt.Println("密码已更新，所有已登录的会话都已退出。")
	return nil
}
