package sub

import (
	"encoding/json"
	"net/netip"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestServiceRouting(t *testing.T) {
	for _, available := range []bool{true, false} {
		p := params(t)
		if !available {
			p.Nodes = nil
		}
		y, err := Clash(p)
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			Groups []clashGroup `yaml:"proxy-groups"`
			Rules  []string
			DNS    struct {
				Listen string
				Policy map[string][]string `yaml:"nameserver-policy"`
			}
		}
		if err := yaml.Unmarshal(y, &c); err != nil {
			t.Fatal(err)
		}
		group := c.Groups[2]
		want := []string{"REJECT"}
		if available {
			want = []string{"Proxy", "REJECT"}
			for _, g := range c.Groups[:2] {
				if slices.Contains(g.Proxies, "DIRECT") {
					t.Fatal("direct fallback")
				}
			}
		}
		if group.Name != "Anthropic" || group.EmptyFallback != "REJECT" || !slices.Equal(group.Proxies, want) {
			t.Fatalf("unexpected group %+v", group)
		}
		if c.DNS.Listen != "127.0.0.1:1053" || !slices.Contains(c.Rules, "GEOSITE,cn,DIRECT") || c.Rules[len(c.Rules)-1] != "MATCH,Proxy" {
			t.Fatal("unexpected resolver or default routing")
		}
		for i, d := range anthropicDomains {
			if c.Rules[i] != "DOMAIN-SUFFIX,"+d+",Anthropic" || !slices.Equal(c.DNS.Policy["+."+d], []string{"https://1.1.1.1/dns-query#Anthropic", "https://8.8.8.8/dns-query#Anthropic"}) {
				t.Fatalf("missing priority match or DNS policy for %s", d)
			}
		}
		for i, network := range anthropicNetworks {
			typ := "IP-CIDR"
			if netip.MustParsePrefix(network).Addr().Is6() {
				typ = "IP-CIDR6"
			}
			if c.Rules[len(anthropicDomains)+i] != typ+","+network+",Anthropic,no-resolve" {
				t.Fatal(network)
			}
		}
		body, err := SingBox(p)
		if err != nil {
			t.Fatal(err)
		}
		type rule struct {
			Server, Action, Outbound string
			Domains                  []string `json:"domain_suffix"`
			Networks                 []string `json:"ip_cidr"`
		}
		var sb struct{ DNS, Route struct{ Rules []rule } }
		if err := json.Unmarshal(body, &sb); err != nil {
			t.Fatal(err)
		}
		dns, domain, ip := sb.DNS.Rules[0], sb.Route.Rules[2], sb.Route.Rules[3]
		if !slices.Equal(dns.Domains, anthropicDomains) || !slices.Equal(domain.Domains, anthropicDomains) || !slices.Equal(ip.Networks, anthropicNetworks) {
			t.Fatal("sing-box policy drift")
		}
		if available {
			if dns.Server != "dns-proxy" || domain.Outbound != "proxy" || ip.Outbound != "proxy" {
				t.Fatal("proxy routing")
			}
		} else if dns.Action != "reject" || domain.Action != "reject" || ip.Action != "reject" {
			t.Fatal("inactive key must reject")
		}
	}
}
