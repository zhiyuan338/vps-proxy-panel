package app

import (
	"net/netip"
	"os"
	"strings"
)

var globalUnicast = netip.MustParsePrefix("2000::/3")

// Only advertise public unicast addresses. A missing or invalid address must
// leave the original subscription usable, including on single-stack servers.
func publicIPv6(ip netip.Addr) bool {
	return globalUnicast.Contains(ip)
}

func subscriptionIPv6(host string) string {
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Is4() {
		return ""
	}
	if value := strings.TrimSpace(os.Getenv("VPSP_IPV6")); value != "" {
		addr, err := netip.ParseAddr(value)
		if err != nil || !publicIPv6(addr) {
			return "" // includes the explicit "off" setting
		}
		return addr.String()
	}
	return detectIPv6(ip)
}
