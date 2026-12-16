// Package sub renders subscriptions for one key in the format the client
// understands: mihomo (Clash) YAML, sing-box JSON, or base64 share links.
package sub

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"vpsp/internal/core"
	"vpsp/internal/store"
)

//go:embed templates/clash-head.yaml
var clashHead string

//go:embed templates/clash-rules.yaml
var clashRules string

const (
	FormatClash   = "clash"
	FormatSingBox = "singbox"
	FormatBase64  = "base64"
)

// DetectFormat picks the format from an explicit ?format= value or the User-Agent.
func DetectFormat(explicit, userAgent string) string {
	switch strings.ToLower(explicit) {
	case FormatClash, "mihomo", "yaml":
		return FormatClash
	case FormatSingBox, "sing-box", "json":
		return FormatSingBox
	case FormatBase64, "v2ray", "links":
		return FormatBase64
	}
	ua := strings.ToLower(userAgent)
	for _, s := range []string{"clash", "mihomo", "stash", "verge", "nekobox"} {
		if strings.Contains(ua, s) {
			return FormatClash
		}
	}
	for _, s := range []string{"sing-box", "singbox", "sfi", "sfa", "sfm", "sft"} {
		if strings.Contains(ua, s) {
			return FormatSingBox
		}
	}
	return FormatBase64
}

// Params is what every format needs.
type Params struct {
	Host     string // original endpoint and TLS verification identity
	IPv6     string // optional second endpoint, never used as the certificate name
	onlyV6   bool
	Label    string // prefix for node names, e.g. "VPS"
	Insecure bool   // certificate is self-signed
	Nodes    []store.Node
	Key      store.Key
}

type node struct {
	store.Node
	name  string
	host  string
	extra core.NodeExtra
}

// SelectStack filters a per-request copy. Never accept a server address from a URL.
func (p *Params) SelectStack(stack string) bool {
	switch strings.ToLower(stack) {
	case "", "dual":
		return true
	case "ipv4":
		p.IPv6 = ""
		return net.ParseIP(p.Host).To4() != nil
	case "ipv6":
		if p.IPv6 == "" {
			return strings.Contains(p.Host, ":")
		}
		p.onlyV6 = true
		return true
	default:
		return false
	}
}

func (p Params) nodes() []node {
	var out []node
	for _, n := range p.Nodes {
		if !n.Enabled {
			continue
		}
		name := n.Name
		if p.Label != "" {
			name = p.Label + "-" + n.Name
		}
		out = append(out, node{Node: n, name: name, host: p.Host, extra: core.ParseExtra(n)})
	}
	// Append a second block so existing names, positions and default stay intact.
	if p.IPv6 != "" {
		start := len(out)
		for _, n := range out {
			n.host = p.IPv6
			n.name += "-v6"
			out = append(out, n)
		}
		if p.onlyV6 {
			return out[start:]
		}
	}
	return out
}

func hostPort(host string, port int) string { return net.JoinHostPort(host, strconv.Itoa(port)) }

// Links returns one share link per enabled node, in node order.
func Links(p Params) []string {
	var out []string
	for _, n := range p.nodes() {
		k := p.Key.ForNode(n.ID)
		frag := "#" + url.PathEscape(n.name)
		hp := hostPort(n.host, n.Port)
		q := url.Values{}
		switch n.ID {
		case core.NodeReality:
			q.Set("encryption", "none")
			q.Set("flow", "xtls-rprx-vision")
			q.Set("security", "reality")
			q.Set("sni", n.SNI)
			q.Set("fp", "chrome")
			q.Set("pbk", n.extra.PublicKey)
			q.Set("sid", n.extra.ShortID)
			q.Set("type", "tcp")
			out = append(out, "vless://"+k.UUID+"@"+hp+"?"+q.Encode()+frag)
		case core.NodeHy2:
			q.Set("alpn", "h3")
			q.Set("sni", p.Host)
			if p.Insecure {
				q.Set("insecure", "1")
			}
			out = append(out, "hysteria2://"+url.User(k.Password).String()+"@"+hp+"?"+q.Encode()+frag)
		case core.NodeTUIC:
			q.Set("congestion_control", "bbr")
			q.Set("alpn", "h3")
			q.Set("sni", p.Host)
			if p.Insecure {
				q.Set("allow_insecure", "1")
			}
			out = append(out, "tuic://"+url.UserPassword(k.UUID, k.Password).String()+"@"+hp+"?"+q.Encode()+frag)
		case core.NodeAnyTLS:
			q.Set("sni", p.Host)
			if p.Insecure {
				q.Set("insecure", "1")
			}
			out = append(out, "anytls://"+url.User(k.Password).String()+"@"+hp+"?"+q.Encode()+frag)
		case core.NodeVMessWS:
			v := map[string]string{
				"v": "2", "ps": n.name, "add": n.host, "port": strconv.Itoa(n.Port), "id": k.UUID,
				"aid": "0", "scy": "auto", "net": "ws", "type": "none", "host": "", "path": n.extra.Path, "tls": "",
			}
			b, _ := json.Marshal(v)
			out = append(out, "vmess://"+base64.StdEncoding.EncodeToString(b))
		}
	}
	return out
}

func Base64(p Params) []byte {
	return []byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(Links(p), "\n"))))
}

// ---------- mihomo / Clash ----------

type realityOpts struct {
	PublicKey string `yaml:"public-key"`
	ShortID   string `yaml:"short-id"`
}

type wsOpts struct {
	Path string `yaml:"path"`
}

type clashProxy struct {
	Name           string       `yaml:"name"`
	Type           string       `yaml:"type"`
	Server         string       `yaml:"server"`
	Port           int          `yaml:"port"`
	UUID           string       `yaml:"uuid,omitempty"`
	Password       string       `yaml:"password,omitempty"`
	AlterID        *int         `yaml:"alterId,omitempty"`
	Cipher         string       `yaml:"cipher,omitempty"`
	Network        string       `yaml:"network,omitempty"`
	TLS            bool         `yaml:"tls,omitempty"`
	UDP            bool         `yaml:"udp,omitempty"`
	Flow           string       `yaml:"flow,omitempty"`
	ServerName     string       `yaml:"servername,omitempty"`
	SNI            string       `yaml:"sni,omitempty"`
	ALPN           []string     `yaml:"alpn,omitempty"`
	Congestion     string       `yaml:"congestion-controller,omitempty"`
	UDPRelayMode   string       `yaml:"udp-relay-mode,omitempty"`
	Fingerprint    string       `yaml:"client-fingerprint,omitempty"`
	RealityOpts    *realityOpts `yaml:"reality-opts,omitempty"`
	WSOpts         *wsOpts      `yaml:"ws-opts,omitempty"`
	SkipCertVerify bool         `yaml:"skip-cert-verify,omitempty"`
}

type clashGroup struct {
	EmptyFallback string   `yaml:"empty-fallback,omitempty"`
	Name          string   `yaml:"name"`
	Type          string   `yaml:"type"`
	Proxies       []string `yaml:"proxies"`
	URL           string   `yaml:"url,omitempty"`
	Interval      int      `yaml:"interval,omitempty"`
	Tolerance     int      `yaml:"tolerance,omitempty"`
}

func Clash(p Params) ([]byte, error) {
	var proxies []clashProxy
	var names []string
	zero := 0
	for _, n := range p.nodes() {
		k := p.Key.ForNode(n.ID)
		c := clashProxy{Name: n.name, Server: n.host, Port: n.Port}
		switch n.ID {
		case core.NodeReality:
			c.Type, c.UUID, c.Network, c.TLS, c.UDP, c.Flow = "vless", k.UUID, "tcp", true, true, "xtls-rprx-vision"
			c.ServerName, c.Fingerprint = n.SNI, "chrome"
			c.RealityOpts = &realityOpts{PublicKey: n.extra.PublicKey, ShortID: n.extra.ShortID}
		case core.NodeHy2:
			c.Type, c.Password, c.SNI, c.ALPN, c.SkipCertVerify = "hysteria2", k.Password, p.Host, []string{"h3"}, p.Insecure
		case core.NodeTUIC:
			c.Type, c.UUID, c.Password, c.SNI, c.ALPN = "tuic", k.UUID, k.Password, p.Host, []string{"h3"}
			c.Congestion, c.UDPRelayMode, c.SkipCertVerify = "bbr", "native", p.Insecure
		case core.NodeAnyTLS:
			c.Type, c.Password, c.SNI, c.UDP, c.Fingerprint, c.SkipCertVerify = "anytls", k.Password, p.Host, true, "chrome", p.Insecure
		case core.NodeVMessWS:
			c.Type, c.UUID, c.AlterID, c.Cipher, c.UDP, c.Network = "vmess", k.UUID, &zero, "auto", true, "ws"
			c.WSOpts = &wsOpts{Path: n.extra.Path}
		default:
			continue
		}
		proxies = append(proxies, c)
		names = append(names, n.name)
	}
	anthropic := []string{"Proxy", "REJECT"}
	if len(proxies) == 0 {
		// Clients reject a config whose group is empty; DIRECT keeps it loadable.
		names = []string{"DIRECT"}
		anthropic = []string{"REJECT"}
	}
	groups := []clashGroup{
		{Name: "Proxy", Type: "select", Proxies: append(append([]string{}, names...), "Auto")},
		{Name: "Auto", Type: "url-test", Proxies: names, URL: "https://www.gstatic.com/generate_204", Interval: 300, Tolerance: 50},
		{Name: "Anthropic", Type: "select", Proxies: anthropic, EmptyFallback: "REJECT"},
	}
	body, err := yaml.Marshal(map[string]any{"proxies": proxies})
	if err != nil {
		return nil, err
	}
	gbody, err := yaml.Marshal(map[string]any{"proxy-groups": groups})
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	head := clashHead
	if p.IPv6 != "" || strings.Contains(p.Host, ":") {
		// Allow dialing IPv6 literals without changing DNS AAAA or routing policy.
		head = strings.Replace(head, "\nipv6: false\n", "\nipv6: true\n", 1)
	}
	b.WriteString(head)
	// The final section of clash-head is dns.nameserver-policy.
	for _, domain := range anthropicDomains {
		fmt.Fprintf(&b, "    \"+.%s\": [\"https://1.1.1.1/dns-query#Anthropic\", \"https://8.8.8.8/dns-query#Anthropic\"]\n", domain)
	}
	b.WriteString("\n")
	if len(proxies) == 0 {
		b.WriteString("proxies: []\n")
	} else {
		b.Write(body)
	}
	b.WriteString("\n")
	b.Write(gbody)
	b.WriteString("\n")
	b.WriteString("rules:\n")
	writeAnthropicRules(&b)
	b.WriteString(clashRules)
	return []byte(b.String()), nil
}

// ---------- sing-box ----------

type obj = map[string]any

func SingBox(p Params) ([]byte, error) {
	var outs []obj
	var names []string
	for _, n := range p.nodes() {
		k := p.Key.ForNode(n.ID)
		o := obj{"tag": n.name, "server": n.host, "server_port": n.Port}
		tlsCert := obj{"enabled": true, "server_name": p.Host}
		if p.Insecure {
			tlsCert["insecure"] = true
		}
		switch n.ID {
		case core.NodeReality:
			o["type"], o["uuid"], o["flow"] = "vless", k.UUID, "xtls-rprx-vision"
			o["tls"] = obj{
				"enabled": true, "server_name": n.SNI,
				"utls":    obj{"enabled": true, "fingerprint": "chrome"},
				"reality": obj{"enabled": true, "public_key": n.extra.PublicKey, "short_id": n.extra.ShortID},
			}
		case core.NodeHy2:
			o["type"], o["password"] = "hysteria2", k.Password
			tlsCert["alpn"] = []string{"h3"}
			o["tls"] = tlsCert
		case core.NodeTUIC:
			o["type"], o["uuid"], o["password"], o["congestion_control"] = "tuic", k.UUID, k.Password, "bbr"
			tlsCert["alpn"] = []string{"h3"}
			o["tls"] = tlsCert
		case core.NodeAnyTLS:
			o["type"], o["password"] = "anytls", k.Password
			o["tls"] = tlsCert
		case core.NodeVMessWS:
			o["type"], o["uuid"], o["security"], o["alter_id"] = "vmess", k.UUID, "auto", 0
			o["transport"] = obj{"type": "ws", "path": n.extra.Path}
		default:
			continue
		}
		outs = append(outs, o)
		names = append(names, n.name)
	}
	selector := append(append([]string{}, names...), "auto")
	auto := names
	if len(names) == 0 {
		selector, auto = []string{"direct"}, []string{"direct"}
	}
	outbounds := []obj{
		{"type": "selector", "tag": "proxy", "outbounds": selector, "default": selector[0]},
		{"type": "urltest", "tag": "auto", "outbounds": auto, "url": "https://www.gstatic.com/generate_204", "interval": "5m", "tolerance": 50},
	}
	outbounds = append(outbounds, outs...)
	outbounds = append(outbounds, obj{"type": "direct", "tag": "direct"})

	ruleSet := func(tag, path string) obj {
		return obj{"type": "remote", "tag": tag, "format": "binary",
			"update_interval": "24h",
			"url":             "https://testingcf.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@sing/geo/" + path}
	}
	cfg := obj{
		"log": obj{"level": "warn"},
		"dns": obj{
			"servers": []obj{
				{"type": "https", "tag": "dns-cn", "server": "223.5.5.5"},
				{"type": "https", "tag": "dns-proxy", "server": "1.1.1.1", "detour": "proxy"},
			},
			"rules": []obj{
				anthropicRule("domain_suffix", anthropicDomains, "server", "dns-proxy", len(names) > 0),
				{"rule_set": "geosite-cn", "server": "dns-cn"},
				{"rule_set": "geosite-geolocation-!cn", "server": "dns-proxy"},
			},
			"final":    "dns-proxy",
			"strategy": "ipv4_only",
		},
		"inbounds": []obj{
			{"type": "tun", "tag": "tun-in", "address": []string{"172.19.0.1/30"}, "auto_route": true, "strict_route": true},
			{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 2080},
		},
		"outbounds": outbounds,
		"route": obj{
			"rule_set": []obj{
				ruleSet("geosite-cn", "geosite/cn.srs"),
				ruleSet("geoip-cn", "geoip/cn.srs"),
				ruleSet("geosite-geolocation-!cn", "geosite/geolocation-!cn.srs"),
			},
			"rules": []obj{
				{"action": "sniff"},
				{"protocol": "dns", "action": "hijack-dns"},
				anthropicRule("domain_suffix", anthropicDomains, "outbound", "proxy", len(names) > 0),
				anthropicRule("ip_cidr", anthropicNetworks, "outbound", "proxy", len(names) > 0),
				{"ip_is_private": true, "outbound": "direct"},
				{"clash_mode": "Direct", "outbound": "direct"},
				{"clash_mode": "Global", "outbound": "proxy"},
				{"rule_set": []string{"geosite-cn", "geoip-cn"}, "outbound": "direct"},
			},
			"final":                   "proxy",
			"auto_detect_interface":   true,
			"default_domain_resolver": "dns-cn",
		},
		"experimental": obj{
			"cache_file": obj{"enabled": true},
			"clash_api":  obj{"external_controller": "127.0.0.1:9090"},
		},
	}
	return json.MarshalIndent(cfg, "", "  ")
}

// Render returns the body, content type and file extension for a format.
func Render(format string, p Params) (body []byte, contentType, ext string, err error) {
	switch format {
	case FormatClash:
		body, err = Clash(p)
		return body, "text/yaml; charset=utf-8", "yaml", err
	case FormatSingBox:
		body, err = SingBox(p)
		return body, "application/json; charset=utf-8", "json", err
	default:
		return Base64(p), "text/plain; charset=utf-8", "txt", nil
	}
}

// UserInfo builds the Subscription-Userinfo header value.
func UserInfo(up, down, total, expire int64) string {
	s := fmt.Sprintf("upload=%d; download=%d; total=%d", up, down, total)
	if expire > 0 {
		s += fmt.Sprintf("; expire=%d", expire)
	}
	return s
}
