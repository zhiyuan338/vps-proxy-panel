package sub

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/include"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json"
	"gopkg.in/yaml.v3"

	"vpsp/internal/core"
	"vpsp/internal/store"
)

func params(t *testing.T) Params {
	_, pub, _ := core.RealityKeyPair()
	var nodes []store.Node
	for i, id := range core.NodeOrder {
		ex := core.NodeExtra{}
		sni := ""
		if id == core.NodeReality {
			ex = core.NodeExtra{PublicKey: pub, ShortID: "abcd1234"}
			sni = "www.apple.com"
		}
		if id == core.NodeVMessWS {
			ex.Path = "/ws123"
		}
		nodes = append(nodes, store.Node{ID: id, Name: core.NodeNames[id], Sort: i, Enabled: true, Port: 20000 + i, SNI: sni, Extra: ex.JSON()})
	}
	return Params{
		Host: "203.0.113.7", Label: "VPS", Nodes: nodes,
		Key: store.Key{ID: 1, UUID: "6f1c0e6a-3b1e-4a55-9a3b-1d7d0c0f5a11", Password: "p@ss/word", Enabled: true},
	}
}

func TestDetectFormat(t *testing.T) {
	cases := map[string]string{
		"clash-verge/v2.0":         FormatClash,
		"ClashX Pro/1.9":           FormatClash,
		"mihomo/1.19":              FormatClash,
		"Stash/2.5":                FormatClash,
		"SFI/1.14 (sing-box 1.14)": FormatSingBox,
		"sing-box 1.14.9":          FormatSingBox,
		"Shadowrocket/2070":        FormatBase64,
		"v2rayN/7.0":               FormatBase64,
	}
	for ua, want := range cases {
		if got := DetectFormat("", ua); got != want {
			t.Errorf("%q: got %s want %s", ua, got, want)
		}
	}
	if DetectFormat("singbox", "clash") != FormatSingBox {
		t.Error("explicit format must win")
	}
}

func TestLinksOrderAndDisabled(t *testing.T) {
	p := params(t)
	p.Nodes[2].Enabled = false
	links := Links(p)
	prefixes := []string{"vless://", "hysteria2://", "anytls://", "vmess://"}
	if len(links) != len(prefixes) {
		t.Fatalf("got %d links", len(links))
	}
	for i, pre := range prefixes {
		if !strings.HasPrefix(links[i], pre) {
			t.Errorf("link %d = %s, want prefix %s", i, links[i], pre)
		}
	}
	if !strings.Contains(links[1], "p%40ss%2Fword@") {
		t.Errorf("password not escaped: %s", links[1])
	}
	dec, err := base64.StdEncoding.DecodeString(string(Base64(p)))
	if err != nil || strings.Count(string(dec), "\n") != 3 {
		t.Fatalf("bad base64 body: %v %q", err, dec)
	}
}

func TestClashYAML(t *testing.T) {
	body, err := Clash(params(t))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
		Groups  []struct {
			Name    string   `yaml:"name"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
		Rules []string       `yaml:"rules"`
		DNS   map[string]any `yaml:"dns"`
	}
	if err := yaml.Unmarshal(body, &doc); err != nil {
		t.Fatalf("yaml: %v\n%s", err, body)
	}
	if len(doc.Proxies) != 5 || doc.Proxies[0]["name"] != "VPS-Reality" {
		t.Fatalf("proxies = %v", doc.Proxies)
	}
	if doc.Groups[0].Proxies[0] != "VPS-Reality" || doc.Groups[0].Proxies[5] != "Auto" {
		t.Fatalf("groups = %v", doc.Groups)
	}
	if len(doc.Rules) == 0 || doc.DNS == nil {
		t.Fatal("template sections missing")
	}
}

func TestSingBoxClientConfigIsValid(t *testing.T) {
	for _, variant := range []string{"default", "insecure", "inactive"} {
		p := params(t)
		p.Insecure = variant == "insecure"
		if variant == "inactive" {
			p.Nodes = nil
		}
		body, err := SingBox(p)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(include.Context(context.Background()))
		opts, err := json.UnmarshalExtendedContext[option.Options](ctx, body)
		if err != nil {
			cancel()
			t.Fatalf("parse: %v\n%s", err, body)
		}
		b, err := box.New(box.Options{Context: ctx, Options: opts})
		if err != nil {
			cancel()
			t.Fatalf("box.New: %v", err)
		}
		b.Close()
		cancel()
	}
}

func TestEmptyNodesStillLoadable(t *testing.T) {
	p := params(t)
	for i := range p.Nodes {
		p.Nodes[i].Enabled = false
	}
	body, err := Clash(p)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	if _, err := SingBox(p); err != nil {
		t.Fatal(err)
	}
}
