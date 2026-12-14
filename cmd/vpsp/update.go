package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os/exec"
	"time"

	"vpsp/internal/update"
)

// cmdUpdate updates the binary from the shell and restarts the service.
func cmdUpdate(args []string) error {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	check := fs.Bool("check", false, "only check, do not install")
	fs.Parse(args)
	if !update.Valid(version) {
		return errors.New("开发版本不能在线更新")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	rel, err := update.Latest(ctx, version)
	if err != nil {
		return err
	}
	fmt.Printf("当前版本 %s，最新版本 %s\n", version, rel.Tag)
	if !update.Newer(rel.Tag, version) {
		fmt.Println("已经是最新版本")
		return nil
	}
	if *check {
		fmt.Println("有新版本，运行 vpsp update 安装")
		return nil
	}
	exe, err := update.Executable()
	if err != nil {
		return err
	}
	fmt.Printf("下载并安装 %s …\n", rel.Tag)
	if err := update.Apply(ctx, rel.Tag, exe); err != nil {
		return err
	}
	fmt.Printf("已更新到 %s\n", rel.Tag)
	if _, err := exec.LookPath("systemctl"); err == nil && exec.Command("systemctl", "is-active", "--quiet", "vpsp").Run() == nil {
		if out, err := exec.Command("systemctl", "restart", "vpsp").CombinedOutput(); err != nil {
			return fmt.Errorf("重启服务失败：%v %s", err, out)
		}
		fmt.Println("服务已重启")
	}
	return nil
}
