package app

import (
	"net/netip"

	"github.com/sagernet/netlink"
	"golang.org/x/sys/unix"
)

func detectIPv6(host netip.Addr) string {
	addresses, err := netlink.AddrList(nil, netlink.FAMILY_ALL)
	if err != nil {
		return ""
	}
	return chooseIPv6(host, addresses)
}

// Match the configured IPv4 interface, never a container, VPN or other NIC.
// Prefer permanent addresses, then break ties independently of enumeration order.
func chooseIPv6(host netip.Addr, addresses []netlink.Addr) string {
	var index int
	for _, a := range addresses {
		if a.IPNet != nil && a.IP.Equal(host.AsSlice()) {
			index = a.LinkIndex
			break
		}
	}
	if index <= 0 {
		return ""
	}
	const bad = unix.IFA_F_TEMPORARY | unix.IFA_F_DEPRECATED | unix.IFA_F_TENTATIVE | unix.IFA_F_DADFAILED
	var best netip.Addr
	var permanent bool
	for _, a := range addresses {
		if a.LinkIndex != index || a.IPNet == nil || a.Flags&bad != 0 || a.Scope != unix.RT_SCOPE_UNIVERSE {
			continue
		}
		ip, ok := netip.AddrFromSlice(a.IP)
		if !ok || !publicIPv6(ip) {
			continue
		}
		fixed := a.Flags&unix.IFA_F_PERMANENT != 0
		if !best.IsValid() || (fixed && !permanent) || (fixed == permanent && ip.Less(best)) {
			best, permanent = ip, fixed
		}
	}
	if !best.IsValid() {
		return ""
	}
	return best.String()
}
