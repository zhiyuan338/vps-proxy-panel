package app

import (
	"net"
	"net/netip"
	"slices"
	"testing"

	"github.com/sagernet/netlink"
	"golang.org/x/sys/unix"
)

func TestChooseIPv6(t *testing.T) {
	host := netip.MustParseAddr("192.0.2.8")
	addr := func(s string, index, flags int) netlink.Addr {
		return netlink.Addr{IPNet: &net.IPNet{IP: net.ParseIP(s)}, LinkIndex: index, Flags: flags}
	}
	fixed := unix.IFA_F_PERMANENT
	addrs := []netlink.Addr{
		addr(host.String(), 2, 0), addr("2001:db8::1", 3, fixed),
		addr("fe80::1", 2, fixed), addr("fd00::1", 2, fixed),
	}
	for _, flag := range []int{unix.IFA_F_TEMPORARY, unix.IFA_F_DEPRECATED, unix.IFA_F_TENTATIVE, unix.IFA_F_DADFAILED} {
		addrs = append(addrs, addr("2001:db8::2", 2, fixed|flag))
	}
	if chooseIPv6(host, addrs) != "" {
		t.Fatal("advertised an unusable address")
	}
	addrs = append(addrs, addr("2001:db8::3", 2, 0))
	if chooseIPv6(host, addrs) != "2001:db8::3" {
		t.Fatal("missing non-temporary SLAAC address")
	}
	addrs = append(addrs, addr("2001:db8::9", 2, fixed), addr("2001:db8::8", 2, fixed))
	for range 2 {
		if chooseIPv6(host, addrs) != "2001:db8::8" || chooseIPv6(host.Next(), addrs) != "" {
			t.Fatal("expected stable address on the matching interface only")
		}
		slices.Reverse(addrs)
	}
}
