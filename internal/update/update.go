// Package update checks GitHub Releases for a newer vpsp and replaces the
// running binary with it (sha256-verified). The caller restarts the process.
package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Repo is the GitHub repository releases come from (override with -ldflags
// "-X vpsp/internal/update.Repo=owner/name" or VPSP_REPO).
var Repo = "zhiyuan338/vps-proxy-panel"

// Base URLs, replaced in tests.
var (
	APIBase      = "https://api.github.com"
	DownloadBase = "https://github.com"
)

func repo() string {
	if r := os.Getenv("VPSP_REPO"); r != "" {
		return r
	}
	return Repo
}

// Release is the part of a GitHub release we use.
type Release struct {
	Tag       string    `json:"tag"`
	URL       string    `json:"url"`
	Published time.Time `json:"published_at"`
}

var client = &http.Client{Timeout: 20 * time.Second}

// goos is replaced in tests so Apply can run on a developer Mac.
var goos = runtime.GOOS

// Latest asks GitHub for the newest non-prerelease release.
func Latest(ctx context.Context, current string) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", APIBase+"/repos/"+repo()+"/releases/latest", nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "vpsp/"+current)
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("连接 GitHub 失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Release{}, fmt.Errorf("GitHub 返回 %s", resp.Status)
	}
	var b struct {
		TagName     string    `json:"tag_name"`
		HTMLURL     string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&b); err != nil {
		return Release{}, err
	}
	if _, ok := parse(b.TagName); !ok {
		return Release{}, fmt.Errorf("无法识别的版本号 %q", b.TagName)
	}
	return Release{Tag: b.TagName, URL: b.HTMLURL, Published: b.PublishedAt}, nil
}

// parse reads "v1.2.3" (a leading v and a -suffix are optional).
func parse(v string) ([3]int, bool) {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// Valid reports whether v is a release version (not "dev").
func Valid(v string) bool { _, ok := parse(v); return ok }

// Custom reports a build with a suffix (e.g. v0.1.0-nj.2): never auto-updated.
func Custom(v string) bool { return Valid(v) && strings.ContainsAny(v, "-+") }

// Newer reports whether latest is a higher version than current.
func Newer(latest, current string) bool {
	l, ok1 := parse(latest)
	c, ok2 := parse(current)
	if !ok1 || !ok2 {
		return false
	}
	for i := range 3 {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

// Apply downloads release tag for this OS/arch, verifies its sha256 against
// the release's SHA256SUMS, checks that it runs and reports the expected
// version, then atomically replaces exe (the previous binary is kept as
// exe.old). It does not restart anything.
func Apply(ctx context.Context, tag, exe string) error {
	if goos != "linux" {
		return errors.New("只支持 Linux 服务器")
	}
	asset := "vpsp-" + goos + "-" + runtime.GOARCH
	base := DownloadBase + "/" + repo() + "/releases/download/" + tag + "/"
	dir := filepath.Dir(exe)

	sums, err := fetch(ctx, base+"SHA256SUMS", 1<<16)
	if err != nil {
		return fmt.Errorf("下载校验文件失败：%w", err)
	}
	want := ""
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			want = strings.ToLower(f[0])
		}
	}
	if len(want) != 64 {
		return fmt.Errorf("校验文件里没有 %s", asset)
	}

	tmp, err := os.CreateTemp(dir, ".vpsp-update-*")
	if err != nil {
		return fmt.Errorf("无法写入 %s：%w", dir, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after the rename
	if err := download(ctx, base+asset, tmp); err != nil {
		tmp.Close()
		return fmt.Errorf("下载 %s 失败：%w", asset, err)
	}
	if _, err := tmp.Seek(0, 0); err != nil {
		tmp.Close()
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(h, tmp); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return errors.New("sha256 校验失败，已放弃更新")
	}
	if err := os.Chmod(tmpName, 0o755); err != nil {
		return err
	}
	return install(ctx, tmpName, exe, tag)
}

// install checks the new binary and swaps it in.
func install(ctx context.Context, newPath, exe, tag string) error {
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, newPath, "version").Output()
	if err != nil {
		return fmt.Errorf("新版本无法运行：%w", err)
	}
	if got := strings.TrimSpace(string(out)); got != tag {
		return fmt.Errorf("新程序版本是 %q，预期 %s", got, tag)
	}
	// Keep the old binary for manual rollback; a hard link costs nothing.
	old := exe + ".old"
	os.Remove(old)
	if err := os.Link(exe, old); err != nil {
		copyFile(exe, old)
	}
	if err := os.Rename(newPath, exe); err != nil {
		return fmt.Errorf("替换程序失败：%w", err)
	}
	return nil
}

func fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	resp, err := get(ctx, url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func download(ctx context.Context, url string, w io.Writer) error {
	resp, err := get(ctx, url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(w, io.LimitReader(resp.Body, 512<<20))
	return err
}

func get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "vpsp-updater")
	// Downloads are large; rely on ctx for the deadline, not client.Timeout.
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %s", resp.Status)
	}
	return resp, nil
}

func copyFile(src, dst string) {
	in, err := os.Open(src)
	if err != nil {
		return
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return
	}
	io.Copy(out, in)
	out.Close()
}

// Executable is the resolved path of the running binary.
func Executable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(exe)
}
