package sub

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"vpsp/internal/store"
)

func TestDualSubscriptions(t *testing.T) {
	p := params(t)
	p.Key.Overrides = map[string]store.Credential{"tuic": {UUID: "imported", Password: "imported"}}
	original := Links(p)
	p.IPv6 = "2001:db8::7"
	links := Links(p)
	if len(links) != 10 || !slices.Equal(links[:5], original) {
		t.Fatal("original link order or identity changed")
	}
	for i, link := range links[5:] {
		name := "VPS-" + p.Nodes[i].Name + "-v6"
		if strings.HasPrefix(link, "vmess://") {
			b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(link, "vmess://"))
			var v map[string]string
			if err != nil || json.Unmarshal(b, &v) != nil || v["add"] != p.IPv6 || v["ps"] != name || v["path"] != "/ws123" {
				t.Fatal("VMess IPv6 link")
			}
			continue
		}
		u, err := url.Parse(link)
		old, _ := url.Parse(original[i])
		if err != nil || u.Hostname() != p.IPv6 || !strings.HasPrefix(u.Host, "[") || u.Fragment != name ||
			u.Port() != old.Port() || u.User.String() != old.User.String() || u.RawQuery != old.RawQuery {
			t.Fatalf("invalid v6 link %d", i)
		}
	}
	y, err := Clash(p)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		IPv6    bool `yaml:"ipv6"`
		Proxies []clashProxy
		Groups  []clashGroup `yaml:"proxy-groups"`
	}
	if yaml.Unmarshal(y, &doc) != nil || !doc.IPv6 || len(doc.Proxies) != 10 || len(doc.Groups) != 3 {
		t.Fatal("dual Clash profile")
	}
	b, err := SingBox(p)
	var sb struct{ Outbounds []map[string]any }
	if err != nil || json.Unmarshal(b, &sb) != nil || len(sb.Outbounds) != 13 {
		t.Fatal("dual sing-box profile")
	}
	var names []string
	for _, n := range doc.Proxies {
		names = append(names, n.Name)
	}
	for i := range 5 {
		v4, v6 := doc.Proxies[i], doc.Proxies[i+5]
		if v4.Server != p.Host || v6.Server != p.IPv6 || v6.Name != v4.Name+"-v6" || v6.SkipCertVerify {
			t.Fatalf("bad endpoint %d", i)
		}
		if i > 0 && i < 4 && v6.SNI != p.Host || i == 0 && v6.ServerName != p.Nodes[i].SNI {
			t.Fatalf("bad certificate identity %d", i)
		}
		v6.Server, v6.Name = v4.Server, v4.Name
		if !reflect.DeepEqual(v4, v6) {
			t.Fatal("Clash transport settings changed")
		}
		a, b := sb.Outbounds[2+i], sb.Outbounds[7+i]
		if b["server"] != p.IPv6 || b["tag"] != names[i+5] || a["server"] != p.Host {
			t.Fatal("sing-box endpoint")
		}
		b["server"], b["tag"] = a["server"], a["tag"]
		if !reflect.DeepEqual(a, b) {
			t.Fatal("sing-box transport settings changed")
		}
	}
	if doc.Proxies[7].UUID != "imported" || sb.Outbounds[9]["uuid"] != "imported" {
		t.Fatal("imported credentials lost")
	}
	if !slices.Equal(doc.Groups[1].Proxies, names) || !slices.Equal(doc.Groups[0].Proxies, append(slices.Clone(names), "Auto")) {
		t.Fatal("Clash selector order")
	}
	for _, group := range sb.Outbounds[:2] {
		var got []string
		for _, item := range group["outbounds"].([]any) {
			got = append(got, item.(string))
		}
		want := slices.Clone(names)
		if group["type"] == "selector" {
			want = append(want, "auto")
		}
		if !slices.Equal(got, want) {
			t.Fatal("sing-box selector order")
		}
	}
}

func TestDualDisabledAndFallback(t *testing.T) {
	p := params(t)
	p.Nodes[2].Enabled = false
	orig := Links(p)
	if p.SelectStack("ipv6") || !p.SelectStack("dual") || !slices.Equal(Links(p), orig) {
		t.Fatal("IPv4-only fallback")
	}
	p.IPv6 = "2001:db8::7"
	if got := Links(p); len(got) != 8 || !slices.Equal(got[:4], orig) || strings.Contains(strings.Join(got, "\n"), "tuic://") {
		t.Fatal("disabled node present in subscription")
	}
	if !p.SelectStack("ipv6") || len(Links(p)) != 4 {
		t.Fatal("IPv6-only filter")
	}
}
