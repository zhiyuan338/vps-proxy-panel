package sub

import (
	"fmt"
	"io"
	"strings"
)

// Keep explicit service domains ahead of geodata. Do not block shared CDNs
// or send unrelated captcha and telemetry services through this group.
var anthropicDomains = []string{
	"anthropic.com", "anthropic.team", "claude.ai", "claude.com", "claudeusercontent.com",
	"claude.app", "claude.dev", "claude.new", "claude.site", "claudeacademy.com",
	"claudemcpclient.com", "claudemcpcontent.com", "claudepages.dev", "claudestudio.com",
	"clau.de", "ant.dev", "antspace.dev",
}

// Inbound ranges only: https://platform.claude.com/docs/en/api/ip-addresses
var anthropicNetworks = []string{"160.79.104.0/23", "153.61.224.0/22", "2607:6bc0::/48"}

func writeAnthropicRules(w io.Writer) {
	for _, domain := range anthropicDomains {
		fmt.Fprintf(w, "  - DOMAIN-SUFFIX,%s,Anthropic\n", domain)
	}
	for _, network := range anthropicNetworks {
		kind := "IP-CIDR"
		if strings.Contains(network, ":") {
			kind = "IP-CIDR6"
		}
		fmt.Fprintf(w, "  - %s,%s,Anthropic,no-resolve\n", kind, network)
	}
}

// sing-box uses the existing proxy selector, which only contains real nodes
// and their urltest group when at least one node is enabled.
func anthropicRule(match string, values []string, target, tag string, available bool) obj {
	rule := obj{match: values}
	if available {
		rule[target] = tag
	} else {
		rule["action"] = "reject"
	}
	return rule
}
