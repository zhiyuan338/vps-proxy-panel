package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		latest, current string
		want            bool
	}{
		{"v0.1.2", "v0.1.1", true},
		{"v0.2.0", "v0.1.9", true},
		{"v1.0.0", "v0.99.99", true},
		{"v0.1.1", "v0.1.1", false},
		{"v0.1.0", "v0.1.1", false},
		{"v0.1.10", "v0.1.9", true},
		{"v0.1.2", "dev", false},
		{"", "v0.1.1", false},
		{"v0.1.2-rc1", "v0.1.1", true},
	}
	for _, c := range cases {
		if got := Newer(c.latest, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

// fakeRelease serves the GitHub API and a release whose "binary" is a shell
// script printing the tag.
func fakeRelease(t *testing.T, tag string, corrupt bool) {
	t.Helper()
	asset := "vpsp-linux-" + runtime.GOARCH
	bin := []byte("#!/bin/sh\necho " + tag + "\n")
	sum := sha256.Sum256(bin)
	if corrupt {
		sum[0] ^= 0xff
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":%q,"html_url":"https://example/%s","published_at":"2026-12-14T00:00:00Z"}`, tag, tag)
	})
	mux.HandleFunc("/o/r/releases/download/"+tag+"/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n%s  vpsp-linux-other\n", hex.EncodeToString(sum[:]), asset, strings.Repeat("0", 64))
	})
	mux.HandleFunc("/o/r/releases/download/"+tag+"/"+asset, func(w http.ResponseWriter, r *http.Request) {
		w.Write(bin)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	oldAPI, oldDL, oldOS := APIBase, DownloadBase, goos
	APIBase, DownloadBase, goos = srv.URL, srv.URL, "linux"
	t.Setenv("VPSP_REPO", "o/r")
	t.Cleanup(func() { APIBase, DownloadBase, goos = oldAPI, oldDL, oldOS })
}

func writeExe(t *testing.T) string {
	exe := filepath.Join(t.TempDir(), "vpsp")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho v0.1.1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func TestApply(t *testing.T) {
	fakeRelease(t, "v0.2.0", false)
	ctx := context.Background()
	rel, err := Latest(ctx, "v0.1.1")
	if err != nil || rel.Tag != "v0.2.0" {
		t.Fatalf("Latest = %+v, %v", rel, err)
	}
	exe := writeExe(t)
	if err := Apply(ctx, rel.Tag, exe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); !strings.Contains(string(b), "v0.2.0") {
		t.Fatalf("binary not replaced: %q", b)
	}
	if b, _ := os.ReadFile(exe + ".old"); !strings.Contains(string(b), "v0.1.1") {
		t.Fatalf("old binary not kept: %q", b)
	}
	if st, _ := os.Stat(exe); st.Mode().Perm()&0o111 == 0 {
		t.Fatal("new binary not executable")
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".vpsp-update-*"))
	if len(left) != 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

func TestApplyRejectsBadChecksum(t *testing.T) {
	fakeRelease(t, "v0.2.0", true)
	exe := writeExe(t)
	err := Apply(context.Background(), "v0.2.0", exe)
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("want checksum error, got %v", err)
	}
	if b, _ := os.ReadFile(exe); !strings.Contains(string(b), "v0.1.1") {
		t.Fatal("binary must stay untouched")
	}
}

func TestManagerStart(t *testing.T) {
	fakeRelease(t, "v0.2.0", false)
	t.Setenv("INVOCATION_ID", "test")
	m := &Manager{Current: "dev"}
	if ok, _ := m.CanApply(); ok {
		t.Fatal("dev build must not self-update")
	}
	m = &Manager{Current: "v0.1.1"}
	if st := m.Check(context.Background()); !st.Available || st.Latest != "v0.2.0" || !st.CanApply {
		t.Fatalf("status = %+v", st)
	}
	// Start would replace the test binary itself, so only check the guard.
	m.Current = "v0.2.0"
	if ok, reason := m.Start(); ok || reason == "" {
		t.Fatalf("Start on latest = %v %q", ok, reason)
	}
}

func TestAutoOncePerDay(t *testing.T) {
	fakeRelease(t, "v0.1.1", false) // nothing newer: Start is a no-op
	t.Setenv("INVOCATION_ID", "test")
	checks := 0
	m := &Manager{Current: "v0.1.1", Loc: time.UTC, Auto: func() bool { checks++; return true }}
	at := time.Date(2026, 12, 14, AutoHour, 5, 0, 0, time.UTC)
	m.tick(context.Background(), at)
	first := m.autoTried
	m.tick(context.Background(), at.Add(10*time.Minute))
	if !m.autoTried.Equal(first) {
		t.Fatal("second tick in the same window must not try again")
	}
	m.tick(context.Background(), at.Add(24*time.Hour))
	if !m.autoTried.After(first) {
		t.Fatal("next day must try again")
	}
	if checks == 0 {
		t.Fatal("Auto not consulted")
	}
}

func TestCustomBuildNotAutoUpdated(t *testing.T) {
	fakeRelease(t, "v0.2.0", false)
	t.Setenv("INVOCATION_ID", "test")
	if !Custom("v0.1.0-nj.2") || Custom("v0.1.1") || Custom("dev") {
		t.Fatal("Custom")
	}
	m := &Manager{Current: "v0.1.0-nj.2", Loc: time.UTC, Auto: func() bool { return true }}
	m.tick(context.Background(), time.Date(2026, 12, 14, AutoHour, 5, 0, 0, time.UTC))
	if !m.autoTried.IsZero() || m.Status().Updating != "" || m.Status().Auto {
		t.Fatal("custom build must not auto-update")
	}
	if !m.Status().Available {
		t.Fatal("a newer release should still be shown")
	}
}
