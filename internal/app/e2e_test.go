package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"

	"vpsp/internal/sub"
)

// TestProxyEndToEnd sends real traffic through every node: the server core
// runs on localhost, a sing-box client is built from the generated
// subscription, and an HTTPS request goes out through each node. It needs
// internet access (Reality verifies against the real SNI site), so it only
// runs with VPSP_NET_TEST=1.
func TestProxyEndToEnd(t *testing.T) {
	if os.Getenv("VPSP_NET_TEST") == "" {
		t.Skip("set VPSP_NET_TEST=1 to run (needs internet)")
	}
	a := newTestApp(t)
	if err := a.Store.Set(SetLabel, ""); err != nil {
		t.Fatal(err)
	}
	k, err := a.CreateKey(KeyInput{Name: "e2e"})
	if err != nil {
		t.Fatal(err)
	}
	if !a.Core.Status().Running {
		t.Fatalf("core not running: %+v", a.Core.Status())
	}
	p, err := a.SubParams(k)
	if err != nil {
		t.Fatal(err)
	}
	// Use both loopback families with the same listeners and credentials.
	p.IPv6 = "::1"
	body, err := sub.SingBox(p)
	if err != nil {
		t.Fatal(err)
	}
	var client struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(body, &client); err != nil || len(client.Outbounds) != 13 {
		t.Fatal("expected ten nodes, two groups and direct")
	}

	for _, ob := range client.Outbounds {
		tag, _ := ob["tag"].(string)
		switch ob["type"] {
		case "selector", "urltest", "direct":
			continue
		}
		t.Run(tag, func(t *testing.T) {
			port := runClient(t, ob)
			proxy, _ := url.Parse(fmt.Sprintf("socks5h://127.0.0.1:%d", port))
			hc := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy)}}
			res, err := hc.Get("https://www.gstatic.com/generate_204")
			if err != nil {
				t.Fatalf("request through %s: %v", tag, err)
			}
			res.Body.Close()
			if res.StatusCode != 204 {
				t.Fatalf("status %d", res.StatusCode)
			}
		})
	}
	a.Flush(time.Now())
	got, _ := a.Store.Key(k.ID)
	total := got.Up + got.Down
	if total < 1000 {
		t.Fatalf("traffic not counted: up=%d down=%d", got.Up, got.Down)
	}
	t.Logf("counted %d bytes for the key across all nodes", total)
}

func runClient(t *testing.T, outbound map[string]any) int {
	t.Helper()
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	ob := map[string]any{}
	for k, v := range outbound {
		ob[k] = v
	}
	ob["tag"] = "node"
	cfg := map[string]any{
		"log":       map[string]any{"level": "error"},
		"inbounds":  []any{map[string]any{"type": "mixed", "listen": "127.0.0.1", "listen_port": port}},
		"outbounds": []any{ob},
		"route":     map[string]any{"final": "node"},
	}
	raw, _ := json.Marshal(cfg)
	ctx, cancel := context.WithCancel(include.Context(context.Background()))
	opts, err := sjson.UnmarshalExtendedContext[option.Options](ctx, raw)
	if err != nil {
		cancel()
		t.Fatalf("client config: %v", err)
	}
	b, err := box.New(box.Options{Context: ctx, Options: opts})
	if err != nil {
		cancel()
		t.Fatalf("client: %v", err)
	}
	if err := b.Start(); err != nil {
		cancel()
		t.Fatalf("client start: %v", err)
	}
	t.Cleanup(func() {
		b.Close()
		cancel()
	})
	return port
}
